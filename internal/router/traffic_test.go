package router

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/liangbai2333/polynet/internal/network"
)

// counting makes q count what each of its networks carries, and returns where.
func counting(q *Request) map[*Port]Traffic {
	q.Traffic = make(map[*Port]Traffic)
	for _, n := range q.Nets {
		t := Traffic{Total: new(Bytes)}
		for range n.Status.Peers {
			t.Peers = append(t.Peers, new(Bytes))
		}
		q.Traffic[n.Port] = t
	}
	return q.Traffic
}

// device is a peer with an ID, an address unless it is "", and subnets.
func device(id, address string, routes ...string) network.Peer {
	p := network.Peer{ID: id, Name: id}
	if address != "" {
		p.Addrs = []netip.Addr{addr(address)}
	}
	for _, r := range routes {
		p.Routes = append(p.Routes, prefix(r))
	}
	return p
}

// TestTraffic checks for which peer an address counts, in both directions.
func TestTraffic(t *testing.T) {
	status := func(peers ...network.Peer) network.Status {
		s := joined("100.64.0.9")
		s.Peers = peers
		return s
	}
	a := status(
		// The tables merge the addresses of these two into one /31.
		device("nas", "100.64.0.2"), device("db", "100.64.0.3"),
		// The gateway's address is in its own subnet, web's too.
		device("gateway", "10.0.0.1", "10.0.0.0/24"), device("web", "10.0.0.80"),
		// And here they become one /23.
		device("low", "", "10.1.0.0/24"), device("high", "", "10.1.1.0/24", "10.1.1.128/25"),
		device("part", "", "10.1.1.128/26"),
		device("first", "10.3.0.1", "10.2.0.0/24"), device("second", "10.3.0.1", "10.2.0.0/24"),
		// Nobody can have a subnet as large as this.
		device("exit", "", "0.0.0.0/0"),
	)
	// The same addresses, so all of them are others on this device.
	q := request(a, a)
	traffic := counting(&q)
	s := Compute(q).Snapshot
	for remote, want := range map[string]string{
		"100.64.0.2": "nas", "100.64.0.3": "db",
		"10.0.0.0": "gateway", "10.0.0.1": "gateway", "10.0.0.79": "gateway", "10.0.0.80": "web", "10.0.0.81": "gateway",
		"10.1.0.255": "low", "10.1.1.0": "high", "10.1.1.127": "high", "10.1.1.128": "part", "10.1.1.192": "high",
		"10.2.0.4": "first", "10.3.0.1": "first",
	} {
		for i, n := range q.Nets {
			local, meter, ok := s.Net(n.Port).Source(addr(remote).As4())
			if !ok || i == 1 && !testFakeips.Contains(netip.AddrFrom4(local)) {
				t.Fatalf("%s: Source(%s) = %v, %v", n.Port.Name, remote, local, ok)
			}
			target, ok := s.Target(local)
			if !ok || target.Port != n.Port {
				t.Fatalf("%s: Target(%v) = %+v, %v", n.Port.Name, local, target, ok)
			}
			meter.Received(20)
			target.Meter.Sent(300)
			for port, c := range traffic {
				for i, p := range a.Peers {
					sent, received := c.Peers[i].Sent.Swap(0), c.Peers[i].Received.Swap(0)
					if port == n.Port && p.ID == want {
						if sent != 300 || received != 20 {
							t.Errorf("%s, %s: %s sent %d and received %d, want 300 and 20", port.Name, remote, p.ID, sent, received)
						}
					} else if sent != 0 || received != 0 {
						t.Errorf("%s, %s: %s in %s sent %d and received %d, want nothing", n.Port.Name, remote, p.ID, port.Name, sent, received)
					}
				}
				sent, received := c.Total.Sent.Swap(0), c.Total.Received.Swap(0)
				if port == n.Port && (sent != 300 || received != 20) || port != n.Port && sent+received != 0 {
					t.Errorf("%s, %s: %s sent %d and received %d in all", n.Port.Name, remote, port.Name, sent, received)
				}
			}
		}
	}

	// Without the first, the second counts.
	q.Nets[0].Status = status(a.Peers[8])
	traffic = counting(&q)
	target, ok := Compute(q).Snapshot.Target(addr("10.2.0.4").As4())
	if !ok {
		t.Fatal("no target after the first has left")
	}
	target.Meter.Sent(1)
	if got := traffic[q.Nets[0].Port].Peers[0].Sent.Load(); got != 1 {
		t.Errorf("the second sent %d, want 1", got)
	}
}

