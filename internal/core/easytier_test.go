package core

import (
	"encoding/binary"
	"errors"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"testing"
	"testing/synctest"

	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/networktest"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Each EasyTier network has its whole prefix. Both kinds of networks
// keep out connections from peers by default.

const (
	tcpSYN = 0x02
	tcpACK = 0x10

	icmpEchoReply = 0
	icmpEcho      = 8
)

func ip4(proto ipproto.Proto, src, dst string) packet.IP4Header {
	return packet.IP4Header{IPProto: proto, Src: netip.MustParseAddr(src), Dst: netip.MustParseAddr(dst)}
}

// tcp returns a TCP segment without data.
func tcp(src, dst string, flags byte) []byte {
	h := make([]byte, 20)
	binary.BigEndian.PutUint16(h, 2000)
	binary.BigEndian.PutUint16(h[2:], 2000)
	h[12], h[13] = 5<<4, flags
	return packet.Generate(ip4(ipproto.TCP, src, dst), h)
}

func ping(src, dst string, kind packet.ICMP4Type) []byte {
	return packet.Generate(packet.ICMP4Header{IP4Header: ip4(ipproto.ICMPv4, src, dst), Type: kind}, []byte{0, 1, 0, 1})
}

// checkDelivered checks how many of the packets reach the TUN if n delivers
// them.
func checkDelivered(t *testing.T, what string, received <-chan []byte, n *sendNetwork, want int, pkts ...[]byte) {
	t.Helper()
	n.deliver(pkts...)
	synctest.Wait()
	for range want {
		select {
		case <-received:
		default:
			t.Errorf("%s: a packet did not get in", what)
		}
	}
	checkNoPacket(t, what, received)
}

func checkDropped(t *testing.T, h *harness, network string, want map[string]uint64) {
	t.Helper()
	for _, n := range h.c.Status().Networks {
		if n.Name == network && !maps.Equal(n.Packets.Dropped, want) {
			t.Errorf("%s dropped %v, want %v", network, n.Packets.Dropped, want)
		}
	}
}

// TestInbound checks that only replies get in on either kind of network.
func TestInbound(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), et("lab")))
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2", "10.0.0.3"))
		settle()
		home, lab, received := h.sender("home"), h.sender("lab"), dev.received(t)

		answers := func(src, dst string) [][]byte {
			return [][]byte{udp(src, dst), tcp(src, dst, tcpSYN|tcpACK), ping(src, dst, icmpEchoReply)}
		}
		checkDelivered(t, "started in home", received, home, 0, knock("100.64.0.1", "100.64.0.9")...)
		checkDelivered(t, "started in lab", received, lab, 0, knock("10.0.0.2", "10.0.0.1")...)
		checkDropped(t, h, "home", map[string]uint64{"inbound": 3})
		checkDropped(t, h, "lab", map[string]uint64{"inbound": 3})

		for _, pkt := range knock("198.19.0.1", "100.64.0.1") {
			dev.inject(t, pkt)
		}
		for _, pkt := range knock("198.19.0.1", "10.0.0.2") {
			dev.inject(t, pkt)
		}
		synctest.Wait() // until they are sent
		checkDelivered(t, "answers from home", received, home, 3, answers("100.64.0.1", "100.64.0.9")...)
		checkDelivered(t, "answers from lab", received, lab, 3, answers("10.0.0.2", "10.0.0.1")...)
		checkDelivered(t, "started in lab after that", received, lab, 0, knock("10.0.0.3", "10.0.0.1")...)
		checkDropped(t, h, "lab", map[string]uint64{"inbound": 6})
	})
}

// TestNoFilter checks that nothing at all comes from a network of a kind that
// core does not know.
func TestNoFilter(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		if err := h.c.Start(t.Context(), &config.Config{Networks: []config.Network{{Name: "new"}}}); err != nil {
			t.Fatal(err)
		}
		h.net("new").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		settle()
		n, received := h.sender("new"), dev.received(t)
		dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
		checkPacket(t, "to the network", n.sent, "100.64.0.9", "100.64.0.1")
		checkDelivered(t, "from the network", received, n, 0,
			udp("100.64.0.1", "100.64.0.9"), tcp("100.64.0.1", "100.64.0.9", tcpACK), ping("100.64.0.1", "100.64.0.9", icmpEchoReply))
		checkDropped(t, h, "new", map[string]uint64{"inbound": 3})
	})
}

