// Package core runs the networks in the configuration, forwards packets
// between them and the local TUN, answers DNS queries for names in them, and
// reports their state. It has all of ipc.Backend except UpdateDaemon.
//
// The configuration file is the source of truth: AddNetwork and
// RemoveNetwork change the file and Reload reads it; each then compares the
// whole new configuration with the running one and applies the
// difference. Whenever the networks change, a forwarder computes which
// address and which domain belongs to which network. It then updates, in this
// order, the tables for packets, the system's routes to the local TUN, the
// table for DNS answers, and the domains that the system asks Polynet about.
// It does the same when something else changes the system's network settings,
// and tells the networks afterwards.
package core

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/logs"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// Options configure a Core.
type Options struct {
	// Paths are where the configuration file and the networks' state
	// directories are. The state directories must be absolute.
	Paths config.Paths

	// Log is the daemon's log, which Logs reads. Required.
	Log *logs.Log

	// Logger receives the logs of core and the networks. Nil means
	// Log.Logger().
	Logger *slog.Logger

	// Version is reported in Status.
	Version string

	// DeviceName returns this device's name, from which networks without a
	// hostname in their settings get one. Nil means os.Hostname. A name that
	// comes with an error is still used.
	DeviceName func() (string, error)

	// TUN is the local TUN, up and with the address LocalAddr. The Core
	// owns it from New on and closes it. Nil means that the networks run,
	// but no packets are forwarded.
	TUN TUN

	// LocalAddr is this device's address on TUN, and FakeipRange the range
	// it was taken from. Required with TUN. They stay the same when the
	// configuration changes. Without TUN, FakeipRange only says which
	// addresses are not a proxy's.
	LocalAddr   netip.Addr
	FakeipRange netip.Prefix

	// NoSTUN turns off STUN in EasyTier networks, so that they send
	// nothing to the internet by themselves. For tests only: without STUN,
	// hole punching cannot work.
	NoSTUN bool
}

// errClosed is returned by operations after Close.
var errClosed = errors.New("core: closed")

// Core runs the networks. Create it with New, start the networks with
// Start and stop them with Close. Its methods are safe for concurrent use.
type Core struct {
	opts      Options
	log       *slog.Logger
	host      *easytier.Host
	startedAt time.Time

	fwd *forwarder // nil if packets are not forwarded

	// Replaced by tests before Start.
	newNetwork func(config.Network, *router.Port) (network.Network, error)
	lookup     lookupFunc
	closeHost  func(context.Context) error

	// ops serializes Start, AddNetwork, RemoveNetwork, Reload and the part
	// of Close that stops the networks. It is held while networks start and
	// stop; mu is not.
	ops    sync.Mutex
	closed bool // guarded by ops

	mu   sync.Mutex
	cfg  *config.Config // the running configuration
	subs map[chan struct{}]struct{}

	// nets are the networks in cfg, in its order. The slice is replaced as a
	// whole once all of a new configuration is applied, never modified. It is
	// nil before the first one and after Close.
	nets []*entry

	// running are the networks that hear about changes in the system: those
	// in nets that could be created, and those that an operation is starting
	// or stopping.
	running []network.Network

	// forget has the networks that were logged out, were paused or left the
	// configuration, until the forwarder has dropped its records of them. The
	// next network may have the same name.
	forget []string

	restartRequired bool // cfg has another fakeipRange than the forwarder

	failedUpdate *ipc.FailedUpdate // for Status

	trafficClock trafficClock
}

// New returns a Core with no networks running. With a TUN, it forwards
// packets until Close.
func New(opts Options) *Core {
	logger := opts.Logger
	if logger == nil {
		logger = opts.Log.Logger()
	}
	var system easytier.System
	if opts.TUN != nil {
		system = opts.TUN
	}
	if opts.DeviceName == nil {
		opts.DeviceName = os.Hostname
	}
	c := &Core{
		opts:      opts,
		log:       logger,
		host:      easytier.NewHost(logger.With("component", "easytier"), system),
		startedAt: time.Now(),
		lookup:    systemLookup,
		cfg:       &config.Config{},
		subs:      make(map[chan struct{}]struct{}),
	}
	c.newNetwork = c.createNetwork
	c.closeHost = c.host.Close
	c.trafficClock.now = time.Now
	if opts.TUN != nil {
		c.trafficClock.timer = time.AfterFunc(time.Minute, c.collectTraffic)
		c.fwd = newForwarder(opts, logger, c.forwarderInputs, c.forwarded, c.systemChanged)
	}
	return c
}

// Start starts the networks in cfg, in order. Networks that fail to start
// stay in Status with their problems.
func (c *Core) Start(ctx context.Context, cfg *config.Config) error {
	c.ops.Lock()
	defer c.ops.Unlock()
	if c.closed {
		return errClosed
	}
	c.apply(ctx, cfg)
	return nil
}

// ForwardingFailed receives an error if the local TUN breaks. Forwarding
// cannot be repaired then: close the Core and exit, so that the system
// removes the TUN and the routes to it. Without a TUN the channel is nil.
func (c *Core) ForwardingFailed() <-chan error {
	if c.fwd == nil {
		return nil
	}
	return c.fwd.failed
}

