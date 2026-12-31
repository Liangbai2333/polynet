package router

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

func advertised(routes ...string) network.Status {
	s := joined("100.64.0.9")
	for _, r := range routes {
		s.Peers = append(s.Peers, network.Peer{Routes: []netip.Prefix{prefix(r)}})
	}
	return s
}

func request(statuses ...network.Status) Request {
	q := Request{Local: testLocal, Fakeips: testFakeips, Now: time.Unix(1800000000, 0)}
	for i, status := range statuses {
		name := string(rune('a' + i))
		q.Configured = append(q.Configured, name)
		q.Nets = append(q.Nets, Input{&Port{Name: name}, status})
	}
	return q
}

func TestOverlaps(t *testing.T) {
	for _, tt := range []struct {
		name           string
		earlier, later []string
		lan            string
		want           []Range
		problems       []problem.Problem
	}{
		{
			name:    "only intersections, no merging neighbors",
			earlier: []string{"10.0.4.0/24", "10.0.5.0/24", "10.0.4.8/32"},
			later:   []string{"10.0.0.0/16", "10.0.4.0/26"},
			lan:     "10.0.6.9/25",
			want: []Range{
				{Remote: prefix("10.0.4.0/24"), Local: prefix("198.19.63.0/24")},
				{Remote: prefix("10.0.5.0/24"), Local: prefix("198.19.62.0/24")},
				{Remote: prefix("10.0.6.0/25"), Local: prefix("198.19.61.128/25")},
			},
		},
		{
			name:    "more specific routes cannot take over, blocks aligned",
			earlier: []string{"10.0.0.0/8"},
			later:   []string{"10.0.4.0/23", "10.0.1.0/25", "10.0.1.99/32", "10.0.6.1/32"},
			want: []Range{
				{Remote: prefix("10.0.1.0/25"), Local: prefix("198.19.63.128/25")},
				{Remote: prefix("10.0.4.0/23"), Local: prefix("198.19.60.0/23")},
				host("10.0.6.1", "198.19.1.0"),
			},
		},
		{
			name:    "a lost host inside a subnet",
			earlier: []string{"10.0.1.99/32"},
			later:   []string{"10.0.1.0/24"},
			want:    []Range{host("10.0.1.99", "198.19.1.0")},
		},
		{
			name:     "not enough space for one subnet",
			lan:      "10.1.0.0/16",
			later:    []string{"10.0.0.0/8"},
			want:     []Range{{Remote: prefix("10.1.0.0/16")}},
			problems: []problem.Problem{full("10.1.0.0/16", "b")},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := request(advertised(tt.earlier...), advertised(tt.later...))
			if tt.lan != "" {
				q.LAN = []netip.Prefix{prefix(tt.lan)}
			}
			got := Compute(q)
			if changes := got.Snapshot.Changed(q.Nets[1].Port); !slices.EqualFunc(changes, tt.want, sameAddrs) {
				t.Errorf("changed %v, want %v", changes, tt.want)
			}
			if !reflect.DeepEqual(got.Problems, tt.problems) {
				t.Errorf("problems %v, want %v", got.Problems, tt.problems)
			}
			for _, n := range q.Nets {
				slices.Reverse(n.Status.Peers)
			}
			if !reflect.DeepEqual(Compute(q), got) {
				t.Error("reversing the peers changed the result")
			}
		})
	}
}

func covers(ps []netip.Prefix, a netip.Addr) bool {
	return slices.ContainsFunc(ps, func(p netip.Prefix) bool { return p.Contains(a) })
}

