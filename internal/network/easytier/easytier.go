// Package easytier joins EasyTier networks with easytier-go
// (docs/decisions.md ADR-009, ADR-019). Every network is one instance in a
// Host shared by the whole process.
//
// A network listens on no port. It connects to its configured nodes, and
// through those finds the other members, to which it tries to connect
// directly. sockets decides which sockets easytier-go gets for that.
package easytier

import (
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

var (
	// pollInterval is how often a network asks its instance for peers even
	// without events. Members joining or leaving elsewhere in the network
	// cause no event here, so this bounds how late they show up.
	pollInterval = 2 * time.Second

	// eventDelay is how long after an event the peers are fetched, so that
	// a burst of events causes one fetch and new routes have time to sync.
	eventDelay = 200 * time.Millisecond
)

const (
	rpcTimeout   = 5 * time.Second
	closeTimeout = 10 * time.Second
)

// Network is one EasyTier network. It does not implement
// network.Authenticator: EasyTier has no login.
type Network struct {
	cfg     Config
	nodes   []nodeURL
	noSTUN  bool
	receive network.Receiver // never nil
	owns    func(netip.Addr) bool
	host    *Host
	log     *slog.Logger
	changed chan struct{}
	status  atomic.Pointer[network.Status]
	sockets atomic.Pointer[socketNetwork]
	out     atomic.Pointer[outbound] // nil between instances, in Failed and after Close

	// latencies are the round-trip times to the peers in status that have
	// one, by Peer.ID.
	latencies atomic.Pointer[map[string]time.Duration]

	mu           sync.Mutex
	started      bool
	closed       bool
	cancel       context.CancelFunc
	inst         *corehost.Instance // while running
	closeErr     error
	removeSecret func()
	wg           sync.WaitGroup

	// Only the goroutine of run uses these.
	roster           roster
	links            links
	routes           routeWatch
	instanceStart    time.Time
	offline          offlineWatch
	listRoutes       func(*corehost.Instance, context.Context) ([]*corehost.Route, error)
	lastConnectError string          // the last connect error logged above debug level
	refused          map[string]bool // the IDs of the peers in logRefused's logs
}

var _ network.Network = (*Network)(nil)

// New checks cfg and opts and returns a stopped network.
func New(cfg Config, opts Options) (*Network, error) {
	nodes, err := validate(cfg, opts)
	if err != nil {
		return nil, err
	}
	cfg.Peers, cfg.PublicRoutes = slices.Clone(cfg.Peers), slices.Clone(cfg.PublicRoutes)
	n := &Network{
		cfg:        cfg,
		nodes:      nodes,
		noSTUN:     opts.NoSTUN,
		receive:    opts.Receive,
		owns:       opts.Owns,
		host:       opts.Host,
		log:        opts.Logger,
		changed:    make(chan struct{}, 1),
		refused:    make(map[string]bool),
		listRoutes: (*corehost.Instance).ListRoute,
	}
	if n.log == nil {
		n.log = slog.New(slog.DiscardHandler)
	}
	if n.receive == nil {
		n.receive = func([][]byte, int) {}
	}
	if n.owns == nil {
		n.owns = func(netip.Addr) bool { return false }
	}
	n.latencies.Store(&map[string]time.Duration{})
	n.status.Store(&network.Status{
		State:  network.Stopped,
		Self:   network.Self{Name: cfg.Hostname, Addrs: []netip.Addr{cfg.IPv4.Addr()}},
		Prefix: cfg.IPv4.Masked(),
	})
	return n, nil
}

func (n *Network) Name() string { return n.cfg.Name }

// Start creates the instance and starts it in the background: the first
// network to start also creates the shared easytier-go Host, which takes a
// few seconds. Failures after Start returns put the network in Failed.
// Start fails only when the network was already started or closed.
func (n *Network) Start(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.closed:
		return errors.New("easytier: network is closed")
	case n.started:
		return errors.New("easytier: network already started")
	}
	n.started = true
	n.removeSecret = n.host.redact.add(n.cfg.NetworkSecret)
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	n.cancel = cancel
	n.updateLocked(func(s *network.Status) { s.State = network.Starting })
	n.wg.Add(1)
	go n.run(runCtx)
	return nil
}

