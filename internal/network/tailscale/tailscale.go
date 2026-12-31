// Package tailscale joins one tailnet with tsnet in custom-TUN mode and
// implements network.Network, network.Authenticator and network.Resolver.
//
// The TUN is in memory: Send puts packets into it, and packets from the
// tailnet go to Options.Receive after tsnet applies the tailnet's ACLs.
// Peers can always connect to TCP port 1, tsnet's own peer API. tsnet
// handles it internally, so those connections never reach the memory TUN.
package tailscale

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"tailscale.com/client/local"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/netmon"
	"tailscale.com/net/netx"
	"tailscale.com/net/tsaddr"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// pollInterval is how often the status is re-read without a notification
// from tsnet. Peer paths (direct or relayed) change without one. It is also
// how often setting RouteAll is retried.
const pollInterval = 5 * time.Second

// Network is one tailnet. Create it with New.
type Network struct {
	cfg     Config
	opts    Options
	log     *slog.Logger
	changed chan struct{}
	refresh chan struct{} // wakes the refresh loop; capacity 1

	// staleControl wakes closeStaleLoop; capacity 1.
	staleControl chan struct{}

	// Set before Start; tests change them.
	pollInterval time.Duration
	boundDial    netx.DialFunc // nil: dialBound
	routedDial   netx.DialFunc
	lookupIP     func(ctx context.Context, host string) ([]netip.Addr, error)
	editPrefs    func(context.Context, *ipn.MaskedPrefs) (*ipn.Prefs, error)                       // nil: lc.EditPrefs
	derpMap      func(context.Context) (*tailcfg.DERPMap, error)                                   // nil: lc.CurrentDERPMap
	sendPing     func(context.Context, netip.Addr, tailcfg.PingType) (*ipnstate.PingResult, error) // nil: lc.Ping

	closeOnce sync.Once

	// dev is set once tsnet has started, and stays set after Close.
	dev atomic.Pointer[memTUN]

	// monitor is tsnet's network monitor while tsnet runs. SystemChanged
	// reads it without mu, which Start and Close can hold for a long time.
	monitor atomic.Pointer[netmon.Monitor]

	// status is the published snapshot. It is replaced under mu and never
	// modified, so Status reads it without locking.
	status atomic.Pointer[network.Status]

	mu     sync.Mutex
	phase  phase
	srv    *tsnet.Server
	lc     *local.Client
	ctx    context.Context
	cancel context.CancelFunc // cancels ctx; Close calls it
	wg     sync.WaitGroup     // what Close waits for: the loops and calls; see call

	showLoginURL bool   // Login was called without an auth key
	loggingIn    bool   // Login was called, and Logout was not
	errMsg       string // last error the backend sent on the IPN bus
	// authKey is the key of the last Login, kept until the next Login,
	// Logout or Close only to remove it from the backend's errors. tsnet's
	// control client holds it as long.
	authKey string

	// gen changes whenever Login or Logout changes the fields above, and
	// once the backend has logged out. A status read that started under an
	// older gen is dropped: it may show a login URL from before Login reset
	// it or the peers of the account that Logout has left.
	gen uint64
}

type phase int

const (
	phaseNew phase = iota
	phaseStarted
	phaseClosed
)

var (
	_ network.Network       = (*Network)(nil)
	_ network.Authenticator = (*Network)(nil)
	_ network.Resolver      = (*Network)(nil)
)

// New checks cfg and opts and returns a stopped network.
func New(cfg Config, opts Options) (*Network, error) {
	if cfg.Name == "" {
		return nil, errors.New("tailscale: Config.Name is empty")
	}
	if cfg.Hostname == "" {
		return nil, errors.New("tailscale: Config.Hostname is empty")
	}
	if cfg.ControlURL != "" {
		u, err := url.Parse(cfg.ControlURL)
		if err != nil {
			return nil, fmt.Errorf("tailscale: Config.ControlURL: %w", err)
		}
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, fmt.Errorf("tailscale: Config.ControlURL %q is not an http or https URL", cfg.ControlURL)
		}
	}
	if opts.StateDir == "" {
		return nil, errors.New("tailscale: Options.StateDir is empty")
	}
	if !filepath.IsAbs(opts.StateDir) {
		return nil, fmt.Errorf("tailscale: Options.StateDir %q is not absolute", opts.StateDir)
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	n := &Network{
		cfg:          cfg,
		opts:         opts,
		log:          log,
		changed:      make(chan struct{}, 1),
		refresh:      make(chan struct{}, 1),
		staleControl: make(chan struct{}, 1),
		pollInterval: pollInterval,
		routedDial:   dialRouted,
		lookupIP:     lookupIP,
	}
	n.status.Store(&network.Status{State: network.Stopped})
	return n, nil
}

