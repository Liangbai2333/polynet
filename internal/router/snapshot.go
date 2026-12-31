// Package router decides which network each address belongs to. It turns the
// networks' states into a Snapshot, which the data plane and the DNS server
// read (docs/decisions.md ADR-016, ADR-020, ADR-028).
//
// Only IPv4 is forwarded.
package router

import (
	"encoding/binary"
	"net/netip"

	"github.com/gaissmai/bart"
	"go4.org/netipx"
)

// Snapshot is an immutable set of tables. It is published with an atomic
// pointer and read without locks.
//
// Every address a network claims has at most one address on this device, its
// local address: the real address, or a fake IP if an earlier network or the
// LAN has the same one. No two share a local address. The data plane keeps
// no connection state, so replies find their connection only because of
// this; Target and Net.Local are each other's inverse.
type Snapshot struct {
	local        [4]byte
	fakeips      netip.Prefix
	members      []Member
	reservations []Reservation
	out          bart.Table[outbound]
	in           map[*Port]*Net
	routed       *netipx.IPSet
	routes       []netip.Prefix // routed as prefixes
}

// outbound is what one range of local addresses stands for.
type outbound struct {
	net    *Net
	remote mapping
}

// Target is where a packet from this device goes.
type Target struct {
	Port   *Port
	Self   [4]byte // the new source: this device's address in the network
	Remote [4]byte // the new destination: the peer's real address
	Meter  Meter   // counts the packet once the network has taken it
}

// Net is one network's part of a Snapshot, for packets it delivers.
type Net struct {
	port   *Port
	self   [4]byte
	ranges bart.Table[claim]
	total  *Bytes // nil if nobody counts
}

// claim is what one range of addresses in a network stands for, and who has
// it.
type claim struct {
	mapping
	peer *Bytes // of the peer that all of the range belongs to; nil if nobody counts
}

// Range is a range of addresses in a network and what stands for it on this
// device.
type Range struct {
	Remote netip.Prefix // in the network

	// Local is as long as Remote; the host bits stay the same. It is Remote
	// itself or part of the fake IP range. The zero Prefix means that the
	// network claims the range but it cannot be reached from this device.
	Local netip.Prefix

	// LAN and Networks say what has some of the addresses in Remote and comes
	// first, so that Local is not Remote: the LAN, and earlier networks, by
	// name in configuration order. They only explain the range. Networks must
	// not be modified.
	LAN      bool
	Networks []string
}

// Member is a network and the addresses it claims: those of its peers and of
// the subnets they advertise.
type Member struct {
	Port *Port
	Self netip.Addr // this device's address in the network

	// Ranges may contain one another; the longest prefix with an address
	// counts.
	Ranges []Range

	// Traffic is where to count the bytes that the network carries. Owners,
	// which comes from the function, says for which of Traffic.Peers each address
	// counts. Without a Traffic, nothing is counted.
	Traffic Traffic
	Owners  *bart.Table[int]
}

// A Reservation routes a whole network prefix to the local TUN, even
// before the network has a Self. It never authorizes a source (ADR-030).
type Reservation struct {
	Port   *Port
	Prefix netip.Prefix
}

// Tables is what a Snapshot is made of.
type Tables struct {
	Local        netip.Addr     // this device's address on the local TUN
	Fakeips      netip.Prefix   // the range Polynet takes its own addresses from
	LAN          []netip.Prefix // on link at this device's other interfaces
	Members      []Member
	Reservations []Reservation // in configuration order
}

// Place is one address in a network, seen from both sides.
type Place struct {
	Port   *Port
	Remote netip.Addr // in the network
	Local  netip.Addr // on this device; the zero Addr if it cannot be reached
}

// mapping replaces the network bits of an address.
type mapping struct {
	base     uint32
	hostMask uint32
	valid    bool
}

func newMapping(to netip.Prefix) mapping {
	if !to.IsValid() {
		return mapping{}
	}
	a := to.Masked().Addr().As4()
	return mapping{binary.BigEndian.Uint32(a[:]), uint32(1<<(32-to.Bits()) - 1), true}
}

func (m mapping) apply(a [4]byte) (out [4]byte) {
	binary.BigEndian.PutUint32(out[:], m.base|binary.BigEndian.Uint32(a[:])&m.hostMask)
	return out
}

