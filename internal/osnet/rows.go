package osnet

import (
	"cmp"
	"net/netip"
	"slices"
)

// forwardRow is what counts of a row in Windows's routing table.
type forwardRow struct {
	dst     netip.Prefix
	index   int // of the interface
	nextHop netip.Addr

	// system is set for the rows that Windows itself adds for each address,
	// and toSelf for those that do not lead out of this device.
	system, toSelf bool
}

// entries returns the rows that say where Windows sends something. For each
// address there are others: one for the address itself and one for each
// broadcast address, on its own interface, and one for all multicasts, which
// every interface has.
func entries(rows []forwardRow) []entry {
	var routes []entry
	for _, r := range rows {
		if r.system && r.toSelf || r.dst.Addr().IsMulticast() {
			continue
		}
		routes = append(routes, entry{dst: r.dst, index: r.index, host: r.dst.IsSingleIP()})
	}
	return routes
}

// linkKind says how likely it is that an interface with a default route leads
// to the internet by itself, and is not a VPN or a proxy that sends everything
// on through another one. A higher one is more likely.
//
// On Windows the type alone does not tell. Most VPNs have an interface of a
// type of its own, but some pretend to have an Ethernet adapter, with a hardware
// address. And not everything virtual is a VPN: with Hyper-V, the computer's own
// address can be on a virtual Ethernet adapter, and the real one has none.
type linkKind int

const (
	notPhysical linkKind = iota // a tunnel, the loopback interface, or one that is down
	dialUp                      // PPP: a DSL line without a router, or a VPN of Windows's own
	otherLink                   // looks like Ethernet, but has no hardware
	hardware
)

// defaultRoute is one of Windows's default routes.
type defaultRoute struct {
	index  int
	kind   linkKind
	metric uint32 // of the route and its interface together; the lowest one wins
}

// bestDefault returns the physical interface that leads to the internet, or 0
// if there is none. One with hardware wins even if Windows prefers another: a
// VPN that takes the default route leaves the one that was there, and gives
// its own a lower metric.
func bestDefault(routes []defaultRoute) int {
	routes = slices.DeleteFunc(slices.Clone(routes), func(r defaultRoute) bool { return r.kind == notPhysical })
	if len(routes) == 0 {
		return 0
	}
	return slices.MinFunc(routes, func(a, b defaultRoute) int {
		return cmp.Or(cmp.Compare(b.kind, a.kind), cmp.Compare(a.metric, b.metric), cmp.Compare(a.index, b.index))
	}).index
}