// Close stops forwarding, takes the DNS domains back from the system and
// closes the local TUN, then closes every network, then the shared EasyTier
// host. It waits for an operation in progress to finish. ctx bounds closing
// the host. After Close, operations fail. Safe to call twice.
func (c *Core) Close(ctx context.Context) error {
	// Before waiting for ops: an operation in progress may be closing a
	// network that is stuck writing a packet to the TUN, and only closing
	// the TUN releases it.
	if c.fwd != nil {
		c.fwd.stop()
	}
	c.trafficClock.stop()
	c.ops.Lock()
	defer c.ops.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	c.mu.Lock()
	nets := c.nets
	c.mu.Unlock()
	c.stop(nets)
	c.publish(nil, c.cfg)
	if err := c.closeHost(ctx); err != nil {
		c.log.Error("closing the EasyTier host failed", "err", err)
		return err
	}
	return nil
}

// Status returns a snapshot of every network, in configuration order. It
// never waits for a network or an operation in progress.
func (c *Core) Status() ipc.Status {
	c.mu.Lock()
	nets, restartRequired, failedUpdate := c.nets, c.restartRequired, c.failedUpdate
	c.mu.Unlock()
	s := ipc.Status{
		Version:   c.opts.Version,
		StartedAt: c.startedAt,
		Networks:  make([]ipc.NetworkStatus, len(nets)),

		FailedUpdate: failedUpdate,
	}
	fwd := new(outcome)
	if c.fwd != nil {
		fwd = c.fwd.current.Load()
		s.Forwarding = ipc.Forwarding{
			Enabled:    true,
			Interface:  c.fwd.tun.Interface(),
			Address:    c.fwd.local,
			Dropped:    c.fwd.engine.Counters().Dropped(),
			Problems:   fwd.problems,
			DNSDomains: fwd.domains,
			DNSServer:  fwd.dnsServer,
		}
		if restartRequired {
			s.Forwarding.Problems = append(slices.Clip(fwd.problems), problem.Problem{
				Code:   problem.RestartRequired,
				Params: map[string]string{problem.ParamField: "fakeipRange"},
			})
		}
	}
	s.Offline = fwd.noRoute
	for i, e := range nets {
		n := ipc.NetworkStatus{
			Name: e.cfg.Name, Kind: kindOf(e.cfg), Status: e.status(), Inbound: e.cfg.Inbound, Paused: e.cfg.Paused,
		}
		s.Offline = s.Offline && !reachable(n.Status)
		if e.port != nil {
			n.Packets = &ipc.Packets{
				Sent:     e.port.Counters.Sent.Load(),
				Received: e.port.Counters.Received.Load(),
				Dropped:  e.port.Counters.Dropped(),
			}
			n.Mappings, n.LocalAddrs = localView(fwd.snapshot, e.port, n.Peers)
			n.ShortNames = fwd.shortNames(e.port)
		}
		s.Networks[i] = n
	}
	for i, e := range nets {
		if e.servers != nil {
			n := &s.Networks[i]
			n.Problems = e.servers.problems(n.Status, s.Offline)
		}
	}
	return s
}

// reachable reports whether the network with the status st has a connection.
func reachable(st network.Status) bool { return st.State == network.Connected && !st.CutOff }

// offline returns what Status says about Offline.
func (c *Core) offline() bool { return c.fwd != nil && c.offlineWith(c.fwd.current.Load()) }

// offlineWith is offline with what the forwarder has done.
func (c *Core) offlineWith(fwd *outcome) bool {
	if !fwd.noRoute {
		return false
	}
	c.mu.Lock()
	nets := c.nets
	c.mu.Unlock()
	return !slices.ContainsFunc(nets, func(e *entry) bool { return reachable(e.status()) })
}

// updateChecks tells every network's connectCheck that offline may return
// something else.
func (c *Core) updateChecks() {
	c.mu.Lock()
	nets := c.nets
	c.mu.Unlock()
	for _, e := range nets {
		if e.servers != nil {
			e.servers.update()
		}
	}
}

// localView returns what is different on this device in p's network, and
// which addresses to use here for each of its peers, by ID. s is nil without
// tables.
func localView(s *router.Snapshot, p *router.Port, peers []network.Peer) (mappings []ipc.Mapping, addrs map[string][]netip.Addr) {
	if s == nil || s.Net(p) == nil {
		return nil, nil
	}
	for _, r := range s.Changed(p) {
		mappings = append(mappings, ipc.Mapping{Remote: r.Remote, Local: r.Local, LAN: r.LAN, Networks: r.Networks})
	}
	addrs = make(map[string][]netip.Addr)
	for _, peer := range peers {
		for _, a := range peer.Addrs {
			if !a.Is4() {
				continue
			}
			if local, ok := s.Net(p).Local(a.As4()); ok {
				addrs[peer.ID] = append(addrs[peer.ID], netip.AddrFrom4(local))
			}
		}
	}
	return mappings, addrs
}

