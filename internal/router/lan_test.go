package router

import (
	"encoding/json"
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/problem"
)

func TestLANOverFakeIPs(t *testing.T) {
	// Lab needs a fake IP before corp, despite being configured last.
	// Reallocating in configuration order would swap the two addresses.
	const self = "100.64.0.9"
	q := request(joined(self, "100.64.0.1", "100.64.0.2"), joined(self), joined(self, "100.64.0.1"))
	q.Configured = []string{"home", "corp", "lab"}
	for i, name := range q.Configured {
		q.Nets[i].Port.Name = name
	}
	q.Fakeips = prefix("10.200.0.0/16")
	q.Local = q.Fakeips.Addr().Next()
	q.Memory = Compute(q).Memory
	q.Now = q.Now.Add(30 * time.Second)
	q.Nets[1].Status = joined(self, "100.64.0.2")
	before := Compute(q)
	corp, lab := q.Nets[1].Port, q.Nets[2].Port
	check := func(res Result) {
		t.Helper()
		if len(res.Problems) != 0 {
			t.Errorf("unexpected problems: %v", res.Problems)
		}
		for port, want := range map[*Port]Range{
			corp: host("100.64.0.2", "10.200.4.1"),
			lab:  host("100.64.0.1", "10.200.4.0"),
		} {
			dst, ok := res.Snapshot.Target(want.Local.Addr().As4())
			if !ok || dst.Port != port || dst.Remote != want.Remote.Addr().As4() {
				t.Errorf("%s: %v did not reach %v", port.Name, want.Local, want.Remote)
			}
		}
	}
	check(before)

	q.Memory = before.Memory
	q.Now = q.Now.Add(30 * time.Second)
	q.LAN = []netip.Prefix{prefix("10.0.0.0/8")}
	covered := Compute(q)
	if covered.Memory != q.Memory {
		t.Errorf("LAN changed memory: %v", covered.Memory.Mappings)
	}
	want := []problem.Problem{full("100.64.0.2/32", "corp"), full("100.64.0.1/32", "lab")}
	for _, p := range want {
		p.Params[problem.ParamRange] = q.Fakeips.String()
	}
	if !reflect.DeepEqual(covered.Problems, want) {
		t.Errorf("problems %v, want %v", covered.Problems, want)
	}
	for _, m := range before.Memory.Mappings {
		if _, ok := covered.Snapshot.Target(m.Local.Addr().As4()); ok {
			t.Errorf("published %v on the LAN", m)
		}
	}

	// Restart while still on the LAN. Leaving it must restore both peers.
	data, err := json.Marshal(covered.Memory)
	if err != nil {
		t.Fatal(err)
	}
	q.Memory = nil
	if err := json.Unmarshal(data, &q.Memory); err != nil {
		t.Fatal(err)
	}
	if again := Compute(q); again.Memory != q.Memory || !reflect.DeepEqual(again.Problems, want) {
		t.Error("restart changed covered mappings")
	}
	q.Now = q.Now.Add(30 * time.Second)
	q.LAN = nil
	after := Compute(q)
	if after.Memory != q.Memory {
		t.Error("leaving the LAN changed memory")
	}
	check(after)
}

func TestLANOverPartOfBlock(t *testing.T) {
	q := request(advertised("10.0.0.0/24"), advertised("10.0.0.0/24"))
	q.Memory = Compute(q).Memory
	q.LAN = []netip.Prefix{prefix("198.19.63.128/25")}
	for _, remote := range []string{"10.0.0.0/24", "10.0.0.7/32"} {
		// Even a remaining host outside the covered half uses the /24
		// allocation and must stay unreachable until the LAN leaves.
		q.Nets[1].Status = advertised(remote)
		res := Compute(q)
		if !slices.Equal(res.Memory.Mappings, q.Memory.Mappings) {
			t.Errorf("%s: lost the old block: %v", remote, res.Memory.Mappings)
		}
		if !reflect.DeepEqual(res.Problems, []problem.Problem{full(remote, "b")}) {
			t.Errorf("%s: problems %v", remote, res.Problems)
		}
		if got := res.Snapshot.Changed(q.Nets[1].Port); !slices.EqualFunc(got, []Range{{Remote: prefix(remote)}}, sameAddrs) {
			t.Errorf("%s: published %v", remote, got)
		}
	}
}

