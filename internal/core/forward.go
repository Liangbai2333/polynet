package core

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/nat"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

const (
	// coalesceDelay is how long changes in the networks are collected
	// before the tables are computed again: they come in bursts, such as
	// when a network connects (ADR-020).
	coalesceDelay = 100 * time.Millisecond

	// checkInterval is how often everything is computed again and compared
	// with the system without a change here or a signal from the TUN:
	// remembered addresses expire, what failed is tried again, and there may
	// be changes in the system that cause no signal.
	checkInterval = 30 * time.Second

	// retryDelay is how soon the first check after a failure comes. Right
	// after the device has slept, the system can be too busy for a moment.
	// The delay doubles until the regular checks are about as frequent.
	retryDelay = 2 * time.Second
)

// newTable makes the table for DNS. Tests replace it.
var newTable = dns.NewTable

// TUN is the local TUN, the network interface between this device's programs
// and the networks, with the system's settings that lead to it. *osnet.TUN is
// the real one. core calls the methods below from one goroutine at a time,
// never after Close.
type TUN interface {
	tun.Device

	// Interface is its name, like "utun7".
	Interface() string

	// Sync makes the system's routes to the TUN match want. It leaves other
	// programs' routes alone and returns a route_conflict problem for each
	// one in the way.
	Sync(want []netip.Prefix) ([]problem.Problem, error)

	// LAN returns the LAN: the IPv4 prefixes on link at this device's other
	// interfaces, and the DNS servers that the LAN assigned to this device, as
	// single addresses (ADR-032). They come from whoever runs the LAN.
	LAN() ([]netip.Prefix, error)

	// DefaultRoute reports whether a physical interface has a default route,
	// for IPv4 or for IPv6. That of a VPN does not count.
	DefaultRoute() (bool, error)

	// Changed receives a value soon after anything but the methods here
	// changed the system's interfaces, addresses, routes or DNS settings, and
	// after the device has slept. Signals are coalesced and come at most once
	// per second.
	Changed() <-chan struct{}

	// Slept reports whether the device has slept since the last call.
	Slept() bool

	// SetInbound tells the system's firewall whether some network lets
	// connections in. While none does, it can keep out what comes from the TUN;
	// nat decides about each network either way. Setting the same again is not
	// an error. It starts with false, and Close sets that too.
	SetInbound(open bool) error

	// PhysicalInterface returns the index of the physical interface that leads
	// to the internet, even while a VPN has the default route, or 0 if there
	// is none.
	PhysicalInterface() int

	// PermitOwn lets this process itself connect to exactly these addresses
	// through the TUN, where the system keeps its other connections out. They
	// are EasyTier nodes that the user reaches over another network (ADR-030).
	// EasyTier calls it, from any goroutine and also after Close.
	PermitOwn(tcp, udp []netip.AddrPort) error

	// ListenDNS listens for DNS queries at an address that only this device
	// can reach, over UDP and TCP at the same port.
	ListenDNS() (net.PacketConn, net.Listener, error)

	// SyncDNS makes the system send queries for names in these domains, and
	// in no others, to where the last ListenDNS listens. taken are those that
	// go to another program's DNS server instead, which SyncDNS leaves alone.
	//
	// If there are any, it also makes the system look for names without a dot
	// in dns.ShortNames first.
	SyncDNS(domains []string) (taken []string, err error)

	// FlushDNS empties the system's cache of DNS answers.
	FlushDNS() error
}

// inputs is what the forwarder works from.
type inputs struct {
	nets   []dns.Net // all networks in configuration order, without what is remembered
	forget []string  // networks whose records must go first

	traffic []router.Traffic // where to count what each of nets carries

	inbound bool // some network that is not paused lets connections in

	// until is when the first KeepHosts in nets is over, so that everything
	// must be computed again. The zero Time if there is none.
	until time.Time
}

// outcome is what the forwarder has done, for the rest of core. It is
// replaced as a whole, never modified.
type outcome struct {
	snapshot  *router.Snapshot // nil before the first and after the last
	names     *dns.Table       // made with snapshot
	problems  []problem.Problem
	domains   []string       // that the system asks Polynet about, sorted
	dnsServer netip.AddrPort // where Polynet answers; the zero AddrPort if it does not
	noRoute   bool           // no physical interface has a default route
}

