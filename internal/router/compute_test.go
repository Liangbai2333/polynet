package router

import (
	"fmt"
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

var (
	testLocal   = addr("198.19.0.1")
	testFakeips = netip.MustParsePrefix("198.19.0.0/18")
)

// joined is the status of a network where this device has the address self
// and there is one peer for each of peers.
func joined(self string, peers ...string) network.Status {
	s := network.Status{State: network.Connected}
	if self != "" {
		s.Self.Addrs = []netip.Addr{addr(self)}
	}
	for i, p := range peers {
		s.Peers = append(s.Peers, network.Peer{ID: fmt.Sprint(i), Addrs: []netip.Addr{addr(p)}, Online: true})
	}
	return s
}

func full(route, network string) problem.Problem {
	return problem.Problem{Code: problem.FakeipRangeFull, Params: map[string]string{
		"route": route, "network": network, "range": testFakeips.String(),
	}}
}

// compute returns the results for nets, with nothing remembered.
func compute(nets []Input) (*Snapshot, []problem.Problem) {
	res := Compute(Request{Local: testLocal, Fakeips: testFakeips, Nets: nets})
	return res.Snapshot, res.Problems
}

func TestCompute(t *testing.T) {
	type net struct {
		name   string
		status network.Status
	}
	with := func(s network.Status, change func(*network.Status)) network.Status {
		change(&s)
		return s
	}
	for _, tt := range []struct {
		name    string
		nets    []net
		owners  map[string]string // address to network
		routes  []string
		changed map[string][]Range
	}{
		{name: "no networks"},
		{
			name:   "one network",
			nets:   []net{{"home", joined("100.64.0.9", "100.64.0.1", "100.64.0.4")}},
			owners: map[string]string{"100.64.0.1": "home", "100.64.0.4": "home"},
			routes: []string{"100.64.0.1/32", "100.64.0.4/32"},
		},
		{
			name: "no address in the network",
			nets: []net{
				{"home", joined("", "100.64.0.1", "100.64.0.2")},
				{"lab", joined("100.64.0.9", "100.64.0.1")},
			},
			// home reserves the address but does not receive packets.
			changed: map[string][]Range{"lab": {host("100.64.0.1", "198.19.1.0")}},
		},
		{
			name: "only an IPv6 address in the network",
			nets: []net{{"home", joined("fd7a:115c:a1e0::9", "100.64.0.1")}},
		},
		{
			name: "the connection state does not matter",
			nets: []net{
				{"a", with(joined("100.64.0.9", "100.64.0.1"), func(s *network.Status) { s.State = network.Connecting })},
				{"b", with(joined("100.64.0.9", "100.64.0.2"), func(s *network.Status) { s.State = network.NeedsLogin })},
			},
			owners: map[string]string{"100.64.0.1": "a", "100.64.0.2": "b"},
			routes: []string{"100.64.0.1/32", "100.64.0.2/32"},
		},
		{
			name: "offline peers and their subnets count",
			nets: []net{{"home", with(joined("100.64.0.9", "100.64.0.1"), func(s *network.Status) {
				s.Peers[0].Online = false
				s.Peers[0].Routes = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
			})}},
			owners: map[string]string{"100.64.0.1": "home", "192.0.2.17": "home"},
			routes: []string{"100.64.0.1/32", "192.0.2.0/24"},
		},
		{
			name: "every IPv4 address of a peer",
			nets: []net{{"home", with(joined("100.64.0.9", "100.64.0.1"), func(s *network.Status) {
				s.Self.Addrs = []netip.Addr{addr("fd7a::9"), addr("100.64.0.9")}
				s.Peers[0].Addrs = []netip.Addr{addr("fd7a::1"), addr("100.64.0.1"), addr("100.64.0.3"), {}, addr("::ffff:100.64.0.6")}
			})}},
			owners: map[string]string{"100.64.0.1": "home", "100.64.0.3": "home", "100.64.0.6": "home"},
			routes: []string{"100.64.0.1/32", "100.64.0.3/32", "100.64.0.6/32"},
		},
		{
			name: "addresses no peer can have",
			nets: []net{{"home", joined("100.64.0.9",
				"0.0.0.0", "127.0.0.1", "127.255.255.255", "169.254.0.1", "169.254.255.255",
				"224.0.0.1", "239.255.255.255", "240.0.0.1", "255.255.255.255",
				// Just outside the blocks above.
				"126.255.255.255", "128.0.0.0", "169.253.255.255", "169.255.0.0", "223.255.255.255",
			)}},
			owners: map[string]string{
				"126.255.255.255": "home", "128.0.0.0": "home",
				"169.253.255.255": "home", "169.255.0.0": "home", "223.255.255.255": "home",
			},
			routes: []string{"126.255.255.255/32", "128.0.0.0/32", "169.253.255.255/32", "169.255.0.0/32", "223.255.255.255/32"},
		},
		{
			name: "the fake IP range",
			nets: []net{{"home", joined("100.64.0.9",
				"198.19.0.0", "198.19.0.1", "198.19.63.255", // inside; the second is this device
				"198.18.255.255", "198.19.64.0",
			)}},
			owners: map[string]string{"198.18.255.255": "home", "198.19.64.0": "home"},
			routes: []string{"198.18.255.255/32", "198.19.64.0/32"},
		},
		{
			name: "this device's own address",
			nets: []net{
				{"home", with(joined("100.64.0.9", "100.64.0.9", "100.64.0.8", "100.64.0.1"), func(s *network.Status) {
					s.Self.Addrs = append(s.Self.Addrs, addr("100.64.0.8"))
				})},
				// It is an ordinary peer's address in another network.
				{"lab", joined("100.64.0.1", "100.64.0.9")},
			},
			owners: map[string]string{"100.64.0.1": "home", "100.64.0.9": "lab"},
			routes: []string{"100.64.0.1/32", "100.64.0.9/32"},
		},
		{
			name:   "the same address twice in a network",
			nets:   []net{{"home", joined("100.64.0.9", "100.64.0.1", "100.64.0.1", "::ffff:100.64.0.1")}},
			owners: map[string]string{"100.64.0.1": "home"},
			routes: []string{"100.64.0.1/32"},
		},
		{
			name: "conflicts",
			nets: []net{
				{"a", joined("100.64.0.9", "100.64.0.2", "100.64.0.1")},
				{"b", joined("100.64.0.9", "100.64.0.3", "100.64.0.2")},
				{"c", joined("100.64.0.9", "100.64.0.3", "100.64.0.2", "100.64.0.1", "100.64.0.6")},
			},
			owners: map[string]string{"100.64.0.1": "a", "100.64.0.2": "a", "100.64.0.3": "b", "100.64.0.6": "c"},
			routes: []string{"100.64.0.1/32", "100.64.0.2/31", "100.64.0.6/32"},
			changed: map[string][]Range{
				"b": {host("100.64.0.2", "198.19.1.0")},
				"c": {
					host("100.64.0.1", "198.19.1.1"),
					host("100.64.0.2", "198.19.1.2"),
					host("100.64.0.3", "198.19.1.3"),
				},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ports := make(map[string]*Port)
			var nets, reversed []Input
			for _, n := range tt.nets {
				ports[n.name] = &Port{Name: n.name}
				nets = append(nets, Input{ports[n.name], n.status})
				n.status.Peers = slices.Clone(n.status.Peers)
				slices.Reverse(n.status.Peers)
				reversed = append(reversed, Input{ports[n.name], n.status})
			}
			s, conflicts := compute(nets)
			if len(conflicts) != 0 {
				t.Errorf("unexpected conflicts %v", conflicts)
			}
			var routes []string
			for _, r := range s.Routes() {
				if r != testFakeips { // always there, checked in TestSnapshot
					routes = append(routes, r.String())
				}
			}
			if !slices.Equal(routes, tt.routes) {
				t.Errorf("routes %v, want %v", routes, tt.routes)
			}
			if s.Local() != testLocal.As4() {
				t.Errorf("local address %v", s.Local())
			}
			for _, n := range nets {
				if got, want := s.Changed(n.Port), tt.changed[n.Port.Name]; !slices.EqualFunc(got, want, sameAddrs) {
					t.Errorf("%s: changed %v, want %v", n.Port.Name, got, want)
				}
				self := ipv4(n.Status.Self.Addrs)
				if sn := s.Net(n.Port); (sn != nil) != (len(self) > 0) {
					t.Errorf("%s in the snapshot: %v", n.Port.Name, sn != nil)
				} else if sn != nil && sn.Self() != self[0].As4() {
					t.Errorf("%s: self %v, want %v", n.Port.Name, sn.Self(), self[0])
				}
				for _, p := range n.Status.Peers {
					for _, a := range ipv4(p.Addrs) {
						checkOwner(t, s, nets, a, ports[tt.owners[a.String()]])
					}
				}
			}
			for a, name := range tt.owners {
				checkOwner(t, s, nets, addr(a), ports[name])
			}
			// The order of the peers does not matter.
			if s2, conflicts2 := compute(reversed); !reflect.DeepEqual(s2, s) || !reflect.DeepEqual(conflicts2, conflicts) {
				t.Errorf("reversing the peers changed the result")
			}
		})
	}
}

// checkOwner checks that only want uses a unchanged, and every local
// address leads back to the same peer in the same network.
func checkOwner(t *testing.T, s *Snapshot, nets []Input, a netip.Addr, want *Port) {
	t.Helper()
	target, ok := s.Target(a.As4())
	if target.Port != want || ok != (want != nil) || ok && target.Remote != a.As4() {
		t.Errorf("Target(%v) = %+v, %v; want port %+v", a, target, ok, want)
	}
	for _, n := range nets {
		sn := s.Net(n.Port)
		if sn == nil {
			continue
		}
		local, ok := sn.Local(a.As4())
		if (ok && local == a.As4()) != (n.Port == want) {
			t.Errorf("network %s: Local(%v) = %v, %v", n.Port.Name, a, local, ok)
		}
		if ok {
			if got, found := s.Target(local); !found || got != (Target{Port: n.Port, Self: sn.Self(), Remote: a.As4()}) {
				t.Errorf("%s: Target(%v) = %v, %v, want %v", n.Port.Name, local, got, found, a)
			}
		}
	}
}

// FuzzCompute gives up to four networks any addresses, and compares the
// result with the rules written out one address at a time.
func FuzzCompute(f *testing.F) {
	// Each address takes six bytes: the network, what it is, and four bytes
	// of address. See below.
	const (
		self = iota
		peer
		mapped // a peer's address, as an IPv4-mapped IPv6 address
		ipv6   // a peer's address
		kinds
	)
	f.Add([]byte{})
	f.Add([]byte{ // one network, a peer listed twice, this device as a peer
		0, self, 100, 64, 0, 9,
		0, peer, 100, 64, 0, 1,
		0, mapped, 100, 64, 0, 1,
		0, peer, 100, 64, 0, 9,
		0, ipv6, 100, 64, 0, 1,
		0, mapped, 100, 64, 0, 2,
	})
	f.Add([]byte{ // three networks with the same peer, one not logged in
		0, peer, 100, 64, 0, 1,
		1, self, 100, 64, 0, 9,
		1, peer, 100, 64, 0, 1,
		2, self, 100, 64, 0, 1,
		2, peer, 100, 64, 0, 1,
		3, self, 100, 64, 0, 7,
		3, peer, 100, 64, 0, 1,
		3, peer, 100, 64, 0, 9,
	})
	f.Add([]byte{ // addresses that must not be used
		0, self, 100, 64, 0, 9,
		0, peer, 198, 19, 0, 1,
		0, peer, 198, 19, 63, 255,
		0, peer, 0, 0, 0, 0,
		0, peer, 127, 0, 0, 1,
		0, peer, 169, 254, 1, 1,
		0, peer, 224, 0, 0, 251,
		0, peer, 255, 255, 255, 255,
		1, self, 127, 0, 0, 1,
		1, peer, 100, 64, 0, 1,
	})
	excluded := []netip.Prefix{
		testFakeips,
		netip.MustParsePrefix("0.0.0.0/32"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("224.0.0.0/3"),
	}
	allowed := func(a netip.Addr) bool {
		return !slices.ContainsFunc(excluded, func(p netip.Prefix) bool { return p.Contains(a) })
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 4096 {
			return
		}
		nets := make([]Input, 4)
		for i := range nets {
			nets[i].Port = &Port{Name: fmt.Sprint(i)}
		}
		var addrs []netip.Addr // every IPv4 address of a peer
		claims := make([]map[netip.Addr]bool, len(nets))
		selves := make([][]netip.Addr, len(nets))
		for i := range claims {
			claims[i] = make(map[netip.Addr]bool)
		}
		for ; len(data) >= 6; data = data[6:] {
			i := int(data[0]) % len(nets)
			a := netip.AddrFrom4([4]byte(data[2:6]))
			st := &nets[i].Status
			switch data[1] % kinds {
			case self:
				st.Self.Addrs = append(st.Self.Addrs, a)
				// The range check is for peers only.
				if allowed(a) || testFakeips.Contains(a) {
					selves[i] = append(selves[i], a)
				}
				continue
			case ipv6:
				b := a.As16()
				b[0] = 0xfd
				st.Peers = append(st.Peers, network.Peer{Addrs: []netip.Addr{netip.AddrFrom16(b)}})
				continue
			case mapped:
				st.Peers = append(st.Peers, network.Peer{Addrs: []netip.Addr{netip.AddrFrom16(a.As16())}})
			case peer:
				st.Peers = append(st.Peers, network.Peer{Addrs: []netip.Addr{a}})
			}
			addrs = append(addrs, a)
			claims[i][a] = true
		}

		s, problems := compute(nets)

		if len(problems) != 0 {
			t.Fatalf("unexpected problems %v", problems)
		}
		var routed int
		slices.SortFunc(addrs, netip.Addr.Compare)
		for _, a := range slices.Compact(addrs) {
			var owner *Port
			taken := false
			for i, n := range nets {
				claim := claims[i][a] && !slices.Contains(selves[i], a) && allowed(a)
				if len(selves[i]) > 0 {
					if _, ok := s.Net(n.Port).Local(a.As4()); ok != claim {
						t.Fatalf("%d: Local(%v) available = %v, want %v", i, a, ok, claim)
					}
					if claim && !taken {
						owner = n.Port
						routed++
					}
				}
				taken = taken || claim
			}
			checkOwner(t, s, nets, a, owner)
		}
		// Every address checked above has a route, and nothing else does but
		// the fake IP range.
		covered := -1 << (32 - testFakeips.Bits())
		for _, r := range s.Routes() {
			covered += 1 << (32 - r.Bits())
		}
		if covered != routed {
			t.Errorf("routes %v for %d addresses", s.Routes(), routed)
		}
	})
}
