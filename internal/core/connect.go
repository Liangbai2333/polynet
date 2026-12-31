package core

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"golang.org/x/net/idna"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale"
	"github.com/liangbai2333/polynet/internal/problem"
)

const (
	// cannotConnectDelay is how long a network must have been unable to
	// connect before its status says so.
	cannotConnectDelay = 30 * time.Second

	// serverLookupDelay is how long a network must have been unable to connect
	// before a connectCheck looks up its servers.
	serverLookupDelay = 20 * time.Second

	// serverLookupInterval is how often it does so again.
	serverLookupInterval = 30 * time.Second

	// serverLookupTimeout bounds each time.
	serverLookupTimeout = 10 * time.Second
)

// lookupFunc asks the system's resolver for the addresses of host.
type lookupFunc func(ctx context.Context, host string) ([]netip.Addr, error)

func systemLookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// connectCheck watches a network that should be connecting and is not, and one
// that has lost its servers, and adds one of these problems to its status:
//
//   - fake_ip if there is a reason: a proxy, on this device or on the router,
//     gives one of the servers that the network needs a fake IP (ADR-017).
//   - cannot_connect without one, after cannotConnectDelay in which this device
//     had a network connection (ADR-038).
//
// It asks DNS only during that time, and never makes anything else wait.
type connectCheck struct {
	network string
	hosts   []string // the servers that have a name
	own     netip.Prefix
	status  func() network.Status
	offline func() bool // whether this device has no network connection
	lookup  lookupFunc
	changed func() // called when the problem comes, changes or goes
	log     *slog.Logger

	mu        sync.Mutex
	loggingIn bool               // the user started a login that has not ended
	login     int                // counts what has changed loggingIn
	connected bool               // at the last update
	cancel    context.CancelFunc // stops run, nil if it does not run
	stopCount context.CancelFunc // stops count, nil if it does not run
	stopped   bool

	// fakes has the hosts that had a fake IP when they were last looked up.
	fakes map[string]netip.Addr

	overdue bool    // count has come to its end
	found   finding // at the last change

	running sync.WaitGroup
}

// finding is what a connectCheck has found out about a network.
type finding struct {
	code problem.Code // FakeIP, CannotConnect, or "" for nothing

	// With FakeIP, the first server that has one.
	host string
	addr netip.Addr
}

func (c *Core) newConnectCheck(n config.Network, nw network.Network) *connectCheck {
	return &connectCheck{
		network: n.Name,
		hosts:   serverNames(n),
		own:     c.opts.FakeipRange,
		status:  nw.Status,
		offline: c.offline,
		lookup:  c.lookup,
		changed: c.notify,
		log:     c.log.With("network", n.Name),
		fakes:   make(map[string]netip.Addr),
	}
}

// serverNames returns the names of the servers that n connects to, each once,
// in the form in which DNS is asked for them. Unlike Network.ServerHosts, it
// has Tailscale's own control server for a tailnet without a controlUrl.
func serverNames(n config.Network) []string {
	hosts := n.ServerHosts()
	if n.Tailscale != nil {
		hosts = []string{tailscale.ControlHost(n.Tailscale.ControlURL)}
	}
	var names []string
	for _, h := range hosts {
		if ascii, err := idna.Lookup.ToASCII(h); err == nil {
			h = ascii
		}
		if _, err := netip.ParseAddr(h); err != nil && h != "" && !slices.Contains(names, h) {
			names = append(names, h)
		}
	}
	return names
}

// update looks at the network's status. It is called after that, or what
// offline returns, has changed.
func (s *connectCheck) update() { s.updateWith(func() {}) }

// updateWith is update with a change to the login, which comes after what the
// status says by now: that belongs to the time before. change is called with
// s.mu held.
func (s *connectCheck) updateWith(change func()) {
	s.mu.Lock()
	st := s.status()
	connected := st.State == network.Connected
	if connected && !s.connected {
		s.setLoggingInLocked(false)
	}
	s.connected = connected
	change()

	waiting := s.waiting(st)
	switch {
	case waiting && s.cancel == nil && !s.stopped && len(s.hosts) > 0:
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		s.running.Go(func() { s.run(ctx) })
	case !waiting && s.cancel != nil:
		s.cancel()
		s.cancel = nil
		clear(s.fakes)
	}
	// Nothing can connect without a network connection. Once there is one, the
	// network gets the whole time again.
	switch counts := waiting && !s.offline(); {
	case counts && s.stopCount == nil && !s.stopped:
		ctx, cancel := context.WithCancel(context.Background())
		s.stopCount = cancel
		s.running.Go(func() { s.count(ctx) })
	case !counts:
		s.stopCountLocked()
	}
	changed := s.noteLocked()
	s.mu.Unlock()
	if changed {
		s.changed()
	}
}

func (s *connectCheck) stopCountLocked() {
	if s.stopCount != nil {
		s.stopCount()
		s.stopCount = nil
	}
	s.overdue = false
}

