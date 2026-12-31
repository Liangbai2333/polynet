package router

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

const day = 24 * time.Hour

func TestMissingSince(t *testing.T) {
	p := prefix("10.0.0.0/24")
	now := request().Now
	zero := time.Time{}
	before := now.Add(-7*day + time.Nanosecond)
	for _, tt := range []struct {
		name  string
		state network.State
		since time.Time
		back  bool
		want  []Claim
	}{
		{"just missing", network.Connected, zero, false, []Claim{{p, now}}},
		{"clock moved back", network.Connected, now.Add(day), false, []Claim{{p, now}}},
		{"not yet seven days", network.Connected, before, false, []Claim{{p, before}}},
		{"seven days", network.Connected, now.Add(-7 * day), false, nil},
		{"offline does not start the clock", network.Connecting, zero, false, []Claim{{p, zero}}},
		{"offline keeps the clock", network.Connecting, before, false, []Claim{{p, before}}},
		{"offline after seven days", network.Connecting, now.Add(-7 * day), false, []Claim{{p, now.Add(-7 * day)}}},
		{"clock moved back while offline", network.Connecting, now.Add(day), false, []Claim{{p, now}}},
		{"back", network.Connected, now.Add(-day), true, []Claim{{p, zero}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := request(advertised())
			q.Nets[0].Status.State = tt.state
			if tt.back {
				q.Nets[0].Status = advertised(p.String())
			}
			c := Claim{p, tt.since}
			q.Memory = &Memory{Fakeips: testFakeips, Claims: map[string][]Claim{"a": {c}}}
			res := Compute(q)
			if got := res.Memory.Claims["a"]; !slices.Equal(got, tt.want) {
				t.Errorf("claims %v, want %v", got, tt.want)
			}
			if q.Memory.Claims["a"][0] != c {
				t.Error("input was modified")
			}
			if covers(res.Snapshot.Routes(), p.Addr()) != tt.back {
				t.Errorf("unexpected routes %v", res.Snapshot.Routes())
			}
			q.Memory = res.Memory
			if Compute(q).Memory != q.Memory {
				t.Error("unchanged memory was replaced")
			}
		})
	}
}

func TestMissingSinceOnRestart(t *testing.T) {
	q := request(advertised("10.0.0.0/24"))
	q.Memory = Compute(q).Memory
	q.Nets[0].Status = advertised()
	q.Memory = Compute(q).Memory
	since := q.Now
	port := q.Nets[0].Port
	for i := 1; i <= 7; i++ {
		q.Now = q.Now.Add(day)
		q.Nets = nil
		q.Memory = Compute(q).Memory
		q.Nets = []Input{{Port: port, Status: network.Status{State: network.Connected}}}
		q.Memory = Compute(q).Memory
		if got := q.Memory.Claims["a"]; len(got) != 1 || got[0].MissingSince != since {
			t.Fatalf("day %d before Self: %v, want missing since %v", i, got, since)
		}
		q.Nets[0].Status = advertised()
		q.Memory = Compute(q).Memory
	}
	if got := q.Memory.Claims["a"]; len(got) != 0 {
		t.Errorf("still remembered after seven days: %v", got)
	}
}

