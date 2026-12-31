package osnet

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/liangbai2333/polynet/internal/problem"
)

// windowsRows is Windows's routing table with a LAN on interface 3, a VPN for
// all traffic on 9, and the TUN on 10.
func windowsRows(more ...forwardRow) []forwardRow {
	row := func(dst string, index int, nextHop string) forwardRow {
		return forwardRow{dst: prefix(dst), index: index, nextHop: netip.MustParseAddr(nextHop)}
	}
	made := func(dst string, index int, toSelf bool) forwardRow {
		r := row(dst, index, "0.0.0.0")
		r.system, r.toSelf = true, toSelf
		return r
	}
	rows := []forwardRow{
		row("0.0.0.0/0", 3, "10.0.2.2"),
		row("0.0.0.0/0", 9, "0.0.0.0"),
		made("10.0.2.0/24", 3, false),
		made("10.0.2.15/32", 3, true),
		made("10.0.2.255/32", 3, true),
		made("127.0.0.0/8", 1, false),
		made("127.0.0.1/32", 1, true),
		made("127.255.255.255/32", 1, true),
		made("198.19.0.1/32", 10, true),
	}
	for _, index := range []int{1, 3, 9, 10} {
		rows = append(rows, made("224.0.0.0/4", index, false), made("255.255.255.255/32", index, true))
	}
	return append(rows, more...)
}

func TestEntries(t *testing.T) {
	want := []entry{
		on(prefix("0.0.0.0/0"), 3), on(prefix("0.0.0.0/0"), 9), on(prefix("10.0.2.0/24"), 3), on(prefix("127.0.0.0/8"), 1),
		on(prefix("100.64.0.2/32"), 10), on(prefix("100.64.0.4/30"), 9),
	}
	got := entries(windowsRows(
		forwardRow{dst: prefix("100.64.0.2/32"), index: 10, nextHop: netip.IPv4Unspecified()},
		forwardRow{dst: prefix("100.64.0.4/30"), index: 9, nextHop: netip.IPv4Unspecified()},
		forwardRow{dst: prefix("239.0.0.0/8"), index: 9, nextHop: netip.IPv4Unspecified()}, // by a program
	))
	if !slices.Equal(got, want) {
		t.Errorf("entries %v, want %v", got, want)
	}
}

// TestPlanWindows plans from Windows's table, where every interface can have a
// route to the same prefix, and some routes are Windows's own.
func TestPlanWindows(t *testing.T) {
	const tun, lan, vpn = 10, 3, 9
	names := map[int]string{lan: "Ethernet", vpn: "vpn", tun: "Polynet"}
	block := prefix("100.64.0.4/30")
	ours := forwardRow{dst: block, index: tun, nextHop: netip.MustParseAddr("198.19.0.2")}
	theirs := forwardRow{dst: block, index: vpn, nextHop: netip.IPv4Unspecified()}
	taken := []problem.Problem{conflict(block, "vpn")}
	for _, tc := range []struct {
		name         string
		more         []forwardRow
		want         []netip.Prefix
		add, removed []netip.Prefix
		conflicts    []problem.Problem
		left         []netip.Prefix
	}{
		{name: "nothing"}, // does not remove Windows's routes to the TUN
		{name: "missing", want: []netip.Prefix{block}, add: []netip.Prefix{block}, left: []netip.Prefix{block}},
		{name: "there", more: []forwardRow{ours}, want: []netip.Prefix{block}, left: []netip.Prefix{block}},
		{name: "there with another next hop", more: []forwardRow{{dst: block, index: tun, nextHop: netip.IPv4Unspecified()}}, want: []netip.Prefix{block}, left: []netip.Prefix{block}},
		{name: "no longer wanted", more: []forwardRow{ours, theirs}, removed: []netip.Prefix{block}},
		{name: "another program's", more: []forwardRow{theirs}, want: []netip.Prefix{block}, conflicts: taken},
		{name: "another program's too", more: []forwardRow{ours, theirs}, want: []netip.Prefix{block}, removed: []netip.Prefix{block}, conflicts: taken},
		{name: "the LAN's", want: []netip.Prefix{prefix("10.0.2.0/24")}, conflicts: []problem.Problem{conflict(prefix("10.0.2.0/24"), "Ethernet")}},
		{name: "more than the LAN", want: []netip.Prefix{prefix("10.0.0.0/8")}, add: []netip.Prefix{prefix("10.0.0.0/8")},
			conflicts: []problem.Problem{conflict(prefix("10.0.2.0/24"), "Ethernet")}, left: []netip.Prefix{prefix("10.0.0.0/8")}},
		{name: "this device's address", want: []netip.Prefix{prefix("10.0.2.15/32")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := state{
				routes: entries(windowsRows(tc.more...)), names: names,
				local: map[netip.Addr]int{localIP: tun, netip.MustParseAddr("10.0.2.15"): lan, netip.MustParseAddr("127.0.0.1"): 1},
			}
			p := s.planRoutes(tun, localIP, tc.want)
			var removed []netip.Prefix
			for _, r := range p.remove {
				if r.index != tun {
					t.Errorf("removes %v, which is not ours", r)
				}
				removed = append(removed, r.dst)
			}
			if !slices.Equal(p.add, tc.add) || !slices.Equal(removed, tc.removed) {
				t.Errorf("adds %v and removes %v, want %v and %v", p.add, removed, tc.add, tc.removed)
			}
			if got := p.problems(names); !reflect.DeepEqual(got, tc.conflicts) {
				t.Errorf("conflicts %v, want %v", got, tc.conflicts)
			}
			if got := p.left(tc.want); !slices.Equal(got, tc.left) {
				t.Errorf("leaves %v, want %v", got, tc.left)
			}
		})
	}
}

func TestBestDefault(t *testing.T) {
	for _, tc := range []struct {
		name   string
		routes []defaultRoute
		want   int
	}{
		{"none", nil, 0},
		{"one", []defaultRoute{{3, hardware, 25}}, 3},
		{"the lowest metric", []defaultRoute{{3, hardware, 50}, {4, hardware, 25}, {5, hardware, 75}}, 4},
		{"the same metric", []defaultRoute{{5, hardware, 25}, {4, hardware, 25}}, 4},
		{"a VPN with a tunnel", []defaultRoute{{9, notPhysical, 0}, {3, hardware, 25}}, 3},
		{"a VPN that looks like Ethernet", []defaultRoute{{9, otherLink, 1}, {3, hardware, 25}}, 3},
		{"a VPN of Windows's own", []defaultRoute{{9, dialUp, 1}, {3, hardware, 4250}}, 3},
		{"only a VPN", []defaultRoute{{9, notPhysical, 0}}, 0},
		{"Hyper-V", []defaultRoute{{12, otherLink, 25}}, 12},
		{"Hyper-V and a VPN with a tunnel", []defaultRoute{{9, notPhysical, 0}, {12, otherLink, 25}}, 12},
		{"Hyper-V and a VPN of Windows's own", []defaultRoute{{9, dialUp, 1}, {12, otherLink, 4250}}, 12},
		{"DSL without a router", []defaultRoute{{13, dialUp, 25}}, 13},
	} {
		before := slices.Clone(tc.routes)
		if got := bestDefault(tc.routes); got != tc.want {
			t.Errorf("%s: interface %d, want %d", tc.name, got, tc.want)
		}
		if !slices.Equal(tc.routes, before) {
			t.Errorf("%s: changed its argument", tc.name)
		}
	}
}