// shortNames returns the names that lead to hosts in p's network without its
// name; see dns.Table. It is nil as long as the system does not ask Polynet.
func (o *outcome) shortNames(p *router.Port) map[string]bool {
	if o.names == nil || !o.dnsServer.IsValid() || len(o.domains) == 0 {
		return nil
	}
	return o.names.ShortNames(p)
}

// forwarder moves packets between the local TUN and the networks. It
// computes the tables that say what goes where, and keeps the system's
// routes and DNS settings in line with them.
type forwarder struct {
	tun     TUN
	local   netip.Addr
	fakeips netip.Prefix
	engine  *nat.Engine
	log     *slog.Logger

	// inputs returns what to compute from. It reports false as long as no
	// configuration is in force: computing from a part of one would forget
	// the addresses and domains of all networks that are missing in it.
	inputs func() (inputs, bool)
	report func(old, now *outcome) // called after now has replaced old

	// systemChanged tells the networks about the TUN's signals, after the
	// routes are right again: EasyTier decides by them how to connect.
	systemChanged func(slept bool)

	current atomic.Pointer[outcome] // never nil

	changed     chan struct{} // the networks changed; capacity 1
	failed      chan error    // see Core.ForwardingFailed; capacity 1
	stopOnce    sync.Once
	stopping    chan struct{} // closed first when stopping
	controlDone chan struct{} // closed when control returns
	readDone    chan struct{} // closed when read returns

	// The rest belongs to control, and to stop after it.
	signalled bool        // the TUN gave a signal that the networks have not heard of
	slept     bool        // and the device has slept
	hostsKept *time.Timer // fires at inputs.until

	records *records
	dns     *systemDNS
	lan     []netip.Prefix // the last that LAN returned
	lanErr  failure        // of LAN
	routing failure        // of Sync

	noRoute  bool    // what DefaultRoute returned, false if it failed
	routeErr failure // of DefaultRoute

	inbound  bool    // what the last SetInbound was for
	firewall failure // of SetInbound

	snapshot  *router.Snapshot
	names     *dns.Table
	noRoom    []problem.Problem // addresses that the fake IP range has no room for
	conflicts []problem.Problem // from the last Sync
}

// newForwarder starts forwarding for opts.TUN, which it closes in stop.
func newForwarder(opts Options, log *slog.Logger, in func() (inputs, bool), report func(old, now *outcome), systemChanged func(slept bool)) *forwarder {
	f := &forwarder{
		tun:           opts.TUN,
		local:         opts.LocalAddr,
		fakeips:       opts.FakeipRange,
		engine:        nat.New(opts.TUN, log),
		log:           log,
		inputs:        in,
		report:        report,
		systemChanged: systemChanged,
		changed:       make(chan struct{}, 1),
		failed:        make(chan error, 1),
		stopping:      make(chan struct{}),
		controlDone:   make(chan struct{}),
		readDone:      make(chan struct{}),
		hostsKept:     time.NewTimer(0),
		dns:           newSystemDNS(opts.TUN, log),
		lanErr:        failure{log: log, what: "cannot read the local networks"},
		routing:       failure{log: log, what: "cannot update the routes"},
		routeErr:      failure{log: log, what: "cannot look for a default route"},
		firewall:      failure{log: log, what: "cannot set up the firewall for connections from the networks"},
	}
	f.hostsKept.Stop()
	f.current.Store(&outcome{})
	go func() {
		// Nothing here depends on the events, but the utun driver blocks
		// once their buffer is full.
		for range f.tun.Events() {
		}
	}()
	go f.read()
	go f.control(filepath.Join(opts.Paths.State, recordsName))
	return f
}

// networksChanged makes control compute the tables again soon.
func (f *forwarder) networksChanged() {
	select {
	case f.changed <- struct{}{}:
	default:
	}
}

// routedToTUN reports whether what this device sends to a goes into the TUN.
// Safe for concurrent use.
func (f *forwarder) routedToTUN(a netip.Addr) bool {
	s := f.current.Load().snapshot
	return s != nil && s.Routed(a)
}

