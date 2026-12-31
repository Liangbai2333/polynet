package osnet

import (
	"errors"
	"net/netip"
	"reflect"
	"slices"
	"syscall"
	"testing"

	"github.com/liangbai2333/polynet/internal/problem"
)

var (
	prefix  = netip.MustParsePrefix
	localIP = netip.MustParseAddr("198.19.0.1")
	names   = map[int]string{1: "lo0", 2: "en0", 3: "utun7"}
)

// on describes a route of the kind installed by Sync.
func on(dst netip.Prefix, index int) entry {
	return entry{dst: dst, index: index, host: dst.IsSingleIP()}
}

func TestCheckRange(t *testing.T) {
	rng := prefix("198.19.0.0/18")
	for _, tc := range []struct {
		name   string
		rng    netip.Prefix
		routes []entry
		local  netip.Addr
		owner  string
		warn   []entry
	}{
		{name: "empty", rng: rng},
		{name: "unrelated", rng: rng, routes: []entry{on(prefix("198.19.64.0/18"), 2)}, local: netip.MustParseAddr("198.19.64.1")},
		{name: "equal", rng: rng, routes: []entry{on(rng, 2)}, owner: "en0"},
		{name: "subnet", rng: rng, routes: []entry{on(prefix("198.19.32.0/19"), 1)}, owner: "lo0"},
		{name: "host at end", rng: rng, routes: []entry{on(prefix("198.19.63.255/32"), 2)}, owner: "en0"},
		{name: "assigned", rng: rng, local: localIP, owner: "utun7"},
		{name: "assignment before loopback route", rng: rng, local: localIP, routes: []entry{on(prefix("198.19.0.1/32"), 1)}, owner: "utun7"},
		{name: "ignore broad routes", rng: rng, routes: []entry{on(prefix("0.0.0.0/0"), 2), on(prefix("128.0.0.0/1"), 1), on(prefix("198.0.0.0/7"), 1)}},
		{name: "covering routes", rng: rng, routes: []entry{on(prefix("198.0.0.0/8"), 2), on(prefix("198.18.0.0/15"), 1), on(prefix("198.19.0.0/17"), 2)},
			warn: []entry{on(prefix("198.0.0.0/8"), 2), on(prefix("198.18.0.0/15"), 1), on(prefix("198.19.0.0/17"), 2)}},
		{
			name: "custom range", rng: prefix("198.19.1.0/24"),
			routes: []entry{on(rng, 2), on(prefix("198.19.0.0/23"), 1)},
			warn:   []entry{on(rng, 2), on(prefix("198.19.0.0/23"), 1)},
		},
		{name: "scoped route occupies range", rng: rng, routes: []entry{{dst: rng, index: 2, scoped: true}}, owner: "en0"},
		{name: "occupied despite cover", rng: rng, routes: []entry{on(prefix("198.18.0.0/15"), 1), on(rng, 2)}, owner: "en0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := state{routes: tc.routes, names: names}
			if tc.local.IsValid() {
				s.local = map[netip.Addr]int{tc.local: 3}
			}
			warn, err := s.checkRange(tc.rng)
			if !slices.Equal(warn, tc.warn) {
				t.Errorf("warnings = %v, want %v", warn, tc.warn)
			}
			checkRangeError(t, err, tc.rng, tc.owner)
		})
	}
}

func checkRangeError(t *testing.T, err error, rng netip.Prefix, owner string) {
	t.Helper()
	var want error
	if owner != "" {
		want = problem.New(problem.FakeipRangeInUse, map[string]string{"range": rng.String(), "interface": owner})
	}
	if !reflect.DeepEqual(err, want) {
		t.Errorf("CheckRange(%v) = %v, want %v", rng, err, want)
	}
}

func conflict(dst netip.Prefix, name string) problem.Problem {
	return problem.Problem{Code: problem.RouteConflict, Params: map[string]string{"route": dst.String(), "interface": name}}
}