// TestFailedKeepsPrefix checks that an EasyTier network that does not start
// keeps its prefix: packets for its devices go into the TUN and are dropped
// there, and a later network with the same devices gets other addresses for
// them, which stay when the first one works again.
func TestFailedKeepsPrefix(t *testing.T) {
	broken := errors.New("test failure")
	for name, set := range map[string]func(h *harness, err error){
		"not created": func(h *harness, err error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.newErr["lab"] = err
		},
		"not started": func(h *harness, err error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.onMade = func(name string, n *networktest.Network) {
				if name == "lab" {
					n.SetStartError(err)
				}
			}
		},
		// This error is in the network's own status.
		"not started, with a problem": func(h *harness, err error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.onMade = func(name string, n *networktest.Network) {
				if name == "lab" && err != nil {
					p := problem.Problem{Code: problem.NetworkStartFailed, Params: map[string]string{"network": "lab", "detail": err.Error()}}
					n.SetStatus(network.Status{State: network.Failed, Problems: []problem.Problem{p}})
					n.SetStartError(&problem.Error{Problems: []problem.Problem{p}})
				}
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				set(h, broken)
				h.start(file(et("lab"), etIPv4("attic", "10.0.0.9/24")))
				h.net("attic").SetStatus(named("10.0.0.9", "10.0.0.2"))
				settle()
				attic := h.sender("attic")
				checkAttic := func() {
					t.Helper()
					if syncs := dev.takeSyncs(); !slices.Equal(syncs[len(syncs)-1].want, prefixes("10.0.0.0/24")) {
						t.Errorf("routes %v", syncs[len(syncs)-1].want)
					}
					dev.checkAnswer(t, "db.attic", "198.19.1.0")
					dev.inject(t, udp("198.19.0.1", "198.19.1.0"))
					checkPacket(t, "to attic", attic.sent, "10.0.0.9", "10.0.0.2")
				}
				checkAttic()
				s := h.c.Status()
				if lab := s.Networks[0]; lab.State != network.Failed || len(lab.Problems) != 1 || lab.Problems[0].Params["detail"] != "test failure" {
					t.Errorf("lab: %+v", lab)
				}
				dev.checkAnswer(t, "db.lab", "RCodeServerFailure")
				dev.inject(t, udp("198.19.0.1", "10.0.0.2"))
				checkNoPacket(t, "the real address, to attic", attic.sent)
				if d := h.c.Status().Forwarding.Dropped; d["no_route"] != 1 {
					t.Errorf("dropped %v, want one for no_route", d)
				}

				set(h, nil)
				h.reload(file(etIPv4("lab", "10.0.0.3/24"), etIPv4("attic", "10.0.0.9/24")))
				h.net("lab").SetStatus(named("10.0.0.3", "10.0.0.2"))
				settle()
				checkAttic()
				dev.checkAnswer(t, "db.lab", "10.0.0.2")
				dev.inject(t, udp("198.19.0.1", "10.0.0.2"))
				checkPacket(t, "to lab", h.sender("lab").sent, "10.0.0.3", "10.0.0.2")
				checkNoPacket(t, "to attic", attic.sent)
			})
		})
	}
}

// TestOwns checks what an EasyTier network hears about the addresses that its
// own packets go to: only those that lead back to it are its own.
func TestOwns(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		all := []string{
			"10.0.0.2",   // a device in both
			"10.0.0.77",  // nobody
			"10.0.5.9",   // in a subnet of lab that is also the LAN
			"10.0.6.9",   // in another subnet of lab
			"10.0.7.9",   // in a subnet of attic
			"100.64.0.1", // in home
			"198.19.0.1",
			"198.19.1.0", // stands for attic's 10.0.0.2
			"203.0.113.1",
			"fd7a::1",
		}
		check := func(what string, n *sendNetwork, want ...string) {
			t.Helper()
			var got []string
			for _, a := range all {
				if n.owns(netip.MustParseAddr(a)) {
					got = append(got, a)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: owns %q, want %q", what, got, want)
			}
		}
		dev.set(func() { dev.lan = prefixes("10.0.5.0/24") })
		h.start(file(ts("home"), et("lab"), etIPv4("attic", "10.0.0.9/24")))
		lab, attic := h.sender("lab"), h.sender("attic")
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		labStatus, atticStatus := joined("10.0.0.1", "10.0.0.2"), joined("10.0.0.9", "10.0.0.2")
		labStatus.Peers[0].Routes = prefixes("10.0.5.0/24", "10.0.6.0/24")
		atticStatus.Peers[0].Routes = prefixes("10.0.7.0/24")
		h.net("lab").SetStatus(labStatus)
		h.net("attic").SetStatus(atticStatus)
		check("lab, before the tables", lab)
		settle()
		check("lab", lab, "10.0.0.2", "10.0.0.77", "10.0.6.9")
		check("attic", attic, "10.0.7.9", "198.19.1.0")

		a := netip.MustParseAddr("10.0.0.2")
		if n := testing.AllocsPerRun(100, func() { lab.owns(a) }); n != 0 {
			t.Errorf("%v allocations for a packet", n)
		}

		// The tables change.
		h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2"))
		settle()
		check("lab without subnets", lab, "10.0.0.2", "10.0.0.77")

		// The network restarts. The new one connects at once, while the old
		// routes are still there.
		h.reload(file(ts("home"), etIPv4("lab", "10.0.0.3/24"), etIPv4("attic", "10.0.0.9/24")))
		renewed := h.sender("lab")
		if renewed == lab {
			t.Fatal("lab did not restart")
		}
		check("the new lab, before the tables", renewed, "10.0.0.2", "10.0.0.77")
		settle()
		check("the new lab", renewed, "10.0.0.2", "10.0.0.77")
		check("attic after that", attic, "10.0.7.9", "198.19.1.0")

		if err := h.c.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		check("the new lab after closing", renewed)
	})
}