// Close stops the instance and every goroutine of the network, but not the
// shared Host. It waits for the Receiver to return, and does not call it
// again. Afterwards the state is Stopped and Changed stays silent.
func (n *Network) Close() error {
	n.mu.Lock()
	if n.closed {
		n.mu.Unlock()
		n.wg.Wait() // for the other Close, if it is still running
		return nil
	}
	n.closed = true
	n.out.Store(nil) // first, so that Send does not take packets in Stopped
	s := *n.status.Load()
	s.State, s.Problems, s.Peers = network.Stopped, nil, nil
	n.status.Store(&s)
	cancel := n.cancel
	n.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	n.wg.Wait()
	select {
	case <-n.changed: // a signal from before Close
	default:
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.removeSecret != nil {
		n.removeSecret()
	}
	if n.started {
		n.log.Info("stopped the EasyTier network")
	}
	return n.closeErr
}

func (n *Network) Status() network.Status { return *n.status.Load() }

func (n *Network) Changed() <-chan struct{} { return n.changed }

// SystemChanged implements network.Network.
func (n *Network) SystemChanged(slept bool) {
	if sn := n.sockets.Load(); sn != nil {
		if slept {
			sn.sleeps.Add(1)
		}
		sn.notify()
	}
}

// Ping implements network.Network. EasyTier has no ping to call, but it
// measures the latency to its peers itself all the time, see links.fill. Ping
// returns what the last refresh got.
func (n *Network) Ping(ctx context.Context, peerID string) (time.Duration, bool) {
	s := n.status.Load()
	if ctx.Err() != nil || s.State != network.Connected {
		return 0, false
	}
	i := slices.IndexFunc(s.Peers, func(p network.Peer) bool { return p.ID == peerID })
	if i < 0 || !s.Peers[i].Online {
		return 0, false
	}
	d, ok := (*n.latencies.Load())[peerID]
	return d, ok
}

// Send queues a copy of pkt for the network and never blocks. It reports
// false if it dropped pkt: too many packets are waiting, the instance is not
// running, or pkt is not an IPv4 packet of at most 1280 bytes. While the
// network is Connecting it takes packets too: without a connection to the
// configured nodes, there can still be direct ones to other members.
func (n *Network) Send(pkt []byte) bool {
	out := n.out.Load()
	return out != nil && out.send(pkt)
}

// update replaces the snapshot with a changed copy and signals Changed if it
// differs. f gets a shallow copy: it must assign new slices, never modify the
// old ones. Nothing happens after Close.
func (n *Network) update(f func(*network.Status)) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.updateLocked(f)
}

func (n *Network) updateLocked(f func(*network.Status)) {
	if n.closed {
		return
	}
	old := n.status.Load()
	s := *old
	f(&s)
	if statusEqual(old, &s) {
		return
	}
	n.status.Store(&s)
	select {
	case n.changed <- struct{}{}:
	default:
	}
	if s.State != old.State {
		if s.State == network.Failed {
			n.log.Error("the EasyTier network failed", "problems", s.Problems)
		} else {
			n.log.Info("EasyTier network state", "state", s.State)
		}
	}
}

// fail puts the network in Failed. Its peers stay, offline.
func (n *Network) fail(err error) {
	detail := n.host.redact.redact(err.Error())
	n.roster = n.roster.update(network.Failed, nil, time.Now())
	peers := named(n.roster.peers(), n.cfg.Hostname, n.cfg.IPv4)
	n.out.Store(nil) // first, so that Send does not take packets in Failed
	n.update(func(s *network.Status) {
		s.State, s.Peers = network.Failed, peers
		s.Problems = []problem.Problem{{
			Code: problem.NetworkStartFailed,
			Params: map[string]string{
				problem.ParamNetwork: n.cfg.Name,
				problem.ParamDetail:  detail,
			},
		}}
	})
}