func TestReclaimSkipsLAN(t *testing.T) {
	// The reserved addresses rule out the first /26. Only the second
	// can be reclaimed, even though the third has been idle longer.
	for _, lan := range []string{"198.19.0.128/25", "198.19.0.128/26", "198.19.0.128/27"} {
		t.Run(lan, func(t *testing.T) {
			q := request(advertised("10.0.0.0/26"))
			q.Fakeips = prefix("198.19.0.0/24")
			q.LAN = []netip.Prefix{prefix("10.0.0.0/26"), prefix(lan), prefix("198.19.0.192/26")}
			covered := Mapping{"a", prefix("10.1.0.0/26"), prefix("198.19.0.128/26"), q.Now.Add(-2 * day)}
			free := Mapping{"a", prefix("10.2.0.0/26"), prefix("198.19.0.64/26"), q.Now.Add(-day)}
			q.Memory = &Memory{Fakeips: q.Fakeips, Mappings: []Mapping{covered, free}}
			res := Compute(q)
			want := []Mapping{covered, {Network: "a", Remote: q.LAN[0], Local: free.Local}}
			if !slices.Equal(res.Memory.Mappings, want) {
				t.Errorf("mappings %v, want %v", res.Memory.Mappings, want)
			}
			q.Memory = res.Memory
			q.Now = q.Now.Add(28 * day)
			if got := Compute(q).Memory.Mappings; !slices.Equal(got, want[1:]) {
				t.Errorf("covered block did not expire after 30 days: %v", got)
			}
		})
	}
}

func TestLANHistory(t *testing.T) {
	// Track ownership by address, independently of allocation boundaries
	// and Memory's idle timestamps. Alternate LANs and priorities often
	// enough to fill the pool and exercise the cache protection interval.
	type owner struct {
		port   *Port
		remote [4]byte
		idle   time.Time
	}
	var last [256]owner
	rng := rand.New(rand.NewPCG(1, 2))
	q := request(advertised(), advertised(), advertised())
	q.Fakeips = prefix("198.19.0.0/24")
	for step := range 1024 {
		// Start a new history before remembered claims fill every subnet.
		if step%32 == 0 {
			clear(last[:])
			q.Memory = nil
		}
		q.Now = q.Now.Add(time.Duration(rng.IntN(15)+1) * time.Minute)
		rng.Shuffle(len(q.Nets), func(i, j int) {
			q.Nets[i], q.Nets[j] = q.Nets[j], q.Nets[i]
			q.Configured[i], q.Configured[j] = q.Configured[j], q.Configured[i]
		})
		for i := range q.Nets {
			a := netip.AddrFrom4([4]byte{10, 0, 0, byte(rng.IntN(256))})
			q.Nets[i].Status = advertised(netip.PrefixFrom(a, 26+rng.IntN(7)).Masked().String())
		}
		q.LAN = nil
		if rng.IntN(2) == 0 {
			q.LAN = append(q.LAN, prefix("10.0.0.0/24"))
		}
		if rng.IntN(3) != 0 {
			a := netip.AddrFrom4([4]byte{198, 19, 0, byte(rng.IntN(256))})
			q.LAN = append(q.LAN, netip.PrefixFrom(a, 24+rng.IntN(9)).Masked())
		}
		res := Compute(q)
		// Check even assignments hidden from the snapshot.
		if q.Memory != nil {
			for _, old := range q.Memory.Mappings {
				if !old.UnusedSince.IsZero() && q.Now.Sub(old.UnusedSince) >= time.Hour {
					continue
				}
				if !slices.ContainsFunc(res.Memory.Mappings, func(m Mapping) bool {
					return m.Network == old.Network && m.Remote == old.Remote && m.Local == old.Local
				}) {
					t.Fatalf("step %d: lost a protected mapping %v", step, old)
				}
			}
		}
		for i, prev := range last {
			ip := [4]byte{198, 19, 0, byte(i)}
			dst, ok := res.Snapshot.Target(ip)
			if !ok {
				if prev.port != nil && prev.idle.IsZero() {
					last[i].idle = q.Now
				}
				continue
			}
			if covers(q.LAN, netip.AddrFrom4(ip)) {
				t.Fatalf("step %d: published %v on LAN %v", step, ip, q.LAN)
			}
			if prev.port != nil && (prev.port != dst.Port || prev.remote != dst.Remote) &&
				(prev.idle.IsZero() || q.Now.Sub(prev.idle) < time.Hour) {
				t.Fatalf("step %d: %v changed from %s/%v to %s/%v too soon", step, ip, prev.port.Name, prev.remote, dst.Port.Name, dst.Remote)
			}
			last[i] = owner{port: dst.Port, remote: dst.Remote}
		}
		q.Memory = res.Memory
	}
}
