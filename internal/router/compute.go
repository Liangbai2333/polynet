package router

import (
	"iter"
	"net/netip"
	"slices"
	"time"

	"go4.org/netipx"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Input is one network as Compute sees it.
type Input struct {
	Port   *Port
	Status network.Status
}

// Request is what Compute works from.
type Request struct {
	Local   netip.Addr     // this device's address on the local TUN, in Fakeips
	Fakeips netip.Prefix   // the range Polynet takes its own addresses from
	LAN     []netip.Prefix // on link at this device's other interfaces

	// Nets are the networks that forward packets, in configuration order,
	// each with its own Port.
	Nets []Input

	// Configured lists all networks in configuration order, including those
	// absent from Nets. If nil, Nets is the entire configuration.
	Configured []string

	// Traffic is where to count the bytes that each of Nets carries. Those that
	// are not in it are not counted.
	Traffic map[*Port]Traffic

	Memory *Memory // from the last Result or the disk; nil if there is none
	Now    time.Time
}

// Result is what Compute decided.
type Result struct {
	Snapshot *Snapshot
	Memory   *Memory
	Problems []problem.Problem
}

// Compute reserves addresses in configuration order, including the claims of
// absent networks. Only current claims with a Self can forward traffic.
// A disconnected network can still have both: keep sending traffic to it
// rather than letting that traffic escape through the default route.
func Compute(req Request) Result {
	if !req.Local.Is4() {
		req.Local = netip.IPv4Unspecified()
	}
	if !req.Fakeips.Addr().Is4() {
		req.Fakeips = netip.Prefix{}
	}
	req.Fakeips = req.Fakeips.Masked()
	var lan []netip.Prefix
	for _, p := range req.LAN {
		if p.IsValid() && p.Addr().Is4() {
			lan = append(lan, p.Masked())
		}
	}
	lan = outermost(lan)

	nets := make(map[string]Input)
	order := req.Configured
	for _, in := range req.Nets {
		if in.Port == nil {
			continue
		}
		nets[in.Port.Name] = in
		if req.Configured == nil {
			order = append(order, in.Port.Name)
		}
	}

	old := req.Memory
	if old == nil {
		old = &Memory{}
	}
	next := &Memory{Fakeips: req.Fakeips, Claims: make(map[string][]Claim)}
	tables := Tables{Local: req.Local, Fakeips: req.Fakeips, LAN: lan}
	earlier := slices.Clone(lan)
	before := []owner{{prefixes: lan}}
	var plans []plan
	var needs []key
	configured := make(map[string]bool)
	for _, name := range order {
		if configured[name] {
			continue
		}
		configured[name] = true
		in := nets[name]
		self := ipv4(in.Status.Self.Addrs)
		current := peerPrefixes(in.Status.Peers, self, req.Fakeips)
		claims := remember(old.Claims[name], current, self, req.Fakeips, in.Status.State == network.Connected, req.Now)
		if len(claims) > 0 {
			next.Claims[name] = claims
		}
		all := make([]netip.Prefix, len(claims))
		for i, c := range claims {
			all[i] = c.Prefix
		}
		all = outermost(all)
		var lost []netip.Prefix
		for p := range intersections(all, earlier) {
			lost = append(lost, p)
			needs = append(needs, key{name, p})
		}
		// A configured prefix reserves space against later networks.
		// Only peers and advertised subnets need mappings or memory.
		own := all
		if p := in.Status.Prefix; validClaim(p, req.Fakeips) {
			tables.Reservations = append(tables.Reservations, Reservation{in.Port, p})
			own = outermost(append(slices.Clone(all), p))
		}
		earlier = outermost(append(earlier, own...))
		if len(self) != 0 {
			member := Member{Port: in.Port, Self: self[0]}
			if t, ok := req.Traffic[in.Port]; ok {
				member.Traffic, member.Owners = t, Owners(in.Status.Peers)
			}
			plans = append(plans, plan{
				member:  member,
				current: outermost(current),
				lost:    lost,
				before:  before,
			})
		}
		before = append(before, owner{[]string{name}, own})
	}

	var saved []Mapping
	if old.Fakeips == req.Fakeips {
		saved = old.Mappings
	}
	assigned, mappings := allocate(req, lan, configured, saved, needs)
	next.Mappings = mappings
	if next.equal(old) {
		next = req.Memory
	}
	var problems []problem.Problem
	for _, p := range plans {
		member, ps := p.publish(assigned, req.Fakeips)
		tables.Members = append(tables.Members, member)
		problems = append(problems, ps...)
	}
	return Result{Snapshot: NewSnapshot(tables), Memory: next, Problems: problems}
}

type plan struct {
	member  Member
	current []netip.Prefix
	lost    []netip.Prefix // including claims that are only remembered
	before  []owner        // what comes before the network
}

// owner is the LAN or a network, with the addresses that no later network can
// use: sorted, and none inside another. They include claims that are only
// remembered.
type owner struct {
	network  []string // its name alone, for Range.Networks; nil for the LAN
	prefixes []netip.Prefix
}

// explain sets LAN and Networks in ranges, which are sorted and disjoint. An
// owner can have a part of a range, all of it or more.
func explain(ranges []Range, owners []owner) {
	for _, o := range owners {
		ps := o.prefixes
		for i := 0; i < len(ranges) && len(ps) > 0; {
			r := &ranges[i]
			switch {
			case r.Remote.Overlaps(ps[0]):
				switch {
				case o.network == nil:
					r.LAN = true
				case r.Networks == nil:
					r.Networks = o.network // shared, because most have just one
				default:
					r.Networks = append(slices.Clip(r.Networks), o.network...)
				}
				i++ // ps[0] may have some of the next one too
			case r.Remote.Addr().Less(ps[0].Addr()):
				i++
			default:
				ps = ps[1:]
			}
		}
	}
}

// publish clips the mappings to the current peer list. A remembered /24
// can still determine the mapping of a single /32 inside it, but must not
// authorize packets from the rest of the /24 (ADR-018).
func (p plan) publish(assigned map[key]netip.Prefix, fakeips netip.Prefix) (Member, []problem.Problem) {
	m := p.member
	m.Ranges = make([]Range, 0, len(p.current))
	var real netipx.IPSetBuilder
	for _, r := range p.current {
		real.AddPrefix(r)
	}
	var problems []problem.Problem
	for remote, lost := range intersections(p.current, p.lost) {
		real.RemovePrefix(remote)
		block := assigned[key{m.Port.Name, lost}]
		r := Range{Remote: remote}
		if block.IsValid() {
			base := newMapping(block).apply(remote.Addr().As4())
			r.Local = netip.PrefixFrom(netip.AddrFrom4(base), remote.Bits())
		} else {
			problems = append(problems, problem.Problem{
				Code: problem.FakeipRangeFull,
				Params: map[string]string{
					problem.ParamNetwork: m.Port.Name,
					problem.ParamRoute:   remote.String(),
					problem.ParamRange:   fakeips.String(),
				},
			})
		}
		m.Ranges = append(m.Ranges, r)
	}
	explain(m.Ranges, p.before)
	set, _ := real.IPSet() // only validated IPv4 prefixes
	for _, r := range set.Prefixes() {
		m.Ranges = append(m.Ranges, Range{Remote: r, Local: r})
	}
	return m, problems
}

// outermost removes contained prefixes in place. Adjacent ones stay
// separate so that a new neighbor never changes an allocation key.
func outermost(ps []netip.Prefix) []netip.Prefix {
	slices.SortFunc(ps, netip.Prefix.Compare)
	out := ps[:0]
	for _, p := range ps {
		if len(out) == 0 || !out[len(out)-1].Contains(p.Addr()) {
			out = append(out, p)
		}
	}
	return out
}

// intersections walks two sorted, internally disjoint lists. It yields
// each intersection and the containing prefix from b (the allocation key
// when publishing). Overlapping prefixes are nested: advance past the
// smaller one, since the larger may still overlap the next prefix.
func intersections(a, b []netip.Prefix) iter.Seq2[netip.Prefix, netip.Prefix] {
	return func(yield func(netip.Prefix, netip.Prefix) bool) {
		for len(a) > 0 && len(b) > 0 {
			x, y := a[0], b[0]
			switch {
			case x.Bits() <= y.Bits() && x.Contains(y.Addr()):
				if !yield(y, y) {
					return
				}
				b = b[1:]
			case y.Bits() <= x.Bits() && y.Contains(x.Addr()):
				if !yield(x, y) {
					return
				}
				a = a[1:]
			case x.Addr().Less(y.Addr()):
				a = a[1:]
			default:
				b = b[1:]
			}
		}
	}
}

func peerPrefixes(peers []network.Peer, self []netip.Addr, fakeips netip.Prefix) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(peers))
	for _, peer := range peers {
		for _, a := range peer.Addrs {
			p := netip.PrefixFrom(a.Unmap(), 32)
			if validClaim(p, fakeips) {
				out = appendExceptSelf(out, p, self)
			}
		}
		for _, r := range peer.Routes {
			p := r.Masked()
			if validClaim(p, fakeips) {
				out = appendExceptSelf(out, p, self)
			}
		}
	}
	return out
}