// SetFailedUpdate sets Status.FailedUpdate. The caller must not change f any
// more.
func (c *Core) SetFailedUpdate(f *ipc.FailedUpdate) {
	c.mu.Lock()
	c.failedUpdate = f
	c.mu.Unlock()
	c.notify()
}

// SubscribeStatus returns a channel that receives a value after Status may
// have changed: when any network's status changes, when networks are added,
// removed or reordered, and when the addresses on this device, the DNS
// domains, the DNS server's address, the short names, Offline or the
// forwarding problems change, but not when only packets were counted. Signals
// are coalesced: the channel holds at most one.
func (c *Core) SubscribeStatus() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() {
		c.mu.Lock()
		delete(c.subs, ch)
		c.mu.Unlock()
	}
}

// notify signals every subscriber without waiting for any.
func (c *Core) notify() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// changed is called after the networks, their order or their states may have
// changed.
func (c *Core) changed() {
	if c.fwd != nil {
		c.fwd.networksChanged()
	}
	c.updateChecks()
	c.notify()
}

// forwarderInputs returns what the forwarder computes from. ok is false
// before the first configuration is applied and after Close.
func (c *Core) forwarderInputs() (in inputs, ok bool) {
	c.mu.Lock()
	nets := c.nets
	in.forget, c.forget = c.forget, nil
	c.mu.Unlock()
	// Read the statuses after taking forget: when a network gets there, its
	// status has nothing left of its account, so nothing comes back.
	for _, e := range nets {
		s, lost := e.link.look(e.status)
		n := dns.Net{Name: e.cfg.Name, Port: e.port, Status: s, Hosts: e.cfg.ServerHosts()}
		n.Resolver, _ = e.net.(network.Resolver)
		if until := lost.Add(keepHostsFor); !lost.IsZero() && time.Now().Before(until) {
			n.KeepHosts = true
			if in.until.IsZero() || until.Before(in.until) {
				in.until = until
			}
		}
		in.nets = append(in.nets, n)
		in.traffic = append(in.traffic, c.countTraffic(e, s.Peers))
		in.inbound = in.inbound || e.cfg.Inbound && !e.cfg.Paused
	}
	return in, nets != nil
}

// systemChanged tells every network that something else changed the system's
// network settings, or that the device has slept. The forwarder calls it.
func (c *Core) systemChanged(slept bool) {
	c.mu.Lock()
	running := slices.Clone(c.running)
	c.mu.Unlock()
	for _, n := range running {
		n.SystemChanged(slept)
	}
}

// forgetNetwork makes the forwarder drop its records of the network.
func (c *Core) forgetNetwork(name string) {
	if c.fwd == nil {
		return
	}
	c.mu.Lock()
	c.forget = append(c.forget, name)
	c.mu.Unlock()
	c.fwd.networksChanged()
}

// forwarded is called after the forwarder replaced old with now. It signals
// the subscribers if that made a difference to Status.
func (c *Core) forwarded(old, now *outcome) {
	if old.noRoute != now.noRoute {
		c.updateChecks()
	}
	if !slices.Equal(old.domains, now.domains) || old.dnsServer != now.dnsServer ||
		!reflect.DeepEqual(old.problems, now.problems) || c.localViewsDiffer(old, now) ||
		c.offlineWith(old) != c.offlineWith(now) {
		c.notify()
	}
}

// localViewsDiffer reports whether Status shows other addresses on this
// device, or other short names, with the tables now than with old. A network
// that changes from here on signals the subscribers itself.
func (c *Core) localViewsDiffer(old, now *outcome) bool {
	c.mu.Lock()
	nets := c.nets
	c.mu.Unlock()
	for _, e := range nets {
		if e.port == nil {
			continue
		}
		peers := e.status().Peers
		oldMappings, oldAddrs := localView(old.snapshot, e.port, peers)
		mappings, addrs := localView(now.snapshot, e.port, peers)
		if !reflect.DeepEqual(oldMappings, mappings) || !maps.EqualFunc(oldAddrs, addrs, slices.Equal[[]netip.Addr]) ||
			!maps.Equal(old.shortNames(e.port), now.shortNames(e.port)) {
			return true
		}
	}
	return false
}

// Operators returns the operators in the running configuration.
func (c *Core) Operators() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.cfg.Operators)
}

// Logs returns recent log entries and, with follow, the entries after them;
// see ipc.Backend.
func (c *Core) Logs(n int, follow bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func()) {
	if !follow {
		return logEntries(c.opts.Log.Recent(n)), nil, func() {}
	}
	recent, next, cancel := c.opts.Log.Follow(n)
	out := make(chan ipc.LogEntry)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case e := <-next:
				select {
				case out <- ipc.LogEntry(e):
				case <-done:
					return
				}
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return logEntries(recent), out, func() {
		once.Do(func() {
			cancel()
			close(done)
		})
	}
}

func logEntries(es []logs.Entry) []ipc.LogEntry {
	out := make([]ipc.LogEntry, len(es))
	for i, e := range es {
		out[i] = ipc.LogEntry(e)
	}
	return out
}
