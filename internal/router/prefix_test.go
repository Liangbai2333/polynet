package router

import (
	"net/netip"
	"reflect"
	"slices"
	"testing"

	"github.com/liangbai2333/polynet/internal/network"
)

func TestPrefix(t *testing.T) {
	const block = "10.0.0.0/16" // larger than the entire fake IP pool
	for _, tt := range []struct {
		name          string
		first, second string
		lan           string
		routes        []string
	}{
		{"tailnet", "", "", "", nil},
		{"IPv6", "fd00::/8", "", "", nil},
		{"host bits", "10.0.0.1/16", "", "", nil},
		{"too broad", "10.0.0.0/7", "", "", nil},
		{"link local", "169.0.0.0/8", "", "", nil},
		{"loopback", "127.0.0.0/8", "", "", nil},
		{"overlaps pool", "198.19.0.0/16", "", "", nil},
		{"no peers or self yet", block, "", "", []string{block}},
		{"same prefix", block, block, "", []string{block}},
		{"partial overlap", "10.0.1.0/24", block, "", []string{block}},
		{"LAN covers both", block, block, block, nil},
		{"LAN hole", block, block, "10.0.64.0/18", []string{"10.0.0.0/18", "10.0.128.0/17"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := request(network.Status{}, joined("10.0.0.1"))
			for i, p := range []string{tt.first, tt.second} {
				if p != "" {
					q.Nets[i].Status.Prefix = prefix(p)
				}
			}
			if tt.lan != "" {
				q.LAN = []netip.Prefix{prefix(tt.lan)}
			}
			res := Compute(q)
			var want []netip.Prefix
			for _, r := range tt.routes {
				want = append(want, prefix(r))
			}
			want = append(want, testFakeips)
			if got := res.Snapshot.Routes(); !slices.Equal(got, want) {
				t.Errorf("routes %v, want %v", got, want)
			}
			if len(res.Problems) != 0 || len(res.Memory.Claims) != 0 || len(res.Memory.Mappings) != 0 {
				t.Errorf("prefix alone caused problems %v or changed memory %+v", res.Problems, res.Memory)
			}
			if res.Snapshot.Net(q.Nets[0].Port) != nil {
				t.Error("published a network without Self")
			}
			if got := res.Snapshot.Owns(q.Nets[0].Port, addr("10.0.1.1")); got != (len(tt.routes) != 0) {
				t.Errorf("first network owns 10.0.1.1: %v", got)
			}
		})
	}
}

// FuzzPrefixes models a /26 one address at a time. Add a peer in one
// network's prefix, withdraw it and let its remembered address expire.
func FuzzPrefixes(f *testing.F) {
	f.Add(byte(0), []byte{0, 0, 0, 0, 1, 0, 2, 0})
	f.Add(byte(31), []byte{2, 1, 0, 2, 3, 24, 4, 33, 0, 58})
	f.Fuzz(func(t *testing.T, change byte, data []byte) {
		if len(data) < 4 || len(data) > 128 {
			return
		}
		ip := func(x byte) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, 0, x % 64}) }
		q := request(advertised(), advertised(), advertised(), advertised())
		for i := range q.Nets {
			st := &q.Nets[i].Status
			st.Prefix = netip.PrefixFrom(ip(data[i]), 26+int(data[i]>>6)).Masked()
			st.Self.Addrs = []netip.Addr{st.Prefix.Addr()}
		}
		var claims [4][]netip.Prefix
		for data = data[4:]; len(data) >= 2; data = data[2:] {
			i := int(data[0]%5) - 1
			p := netip.PrefixFrom(ip(data[1]), 26+int(data[0]/5)%7).Masked()
			if i < 0 {
				q.LAN = append(q.LAN, p)
				continue
			}
			claims[i] = append(claims[i], p)
			st := &q.Nets[i].Status
			st.Peers = append(st.Peers, network.Peer{Routes: []netip.Prefix{p}})
		}
		i := int(change % 4)
		st := &q.Nets[i].Status
		size := 1 << (32 - st.Prefix.Bits())
		a := ip(st.Prefix.Addr().As4()[3] + byte(1+int(change/4)%(size-1)))
		before := Compute(q)
		q.Memory = before.Memory
		st.Peers = append(st.Peers, network.Peer{Addrs: []netip.Addr{a}, Online: true})
		during := Compute(q)
		q.Memory = during.Memory
		st.Peers = st.Peers[:len(st.Peers)-1]
		q.Memory = Compute(q).Memory
		q.Now = q.Now.Add(8 * day)
		after := Compute(q)
		for _, res := range []Result{before, during, after} {
			if len(res.Problems) != 0 {
				t.Fatal(res.Problems)
			}
		}
		for x := range 64 {
			remote := ip(byte(x))
			for _, res := range []Result{before, during, after} {
				s := res.Snapshot
				onLAN := covers(q.LAN, remote)
				var owner, target *Port
				for j, n := range q.Nets {
					claimed := remote != n.Status.Self.Addrs[0] && covers(claims[j], remote)
					if j == i && remote == a && s == during.Snapshot {
						claimed = true
					}
					if !onLAN && owner == nil {
						if claimed {
							owner, target = n.Port, n.Port
						} else if n.Status.Prefix.Contains(remote) {
							owner = n.Port
						}
					}
					if s.Owns(n.Port, remote) != (owner == n.Port) {
						t.Fatalf("%s: wrong owner for %v", n.Port.Name, remote)
					}
					got, ok := s.Net(n.Port).Local(remote.As4())
					if ok != claimed {
						t.Fatalf("%s: Local(%v) available=%v, claimed=%v", n.Port.Name, remote, ok, claimed)
					}
					if !ok {
						continue
					}
					if target != n.Port && !q.Fakeips.Contains(netip.AddrFrom4(got)) {
						t.Fatalf("%s: expected a fake IP for %v, got %v", n.Port.Name, remote, got)
					}
					if back, found := s.Target(got); !found || back.Port != n.Port || back.Remote != remote.As4() {
						t.Fatalf("%s: %v through %v reached %v", n.Port.Name, remote, got, back)
					}
					if old, present := before.Snapshot.Net(n.Port).Local(remote.As4()); present && old != got {
						t.Fatalf("%s: %v changed from %v to %v", n.Port.Name, remote, old, got)
					}
				}
				dst, ok := s.Target(remote.As4())
				if ok != (target != nil) || dst.Port != target || covers(s.Routes(), remote) != (owner != nil) {
					t.Fatalf("%v: target %v, routes %v", remote, dst, s.Routes())
				}
			}
		}
		if !reflect.DeepEqual(before.Snapshot, after.Snapshot) {
			t.Fatal("snapshot changed after withdrawal")
		}
	})
}