// run owns one instance at a time. Keep the roster, retry limit and secret
// registration for the lifetime of the network.
func (n *Network) run(ctx context.Context) {
	defer n.wg.Done()
	for ctx.Err() == nil {
		if err := n.runInstance(ctx); err != nil {
			if ctx.Err() == nil {
				n.fail(err)
			}
			return
		}
	}
}

// runInstance returns nil only to request a fresh instance. Retire the
// socket mark and packet queues with it, even if starting or closing fails.
func (n *Network) runInstance(ctx context.Context) error {
	mark := n.host.sockets.add(underlay{log: n.log, nodes: n.nodes, owns: n.owns})
	defer n.host.sockets.remove(mark)
	sn := n.host.sockets.network(&mark)
	// A first DNS or route notification on an unchanged link isn't a renewal.
	sn.previous = sn.physical()
	n.sockets.Store(sn)
	defer n.sockets.Store(nil)
	n.wg.Go(sn.watchChanges)
	inst, err := n.startInstance(ctx, mark)
	if err != nil {
		return err
	}

	pumpCtx, stopPumps := context.WithCancel(ctx)
	var senders, receiver sync.WaitGroup
	out := newOutbound(n.log, n.host.redact)
	for _, lane := range out.lanes {
		senders.Go(func() { out.run(pumpCtx, lane, inst) })
	}
	receiver.Go(func() { receivePackets(pumpCtx, inst, n.receive) })
	n.attach(inst, out)
	n.instanceStart = time.Now()

	n.update(func(s *network.Status) { s.State = network.Connecting })
	restart, err := n.watch(ctx, inst, sn.linkChanged)

	n.out.Store(nil)
	stopPumps()
	if ctx.Err() == nil {
		switch restart {
		case missingRoute:
			n.log.Warn("restarting EasyTier instance: node connection stayed open without a route", "timeout", routeTimeout)
		case offlineAfterChange:
			n.log.Warn("restarting EasyTier instance: no open connections after network change", "timeout", offlineTimeout)
		}
	}
	// SendPacket can retain a buffer until the instance closes. Close rejects
	// further sends and ends pending ones. Never replace an instance whose
	// shutdown we couldn't confirm.
	closeErr := closeInstance(inst)
	if !errors.Is(closeErr, context.DeadlineExceeded) {
		senders.Wait()
	}
	receiver.Wait()
	n.mu.Lock()
	n.inst = nil
	if closeErr != nil && n.closed {
		n.closeErr = closeErr
	}
	n.mu.Unlock()
	if err != nil {
		return err
	}
	return closeErr
}

// attach makes inst the running instance and lets Send use out, unless the
// network has been closed meanwhile.
func (n *Network) attach(inst *corehost.Instance, out *outbound) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.inst = inst
	if !n.closed {
		n.out.Store(out)
	}
}

func (n *Network) startInstance(ctx context.Context, mark uint32) (*corehost.Instance, error) {
	host, err := n.host.get(ctx)
	if err != nil {
		return nil, err
	}
	inst, err := host.CreateInstanceTOML(ctx, n.cfg.NetworkName, "", n.cfg.toml(mark, n.noSTUN))
	if err != nil {
		return nil, err
	}
	if err := inst.Start(ctx); err != nil {
		_ = closeInstance(inst)
		return nil, err
	}
	return inst, nil
}

func closeInstance(inst *corehost.Instance) error {
	ctx, cancel := context.WithTimeout(context.Background(), closeTimeout)
	defer cancel()
	return inst.Close(ctx)
}

type restartReason uint8

const (
	noRestart restartReason = iota
	missingRoute
	offlineAfterChange
)