// Name returns the network's name from the configuration.
func (n *Network) Name() string { return n.cfg.Name }

// Status returns the current snapshot without blocking.
func (n *Network) Status() network.Status { return *n.status.Load() }

// Changed receives a value after Status may have changed.
func (n *Network) Changed() <-chan struct{} { return n.changed }

// SystemChanged implements network.Network.
//
// tsnet notices by itself when a physical interface or its address changes,
// but not when a proxy starts or stops. So connections to the control server
// that go through one are checked here; see closeStale.
//
// Of the rest, only sleep matters: tsnet finds out about that by looking at
// the clock every 15 seconds, and telling its network monitor saves the wait.
// The monitor decides itself whether the sockets have to be opened again.
func (n *Network) SystemChanged(slept bool) {
	n.checkControl()
	if !slept {
		return
	}
	if mon := n.monitor.Load(); mon != nil {
		mon.InjectEvent() // does not block
	}
}

// Send queues a copy of pkt for the tailnet, without blocking. It reports
// false if it dropped pkt: the queue is full, the network is not running, pkt
// is empty or longer than Tailscale's MTU, 1280 bytes, or it goes to tsnet
// itself; see toService. It does not allocate.
func (n *Network) Send(pkt []byte) bool {
	dev := n.dev.Load()
	return dev != nil && !toService(pkt) && dev.send(pkt)
}

// tsnet serves this device at 100.100.100.100 and fd7a:115c:a1e0::53.
var (
	serviceIPv4 = tsaddr.TailscaleServiceIP().As4()
	serviceIPv6 = tsaddr.TailscaleServiceIPv6().As16()
)

// toService reports whether pkt goes to one of tsnet's service addresses.
// They are never a peer's: tsnet takes such a packet itself, whatever the
// protocol and port, and answers DNS queries there. A query sent this way
// would get past the checks in QueryDNS, and its answer past Polynet's DNS
// server, which puts its own addresses into it.
func toService(pkt []byte) bool {
	switch {
	case len(pkt) >= 20 && pkt[0]>>4 == 4:
		return [4]byte(pkt[16:20]) == serviceIPv4
	case len(pkt) >= 40 && pkt[0]>>4 == 6:
		return [16]byte(pkt[24:40]) == serviceIPv6
	}
	return false
}

// Start starts tsnet and returns without waiting for it to connect. If
// tsnet cannot start, Start returns a *problem.Error with a
// network_start_failed problem, and Status shows the same problem.
func (n *Network) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	switch n.phase {
	case phaseStarted:
		return errors.New("tailscale: already started")
	case phaseClosed:
		return errors.New("tailscale: closed")
	}
	n.phase = phaseStarted
	n.publishLocked(network.Status{State: network.Starting})

	if !n.opts.UploadLogs {
		disableLogUpload()
	}
	if err := os.MkdirAll(n.opts.StateDir, 0o700); err != nil {
		return n.failLocked(err)
	}
	port, err := n.udpPort()
	if err != nil {
		return n.failLocked(err)
	}

	dev := newMemTUN(n.opts.Receive)
	srv := &tsnet.Server{
		Dir:        n.opts.StateDir,
		Hostname:   n.cfg.Hostname,
		ControlURL: n.controlURL(),
		Port:       port,
		Tun:        dev,
		Logf:       keepBound(n.log, logf(n.log, slog.LevelDebug)),
		UserLogf:   skipRepeats(logf(n.log, slog.LevelInfo)),
	}
	control := n.controlDialer(srv)
	srv.SystemDial = control.dial
	if err := srv.Start(); err != nil {
		srv.Close()
		dev.Close()
		return n.failLocked(err)
	}
	lc, err := srv.LocalClient()
	if err != nil { // not reached: Start succeeded
		srv.Close()
		return n.failLocked(err)
	}
	dialer := srv.Sys().Dialer.Get()
	keepInTailnet(dialer, n.inTailnet(dialer)) // before the first QueryDNS and Send
	n.srv, n.lc = srv, lc
	if n.editPrefs == nil {
		n.editPrefs = lc.EditPrefs
	}
	if n.derpMap == nil {
		n.derpMap = lc.CurrentDERPMap
	}
	if n.sendPing == nil {
		n.sendPing = lc.Ping
	}
	n.dev.Store(dev)
	n.monitor.Store(srv.Sys().NetMon.Get())

	n.ctx, n.cancel = context.WithCancel(context.Background())
	n.wg.Add(3)
	go n.watchLoop(n.ctx)
	go n.refreshLoop(n.ctx)
	go n.closeStaleLoop(n.ctx, control)
	n.poke()
	return nil
}