func TestRememberedClaims(t *testing.T) {
	// Both networks used to have the /24. Now only one host is left
	// in b. Its mapping must not let b send from the rest of the /24.
	q := request(advertised("10.0.1.0/24"), advertised("10.0.1.0/24", "10.0.1.7/32"))
	first := Compute(q)
	data, err := json.Marshal(first.Memory)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &q.Memory); err != nil {
		t.Fatal(err)
	}
	if Compute(q).Memory != q.Memory {
		t.Fatal("a restart rewrote unchanged memory")
	}
	a, b := q.Nets[0], q.Nets[1]
	b.Status = advertised("10.0.1.7/32")
	for _, tc := range []struct {
		name string
		nets []Input
	}{
		{"absent", []Input{b}},
		{"no self", []Input{{Port: a.Port}, b}},
		{"withdrawn", []Input{{Port: a.Port, Status: advertised()}, b}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q.Nets = tc.nets
			res := Compute(q)
			s := res.Snapshot
			if got := s.Changed(b.Port); !slices.EqualFunc(got, []Range{host("10.0.1.7", "198.19.63.7")}, sameAddrs) {
				t.Errorf("changed %v", got)
			}
			if !slices.Equal(s.Routes(), []netip.Prefix{testFakeips}) || len(res.Problems) != 0 {
				t.Errorf("routes %v, problems %v", s.Routes(), res.Problems)
			}
			for _, ip := range []string{"10.0.1.7", "10.0.1.8", "198.19.63.8"} {
				if _, ok := s.Target(addr(ip).As4()); ok {
					t.Errorf("target for %s", ip)
				}
			}
			if _, ok := s.Net(b.Port).Local(addr("10.0.1.8").As4()); ok {
				t.Error("withdrawn subnet still accepted")
			}
		})
	}

	// A previous winner inside a current broader subnet leaves a hole
	// in the real routes, even though the winner has no route of its own.
	b.Status = advertised("10.0.0.0/16")
	q.Nets = []Input{b}
	s := Compute(q).Snapshot
	if covers(s.Routes(), addr("10.0.1.8")) || !covers(s.Routes(), addr("10.0.2.8")) {
		t.Errorf("routes %v", s.Routes())
	}

	q = request(advertised("10.1.0.0/16"), advertised("10.1.0.0/16"))
	q.Memory = Compute(q).Memory
	q.Nets[1].Status = advertised()
	if ps := Compute(q).Problems; len(ps) != 0 {
		t.Errorf("problems for remembered addresses: %v", ps)
	}
}

func TestForget(t *testing.T) {
	if (*Memory)(nil).Forget("a") != nil {
		t.Error("forgetting from nil")
	}
	q := request(advertised("10.0.0.0/24"), advertised("10.0.0.0/24"))
	q.LAN = []netip.Prefix{prefix("10.0.0.0/24")}
	m := Compute(q).Memory
	got := m.Forget("a")
	if _, ok := got.Claims["a"]; ok || len(got.Mappings) != 1 || got.Mappings[0] != m.Mappings[1] ||
		!slices.Equal(got.Claims["b"], m.Claims["b"]) || got.Fakeips != testFakeips {
		t.Fatalf("after logout: %+v", got)
	}
	got.Claims["b"][0] = Claim{}
	got.Mappings[0] = Mapping{}
	if !reflect.DeepEqual(m, Compute(q).Memory) {
		t.Error("Forget modified or aliased the original")
	}
}

func TestConfigurationChanges(t *testing.T) {
	q := request(advertised("10.0.0.0/24"), advertised("10.0.0.0/24"))
	q.LAN = []netip.Prefix{prefix("10.0.0.0/24")}
	q.Memory = Compute(q).Memory
	q.Nets = nil
	q.LAN = nil
	q.Configured = []string{"a"}
	m := Compute(q).Memory
	if len(m.Claims) != 1 || len(m.Claims["a"]) != 1 || len(m.Mappings) != 1 || m.Mappings[0].Network != "a" {
		t.Errorf("after removing b: %+v", m)
	}
	q.Configured = []string{"a", "b"}
	q.Fakeips = prefix("198.18.0.0/18")
	q.Local = q.Fakeips.Addr().Next()
	m = Compute(q).Memory
	if !reflect.DeepEqual(m.Claims, q.Memory.Claims) || len(m.Mappings) != 1 ||
		m.Mappings[0].Local != prefix("198.18.63.0/24") || m.Fakeips != q.Fakeips {
		t.Errorf("after changing range: %+v", m)
	}
}

func TestMappingLifetime(t *testing.T) {
	q := request(advertised("10.0.0.0/24"))
	lan := []netip.Prefix{prefix("10.0.0.0/24")}
	q.LAN = lan
	q.Memory = Compute(q).Memory
	old := q.Memory.Mappings[0]
	q.LAN = nil
	res := Compute(q)
	if !res.Memory.Mappings[0].UnusedSince.Equal(q.Now) || len(res.Snapshot.Changed(q.Nets[0].Port)) != 0 ||
		!covers(res.Snapshot.Routes(), lan[0].Addr()) {
		t.Fatalf("after leaving LAN: %+v, %v", res.Memory, res.Snapshot.Routes())
	}
	q.Memory = res.Memory
	q.Now = q.Now.Add(30*day - 1)
	if Compute(q).Memory != q.Memory {
		t.Error("lost idle block early")
	}
	q.LAN = lan
	if got := Compute(q).Memory.Mappings; !slices.Equal(got, []Mapping{old}) {
		t.Errorf("after returning to LAN: %v", got)
	}
	q.Now = q.Now.Add(1)
	q.LAN = nil
	if got := Compute(q).Memory.Mappings; len(got) != 0 {
		t.Errorf("not expired: %v", got)
	}
}