// NewSnapshot builds the tables. Every address must be IPv4. It panics if
// two ranges have the same local prefix, or two of one member the same
// remote prefix, because packets would reach the wrong peer.
func NewSnapshot(t Tables) *Snapshot {
	s := &Snapshot{
		local:        t.Local.As4(),
		fakeips:      t.Fakeips,
		members:      t.Members,
		reservations: t.Reservations,
		in:           make(map[*Port]*Net, len(t.Members)),
	}
	var routes netipx.IPSetBuilder
	if t.Fakeips.IsValid() {
		routes.AddPrefix(t.Fakeips)
	}
	for _, r := range t.Reservations {
		routes.AddPrefix(r.Prefix)
	}
	for _, m := range t.Members {
		if s.in[m.Port] != nil {
			panic("router: port used twice")
		}
		n := &Net{port: m.Port, self: m.Self.As4(), total: m.Traffic.Total}
		s.in[m.Port] = n
		for _, r := range m.Ranges {
			if !r.Remote.Addr().Is4() || r.Local.IsValid() && (!r.Local.Addr().Is4() || r.Local.Bits() != r.Remote.Bits()) {
				panic("router: bad range: " + r.Remote.String() + " as " + r.Local.String())
			}
			if _, ok := n.ranges.Get(r.Remote); ok {
				panic("router: remote range used twice: " + r.Remote.String())
			}
			n.ranges.Insert(r.Remote, claim{mapping: newMapping(r.Local)})
			if !r.Local.IsValid() {
				continue
			}
			if _, ok := s.out.Get(r.Local); ok {
				panic("router: local range used twice: " + r.Local.String())
			}
			s.out.Insert(r.Local, outbound{n, newMapping(r.Remote)})
			routes.AddPrefix(r.Local)
		}
		if m.Traffic.Total != nil {
			n.count(m)
		}
	}
	for _, p := range t.LAN {
		routes.RemovePrefix(p)
	}
	set, err := routes.IPSet()
	if err != nil {
		panic("router: " + err.Error()) // only for invalid addresses
	}
	s.routed, s.routes = set, set.Prefixes()
	return s
}

// count sets who has which part of m's ranges, which are all in n.ranges. The
// ranges themselves do not say: one can be a subnet with another peer's
// address in it, or the addresses of two peers next to each other. So n.ranges
// gets a range of its own for everything that a peer claims. That way, one
// lookup finds both the mapping and the peer.
func (n *Net) count(m Member) {
	for _, r := range m.Ranges {
		if i, ok := m.Owners.LookupPrefix(r.Remote); ok {
			n.ranges.Insert(r.Remote, claim{newMapping(r.Local), m.Traffic.Peers[i]})
		}
	}
	for p, i := range m.Owners.All4() {
		// The mapping is that of the smallest range with all of p. Smaller ones
		// in p are there already, and so are the parts of p that are used if
		// not all of it is.
		if c, ok := n.ranges.LookupPrefix(p); ok {
			n.ranges.Insert(p, claim{c.mapping, m.Traffic.Peers[i]})
		}
	}
}

// Local is this device's address on the local TUN.
func (s *Snapshot) Local() [4]byte { return s.local }

// Nowhere is an address on the local TUN that no network ever gets: packets to
// it are dropped. ok is false if Polynet has no addresses of its own.
//
// It is in the part of the range that allocate keeps, next to Local.
func (s *Snapshot) Nowhere() (a [4]byte, ok bool) {
	next := netip.AddrFrom4(s.local).Next()
	return next.As4(), s.fakeips.Contains(next)
}

// Target returns where a packet to the local address dst goes.
func (s *Snapshot) Target(dst [4]byte) (Target, bool) {
	o, ok := s.out.Lookup(netip.AddrFrom4(dst))
	if !ok {
		return Target{}, false
	}
	remote := o.remote.apply(dst)
	// The range may contain addresses that have another local address, such
	// as a peer's in a subnet: replies would come from there, not from dst.
	back, meter, ok := o.net.Source(remote)
	if !ok || back != dst {
		return Target{}, false
	}
	return Target{Port: o.net.port, Self: o.net.self, Remote: remote, Meter: meter}, true
}