// TestForgetEasyTier is TestForget for two EasyTier networks with the same
// prefix, whose devices have the same address.
func TestForgetEasyTier(t *testing.T) {
	const change = "10.0.0.9/24"
	both := file(et("a"), et("b"))
	recsA := []string{"a 10.0.0.2/32"}
	recsBoth := []string{"a 10.0.0.2/32", "b 10.0.0.2/32", "b 10.0.0.2/32=198.19.1.0/32"}
	for name, tt := range map[string]struct {
		files []string // loaded one after the other
		want  []string
	}{
		"other settings":            {[]string{file(et("a"), etIPv4("b", change))}, recsBoth},
		"other settings in both":    {[]string{file(etIPv4("a", change), etIPv4("b", change))}, recsBoth},
		"removed":                   {[]string{file(et("a"))}, recsA},
		"a tailnet":                 {[]string{file(et("a"), ts("b"))}, recsA},
		"paused":                    {[]string{file(et("a"), paused(et("b")))}, recsA},
		"paused, and resumed":       {[]string{file(et("a"), paused(et("b"))), both}, recsA},
		"a tailnet, and back again": {[]string{file(et("a"), ts("b")), both}, recsA},
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				h.start(both)
				h.net("a").SetStatus(joined("10.0.0.1", "10.0.0.2"))
				h.net("b").SetStatus(joined("10.0.0.1", "10.0.0.2"))
				settle()
				h.checkRecorded("after the start", recsBoth...)
				for _, f := range tt.files {
					h.reload(f)
				}
				settle()
				h.checkRecorded("after it", tt.want...)
			})
		})
	}
}

// TestOtherKind checks that a network that keeps its name but becomes one of
// the other kind has nothing left of the old one: names, addresses, routes and
// packets.
func TestOtherKind(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("lab"), ts("home")))
		tailnet := named("100.64.0.9", "100.64.0.1", "lab-net.ts.net")
		h.net("lab").SetStatus(tailnet)
		h.net("home").SetStatus(named("100.64.0.8", "100.64.0.1", "home-net.ts.net"))
		settle()
		dev.checkAnswer(t, "db.lab", "100.64.0.1")
		dev.checkAnswer(t, "db.home", "198.19.1.0")
		oldLab, received := h.sender("lab"), dev.received(t)

		h.reload(file(et("lab"), ts("home")))
		withNAS := named("10.0.0.1", "10.0.0.2")
		withNAS.Peers = append(withNAS.Peers, network.Peer{ID: "nas", Name: "nas", Addrs: []netip.Addr{netip.MustParseAddr("10.0.0.3")}, Online: true})
		h.net("lab").SetStatus(withNAS)
		settle()
		dev.checkAnswer(t, "db.lab", "10.0.0.2")
		dev.checkAnswer(t, "nas.lab", "10.0.0.3")
		dev.checkAnswer(t, "db.home", "100.64.0.1") // nobody else has it now
		h.checkDomains("home", "home-net.ts.net", "lab")
		if syncs := dev.takeSyncs(); !slices.Equal(syncs[len(syncs)-1].want, prefixes("10.0.0.0/24", "100.64.0.1/32")) {
			t.Errorf("routes %v", syncs[len(syncs)-1].want)
		}
		dev.inject(t, udp("198.19.0.1", "10.0.0.2"))
		checkPacket(t, "to the new lab", h.sender("lab").sent, "10.0.0.1", "10.0.0.2")
		checkNoPacket(t, "to the old lab", oldLab.sent)
		checkDelivered(t, "from the old lab", received, oldLab, 0, udp("100.64.0.1", "100.64.0.9"))
		if s := h.c.Status().Networks[0]; s.Kind != network.KindEasyTier {
			t.Errorf("lab is of the kind %v", s.Kind)
		}

		h.reload(file(ts("lab"), ts("home")))
		h.net("lab").SetStatus(tailnet)
		settle()
		dev.checkAnswer(t, "db.lab", "100.64.0.1")
		dev.checkAnswer(t, "db.home", "198.19.1.0")
		dev.checkAnswer(t, "nas.lab", "RCodeNameError")
		h.checkDomains("home", "home-net.ts.net", "lab", "lab-net.ts.net")
	})
}