// controlURL is cfg.ControlURL with the default filled in, so tsnet does
// not fall back to the TS_CONTROL_URL environment variable.
func (n *Network) controlURL() string {
	if n.cfg.ControlURL == "" {
		return ipn.DefaultControlURL
	}
	return n.cfg.ControlURL
}

// failLocked records that tsnet could not start.
func (n *Network) failLocked(err error) error {
	n.log.Error("tailscale: start failed", "err", err)
	p := startFailed(n.cfg.Name, err.Error())
	n.publishLocked(network.Status{State: network.Failed, Problems: []problem.Problem{p}})
	return &problem.Error{Problems: []problem.Problem{p}, Err: err}
}

// Close stops tsnet and every goroutine, and waits for running calls to
// Options.Receive; there are none after it returns. If another Close is
// running, it waits for that one to finish.
func (n *Network) Close() error {
	n.closeOnce.Do(n.close)
	return nil
}

func (n *Network) close() {
	n.mu.Lock()
	n.publishLocked(network.Status{State: network.Stopped})
	n.phase = phaseClosed // after publishing: no signals from now on
	n.authKey = ""
	n.monitor.Store(nil)
	srv, dev, cancel := n.srv, n.dev.Load(), n.cancel
	n.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	n.wg.Wait()
	if srv != nil {
		srv.Close() // closes the TUN too
	}
	if dev != nil {
		dev.Close()
	}
	// Drop a signal sent before Close, so none is received after it.
	select {
	case <-n.changed:
	default:
	}
}

// Login starts a login. Without an auth key it is interactive: the URL
// appears in Status.LoginURL. With one, no URL appears. If the control
// server rejects the login, Status shows a login_failed problem until the
// next Login or Logout. The key is not logged, and neither errors nor
// Status contain it.
//
// When Login returns, Status no longer shows the previous login's
// login_failed problem or login URL; what it shows comes from this login.
func (n *Network) Login(ctx context.Context, authKey string) error {
	lc, err := n.client()
	if err != nil {
		return err
	}
	n.beginLogin(true, authKey)
	defer n.poke()

	// As "tailscale up" does: Start sets the prefs and the key, then
	// StartLoginInteractive registers a fresh node key. Setting the prefs
	// matters after Logout, which replaces them with defaults: Tailscale's
	// control server and the OS host name. Start also drops the login URL
	// tsnet asked for when it started, so the URL shown is this login's.
	if err := lc.Start(ctx, ipn.Options{AuthKey: authKey, UpdatePrefs: n.prefs()}); err != nil {
		return loginError(err, authKey)
	}
	// A rejection of this login can arrive before Start returns, and is
	// cleared here with any from the old client; it comes again, because
	// StartLoginInteractive makes the control client try again at once.
	n.loginStarted(authKey == "")
	if err := lc.StartLoginInteractive(ctx); err != nil {
		return loginError(err, authKey)
	}
	return nil
}

// Logout logs out. When it returns without an error, the state is NeedsLogin
// and Status has nothing left of the account: not this device's addresses,
// nor peers or DNS domains. They stay away until the next Login. If Logout
// fails, Status goes on showing what the backend says. Either way it shows no
// login_failed problem and no login URL.
func (n *Network) Logout(ctx context.Context) error {
	lc, err := n.client()
	if err != nil {
		return err
	}
	n.beginLogin(false, "")
	defer n.poke()

	if err := lc.Logout(ctx); err != nil {
		return fmt.Errorf("tailscale: logout: %w", err)
	}
	n.loggedOut()
	return nil
}