// Save the holes in Memory too: Self may be unknown at the next startup.
func appendExceptSelf(out []netip.Prefix, p netip.Prefix, self []netip.Addr) []netip.Prefix {
	if !slices.ContainsFunc(self, p.Contains) {
		return append(out, p)
	}
	if p.IsSingleIP() {
		return out
	}
	var b netipx.IPSetBuilder
	b.AddPrefix(p)
	for _, a := range self {
		b.Remove(a)
	}
	set, _ := b.IPSet()
	return append(out, set.Prefixes()...)
}

var linkLocal = netip.MustParsePrefix("169.254.0.0/16")

// A masked /8 or longer can only straddle a non-unicast block at
// 169.254/16. The others either include its first address or are disjoint.
func validClaim(p, fakeips netip.Prefix) bool {
	return p.Bits() >= 8 && unicast(p.Addr()) && p == p.Masked() &&
		!p.Overlaps(linkLocal) && !p.Overlaps(fakeips)
}

func unicast(a netip.Addr) bool {
	return a.Is4() && a.IsGlobalUnicast() && a.As4()[0] < 240
}

func ipv4(addrs []netip.Addr) []netip.Addr {
	var out []netip.Addr
	for _, a := range addrs {
		if a = a.Unmap(); unicast(a) {
			out = append(out, a)
		}
	}
	return out
}
