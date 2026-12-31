package osnet

import (
	"net/netip"
	"slices"
	"testing"
)

func TestChangedSince(t *testing.T) {
	a, b, c := "address 192.0.2.1/24", "interface 3 up", "route 10.0.0.0/8"
	gone := "no more route 100.64.0.2/32 to the TUN"
	state := func(others []string, gone ...string) networkState { return networkState{others: others, gone: gone} }
	for _, tc := range []struct {
		name      string
		last, now networkState
		want      string
	}{
		{"nothing at all", state(nil), state(nil), ""},
		{"the same", state([]string{a, c}, gone), state([]string{a, c}, gone), ""},
		{"more", state([]string{a, c}), state([]string{a, b, c}), b},
		{"less", state([]string{a, b, c}), state([]string{b, c}), "no more " + a},
		{"another", state([]string{a}), state([]string{b}), b},
		{"a route of ours is gone", state([]string{a}), state([]string{a}, gone), gone},
		{"it is back", state([]string{a}, gone), state([]string{a}), ""},
		{"another one is gone", state(nil, gone), state(nil, gone, "no more route 100.64.0.3/32 to the TUN"), "no more route 100.64.0.3/32 to the TUN"},
	} {
		if got := tc.now.changedSince(tc.last); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestMissing(t *testing.T) {
	host, block, other := prefix("100.64.0.2/32"), prefix("100.64.0.4/30"), prefix("100.64.0.8/30")
	routes := []entry{on(host, 10), on(block, 9), on(other, 10)}
	if got, want := missing([]netip.Prefix{host, block}, routes, 10), []netip.Prefix{block}; !slices.Equal(got, want) {
		t.Errorf("missing %v, want %v", got, want)
	}
}