// FuzzSubnets enumerates a /24 in four networks and on the LAN. An input
// pair chooses a network (or the LAN), a prefix length and an address.
func FuzzSubnets(f *testing.F) {
	f.Add(byte(0), []byte{0, 0, 1, 0, 2, 7, 3, 8, 4, 0}) // no room
	f.Add(byte(37), []byte{10, 8, 1, 9, 2, 1, 42, 9, 43, 9})
	f.Add(byte(255), []byte{41, 4, 42, 4, 43, 4, 44, 4})
	f.Fuzz(func(t *testing.T, order byte, data []byte) {
		if len(data) > 128 {
			return
		}
		q := request(advertised(), advertised(), advertised(), advertised())
		q.Fakeips = prefix("198.19.0.0/24")
		ip := func(x byte) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, 0, x}) }
		var claims [4][]netip.Prefix
		for i := range q.Nets {
			if order&128 == 0 {
				q.Nets[i].Status.Self.Addrs = []netip.Addr{ip(order + byte(i))}
			}
		}
		for ; len(data) >= 2; data = data[2:] {
			i := int(data[0]%5) - 1
			p := netip.PrefixFrom(ip(data[1]), 24+int(data[0]/5)%9)
			if i < 0 {
				q.LAN = append(q.LAN, p)
				continue
			}
			claims[i] = append(claims[i], p)
			st := &q.Nets[i].Status
			st.Peers = append(st.Peers, network.Peer{Routes: []netip.Prefix{p}})
		}

		res := Compute(q)
		s := res.Snapshot
		var failed [4][]netip.Prefix
		for _, p := range res.Problems {
			i := slices.Index(q.Configured, p.Params[problem.ParamNetwork])
			if i < 0 || p.Code != problem.FakeipRangeFull || p.Params[problem.ParamRange] != q.Fakeips.String() {
				t.Fatalf("unexpected problem %v", p)
			}
			failed[i] = append(failed[i], prefix(p.Params[problem.ParamRoute]))
		}
		for x := range 256 {
			a := ip(byte(x))
			lan := covers(q.LAN, a)
			var winner *Port
			for i, n := range q.Nets {
				claimed := a != n.Status.Self.Addrs[0] && covers(claims[i], a)
				if claimed && !lan && winner == nil {
					winner = n.Port
				}
				local, ok := s.Net(n.Port).Local(a.As4())
				full := covers(failed[i], a)
				if ok && full || (ok || full) != claimed {
					t.Fatalf("%s: %v claimed=%v full=%v local=%v,%v", n.Port.Name, a, claimed, full, local, ok)
				}
				if n.Port == winner && (!ok || local != a.As4()) {
					t.Fatalf("%s did not keep %v", n.Port.Name, a)
				}
				if !ok {
					continue
				}
				if n.Port != winner && !q.Fakeips.Contains(netip.AddrFrom4(local)) {
					t.Fatalf("%s: %v lost but got %v", n.Port.Name, a, local)
				}
				if dst, found := s.Target(local); !found || dst.Port != n.Port || dst.Remote != a.As4() {
					t.Fatalf("%s: %v through %v reached %v", n.Port.Name, a, local, dst)
				}
			}
			dst, ok := s.Target(a.As4())
			if ok != (winner != nil) || dst.Port != winner || covers(s.Routes(), a) != ok {
				t.Fatalf("%v on LAN=%v: target %v, routes %v", a, lan, dst, s.Routes())
			}
		}

		for i, n := range q.Nets {
			for _, r := range s.Changed(n.Port) {
				overlaps := func(p netip.Prefix) bool { return p.Overlaps(r.Remote) }
				want := Range{Remote: r.Remote, Local: r.Local, LAN: slices.ContainsFunc(q.LAN, overlaps)}
				for j, earlier := range q.Nets[:i] {
					// Its own address does not count.
					if slices.ContainsFunc(claims[j], overlaps) && r.Remote != netip.PrefixFrom(earlier.Status.Self.Addrs[0], 32) {
						want.Networks = append(want.Networks, earlier.Port.Name)
					}
				}
				if !want.LAN && want.Networks == nil || !reflect.DeepEqual(r, want) {
					t.Fatalf("%s: got %+v, want %+v", n.Port.Name, r, want)
				}
			}
		}

		q.Memory = res.Memory
		if again := Compute(q); again.Memory != res.Memory || !reflect.DeepEqual(again, res) {
			t.Fatal("computing twice changed the result")
		}
		// Assign each network a two-bit startup phase. Until its phase it
		// is either absent or present with no Self.
		nets := q.Nets
		for phase := range 4 {
			q.Nets = nil
			for i, n := range nets {
				if int(order>>(2*i)&3) <= phase {
					q.Nets = append(q.Nets, n)
				} else if i%2 == 0 {
					q.Nets = append(q.Nets, Input{Port: n.Port})
				}
			}
			step := Compute(q)
			for i, n := range nets {
				var want *Net
				if int(order>>(2*i)&3) <= phase {
					want = s.Net(n.Port)
				}
				if !reflect.DeepEqual(step.Snapshot.Net(n.Port), want) {
					t.Fatalf("%s changed addresses in phase %d", n.Port.Name, phase)
				}
			}
			if phase == 3 && !reflect.DeepEqual(step, res) {
				t.Fatal("startup order changed the result")
			}
			q.Memory = step.Memory
		}
	})
}

func TestSubnetFilter(t *testing.T) {
	for _, tt := range []struct {
		route, want string
	}{
		{"", ""}, {"fd00::/8", ""}, {"::ffff:10.0.0.0/120", ""},
		{"10.0.0.0/7", ""}, {"0.0.0.5/24", ""}, {"127.1.0.0/16", ""},
		{"169.0.0.0/8", ""}, {"169.254.0.0/16", ""}, {"224.1.1.1/32", ""}, {"240.0.0.0/8", ""},
		{"198.19.0.0/16", ""}, {"198.19.1.4/29", ""},
		{"10.1.2.3/8", "10.0.0.0/8"}, {"169.255.1.2/16", "169.255.0.0/16"},
		{"198.19.64.17/24", "198.19.64.0/24"},
	} {
		t.Run(tt.route, func(t *testing.T) {
			s := advertised()
			var p netip.Prefix
			if tt.route != "" {
				p = prefix(tt.route)
			}
			s.Peers = []network.Peer{{Routes: []netip.Prefix{p}}}
			res := Compute(request(s))
			var want []Claim
			if tt.want != "" {
				want = []Claim{{Prefix: prefix(tt.want)}}
			}
			if got := res.Memory.Claims["a"]; !slices.Equal(got, want) {
				t.Errorf("remembered %v, want %v", got, want)
			}
			if got := res.Snapshot.Routes(); len(got) != 1+len(want) {
				t.Errorf("unexpected routes %v", got)
			}
		})
	}
}

func TestSelfInSubnet(t *testing.T) {
	s := advertised("10.0.0.0/29")
	s.Self.Addrs = []netip.Addr{addr("10.0.0.1"), addr("10.0.0.2")}
	q := request(s)
	res := Compute(q)
	for _, a := range s.Self.Addrs {
		_, target := res.Snapshot.Target(a.As4())
		_, local := res.Snapshot.Net(q.Nets[0].Port).Local(a.As4())
		if target || local || covers(res.Snapshot.Routes(), a) {
			t.Errorf("this device is treated as a peer at %v", a)
		}
	}
	q.Memory = res.Memory
	q.Configured = append(q.Configured, "b")
	q.Nets = []Input{{&Port{Name: "b"}, joined("100.64.0.9", "10.0.0.1", "10.0.0.3")}}
	// The absent network should still reserve .3, but not .1.
	if got := Compute(q).Snapshot.Changed(q.Nets[0].Port); !slices.EqualFunc(got, []Range{host("10.0.0.3", "198.19.1.0")}, sameAddrs) {
		t.Errorf("after restart: %v", got)
	}
}