// watch refreshes the status after events and every pollInterval. A physical
// network change needs an immediate, fresh ListPeer before retiring anything.
func (n *Network) watch(ctx context.Context, inst *corehost.Instance, linkChanged <-chan bool) (restartReason, error) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	events := inst.Events()
	var soon <-chan time.Time
	n.offline.graceUntil = time.Time{}
	restart, err := n.refresh(ctx, inst)
	for restart == noRestart && err == nil {
		select {
		case <-ctx.Done():
			return noRestart, ctx.Err()
		case up := <-linkChanged:
			if !n.roster.joined {
				continue
			}
			n.offline.change(up, time.Now())
			if !up {
				continue
			}
		case ev, ok := <-events:
			if !ok {
				return noRestart, instanceEnded(inst)
			}
			n.logEvent(ev)
			if soon == nil {
				soon = time.After(eventDelay)
			}
			continue
		case <-soon:
			soon = nil
		case <-ticker.C:
		}
		restart, err = n.refresh(ctx, inst)
	}
	return restart, err
}

// instanceEnded explains why an instance's event stream closed.
func instanceEnded(inst *corehost.Instance) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := inst.Wait(ctx); err != nil {
		return err
	}
	return errors.New("EasyTier instance stopped")
}

// refresh returns whether to restart, or an error if the instance stopped.
func (n *Network) refresh(ctx context.Context, inst *corehost.Instance) (restartReason, error) {
	if st := inst.State(); st == corehost.StateStopping || st == corehost.StateStopped {
		return noRestart, errors.New("EasyTier instance stopped")
	}
	rctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()
	conns, err := inst.ListPeer(rctx)
	if err != nil {
		n.refreshFailed(ctx, err, nil)
		return noRestart, nil
	}
	routes, err := n.listRoutes(inst, rctx)
	if err != nil {
		n.refreshFailed(ctx, err, conns)
		return noRestart, nil
	}
	now := time.Now()
	state, stuck := n.routes.observe(conns, routes, n.nodes, n.roster.joined, now)
	offline := n.offline.observe(conns, state, n.roster.joined, now)
	if state == network.Connected {
		n.lastConnectError = ""
	}
	listed := peersFromRoutes(routes)
	if now.Sub(n.instanceStart) < lastInstanceTime {
		listed = n.cfg.withoutLastInstance(listed)
	}
	listed = n.cfg.accept(listed)
	n.logRefused(listed)
	n.roster = n.roster.update(state, listed, now)
	peers := named(n.roster.peers(), n.cfg.Hostname, n.cfg.IPv4)
	n.links = n.links.update(conns, now)
	latencies := n.links.fill(peers, routes)
	n.latencies.Store(&latencies)
	n.update(func(s *network.Status) {
		s.State, s.Problems, s.Peers = state, nil, peers
	})
	switch {
	case stuck:
		return missingRoute, nil
	case offline:
		return offlineAfterChange, nil
	}
	return noRestart, nil
}

func (n *Network) refreshFailed(ctx context.Context, err error, peers []*corehost.PeerInfo) {
	n.routes.since = nil // No evidence of a continuously missing route.
	n.offline.since = time.Time{}
	if hasOpenConnection(peers) {
		n.offline.pending = false // ListPeer succeeded even though ListRoute failed.
	}
	if ctx.Err() == nil {
		n.log.Debug("could not list EasyTier peers", "err", n.host.redact.redact(err.Error()))
	}
}

// logEvent logs an instance event at debug level. A failed connection to a
// configured node is a warning the first time it happens with a given
// error, until the network connects again.
func (n *Network) logEvent(ev corehost.Event) {
	msg := n.host.redact.redact(ev.Message)
	level := slog.LevelDebug
	if ev.Kind == "connect_error" && msg != n.lastConnectError {
		level = slog.LevelWarn
		n.lastConnectError = msg
	}
	n.log.Log(context.Background(), level, "EasyTier event", "kind", ev.Kind, "detail", msg)
}
