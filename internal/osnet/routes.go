// Package osnet manages the local TUN, the IPv4 routes and DNS settings that
// lead to it, and watches the system's network settings.
package osnet

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"syscall"

	"github.com/liangbai2333/polynet/internal/problem"
)

type entry struct {
	dst    netip.Prefix
	index  int  // kernel interface index
	host   bool // RTF_HOST, distinct from a route with a /32 mask
	scoped bool // RTF_IFSCOPE
}

// We install unscoped routes only. A single address always uses RTF_HOST,
// never a /32 mask, even though the two have the same netip.Prefix.
func (r entry) managedBy(index int) bool {
	return r.index == index && !r.scoped && (!r.dst.IsSingleIP() || r.host)
}

type state struct {
	routes []entry
	local  map[netip.Addr]int
	names  map[int]string
}

// checkRange returns the covering routes to warn about, or the first
// interface already using the range (ADR-017).
func (s state) checkRange(rng netip.Prefix) ([]entry, error) {
	inUse := func(index int) error {
		return problem.New(problem.FakeipRangeInUse, map[string]string{
			problem.ParamRange:     rng.String(),
			problem.ParamInterface: s.names[index],
		})
	}
	for _, addr := range slices.SortedFunc(maps.Keys(s.local), netip.Addr.Compare) {
		if rng.Contains(addr) {
			return nil, inUse(s.local[addr])
		}
	}
	var warnings []entry
	for _, r := range s.routes {
		if !rng.Overlaps(r.dst) {
			continue
		}
		if r.dst.Bits() >= rng.Bits() {
			return nil, inUse(r.index)
		}
		if r.dst.Bits() >= 8 {
			warnings = append(warnings, r)
		}
	}
	return warnings, nil
}

// physicalDefault returns the interface that leads to the internet, one for
// which physical is true, or 0. A VPN for all traffic takes the default route.
// The physical interface then keeps one with a scope, for the sockets that are
// bound to it.
func physicalDefault(routes []entry, physical func(index int) bool) int {
	for _, scoped := range []bool{false, true} {
		for _, r := range routes {
			if r.dst.Bits() == 0 && r.scoped == scoped && physical(r.index) {
				return r.index
			}
		}
	}
	return 0
}

type plan struct {
	add       []netip.Prefix
	remove    []entry
	conflicts []entry
	skipped   []netip.Addr
}

// planRoutes compares one snapshot of the machine with the requested routes.
// Only the kernel knows which routes survived since the previous sync.
func (s state) planRoutes(index int, addr netip.Addr, want []netip.Prefix) plan {
	var p plan
	// The value records whether an exact unscoped route exists on any
	// interface. Keep the keys for checking more specific routes too.
	present := make(map[netip.Prefix]bool, len(want))
	yield := make(map[netip.Prefix]bool)
	skipped := make(map[netip.Addr]bool)
	for _, dst := range want {
		if dst.IsSingleIP() && s.local[dst.Addr()] != 0 {
			skipped[dst.Addr()] = true
			continue
		}
		present[dst.Masked()] = false
	}
	for _, r := range s.routes {
		if r.scoped {
			continue
		}
		_, exact := present[r.dst]
		if exact {
			present[r.dst] = true
		}
		if r.index == index {
			continue
		}
		if exact {
			// Both can exist. On Darwin a host route wins over a /32 mask, e.g.
			// the gateway route added by configd when a LAN comes back. On
			// Windows each interface can have a route to the same prefix, and
			// the metrics decide.
			yield[r.dst] = true
		}
		// Search the ancestors, never the children. A broader route on
		// another interface doesn't divert any of our traffic.
		for bits := r.dst.Bits(); bits >= 0; bits-- {
			if _, ok := present[netip.PrefixFrom(r.dst.Addr(), bits).Masked()]; !ok {
				continue
			}
			if r.dst.IsSingleIP() && s.local[r.dst.Addr()] != 0 {
				skipped[r.dst.Addr()] = true
			} else {
				p.conflicts = append(p.conflicts, r)
			}
			break
		}
	}
	// Consider removals only after seeing all potential conflicts.
	self := netip.PrefixFrom(addr, 32)
	for _, r := range s.routes {
		if r.managedBy(index) && r.dst != self && (!present[r.dst] || yield[r.dst]) {
			p.remove = append(p.remove, r)
		}
	}
	for dst, exists := range present {
		if !exists {
			p.add = append(p.add, dst)
		}
	}
	slices.SortFunc(p.add, netip.Prefix.Compare)
	p.skipped = slices.SortedFunc(maps.Keys(skipped), netip.Addr.Compare)
	return p
}

// routeTable is the part of a sync that interacts with the kernel.
type routeTable interface {
	read() ([]entry, error)
	add(netip.Prefix) error
	remove(netip.Prefix) error
}

// A delete without a mask removes the first matching route. A foreign
// /32 mask is safe only while our higher-priority host route is present.
func owned(routes []entry, target entry) bool {
	return slices.ContainsFunc(routes, func(r entry) bool {
		return r.dst == target.dst && r.managedBy(target.index)
	})
}

func (p *plan) apply(table routeTable) error {
	var errs []error
	// Install replacements first. When merging or splitting prefixes,
	// even a brief gap can send peer traffic through the default route.
	for _, dst := range p.add {
		// If an Ethernet host route appeared since our snapshot, Darwin
		// may replace it as an ARP entry without returning EEXIST.
		err := table.add(dst)
		if errors.Is(err, syscall.EEXIST) {
			// Someone won the race. Report a conflict even if the route
			// disappears again before we can identify the interface.
			conflict := entry{dst: dst}
			routes, err := table.read()
			if err != nil {
				errs = append(errs, fmt.Errorf("look up conflicting route %v: %w", dst, err))
			}
			for _, r := range routes {
				if !r.scoped && r.dst == dst {
					conflict = r
					break
				}
			}
			p.conflicts = append(p.conflicts, conflict)
		} else if err != nil {
			errs = append(errs, fmt.Errorf("add route %v: %w", dst, err))
		}
	}
	for _, r := range p.remove {
		// Darwin deletes by destination, ignoring the gateway interface.
		// Check each route again immediately before deleting it. There is
		// still a race if someone replaces it between the read and write.
		routes, err := table.read()
		if err != nil {
			errs = append(errs, fmt.Errorf("check before deleting %v: %w", r.dst, err))
			continue
		}
		if owned(routes, r) {
			if err := table.remove(r.dst); err != nil && !errors.Is(err, syscall.ESRCH) {
				errs = append(errs, fmt.Errorf("delete route %v: %w", r.dst, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (p plan) problems(names map[int]string) []problem.Problem {
	slices.SortFunc(p.conflicts, func(a, b entry) int {
		return cmp.Or(a.dst.Compare(b.dst), cmp.Compare(a.index, b.index))
	})
	var problems []problem.Problem
	// A host and a /32 mask on the same interface report one conflict.
	for _, r := range slices.CompactFunc(p.conflicts, func(a, b entry) bool {
		return a.dst == b.dst && a.index == b.index
	}) {
		problems = append(problems, problem.Problem{
			Code: problem.RouteConflict,
			Params: map[string]string{
				problem.ParamRoute:     r.dst.String(),
				problem.ParamInterface: cmp.Or(names[r.index], "unknown"),
			},
		})
	}
	return problems
}