// beginLogin starts a Login (loggingIn, with authKey as its key) or a
// Logout. See newLoginGenLocked.
func (n *Network) beginLogin(loggingIn bool, authKey string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.loggingIn = loggingIn
	n.authKey = authKey
	n.newLoginGenLocked(false)
}

// loginStarted is called once Login's LocalClient.Start has returned. The
// backend now has a new control client: errors and login URLs from the
// old one are gone, so the URL can be shown if showLoginURL.
func (n *Network) loginStarted(showLoginURL bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.newLoginGenLocked(showLoginURL)
}

// loggedOut is called once the backend has logged out. It publishes a
// snapshot without the account, and drops status reads in flight, which may
// still have it. Later ones do not: the backend has forgotten the account.
func (n *Network) loggedOut() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.gen++
	n.publishLocked(network.Status{State: network.NeedsLogin})
}

// newLoginGenLocked forgets the last backend error and sets whether the
// login URL is shown. It drops status reads in flight, which may predate
// the change, and publishes the snapshot without a login_failed problem
// or a login URL, so Status shows neither when Login or Logout returns.
// The next read brings back what still applies.
func (n *Network) newLoginGenLocked(showLoginURL bool) {
	n.showLoginURL = showLoginURL
	n.errMsg = ""
	n.gen++

	s := *n.status.Load()
	s.LoginURL = ""
	s.Problems = slices.DeleteFunc(slices.Clone(s.Problems), func(p problem.Problem) bool {
		return p.Code == problem.LoginFailed
	})
	if len(s.Problems) == 0 {
		s.Problems = nil
	}
	n.publishLocked(s)
}

// backendError records an error the backend sent on the IPN bus.
func (n *Network) backendError(msg string) {
	n.mu.Lock()
	msg = hideKey(msg, n.authKey)
	n.errMsg = msg
	n.mu.Unlock()
	n.log.Warn("tailscale: backend error", "err", msg)
}

// prefs are the backend prefs this network runs with: what tsnet sets when
// it starts, and what the refresh loop sets after that.
func (n *Network) prefs() *ipn.Prefs {
	p := ipn.NewPrefs()
	p.Hostname = n.cfg.Hostname
	p.ControlURL = n.controlURL()
	p.WantRunning = true
	p.RouteAll = n.cfg.AcceptRoutes
	return p
}

// client returns the LocalClient if tsnet is running.
func (n *Network) client() (*local.Client, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.phase == phaseNew:
		return nil, errors.New("tailscale: not started")
	case n.phase == phaseClosed:
		return nil, errors.New("tailscale: closed")
	case n.lc == nil:
		return nil, errors.New("tailscale: not running: start failed")
	}
	return n.lc, nil
}

// loginError wraps err and removes authKey from its text.
func loginError(err error, authKey string) error {
	if s := hideKey(err.Error(), authKey); s != err.Error() {
		return errors.New("tailscale: login: " + s)
	}
	return fmt.Errorf("tailscale: login: %w", err)
}

// hideKey replaces authKey in s.
func hideKey(s, authKey string) string {
	if authKey == "" {
		return s
	}
	return strings.ReplaceAll(s, authKey, "[auth key]")
}

// call begins a call to tsnet, unless it is not running. Close waits until the
// caller calls done, and ends the context that call returns.
func (n *Network) call(ctx context.Context) (_ context.Context, done func(), ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.phase != phaseStarted || n.lc == nil {
		return nil, nil, false
	}
	n.wg.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(n.ctx, cancel)
	return ctx, func() {
		stop()
		cancel()
		n.wg.Done()
	}, true
}

// poke asks the refresh loop to re-read the status.
func (n *Network) poke() {
	select {
	case n.refresh <- struct{}{}:
	default:
	}
}