// waiting reports whether the network should have connected by now, or got its
// servers back, if it is in the state st for long. It should not if the user
// has to do something first or if the control server has answered. Called with
// s.mu held.
func (s *connectCheck) waiting(st network.Status) bool {
	switch st.State {
	case network.Starting, network.Connecting:
		return !hasProblem(st, problem.NeedsApproval)
	case network.Connected:
		return st.CutOff
	case network.NeedsLogin:
		return s.loggingIn && st.LoginURL == "" && !hasProblem(st, problem.LoginFailed)
	}
	return false
}

func hasProblem(st network.Status, code problem.Code) bool {
	return slices.ContainsFunc(st.Problems, func(p problem.Problem) bool { return p.Code == code })
}

func (s *connectCheck) setLoggingInLocked(loggingIn bool) {
	s.loggingIn = loggingIn
	s.login++
}

// beginLogin says that the user starts a login. If that fails, undo takes it
// back, unless the network has connected, or the user has started another login
// or logged out since.
func (s *connectCheck) beginLogin() (undo func()) {
	var before bool
	var login int
	s.updateWith(func() {
		before = s.loggingIn
		s.setLoggingInLocked(true)
		login = s.login
	})
	return func() {
		s.updateWith(func() {
			if s.login == login {
				s.setLoggingInLocked(before)
			}
		})
	}
}

// endLogin says that no login is going on.
func (s *connectCheck) endLogin() {
	s.updateWith(func() { s.setLoggingInLocked(false) })
}

// stop ends the check for good and waits for its goroutines.
func (s *connectCheck) stop() {
	s.mu.Lock()
	s.stopped = true
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.stopCountLocked()
	s.noteLocked()
	s.mu.Unlock()
	s.running.Wait()
}

// count waits until the network should have connected.
func (s *connectCheck) count(ctx context.Context) {
	// The timer stands still while the device sleeps.
	timer := time.NewTimer(cannotConnectDelay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return
	case <-timer.C:
	}
	s.mu.Lock()
	if ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	s.overdue = true
	changed := s.noteLocked()
	s.mu.Unlock()
	if changed {
		s.changed()
	}
}

// run looks up the servers until ctx is done.
func (s *connectCheck) run(ctx context.Context) {
	timer := time.NewTimer(serverLookupDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		timer.Reset(serverLookupInterval)
		s.check(ctx)
	}
}

// check looks up every server once, all at the same time.
func (s *connectCheck) check(ctx context.Context) {
	type result struct {
		addrs []netip.Addr
		err   error
	}
	results := make([]result, len(s.hosts))
	lookupCtx, cancel := context.WithTimeout(ctx, serverLookupTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for i, host := range s.hosts {
		wg.Go(func() { results[i].addrs, results[i].err = s.lookup(lookupCtx, host) })
	}
	wg.Wait()

	s.mu.Lock()
	if ctx.Err() != nil { // the network has connected, or stops
		s.mu.Unlock()
		return
	}
	for i, host := range s.hosts {
		r := results[i]
		// That a name does not exist is an answer, and it has no fake IP then.
		// After any other error, what was found before still counts.
		var dnsErr *net.DNSError
		if r.err != nil && !(errors.As(r.err, &dnsErr) && dnsErr.IsNotFound) {
			s.log.Debug("looking up a server of a network that does not connect", "host", host, "err", r.err)
			continue
		}
		delete(s.fakes, host)
		for _, a := range r.addrs {
			if a = a.Unmap(); tailscale.ProxyFakeIPs.Contains(a) && !s.own.Contains(a) {
				s.fakes[host] = a
				break
			}
		}
	}
	changed := s.noteLocked()
	s.mu.Unlock()
	if changed {
		s.changed()
	}
}

// noteLocked updates s.found and logs what is new. It reports whether anything
// is.
func (s *connectCheck) noteLocked() bool {
	old, now := s.found, s.findLocked()
	if now == old {
		return false
	}
	s.found = now
	if old.code == problem.CannotConnect {
		s.log.Info("no longer reporting that the network cannot connect", "state", s.status().State, "offline", s.offline())
	}
	switch now.code {
	case problem.FakeIP:
		s.log.Warn("the network does not connect, and a proxy gives a server that it needs a fake IP", "host", now.host, "addr", now.addr)
	case problem.CannotConnect:
		s.log.Warn("the network cannot connect", "after", cannotConnectDelay, "state", s.status().State)
	}
	return true
}

func (s *connectCheck) findLocked() finding {
	for _, h := range s.hosts {
		if a, ok := s.fakes[h]; ok {
			return finding{problem.FakeIP, h, a}
		}
	}
	if s.overdue {
		return finding{code: problem.CannotConnect}
	}
	return finding{}
}

// problems returns the problems of the network with the status st, those of
// this check included. offline says that this device has no network connection.
func (s *connectCheck) problems(st network.Status, offline bool) []problem.Problem {
	s.mu.Lock()
	defer s.mu.Unlock()
	// Both can be newer than the last update.
	if !s.waiting(st) || s.found.code == problem.CannotConnect && offline {
		return st.Problems
	}
	params := map[string]string{problem.ParamNetwork: s.network}
	switch s.found.code {
	case "":
		return st.Problems
	case problem.FakeIP:
		params[problem.ParamHost], params[problem.ParamAddress] = s.found.host, s.found.addr.String()
	}
	return append(slices.Clip(st.Problems), problem.Problem{Code: s.found.code, Params: params})
}