// ownerOf is the rule of Owners for one address: -1 if there is no owner.
func ownerOf(peers []network.Peer, a netip.Addr) int {
	owner, bits := -1, -1
	for i, p := range peers {
		if slices.Contains(p.Addrs, a) {
			return i
		}
		for _, r := range p.Routes {
			if r.Contains(a) && r.Bits() > bits {
				owner, bits = i, r.Bits()
			}
		}
	}
	return owner
}

// FuzzTraffic enumerates a /24 in three networks. It checks that counting
// changes nothing else about the tables, above all not who may send from an
// address (ADR-018), and that everything counts for its owner. A pair in the
// input chooses a network, a prefix length, whether it is an address or a
// subnet of a new peer or the last one, and an address.
func FuzzTraffic(f *testing.F) {
	f.Add(byte(9), []byte{0, 2, 0, 3, 0, 4, 1, 2, 1, 3, 2, 0})
	f.Add(byte(0), []byte{216, 0, 0, 7, 219, 0, 222, 128, 217, 0, 1, 7, 220, 64, 5, 7})
	f.Add(byte(77), []byte{100, 0, 103, 0, 106, 32, 101, 0, 107, 200, 110, 200, 2, 200, 5, 201})
	f.Fuzz(func(t *testing.T, self byte, data []byte) {
		if len(data) > 128 {
			return
		}
		ip := func(x byte) netip.Addr { return netip.AddrFrom4([4]byte{10, 0, 0, x}) }
		q := request(network.Status{}, network.Status{}, network.Status{})
		q.Fakeips = prefix("198.19.0.0/22")
		for i := range q.Nets {
			q.Nets[i].Status.Self.Addrs = []netip.Addr{ip(self + byte(i))}
		}
		for ; len(data) >= 2; data = data[2:] {
			st, how, a := &q.Nets[data[0]%3].Status, data[0]/3, ip(data[1])
			if how%2 == 0 || len(st.Peers) == 0 {
				st.Peers = append(st.Peers, network.Peer{})
			}
			p := &st.Peers[len(st.Peers)-1]
			if how /= 2; how < 16 {
				p.Addrs = append(p.Addrs, a)
			} else {
				p.Routes = append(p.Routes, netip.PrefixFrom(a, 24+int(how)%9))
			}
		}

		plain := Compute(q).Snapshot
		traffic := counting(&q)
		s := Compute(q).Snapshot
		for _, n := range q.Nets {
			c := traffic[n.Port]
			owners := Owners(n.Status.Peers)
			for x := range 256 {
				a := ip(byte(x))
				want := ownerOf(n.Status.Peers, a)
				if got, ok := owners.Lookup(a); ok != (want >= 0) || ok && got != want {
					t.Fatalf("%s: %v belongs to %d, want %d", n.Port.Name, a, got, want)
				}
				wantAnswer, wantOK := plain.Answer(n.Port, a)
				if got, ok := s.Answer(n.Port, a); got != wantAnswer || ok != wantOK {
					t.Fatalf("%s: the answer for %v is %v, %v when counted and %v, %v if not", n.Port.Name, a, got, ok, wantAnswer, wantOK)
				}
				wantLocal, wantOK := plain.Net(n.Port).Local(a.As4())
				local, meter, ok := s.Net(n.Port).Source(a.As4())
				if local != wantLocal || ok != wantOK {
					t.Fatalf("%s: %v is %v, %v when counted and %v, %v if not", n.Port.Name, a, local, ok, wantLocal, wantOK)
				}
				if !ok {
					continue
				}
				if meter != (Meter{c.Total, c.Peers[want]}) {
					t.Fatalf("%s: from %v, another peer than %d counts", n.Port.Name, a, want)
				}
				if target, ok := s.Target(local); !ok || target.Meter != meter {
					t.Fatalf("%s: to %v, %v counts, want %v", n.Port.Name, a, target.Meter, meter)
				}
			}
		}
		for x := range 256 {
			for _, a := range []netip.Addr{ip(byte(x)), netip.AddrFrom4([4]byte{198, 19, 1, byte(x)}), netip.AddrFrom4([4]byte{198, 19, 3, byte(x)})} {
				want, wantOK := plain.Target(a.As4())
				got, ok := s.Target(a.As4())
				if got.Meter = (Meter{}); got != want || ok != wantOK {
					t.Fatalf("Target(%v) = %v, %v when counted and %v, %v if not", a, got, ok, want, wantOK)
				}
				if got, want := s.Places(a), plain.Places(a); !slices.Equal(got, want) {
					t.Fatalf("Places(%v) = %v when counted and %v if not", a, got, want)
				}
			}
		}
	})
}