// TestEasyTierPeers checks what Status and Resolve say about the devices in
// two EasyTier networks with the same prefix: with the same names, without
// addresses, and offline.
func TestEasyTierPeers(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		addr := netip.MustParseAddr
		addrs := func(s string) []netip.Addr { return []netip.Addr{addr(s)} }
		peers := []network.Peer{
			{ID: "1", Name: "relay", Online: true},
			{ID: "2", Name: "nas", Online: true},
			{ID: "3", Name: "nas", Addrs: addrs("10.0.0.2"), Routes: prefixes("10.0.6.0/24"), Online: false},
			{ID: "4", Name: "box-10-0-0-3", Addrs: addrs("10.0.0.3"), Online: true},
			{ID: "5", Name: "box-10-0-0-4", Addrs: addrs("10.0.0.4"), Online: true},
		}
		h.start(file(et("lab"), etIPv4("attic", "10.0.0.9/24")))
		for _, name := range []string{"lab", "attic"} {
			h.net(name).SetStatus(network.Status{State: network.Connected, Self: network.Self{Name: "laptop"}, Peers: peers})
		}
		settle()

		s := h.c.Status()
		for i, want := range []struct {
			local    map[string][]netip.Addr
			mappings []ipc.Mapping
		}{
			{map[string][]netip.Addr{"3": addrs("10.0.0.2"), "4": addrs("10.0.0.3"), "5": addrs("10.0.0.4")}, nil},
			{map[string][]netip.Addr{"3": addrs("198.19.1.0"), "4": addrs("198.19.1.1"), "5": addrs("198.19.1.2")}, []ipc.Mapping{
				{Remote: netip.MustParsePrefix("10.0.0.2/32"), Local: netip.MustParsePrefix("198.19.1.0/32"), Networks: []string{"lab"}},
				{Remote: netip.MustParsePrefix("10.0.0.3/32"), Local: netip.MustParsePrefix("198.19.1.1/32"), Networks: []string{"lab"}},
				{Remote: netip.MustParsePrefix("10.0.0.4/32"), Local: netip.MustParsePrefix("198.19.1.2/32"), Networks: []string{"lab"}},
				{Remote: netip.MustParsePrefix("10.0.6.0/24"), Local: netip.MustParsePrefix("198.19.63.0/24"), Networks: []string{"lab"}},
			}},
		} {
			n := s.Networks[i]
			if !reflect.DeepEqual(n.Peers, peers) {
				t.Errorf("%s: peers %+v", n.Name, n.Peers)
			}
			if !reflect.DeepEqual(n.LocalAddrs, want.local) || !reflect.DeepEqual(n.Mappings, want.mappings) {
				t.Errorf("%s: local addresses %v, mappings %v; want %v, %v", n.Name, n.LocalAddrs, n.Mappings, want.local, want.mappings)
			}
		}

		for name, want := range map[string]string{
			"nas.lab": "10.0.0.2", "nas.attic": "198.19.1.0",
			"box-10-0-0-3.lab": "10.0.0.3", "box-10-0-0-4.lab": "10.0.0.4", "box-10-0-0-4.attic": "198.19.1.2",
			"box.lab": "RCodeNameError", "relay.lab": "none",
			"laptop.lab": "198.19.0.1", "laptop.attic": "198.19.0.1",
		} {
			dev.checkAnswer(t, name, want)
		}
		labNAS := ipc.Destination{Network: "lab", Peer: "nas", Address: addr("10.0.0.2"), Local: addr("10.0.0.2")}
		atticNAS := ipc.Destination{Network: "attic", Peer: "nas", Address: addr("10.0.0.2"), Local: addr("198.19.1.0")}
		for query, want := range map[string][]ipc.Destination{
			"nas.lab":    {labNAS},
			"nas.attic":  {atticNAS},
			"10.0.0.2":   {labNAS, atticNAS},
			"198.19.1.0": {atticNAS},
			"10.0.6.7": {
				{Network: "lab", Peer: "nas", Address: addr("10.0.6.7"), Local: addr("10.0.6.7")},
				{Network: "attic", Peer: "nas", Address: addr("10.0.6.7"), Local: addr("198.19.63.7")},
			},
			"relay.lab": nil,
			"10.0.0.5":  nil,
		} {
			if got, err := h.c.Resolve(t.Context(), query); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("Resolve(%q) = %v, %v; want %v", query, got, err, want)
			}
		}
	})
}