func TestReclaim(t *testing.T) {
	// Two /26s fill the only aligned /25 available after the reservation.
	// Block all but two addresses in the bottom half with the LAN.
	for _, tt := range []struct {
		name string
		age  time.Duration
		want string
	}{
		{"cache still hot", time.Hour - 1, ""},
		{"one hour", time.Hour, "198.19.0.5"},
		{"oldest first", 3 * time.Hour, "198.19.0.5"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			q := request(advertised("10.0.0.1/32"))
			q.Fakeips = prefix("198.19.0.0/24")
			q.LAN = []netip.Prefix{
				prefix("10.0.0.0/24"),
				prefix("198.19.0.6/31"), prefix("198.19.0.8/29"), prefix("198.19.0.16/28"),
				prefix("198.19.0.32/27"), prefix("198.19.0.64/26"),
			}
			q.Memory = &Memory{Fakeips: q.Fakeips, Mappings: []Mapping{
				{"a", prefix("10.2.0.0/26"), prefix("198.19.0.128/26"), q.Now.Add(-time.Minute)},
				{"a", prefix("10.3.0.0/26"), prefix("198.19.0.192/26"), q.Now.Add(-time.Minute)},
				{"a", prefix("10.4.0.1/32"), prefix("198.19.0.4/32"), q.Now.Add(-tt.age / 2)},
				{"a", prefix("10.5.0.1/32"), prefix("198.19.0.5/32"), q.Now.Add(-tt.age)},
			}}
			res := Compute(q)
			if len(res.Memory.Mappings) != 4 {
				t.Errorf("unexpected evictions %v", res.Memory.Mappings)
			}
			r := res.Snapshot.Changed(q.Nets[0].Port)[0]
			if tt.want == "" {
				if r.Local.IsValid() || len(res.Problems) != 1 || res.Problems[0].Params["range"] != q.Fakeips.String() {
					t.Errorf("reused too early: %v, %v", r, res.Problems)
				}
			} else if r.Local.Addr() != addr(tt.want) || len(res.Problems) != 0 {
				t.Errorf("got %v, %v, want %s", r, res.Problems, tt.want)
			}
		})
	}
}

func TestFailedReclaim(t *testing.T) {
	// The reservation and a live mapping leave no possible second /19.
	// Even after the failed attempt, the next host must skip the idle IP.
	q := request(advertised("10.0.0.0/19", "10.1.0.0/19", "10.2.0.1/32"))
	q.LAN = []netip.Prefix{prefix("10.0.0.0/8")}
	active := Mapping{Network: "a", Remote: prefix("10.0.0.0/19"), Local: prefix("198.19.32.0/19")}
	idle := Mapping{"a", prefix("192.0.2.1/32"), prefix("198.19.1.0/32"), q.Now.Add(-day)}
	q.Memory = &Memory{Fakeips: testFakeips, Mappings: []Mapping{active, idle}}
	res := Compute(q)
	if len(res.Problems) != 1 || !reflect.DeepEqual(res.Problems[0], full("10.1.0.0/19", "a")) {
		t.Errorf("unexpected problems %v", res.Problems)
	}
	want := []Mapping{active, idle, {Network: "a", Remote: prefix("10.2.0.1/32"), Local: prefix("198.19.1.1/32")}}
	if !slices.Equal(res.Memory.Mappings, want) {
		t.Errorf("mappings %v, want %v", res.Memory.Mappings, want)
	}
	q.Memory = res.Memory
	if Compute(q).Memory != q.Memory {
		t.Error("repeated failure changed memory")
	}
}

