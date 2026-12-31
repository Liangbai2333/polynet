package osnet

import (
	"net/netip"
	"slices"
)

// networkState is what core has to look at again when it changes, as text: what
// other programs and Windows have set, and which of our routes are gone.
//
// Windows says that something has changed, but not who changed it. So the
// watcher compares this with the last time, and leaves out what is ours.
type networkState struct {
	others []string // sorted, as gone
	gone   []string // our own routes that Sync has left there
}

// changedSince returns the first difference that core did not cause, or "". A
// route of ours that is back is no such difference: Sync did that.
func (s networkState) changedSince(last networkState) string {
	if what := firstNew(s.others, last.others); what != "" {
		return what
	}
	if what := firstNew(last.others, s.others); what != "" {
		return "no more " + what
	}
	return firstNew(s.gone, last.gone)
}

// firstNew returns the first element of list that old does not have, or "".
// Both are sorted.
func firstNew(list, old []string) string {
	for _, s := range list {
		if _, found := slices.BinarySearch(old, s); !found {
			return s
		}
	}
	return ""
}

// left returns the routes that are on our interface after apply, unless it
// failed: the wanted ones without those that p leaves to others.
func (p plan) left(want []netip.Prefix) []netip.Prefix {
	var routes []netip.Prefix
	for _, dst := range want {
		dst = dst.Masked()
		if dst.IsSingleIP() && slices.Contains(p.skipped, dst.Addr()) ||
			slices.ContainsFunc(p.conflicts, func(r entry) bool { return r.dst == dst }) {
			continue
		}
		routes = append(routes, dst)
	}
	return routes
}

// missing returns those of want that are not on the interface index.
func missing(want []netip.Prefix, routes []entry, index int) []netip.Prefix {
	have := make(map[netip.Prefix]bool)
	for _, r := range routes {
		if r.managedBy(index) {
			have[r.dst] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(want), func(dst netip.Prefix) bool { return have[dst] })
}