// owns reports whether what this device sends to a ends up with the network of
// p. The EasyTier networks ask before they send a packet. Safe for concurrent
// use.
func (f *forwarder) owns(p *router.Port, a netip.Addr) bool {
	s := f.current.Load().snapshot
	return s != nil && s.Owns(p, a)
}

// read forwards what this device sends, until the TUN is closed.
func (f *forwarder) read() {
	defer close(f.readDone)
	err := f.engine.Run()
	select {
	case <-f.stopping:
		return // whatever Run returned, it is because the TUN was closed
	default:
	}
	if err == nil {
		err = errors.New("it was closed")
	}
	f.failed <- fmt.Errorf("reading from %s: %w", f.tun.Interface(), err)
}

// control is the only goroutine that sets the tables and changes the system.
// It keeps the networks' addresses and domains in the file at path.
func (f *forwarder) control(path string) {
	defer close(f.controlDone)
	f.records = loadRecords(path, f.log)
	// Changes here do not put the next check off. They may never pause for
	// this long.
	checks := time.NewTicker(checkInterval)
	defer checks.Stop()
	retry := time.NewTimer(0)
	retry.Stop()
	defer retry.Stop()
	retrying, delay := false, retryDelay
	retryLater := func() {
		switch {
		case !f.failing():
			retry.Stop()
			retrying, delay = false, retryDelay
		case !retrying && delay < checkInterval/2: // then the regular checks do
			retry.Reset(delay)
			retrying = true
			delay *= 2
		}
	}
	for {
		check := false
		select {
		case <-f.stopping:
			return
		case <-f.changed:
			select {
			case <-f.stopping:
			case <-f.tun.Changed(): // this does not wait
				f.signal()
			case <-time.After(coalesceDelay):
			}
		case <-f.tun.Changed():
			f.signal()
		case <-checks.C:
			check = true
		case <-retry.C:
			retrying = false
			check = true
		case <-f.hostsKept.C:
		case err := <-f.dns.served:
			f.dns.stopped(err)
			f.publish()
			retryLater()
			continue
		case <-f.dns.flushTimer.C:
			f.dns.flush()
			continue
		}
		// One update does for everything that has come by now.
		select {
		case <-f.changed:
		default:
		}
		select {
		case <-f.tun.Changed():
			f.signal()
		default:
		}
		select {
		case <-checks.C:
			check = true
		default:
		}
		select {
		case <-f.stopping:
			return
		default:
		}
		if f.update(check || f.signalled) && f.signalled {
			f.systemChanged(f.slept)
			f.signalled, f.slept = false, false
		}
		retryLater()
	}
}

// failing reports whether the last try to read the LAN or the default route, or
// to set the routes, the firewall or DNS, failed.
func (f *forwarder) failing() bool {
	return f.firewall.last != "" || f.lanErr.last != "" || f.routeErr.last != "" || f.routing.last != "" || f.dns.listenings.last != "" || f.dns.syncing.last != ""
}

// signal notes a signal from the TUN, for the next update that has a
// configuration.
func (f *forwarder) signal() {
	f.signalled = true
	if f.tun.Slept() {
		f.slept = true
		f.log.Info("the device has slept; checking all connections")
	}
}

// update computes the tables and puts them into effect. With check, it also
// looks for what other programs changed in the system. It reports false if it
// did nothing, because there is no configuration.
func (f *forwarder) update(check bool) bool {
	in, ok := f.inputs()
	if !ok {
		return false
	}
	f.hostsKept.Stop()
	if !in.until.IsZero() {
		f.hostsKept.Reset(time.Until(in.until))
	}
	f.records.forget(in.forget)
	f.records.rememberNames(in.nets)
	route, err := f.tun.DefaultRoute()
	f.noRoute = f.routeErr.set(err) == "" && !route
	req := router.Request{
		Local:   f.local,
		Fakeips: f.fakeips,
		LAN:     f.readLAN(),
		Memory:  f.records.now.Memory,
		// The monotonic clock stops while the device sleeps.
		Now: time.Now().Round(0),
	}
	req.Traffic = make(map[*router.Port]router.Traffic)
	for i, n := range in.nets {
		req.Configured = append(req.Configured, n.Name)
		if n.Port != nil {
			req.Traffic[n.Port] = in.traffic[i]
			req.Nets = append(req.Nets, router.Input{Port: n.Port, Status: n.Status})
		}
	}
	res := router.Compute(req)
	// After a crash, the addresses and domains in use must be in the file.
	f.records.now.Memory = res.Memory
	f.records.save()

	f.snapshot, f.names, f.noRoom = res.Snapshot, newTable(res.Snapshot, in.nets), res.Problems
	// The tables go first, so that a new route finds its peer. DNS goes
	// last, so that a new answer finds its route.
	f.engine.SetSnapshot(f.snapshot)
	f.publish()
	f.conflicts = f.sync(f.snapshot.Routes())
	f.setInbound(in.inbound, check)
	f.dns.update(f.names, check)
	f.publish()
	return true
}