func TestInvalidMemory(t *testing.T) {
	q := request(advertised("10.0.0.0/24"))
	q.LAN = []netip.Prefix{prefix("10.0.0.0/24")}
	good := Mapping{Network: "a", Remote: q.LAN[0], Local: prefix("198.19.3.0/24")}
	for _, tt := range []struct{ name, remote, local string }{
		{"missing", "", ""},
		{"IPv6", "fd00::/24", "198.19.1.0/24"},
		{"IPv6 local", "10.1.0.0/24", "fd00::/24"},
		{"lengths", "10.1.0.0/25", "198.19.1.0/24"},
		{"reserved", "10.1.0.0/24", "198.19.0.0/24"},
		{"outside", "10.1.0.0/24", "198.19.64.0/24"},
		{"remote in pool", "198.19.6.0/24", "198.19.1.0/24"},
		{"local host bits", "10.1.0.0/24", "198.19.1.1/24"},
		{"remote host bits", "10.1.0.1/24", "198.19.1.0/24"},
		{"key repeated", "10.0.0.0/24", "198.19.1.0/24"},
		{"local subset", "10.1.0.0/28", "198.19.3.16/28"},
		{"local superset", "10.1.0.0/23", "198.19.2.0/23"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bad := Mapping{Network: "a"}
			if tt.remote != "" {
				bad.Remote, bad.Local = prefix(tt.remote), prefix(tt.local)
			}
			q.Memory = &Memory{
				Fakeips:  testFakeips,
				Mappings: []Mapping{good, bad},
				Claims: map[string][]Claim{"a": {
					{}, {Prefix: prefix("fd00::/8")}, {Prefix: prefix("198.19.1.0/24")}, {Prefix: prefix("10.0.1.1/24")},
				}},
			}
			got := Compute(q).Memory
			if !slices.Equal(got.Mappings, []Mapping{good}) || !slices.Equal(got.Claims["a"], []Claim{{Prefix: good.Remote}}) {
				t.Errorf("after validation: %+v", got)
			}
		})
	}
}

// FuzzMemory mixes valid, overlapping and malformed records. A bad record
// must never give the port access to an address outside its current subnet.
func FuzzMemory(f *testing.F) {
	f.Add([]byte{0, 0, 32, 32, 0, 0})
	f.Add([]byte{0, 8, 29, 29, 0, 0, 4, 8, 32, 32, 1, 1})
	f.Add([]byte{0, 8, 33, 129, 2, 2})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 512 {
			return
		}
		q := request(advertised("10.0.0.0/29"))
		q.Fakeips = prefix("198.19.0.0/24")
		q.Memory = &Memory{Fakeips: q.Fakeips, Claims: map[string][]Claim{}}
		q.LAN = []netip.Prefix{prefix("10.0.0.0/24")}
		for ; len(data) >= 6; data = data[6:] {
			a := netip.AddrFrom4([4]byte{10, 0, 0, data[0]})
			b := netip.AddrFrom4([4]byte{198, 19, 0, data[1]})
			if data[4]&4 != 0 {
				b = netip.AddrFrom16(a.As16())
			}
			remote := netip.PrefixFrom(a, int(data[2]))
			local := netip.PrefixFrom(b, int(data[3]))
			if data[4]&2 != 0 {
				q.LAN = append(q.LAN, remote)
			}
			since := q.Now.Add(-time.Duration(int8(data[5])) * day)
			q.Memory.Claims["a"] = append(q.Memory.Claims["a"], Claim{remote, since})
			q.Memory.Mappings = append(q.Memory.Mappings, Mapping{"a", remote, local, since})
		}
		res := Compute(q)
		reserved := prefix("198.19.0.0/30")
		var occupied []netip.Prefix
		for _, m := range res.Memory.Mappings {
			if !m.Local.Addr().Is4() || !q.Fakeips.Contains(m.Local.Addr()) ||
				m.Local.Overlaps(reserved) || m.Local.Bits() != m.Remote.Bits() ||
				slices.ContainsFunc(occupied, m.Local.Overlaps) {
				t.Fatalf("invalid allocation %v after %v", m, occupied)
			}
			occupied = append(occupied, m.Local)
		}
		for _, r := range res.Snapshot.Changed(q.Nets[0].Port) {
			if r.Remote.Bits() < 29 || !prefix("10.0.0.0/29").Contains(r.Remote.Addr()) {
				t.Fatalf("remembered addresses published: %v", r)
			}
		}
		q.Memory = res.Memory
		if again := Compute(q); again.Memory != res.Memory || !reflect.DeepEqual(again, res) {
			t.Fatal("second compute changed the result")
		}
	})
}