func TestPhysicalDefault(t *testing.T) {
	const en0, en1, vpn = 7, 8, 20
	all := prefix("0.0.0.0/0")
	scoped := func(index int) entry { return entry{dst: all, index: index, scoped: true} }
	for _, tt := range []struct {
		name   string
		routes []entry
		want   int
	}{
		{"none", []entry{on(prefix("192.0.2.0/24"), en0)}, 0},
		{"ordinary", []entry{scoped(en1), on(all, en0)}, en0},
		{"a VPN for all traffic", []entry{on(all, vpn), scoped(en0)}, en0},
		{"only the VPN", []entry{on(all, vpn), scoped(vpn)}, 0},
	} {
		if got := physicalDefault(tt.routes, func(index int) bool { return index != vpn }); got != tt.want {
			t.Errorf("%s: interface %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestPlanRoutes(t *testing.T) {
	host := prefix("100.64.0.2/32")
	next := prefix("100.64.0.10/32")
	block := prefix("100.64.0.0/24")
	subnet := prefix("100.64.0.0/28")
	self := prefix("198.19.0.1/32")
	ours := on(host, 3)
	mask := entry{dst: host, index: 2}
	scoped := entry{dst: host, index: 2, host: true, scoped: true}
	occupied := []problem.Problem{conflict(host, "en0")}
	for _, tc := range []struct {
		name      string
		routes    []entry
		local     netip.Addr
		want, add []netip.Prefix
		remove    []entry
		conflicts []problem.Problem
		skipped   []netip.Addr
	}{
		{name: "missing and duplicate", want: []netip.Prefix{next, host, host}, add: []netip.Prefix{host, next}},
		{name: "already correct", routes: []entry{on(host, 3), on(self, 3)}, want: []netip.Prefix{host}},
		{name: "empty want keeps self", routes: []entry{on(block, 3), on(host, 2), on(self, 3)}, remove: []entry{on(block, 3)}},
		{name: "replace obsolete host with block", routes: []entry{on(host, 3)}, want: []netip.Prefix{block}, add: []netip.Prefix{block}, remove: []entry{on(host, 3)}},
		{name: "foreign host", routes: []entry{on(host, 2)}, want: []netip.Prefix{host}, conflicts: occupied},
		{name: "foreign mask", routes: []entry{mask}, want: []netip.Prefix{host}, conflicts: occupied},
		{name: "foreign host and mask", routes: []entry{on(host, 2), mask}, want: []netip.Prefix{host}, conflicts: occupied},
		{name: "yield to mask", routes: []entry{ours, mask}, want: []netip.Prefix{host}, remove: []entry{ours}, conflicts: occupied},
		{name: "mask listed first", routes: []entry{mask, ours}, want: []netip.Prefix{host}, remove: []entry{ours}, conflicts: occupied},
		{name: "yield to host", routes: []entry{ours, on(host, 2)}, want: []netip.Prefix{host}, remove: []entry{ours}, conflicts: occupied},
		{name: "remove despite foreign mask", routes: []entry{ours, mask}, remove: []entry{ours}},
		{name: "remove despite scoped host", routes: []entry{ours, scoped}, remove: []entry{ours}},
		{name: "keep self despite mask", routes: []entry{on(self, 3), {dst: self, index: 2}}, want: []netip.Prefix{self}, skipped: []netip.Addr{localIP}},
		{name: "unmanaged mask on TUN", routes: []entry{{dst: host, index: 3}}},
		{name: "unmanaged scoped routes on TUN", routes: []entry{{dst: host, index: 3, host: true, scoped: true}, {dst: block, index: 3, scoped: true}}},
		{name: "scoped host does not block add", routes: []entry{scoped}, want: []netip.Prefix{host}, add: []netip.Prefix{host}},
		{name: "scoped host does not displace us", routes: []entry{scoped, ours}, want: []netip.Prefix{host}},
		{name: "scoped more specific route", routes: []entry{scoped}, want: []netip.Prefix{block}, add: []netip.Prefix{block}},
		{name: "scoped subnet on TUN does not count", routes: []entry{{dst: block, index: 3, scoped: true}}, want: []netip.Prefix{block}, add: []netip.Prefix{block}},
		{name: "unwanted subnet", routes: []entry{on(block, 3), {dst: block, index: 2, scoped: true}}, remove: []entry{on(block, 3)}},
		{name: "same prefix", routes: []entry{on(block, 2)}, want: []netip.Prefix{block}, conflicts: []problem.Problem{conflict(block, "en0")}},
		{name: "more specific and sorted", routes: []entry{on(next, 1), on(host, 2), on(subnet, 1), on(next, 1)}, want: []netip.Prefix{block},
			add: []netip.Prefix{block}, conflicts: []problem.Problem{conflict(subnet, "lo0"), conflict(host, "en0"), conflict(next, "lo0")}},
		{name: "more specific under installed route", routes: []entry{on(block, 3), on(host, 1)}, want: []netip.Prefix{block}, conflicts: []problem.Problem{conflict(host, "lo0")}},
		{name: "broader routes", routes: []entry{on(prefix("100.64.0.0/10"), 2), on(prefix("0.0.0.0/1"), 1)}, want: []netip.Prefix{host}, add: []netip.Prefix{host}},
		{name: "local without route", local: host.Addr(), want: []netip.Prefix{host}, skipped: []netip.Addr{host.Addr()}},
		{name: "local with loopback route", local: host.Addr(), routes: []entry{on(host, 1)}, want: []netip.Prefix{host}, skipped: []netip.Addr{host.Addr()}},
		{name: "local inside block", local: host.Addr(), routes: []entry{on(host, 1), on(next, 2)}, want: []netip.Prefix{block},
			add: []netip.Prefix{block}, skipped: []netip.Addr{host.Addr()}, conflicts: []problem.Problem{conflict(next, "en0")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := state{routes: tc.routes, local: map[netip.Addr]int{localIP: 3}}
			if tc.local.IsValid() {
				s.local[tc.local] = 2
			}
			p := s.planRoutes(3, localIP, tc.want)
			if !slices.Equal(p.add, tc.add) || !slices.Equal(p.remove, tc.remove) || !slices.Equal(p.skipped, tc.skipped) {
				t.Errorf("add %v remove %v skip %v, want %v %v %v", p.add, p.remove, p.skipped, tc.add, tc.remove, tc.skipped)
			}
			if got := p.problems(names); !reflect.DeepEqual(got, tc.conflicts) {
				t.Errorf("conflicts = %v, want %v", got, tc.conflicts)
			}
		})
	}
}

func FuzzPlanDeletesOnlyOwnedRoutes(f *testing.F) {
	f.Add([]byte{100, 64, 0, 1, 32, 2, 0, 100, 64, 0, 2, 32, 3, 0})
	f.Add([]byte{198, 19, 0, 1, 32, 2, 4, 100, 64, 0, 0, 31, 2, 1})
	f.Add([]byte{100, 64, 0, 1, 32, 2, 12})
	f.Add([]byte{100, 64, 0, 1, 32, 2, 4, 100, 64, 0, 1, 32, 1, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		s := state{local: map[netip.Addr]int{localIP: 3}}
		var want []netip.Prefix
		for len(data) >= 7 {
			addr := netip.AddrFrom4([4]byte(data))
			dst := netip.PrefixFrom(addr, int(data[4]%33)).Masked()
			s.routes = append(s.routes, entry{
				dst: dst, index: int(data[5]%4) + 1,
				host: data[6]&4 != 0, scoped: data[6]&8 != 0,
			})
			if data[6]&1 != 0 {
				want = append(want, dst)
			}
			if data[6]&2 != 0 {
				s.local[addr] = 2
			}
			data = data[7:]
		}
		for _, r := range s.planRoutes(3, localIP, want).remove {
			if r.index != 3 || r.scoped || (r.dst.IsSingleIP() && !r.host) ||
				!slices.Contains(s.routes, r) || r.dst == netip.PrefixFrom(localIP, 32) {
				t.Fatalf("unsafe deletion: %v", r)
			}
		}
	})
}

type fakeTable struct {
	routes            []entry
	readErr           error
	addErr, removeErr map[netip.Prefix]error
	added, removed    []netip.Prefix
	addAfterRemove    bool
}

func (f *fakeTable) read() ([]entry, error) { return f.routes, f.readErr }
func (f *fakeTable) add(dst netip.Prefix) error {
	if len(f.removed) != 0 {
		f.addAfterRemove = true
	}
	f.added = append(f.added, dst)
	return f.addErr[dst]
}
func (f *fakeTable) remove(dst netip.Prefix) error {
	f.removed = append(f.removed, dst)
	return f.removeErr[dst]
}

func TestApply(t *testing.T) {
	a, b, c := prefix("100.64.0.1/32"), prefix("100.64.0.2/32"), prefix("100.64.0.3/32")
	block := prefix("100.64.0.2/31")
	for _, tc := range []struct {
		name        string
		plan        plan
		table       fakeTable
		add, remove []netip.Prefix
		conflicts   []problem.Problem
		errs        []error
	}{
		{
			name:  "install all replacements before deleting",
			plan:  plan{add: []netip.Prefix{a, block}, remove: []entry{on(b, 3), on(c, 3)}},
			table: fakeTable{routes: []entry{on(b, 3), on(c, 3)}},
			add:   []netip.Prefix{a, block}, remove: []netip.Prefix{b, c},
		},
		{name: "now foreign", plan: plan{remove: []entry{on(a, 3)}}, table: fakeTable{routes: []entry{on(a, 2)}}},
		{
			name: "still ours beside foreign mask", plan: plan{remove: []entry{on(a, 3)}},
			table: fakeTable{routes: []entry{{dst: a, index: 2}, on(a, 3)}}, remove: []netip.Prefix{a},
		},
		{
			name: "only foreign mask remains", plan: plan{remove: []entry{on(a, 3)}},
			table: fakeTable{routes: []entry{{dst: a, index: 2}}},
		},
		{
			name: "only mask on TUN remains", plan: plan{remove: []entry{on(a, 3)}},
			table: fakeTable{routes: []entry{{dst: a, index: 3}}},
		},
		{
			name: "only scoped host on TUN remains", plan: plan{remove: []entry{on(a, 3)}},
			table: fakeTable{routes: []entry{{dst: a, index: 3, host: true, scoped: true}}},
		},
		{
			name: "still ours beside scoped route", plan: plan{remove: []entry{on(a, 3)}},
			table: fakeTable{routes: []entry{on(a, 3), {dst: a, index: 2, host: true, scoped: true}}}, remove: []netip.Prefix{a},
		},
		{
			name: "ignore scoped route on add race", plan: plan{add: []netip.Prefix{a}},
			table: fakeTable{routes: []entry{{dst: a, index: 1, host: true, scoped: true}, on(a, 2)}, addErr: map[netip.Prefix]error{a: syscall.EEXIST}},
			add:   []netip.Prefix{a}, conflicts: []problem.Problem{conflict(a, "en0")},
		},
		{name: "already gone", plan: plan{remove: []entry{on(a, 3)}}},
		{name: "read failed", plan: plan{remove: []entry{on(a, 3)}, add: []netip.Prefix{b}}, table: fakeTable{readErr: syscall.EIO}, add: []netip.Prefix{b}, errs: []error{syscall.EIO}},
		{name: "gone at deletion", plan: plan{remove: []entry{on(a, 3)}}, table: fakeTable{routes: []entry{on(a, 3)}, removeErr: map[netip.Prefix]error{a: syscall.ESRCH}}, remove: []netip.Prefix{a}},
		{name: "lost add race", plan: plan{add: []netip.Prefix{a, b}, conflicts: []entry{on(c, 1)}}, table: fakeTable{routes: []entry{on(a, 2)}, addErr: map[netip.Prefix]error{a: syscall.EEXIST}},
			add: []netip.Prefix{a, b}, conflicts: []problem.Problem{conflict(a, "en0"), conflict(c, "lo0")}},
		{name: "conflict gone", plan: plan{add: []netip.Prefix{a}}, table: fakeTable{addErr: map[netip.Prefix]error{a: syscall.EEXIST}},
			add: []netip.Prefix{a}, conflicts: []problem.Problem{conflict(a, "unknown")}},
		{name: "keep going", plan: plan{remove: []entry{on(a, 3)}, add: []netip.Prefix{b, c}}, table: fakeTable{routes: []entry{on(a, 3)},
			addErr: map[netip.Prefix]error{b: syscall.EINVAL}, removeErr: map[netip.Prefix]error{a: syscall.EPERM}},
			add: []netip.Prefix{b, c}, remove: []netip.Prefix{a}, errs: []error{syscall.EPERM, syscall.EINVAL}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.plan.apply(&tc.table)
			if tc.table.addAfterRemove {
				t.Error("added a route after the first removal")
			}
			if (err == nil) != (len(tc.errs) == 0) {
				t.Errorf("error = %v, want %v", err, tc.errs)
			}
			for _, e := range tc.errs {
				if !errors.Is(err, e) {
					t.Errorf("error %v does not include %v", err, e)
				}
			}
			if !slices.Equal(tc.table.added, tc.add) || !slices.Equal(tc.table.removed, tc.remove) {
				t.Errorf("added %v removed %v, want %v %v", tc.table.added, tc.table.removed, tc.add, tc.remove)
			}
			if got := tc.plan.problems(names); !reflect.DeepEqual(got, tc.conflicts) {
				t.Errorf("conflicts = %v, want %v", got, tc.conflicts)
			}
		})
	}
}