func TestPrefixOwnership(t *testing.T) {
	early := joined("10.0.0.1", "10.0.0.2")
	early.Prefix = prefix("10.0.0.0/26")
	late := joined("10.0.0.65", "10.0.0.3", "10.0.0.66", "10.0.0.200")
	late.Prefix = prefix("10.0.0.0/24")
	late.Peers[0].Routes = []netip.Prefix{prefix("10.0.0.8/29")}
	q := request(joined("100.64.0.1", "10.0.0.4"), early, late)
	q.LAN = []netip.Prefix{prefix("10.0.0.128/25")}
	tail, a, b := q.Nets[0].Port, q.Nets[1].Port, q.Nets[2].Port
	res := Compute(q)
	s := res.Snapshot
	want := []Range{
		host("10.0.0.3", "198.19.1.0"),
		{Remote: prefix("10.0.0.8/29"), Local: prefix("198.19.63.248/29")},
		host("10.0.0.200", "198.19.1.1"),
	}
	if len(res.Problems) != 0 || len(res.Memory.Mappings) != len(want) || !slices.EqualFunc(s.Changed(b), want, sameAddrs) {
		t.Fatalf("got %v, mappings %v, problems %v", s.Changed(b), res.Memory.Mappings, res.Problems)
	}
	for _, tt := range []struct {
		name, ip              string
		owner, target, source *Port
		// DNS answers from the tailnet, early and late, in that order.
		answers [3]string
	}{
		{"self", "10.0.0.1", a, nil, nil, [3]string{"", "198.19.0.1", ""}},
		{"peer", "10.0.0.2", a, a, a, [3]string{"", "10.0.0.2", ""}},
		{"only a later peer", "10.0.0.3", a, nil, b, [3]string{"", "", "198.19.1.0"}},
		{"earlier tailnet peer", "10.0.0.4", tail, tail, tail, [3]string{"10.0.0.4", "", ""}},
		{"two empty prefixes", "10.0.0.5", a, nil, nil, [3]string{}},
		{"later subnet", "10.0.0.10", a, nil, b, [3]string{"", "", "198.19.63.250"}},
		{"later peer", "10.0.0.66", b, b, b, [3]string{"", "", "10.0.0.66"}},
		{"one empty prefix", "10.0.0.67", b, nil, nil, [3]string{"", "", "10.0.0.67"}},
		{"LAN", "10.0.0.200", nil, nil, b, [3]string{"", "", "198.19.1.1"}},
		{"fake IP", "198.19.1.0", b, b, nil, [3]string{}},
		{"outside", "10.0.1.1", nil, nil, nil, [3]string{"10.0.1.1", "10.0.1.1", "10.0.1.1"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ip := addr(tt.ip)
			if got, ok := s.Target(ip.As4()); ok != (tt.target != nil) || got.Port != tt.target {
				t.Errorf("Target(%v) = %v, %v", ip, got, ok)
			}
			for i, n := range q.Nets {
				p := n.Port
				if s.Owns(p, ip) != (p == tt.owner) {
					t.Errorf("wrong ownership for %s", p.Name)
				}
				want := tt.answers[i]
				if got, ok := s.Answer(p, ip); ok != (want != "") || ok && got != addr(want) {
					t.Errorf("Answer(%s, %v) = %v, %v, want %q", p.Name, ip, got, ok, want)
				}
				local, ok := s.Net(p).Local(ip.As4())
				if ok != (p == tt.source) || ok && local != addr(want).As4() {
					t.Errorf("Local(%s, %v) = %v, %v", p.Name, ip, local, ok)
				}
			}
		})
	}
}