// watchLoop turns IPN bus notifications into refreshes. The bus closes a
// watch that falls behind, so it re-subscribes.
func (n *Network) watchLoop(ctx context.Context) {
	defer n.wg.Done()
	const mask = ipn.NotifyInitialState | ipn.NotifyPeerChanges | ipn.NotifyPeerPatches
	for ctx.Err() == nil {
		w, err := n.lc.WatchIPNBus(ctx, mask)
		if err == nil {
			for {
				nt, err := w.Next()
				if err != nil {
					break
				}
				if nt.ErrMessage != nil {
					n.backendError(*nt.ErrMessage)
				}
				n.poke()
			}
			w.Close()
		}
		if ctx.Err() == nil {
			n.log.Debug("tailscale: IPN bus watch ended; resubscribing", "err", err)
			sleep(ctx, time.Second)
			n.poke() // we may have missed something
		}
	}
}

// refreshLoop re-reads the backend's status when poked, and every
// pollInterval, and publishes a new snapshot if it changed. Each time it
// also checks that RouteAll is as configured.
func (n *Network) refreshLoop(ctx context.Context) {
	defer n.wg.Done()
	var lastRoutesErr string
	var servers cutOff
	var regions regionNames
	t := time.NewTicker(n.pollInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.refresh:
		case <-t.C:
		}
		n.mu.Lock()
		gen := n.gen
		n.mu.Unlock()
		b, err := readBackend(ctx, n.lc)
		if err != nil {
			if ctx.Err() == nil {
				n.log.Debug("tailscale: reading status", "err", err)
			}
			continue
		}
		if err := regions.update(ctx, b.st, gen, time.Now(), n.derpMap); err != nil && ctx.Err() == nil {
			n.log.Debug("tailscale: reading the DERP map", "err", err)
		}
		b.regions = regions.byCode
		routesErr := ""
		if err := n.acceptRoutes(ctx, b.prefs); err != nil {
			if ctx.Err() != nil {
				continue
			}
			routesErr = err.Error()
			if routesErr != lastRoutesErr {
				n.log.Error("tailscale: cannot turn the peers' subnets on or off", "err", err)
			}
		}
		lastRoutesErr = routesErr
		gone := n.isCutOff(&servers, b.st.BackendState == ipn.Running.String())

		n.mu.Lock()
		if n.gen != gen {
			n.poke() // read again
		} else if n.phase == phaseStarted {
			b.routes = n.cfg.AcceptRoutes && routesErr == ""
			b.showLoginURL = n.showLoginURL
			b.loggingIn = n.loggingIn
			b.errMsg = n.errMsg
			s := buildStatus(n.cfg.Name, b)
			s.CutOff = gone && s.State == network.Connected
			n.publishLocked(s)
		}
		n.mu.Unlock()
	}
}

// readBackend asks the backend for its status, DNS configuration and prefs,
// and returns a backend with only those set.
//
// The prefs come last, for two reasons:
//   - They change before the state they cause, so they are at least as new as
//     the state.
//   - On a new network map, the backend hands out the new DNS configuration a
//     moment before its resolver answers by it. It holds its lock in between,
//     and GetPrefs needs that lock, so the resolver has caught up with dns
//     when GetPrefs returns. Otherwise the status could announce new answers
//     too early, and whoever drops the old ones from a cache would get them
//     again.
func readBackend(ctx context.Context, lc *local.Client) (backend, error) {
	var b backend
	var err error
	if b.st, err = lc.Status(ctx); err != nil {
		return backend{}, err
	}
	if b.st.CurrentTailnet != nil {
		// This fails if the network map is gone since Status. The backend
		// sends a notification then, so there is another read.
		if b.dns, err = lc.DNSConfig(ctx); err != nil {
			return backend{}, err
		}
	}
	if b.prefs, err = lc.GetPrefs(ctx); err != nil {
		return backend{}, err
	}
	return b, nil
}

// publishLocked replaces the snapshot with s and signals Changed if it
// differs.
func (n *Network) publishLocked(s network.Status) {
	old := n.status.Load()
	if n.phase == phaseClosed || reflect.DeepEqual(&s, old) {
		return
	}
	if s.State != old.State {
		n.log.Info("tailscale: state changed", "from", old.State, "to", s.State)
	}
	if s.CutOff != old.CutOff {
		n.log.Info("tailscale: the control server and the relays", "gone", s.CutOff)
	}
	n.status.Store(&s)
	select {
	case n.changed <- struct{}{}:
	default:
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