// Owns reports whether the network of p has the local address a or, in the
// absence of a target, is the first to reserve it. The LAN always wins.
//
// It goes by the name, unlike the rest: a network that has just restarted asks
// before there is a snapshot with its new port, while the routes are still the
// ones from the old.
func (s *Snapshot) Owns(p *Port, a netip.Addr) bool {
	if !a.Is4() || !s.Routed(a) {
		return false
	}
	if t, ok := s.Target(a.As4()); ok {
		return t.Port.Name == p.Name
	}
	for _, r := range s.reservations {
		if r.Prefix.Contains(a) {
			return r.Port.Name == p.Name
		}
	}
	return false
}

// Net returns the network of p, or nil if it is not in the snapshot.
func (s *Snapshot) Net(p *Port) *Net { return s.in[p] }

// Routes returns the destinations to route to the local TUN, without the
// LAN: local addresses, reserved prefixes and the fake IP range, merged into the
// fewest prefixes that cover nothing else, in address order. Callers must
// not modify it.
func (s *Snapshot) Routes() []netip.Prefix { return s.routes }

// Routed reports whether a is in one of Routes, so that what this device
// sends to it goes into the local TUN, whether or not a network has it.
func (s *Snapshot) Routed(a netip.Addr) bool { return s.routed.Contains(a) }

// Answer returns what stands on this device for the address a in a DNS
// answer from p's network: a's local address if the network claims it, this
// device's own address for its address in the network, or a itself if it has
// nothing to do with Polynet. It reports false if a must not be used: it
// cannot be reached, or it would lead to another network (ADR-011).
func (s *Snapshot) Answer(p *Port, a netip.Addr) (netip.Addr, bool) {
	if !a.Is4() {
		return netip.Addr{}, false
	}
	if n := s.in[p]; n != nil {
		if a.As4() == n.self {
			return netip.AddrFrom4(s.local), true
		}
		if m, ok := n.ranges.Lookup(a); ok {
			return netip.AddrFrom4(m.apply(a.As4())), m.valid
		}
	}
	if _, ok := s.Target(a.As4()); ok || s.fakeips.Contains(a) {
		return netip.Addr{}, false
	}
	// An empty address may gain a peer while the answer is cached.
	for _, r := range s.reservations {
		if r.Port != p && r.Prefix.Contains(a) {
			return netip.Addr{}, false
		}
	}
	return a, true
}

// Places returns the addresses a can mean: the one that a stands for on this
// device, if any, then the others that networks know as a, in configuration
// order.
func (s *Snapshot) Places(a netip.Addr) []Place {
	if !a.Is4() {
		return nil
	}
	var places []Place
	first, ok := s.Target(a.As4())
	if ok {
		places = append(places, Place{first.Port, netip.AddrFrom4(first.Remote), a})
	}
	for _, m := range s.members {
		r, claimed := s.in[m.Port].ranges.Lookup(a)
		if !claimed || ok && m.Port == first.Port {
			continue
		}
		p := Place{Port: m.Port, Remote: a}
		if r.valid {
			p.Local = netip.AddrFrom4(r.apply(a.As4()))
		}
		places = append(places, p)
	}
	return places
}

// Changed returns the ranges of p's network that do not keep their real
// addresses on this device.
func (s *Snapshot) Changed(p *Port) []Range {
	var out []Range
	for _, m := range s.members {
		if m.Port != p {
			continue
		}
		for _, r := range m.Ranges {
			if r.Local != r.Remote {
				out = append(out, r)
			}
		}
	}
	return out
}

// Self is this device's address in the network.
func (n *Net) Self() [4]byte { return n.self }

// Local returns the local address of the peer whose address in the network
// is remote. It reports false if the network does not claim remote, so that
// a packet from there is forged (ADR-018), or if it has no local address.
func (n *Net) Local(remote [4]byte) ([4]byte, bool) {
	local, _, ok := n.Source(remote)
	return local, ok
}

// Source is Local for the source of a packet. meter counts the packet once the
// local TUN has taken it.
func (n *Net) Source(remote [4]byte) (local [4]byte, meter Meter, ok bool) {
	c, ok := n.ranges.Lookup(netip.AddrFrom4(remote))
	if !ok || !c.valid {
		return [4]byte{}, Meter{}, false
	}
	return c.apply(remote), Meter{n.total, c.peer}, true
}