// setInbound tells the firewall whether to let connections in, if that has
// changed. If it failed the last time, a check tries again.
func (f *forwarder) setInbound(open, check bool) {
	if open == f.inbound && (f.firewall.last == "" || !check) {
		return
	}
	f.inbound = open
	f.firewall.set(f.tun.SetInbound(open))
}

// publish tells the rest of core what the forwarder has done so far.
func (f *forwarder) publish() {
	now := &outcome{
		snapshot:  f.snapshot,
		names:     f.names,
		problems:  slices.Concat(f.noRoom, f.names.Problems(), f.conflicts, f.firewallProblems(), f.dns.problems(f.names)),
		domains:   f.dns.given,
		dnsServer: f.dns.addr,
		noRoute:   f.noRoute,
	}
	f.report(f.current.Swap(now), now)
}

// firewallProblems returns a firewall_update_failed if the last SetInbound
// failed.
func (f *forwarder) firewallProblems() []problem.Problem {
	if f.firewall.last == "" {
		return nil
	}
	return []problem.Problem{{
		Code:   problem.FirewallUpdateFailed,
		Params: map[string]string{problem.ParamDetail: f.firewall.last},
	}}
}

// readLAN returns the LAN as it is now, or as it was if that is not known.
func (f *forwarder) readLAN() []netip.Prefix {
	lan, err := f.tun.LAN()
	if f.lanErr.set(err) == "" {
		f.lan = lan
	}
	return f.lan
}

// sync updates the system's routes and returns what is wrong with them.
func (f *forwarder) sync(routes []netip.Prefix) []problem.Problem {
	problems, err := f.tun.Sync(routes)
	detail := f.routing.set(err)
	if detail == "" {
		return problems
	}
	return append(slices.Clip(problems), problem.Problem{
		Code:   problem.RouteUpdateFailed,
		Params: map[string]string{problem.ParamDetail: detail},
	})
}

// stop stops forwarding and closes the TUN, which removes the routes to it.
// Call it before closing the networks: closing the TUN releases any network
// that is waiting to write a packet to it. Safe to call twice.
//
// When it returns, a network may still be delivering a packet that passed
// the checks before the tables went. Writing to the closed TUN fails, so the
// packet does not reach the system.
func (f *forwarder) stop() {
	f.stopOnce.Do(func() {
		close(f.stopping)
		<-f.controlDone
		if in, ok := f.inputs(); ok && len(in.forget) > 0 {
			// Otherwise the next start would find them again.
			f.records.forget(in.forget)
			f.records.save()
		}
		f.dns.stop()
		f.engine.SetSnapshot(nil)
		f.report(f.current.Swap(&outcome{}), &outcome{})
		if err := f.tun.Close(); err != nil {
			f.log.Error("closing the local TUN failed", "interface", f.tun.Interface(), "err", err)
		}
		<-f.readDone
		f.log.Info("stopped forwarding packets", "interface", f.tun.Interface())
	})
}

// failure logs the errors of something that is tried again soon, and then at
// every check. The same error several times in a row is logged once.
type failure struct {
	log  *slog.Logger
	what string
	last string // "" after a success
}

// set notes how another try went. It returns err's text on one line, "" if
// err is nil.
func (f *failure) set(err error) string {
	if err == nil {
		f.last = ""
		return ""
	}
	// Joined errors have a line each.
	text := strings.ReplaceAll(err.Error(), "\n", "; ")
	if text != f.last {
		f.log.Error(f.what+"; trying again", "err", text)
		f.last = text
	}
	return text
}
