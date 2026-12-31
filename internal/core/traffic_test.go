package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/netip"
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// carried is that many packets from udp in each direction.
func carried(sent, received int) ipc.Bytes {
	size := len(udp("192.0.2.1", "192.0.2.2"))
	return ipc.Bytes{Sent: uint64(sent * size), Received: uint64(received * size)}
}

// traffic returns what Traffic has about the named network.
func (h *harness) traffic(name string) ipc.NetworkTraffic {
	h.t.Helper()
	for _, n := range h.c.Traffic().Networks {
		if n.Name == name {
			return n
		}
	}
	h.t.Fatalf("no traffic of %s", name)
	return ipc.NetworkTraffic{}
}

func (h *harness) checkTraffic(what, name string, total ipc.Bytes, peers map[string]ipc.Bytes) {
	h.t.Helper()
	got := h.traffic(name)
	if got.Total != total {
		h.t.Errorf("%s: %s carried %v, want %v", what, name, got.Total, total)
	}
	if !maps.Equal(got.Peers, peers) {
		h.t.Errorf("%s: in %s, the devices carried %v, want %v", what, name, got.Peers, peers)
	}
	var minutes ipc.Bytes
	for _, m := range got.Minutes {
		minutes = add(minutes, m)
	}
	if minutes != total {
		h.t.Errorf("%s: %s carried %v in the last hour, want %v", what, name, minutes, total)
	}
}

// send sends n packets to the address local on this device.
func (d *fakeTUN) send(t *testing.T, local string, n int) {
	t.Helper()
	for range n {
		d.inject(t, udp("198.19.0.1", local))
	}
	synctest.Wait()
}

// withPeers is the status of a connected network with these peers.
func withPeers(self string, peers ...network.Peer) network.Status {
	s := joined(self)
	s.Peers = peers
	return s
}

func peerAddr(id, address string, routes ...string) network.Peer {
	return network.Peer{ID: id, Name: "name-" + id, Addrs: []netip.Addr{netip.MustParseAddr(address)}, Routes: prefixes(routes...), Online: true}
}

// TestTraffic checks what Traffic says about networks that have the same
// addresses, that it counts for the devices that Resolve names, and that
// nobody hears of it.
func TestTraffic(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(open(ts("home")), et("lab"), open(ts("corp")), paused(ts("off"))))
		dev.received(t)
		peers := []network.Peer{
			peerAddr("db", "100.64.0.2"), peerAddr("nas", "100.64.0.3"), // next to each other
			peerAddr("gateway", "100.64.0.7", "10.1.0.0/24"), peerAddr("web", "10.1.0.80"),
			peerAddr("spare", "100.64.0.20", "10.1.0.0/24"),
		}
		h.net("home").SetStatus(withPeers("100.64.0.9", peers...))
		h.net("corp").SetStatus(withPeers("100.64.0.8", peers...))
		settle()
		changed, cancel := h.c.SubscribeStatus()
		defer cancel()

		none := map[string]ipc.Bytes{}
		for _, name := range []string{"home", "lab", "corp", "off"} {
			h.checkTraffic("at first", name, ipc.Bytes{}, none)
		}
		want := map[string]map[string]ipc.Bytes{"home": {}, "corp": {}}
		total := map[string]ipc.Bytes{}
		for i, remote := range []string{"100.64.0.2", "100.64.0.3", "100.64.0.7", "10.1.0.80", "10.1.0.81", "100.64.0.20"} {
			places, err := h.c.Resolve(t.Context(), remote)
			if err != nil || len(places) != 2 || places[1].Local == places[1].Address {
				t.Fatalf("Resolve(%s) = %v, %v; want it in both, and as a fake IP in corp", remote, places, err)
			}
			for _, p := range places {
				dev.send(t, p.Local.String(), i+1)
				self := map[string]string{"home": "100.64.0.9", "corp": "100.64.0.8"}[p.Network]
				h.sender(p.Network).deliver(udp(remote, self), udp(remote, self))
				id := p.Peer[len("name-"):]
				want[p.Network][id] = add(want[p.Network][id], carried(i+1, 2))
				total[p.Network] = add(total[p.Network], carried(i+1, 2))
			}
		}
		if _, ok := want["home"]["spare"]; !ok || len(want["home"]) != 5 {
			t.Fatalf("want %v, which should have all devices", want["home"])
		}
		for name := range want {
			h.checkTraffic("then", name, total[name], want[name])
		}
		h.checkTraffic("then", "lab", ipc.Bytes{}, none)

		// The gateway leaves, and spare has its subnet.
		for _, name := range []string{"home", "corp"} {
			s := h.net(name).Status()
			s.Peers = slices.DeleteFunc(slices.Clone(s.Peers), func(p network.Peer) bool { return p.ID == "gateway" })
			h.net(name).SetStatus(s)
			delete(want[name], "gateway")
		}
		settle()
		pending(changed)
		dev.send(t, "10.1.0.81", 1)
		want["home"]["spare"] = add(want["home"]["spare"], carried(1, 0))
		total["home"] = add(total["home"], carried(1, 0))
		for name := range want {
			h.checkTraffic("without the gateway", name, total[name], want[name])
		}

		got := h.c.Traffic()
		var names []string
		for _, n := range got.Networks {
			names = append(names, n.Name)
		}
		if !slices.Equal(names, h.names()) {
			t.Errorf("networks %q, want %q", names, h.names())
		}
		if want := time.Since(h.c.startedAt); got.Elapsed != want {
			t.Errorf("elapsed %v, want %v", got.Elapsed, want)
		}
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if pending(changed) {
			t.Error("subscribers were told of a new status")
		}
	})
}

// TestTrafficNotForwarded checks that there is no traffic without a TUN, and
// that packets that are dropped do not count.
func TestTrafficNotForwarded(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("home")))
	// Windows's clock goes in steps, and this comes within the first one.
	waitUntil(t, "the clock to go on", func() bool { return h.c.Traffic().Elapsed > 0 })
	if got := h.c.Traffic(); got.Networks != nil || got.Minute.IsZero() {
		t.Errorf("without a TUN: %+v", got)
	}
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home")))
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		settle()
		h.sender("home").deliver(knock("100.64.0.1", "100.64.0.9")...)
		h.sender("home").deliver(udp("100.64.0.2", "100.64.0.9"))
		for range cap(h.sender("home").sent) {
			h.sender("home").sent <- nil
		}
		dev.send(t, "100.64.0.1", 1)
		h.checkTraffic("only drops", "home", ipc.Bytes{}, map[string]ipc.Bytes{})
		if got := h.c.Status().Networks[0].Packets.Dropped; got["queue_full"] != 1 || got["bad_source"] != 1 || got["inbound"] == 0 {
			t.Errorf("dropped %v", got)
		}
	})
}

// TestTrafficGoesOn checks what makes a network's traffic start from zero, and
// what does not.
func TestTrafficGoesOn(t *testing.T) {
	kinds := map[string]struct {
		name, plain, changed string // the name, and the network in the file
		self, peer           string
	}{
		"tailnet":  {"home", ts("home"), tsHost("home", "other"), "100.64.0.9", "100.64.0.1"},
		"EasyTier": {"lab", et("lab"), etIPv4("lab", "10.0.0.1/16"), "10.0.0.1", "10.0.0.2"},
	}
	other := ts("other")
	type step struct {
		kinds string // only this one, or "" for both
		zero  bool
		do    func(h *harness, name, plain, changed string)
	}
	ctx := context.Background()
	for what, s := range map[string]step{
		"connects again": {do: func(h *harness, name, _, _ string) {
			h.net(name).SetStatus(in(network.Connecting, network.Status{}))
			settle()
		}},
		"paused and resumed": {do: func(h *harness, name, _, _ string) {
			h.setPaused(name, true)
			settle()
			h.checkTraffic("paused", name, carried(3, 2), map[string]ipc.Bytes{})
			time.Sleep(3 * checkInterval)
			h.setPaused(name, false)
		}},
		"paused and resumed at once": {do: func(h *harness, name, _, _ string) {
			h.setPaused(name, true)
			h.setPaused(name, false)
		}},
		"other settings": {do: func(h *harness, name, _, changed string) { h.reload(file(other, changed)) }},
		"other settings while it is paused": {do: func(h *harness, name, plain, changed string) {
			h.reload(file(paused(plain), other))
			h.reload(file(paused(changed), other))
			settle()
			h.reload(file(changed, other))
		}},
		"cannot be created for a while": {do: func(h *harness, name, plain, changed string) {
			h.newErr[name] = errors.New("test failure")
			h.reload(file(changed, other))
			settle()
			delete(h.newErr, name)
			h.reload(file(plain, other))
		}},
		"inbound switched": {do: func(h *harness, name, _, _ string) { h.setInbound(name, true) }},
		"moved":            {do: func(h *harness, name, plain, _ string) { h.reload(file(other, plain)) }},
		"logout fails": {kinds: "tailnet", do: func(h *harness, name, _, _ string) {
			h.login(name).SetLogoutError(errors.New("test failure"))
			if err := h.c.Logout(ctx, name); err == nil {
				h.t.Error("Logout did not fail")
			}
		}},
		"logged out": {kinds: "tailnet", zero: true, do: func(h *harness, name, _, _ string) {
			h.login(name).SetLogout(func(context.Context) error {
				h.net(name).SetStatus(network.Status{State: network.NeedsLogin})
				return nil
			})
			if err := h.c.Logout(ctx, name); err != nil {
				h.t.Error(err)
			}
			h.checkTraffic("logged out", name, ipc.Bytes{}, map[string]ipc.Bytes{})
		}},
		"removed and added": {zero: true, do: func(h *harness, name, plain, _ string) {
			h.reload(file(other))
			settle()
			h.reload(file(other, plain))
		}},
		"removed and added at once": {zero: true, do: func(h *harness, name, plain, _ string) {
			if err := h.c.RemoveNetwork(ctx, name); err != nil {
				h.t.Error(err)
			}
			h.reload(file(other, plain))
		}},
		"another control server": {kinds: "tailnet", zero: true, do: func(h *harness, name, _, _ string) {
			h.reload(file(tsURL(name, "https://hs.test"), other))
		}},
		"another control server for a while, paused": {kinds: "tailnet", zero: true, do: func(h *harness, name, plain, _ string) {
			h.reload(file(paused(tsURL(name, "https://hs.test")), other))
			h.reload(file(plain, other))
		}},
		"of the other kind for a while": {zero: true, do: func(h *harness, name, plain, _ string) {
			if name == "lab" {
				h.reload(file(ts(name), other))
			} else {
				h.reload(file(et(name), other))
			}
			h.reload(file(plain, other))
		}},
	} {
		for kind, n := range kinds {
			if s.kinds != "" && s.kinds != kind {
				continue
			}
			t.Run(what+", "+kind, func(t *testing.T) {
				forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
					h.start(file(n.plain, other))
					dev.received(t)
					connected := func() {
						h.net(n.name).SetStatus(joined(n.self, n.peer))
						settle()
					}
					connected()
					dev.send(t, n.peer, 3)
					h.sender(n.name).deliver(udp(n.peer, n.self), udp(n.peer, n.self))
					h.checkTraffic("at first", n.name, carried(3, 2), map[string]ipc.Bytes{n.peer: carried(3, 2)})

					s.do(h, n.name, n.plain, n.changed)
					connected()
					want := carried(3, 2)
					if s.zero {
						want = ipc.Bytes{}
						h.checkTraffic("after that", n.name, want, map[string]ipc.Bytes{})
					} else {
						h.checkTraffic("after that", n.name, want, map[string]ipc.Bytes{n.peer: want})
					}
					dev.send(t, n.peer, 1)
					h.sender(n.name).deliver(udp(n.peer, n.self))
					want = add(want, carried(1, 1))
					h.checkTraffic("later", n.name, want, map[string]ipc.Bytes{n.peer: want})
				})
			})
		}
	}
}

// TestResetTraffic checks the function for a tailnet that gets another control
// server. The network goes on with the same port here, which makes it harder.
func TestResetTraffic(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), ts("corp")))
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		h.net("corp").SetStatus(joined("100.64.0.8", "100.64.0.2"))
		settle()
		dev.send(t, "100.64.0.1", 3)
		dev.send(t, "100.64.0.2", 1)
		h.c.resetTraffic("home")
		h.c.resetTraffic("nobody")
		h.checkTraffic("reset", "home", ipc.Bytes{}, map[string]ipc.Bytes{})
		settle()
		dev.send(t, "100.64.0.1", 2)
		h.checkTraffic("reset", "home", carried(2, 0), map[string]ipc.Bytes{"100.64.0.1": carried(2, 0)})
		h.checkTraffic("not reset", "corp", carried(1, 0), map[string]ipc.Bytes{"100.64.0.2": carried(1, 0)})
	})
}

// TestTrafficNewID checks devices that have another ID after a restart: an
// EasyTier device is known by its address then.
func TestTrafficNewID(t *testing.T) {
	const a, b = "10.0.0.2", "10.0.0.3"
	type packets = map[string]ipc.Bytes
	has := func(s network.Status) bool { return router.Owners(s.Peers).Contains(netip.MustParseAddr(a)) }
	for _, tt := range []struct {
		name  string
		steps []network.Status // a packet is sent to a after each, if there is one with that address
		want  packets
	}{
		{"at once", []network.Status{
			withPeers("", peerAddr("1", a), peerAddr("2", b)),
			withPeers("", peerAddr("2", b), peerAddr("3", a)),
		}, packets{"3": carried(3, 0)}},
		{"later", []network.Status{
			withPeers("", peerAddr("1", a), peerAddr("2", b)),
			withPeers("", peerAddr("2", b)), // nothing is sent now
			withPeers("", peerAddr("2", b), peerAddr("3", a)),
		}, packets{"3": carried(2, 0)}},
		// The first in the list counts, as long as both are there.
		{"both for a while, the old one first", []network.Status{
			withPeers("", peerAddr("1", a)),
			withPeers("", peerAddr("1", a), peerAddr("3", a)),
			withPeers("", peerAddr("3", a)),
		}, packets{"3": carried(3, 0)}},
		{"both for a while, the new one first", []network.Status{
			withPeers("", peerAddr("3", a)),
			withPeers("", peerAddr("1", a), peerAddr("3", a)),
			withPeers("", peerAddr("1", a)),
		}, packets{"1": carried(3, 0)}},
		{"both are still there", []network.Status{
			withPeers("", peerAddr("3", a)),
			withPeers("", peerAddr("1", a), peerAddr("3", a)),
		}, packets{"1": carried(2, 0)}},
		{"many times", []network.Status{
			withPeers("", peerAddr("1", a)),
			withPeers("", peerAddr("2", a)),
			withPeers("", peerAddr("2", a), peerAddr("3", a)),
			withPeers("", peerAddr("3", a), peerAddr("4", a)),
			withPeers("", peerAddr("5", a)),
		}, packets{"5": carried(5, 0)}},
		{"many times, both for a while", []network.Status{
			withPeers("", peerAddr("5", a)),
			withPeers("", peerAddr("4", a), peerAddr("5", a)),
			withPeers("", peerAddr("4", a)),
			withPeers("", peerAddr("3", a), peerAddr("4", a)),
			withPeers("", peerAddr("3", a)),
			withPeers("", peerAddr("2", a)),
		}, packets{"2": carried(6, 0)}},
		{"another address, the same ID", []network.Status{
			withPeers("", peerAddr("1", a), peerAddr("2", b)),
			withPeers("", peerAddr("1", "10.0.0.7"), peerAddr("2", b)),
		}, packets{"1": carried(1, 0)}},
		{"another device gets the address much later", []network.Status{
			withPeers("", peerAddr("1", a), peerAddr("2", b)),
			withPeers("", peerAddr("2", b)),
			withPeers("", peerAddr("2", b)),
			withPeers("", peerAddr("2", a)),
		}, packets{"2": carried(1, 0)}},
		{"another device gets the address much later, after it had none", []network.Status{
			withPeers("", peerAddr("1", a), peerAddr("2", b)),
			withPeers("", noAddr("2")),
			withPeers("", peerAddr("2", a)),
		}, packets{"2": carried(1, 0)}},
		{"the device that had the address last", []network.Status{
			withPeers("", peerAddr("1", a), peerAddr("2", b)),
			withPeers("", peerAddr("2", b)),
			withPeers("", peerAddr("2", a)),
			withPeers("", peerAddr("2", a)),
			withPeers("", peerAddr("3", a)),
		}, packets{"3": carried(3, 0)}},
		{"another device takes the address at once", []network.Status{
			withPeers("", peerAddr("1", a)),
			withPeers("", peerAddr("3", a), peerAddr("1", b)),
		}, packets{"1": carried(1, 0), "3": carried(1, 0)}},
		{"another device takes the address, the first has none", []network.Status{
			withPeers("", peerAddr("1", a)),
			withPeers("", noAddr("1")),
			withPeers("", noAddr("1"), peerAddr("3", a)),
		}, packets{"1": carried(1, 0), "3": carried(1, 0)}},
		{"another device takes the address of an old ID", []network.Status{
			withPeers("", peerAddr("1", a)),
			withPeers("", peerAddr("2", a)),
			withPeers("", peerAddr("2", b)),
			withPeers("", peerAddr("2", b), peerAddr("3", a)),
		}, packets{"2": carried(2, 0), "3": carried(1, 0)}},
		// These are two devices after all.
		{"the same address by mistake, the first one stays", []network.Status{
			withPeers("", peerAddr("1", a)),
			withPeers("", peerAddr("1", a), peerAddr("3", a)),
			withPeers("", peerAddr("1", a), peerAddr("3", b)),
		}, packets{"1": carried(3, 0)}},
		{"the same address by mistake, the first one moves", []network.Status{
			withPeers("", peerAddr("1", a)),
			withPeers("", peerAddr("1", a), peerAddr("3", a)),
			withPeers("", peerAddr("1", b), peerAddr("3", a)),
		}, packets{"3": carried(3, 0)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(file(et("lab")))
				total := 0
				for i, s := range tt.steps {
					h.net("lab").SetStatus(s)
					if tt.name == "at once" && i == 1 {
						// The tables are still the old ones.
						h.checkTraffic("right after the change", "lab", carried(1, 0), packets{"3": carried(1, 0)})
						dev.send(t, a, 1)
						total++
						h.checkTraffic("before there are new tables", "lab", carried(2, 0), packets{"3": carried(2, 0)})
					}
					settle()
					if has(s) {
						dev.send(t, a, 1)
						total++
					}
				}
				h.checkTraffic("in the end", "lab", carried(total, 0), tt.want)
			})
		})
	}

	// Another ID is another device in a tailnet.
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home")))
		h.net("home").SetStatus(withPeers("100.64.0.9", peerAddr("n1", "100.64.0.1")))
		settle()
		dev.send(t, "100.64.0.1", 1)
		h.net("home").SetStatus(withPeers("100.64.0.9", peerAddr("n2", "100.64.0.1")))
		settle()
		dev.send(t, "100.64.0.1", 2)
		h.checkTraffic("another ID", "home", carried(3, 0), map[string]ipc.Bytes{"n2": carried(2, 0)})
	})
}

// noAddr is a peer that has no address yet.
func noAddr(id string, routes ...string) network.Peer {
	return network.Peer{ID: id, Name: "name-" + id, Routes: prefixes(routes...), Online: true}
}

// TestTrafficSpeed checks what a client sees that subtracts from each answer
// the one before, while a device restarts and is there with both IDs: its
// number goes up by exactly what it has carried in between, whether the tables
// are new already or not.
func TestTrafficSpeed(t *testing.T) {
	const a, subnet, behind = "10.0.0.2", "10.9.0.0/24", "10.9.0.7"
	type step struct {
		peers []network.Peer
		id    string // which has the number
	}
	for _, tt := range []struct {
		name  string
		steps []step
	}{
		{"the old one first in the list", []step{
			{[]network.Peer{peerAddr("1", a)}, "1"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("2", a)}, "2"},
		}},
		{"the new one first in the list", []step{
			{[]network.Peer{peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "1"},
			{[]network.Peer{peerAddr("1", a)}, "1"},
		}},
		{"the address comes later", []step{
			{[]network.Peer{peerAddr("1", a)}, "1"},
			{[]network.Peer{peerAddr("1", a), noAddr("2")}, "1"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("2", a)}, "2"},
		}},
		{"the address comes later, both were there from the start", []step{
			{[]network.Peer{noAddr("1"), peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "1"},
			{[]network.Peer{peerAddr("1", a)}, "1"},
		}},
		{"three at once", []step{
			{[]network.Peer{peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("2", a), peerAddr("3", a)}, "3"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a), peerAddr("3", a)}, "1"},
			{[]network.Peer{peerAddr("1", a), peerAddr("3", a)}, "1"},
			{[]network.Peer{peerAddr("3", a)}, "3"},
		}},
		{"the old one comes back", []step{
			{[]network.Peer{peerAddr("1", a)}, "1"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("2", a)}, "2"},
		}},
		{"the new one goes and comes back", []step{
			{[]network.Peer{peerAddr("1", a)}, "1"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "2"},
			{[]network.Peer{peerAddr("1", a)}, "1"},
			{[]network.Peer{peerAddr("1", a), peerAddr("2", a)}, "2"},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(file(open(et("lab"))))
				sent, received := 0, 0
				check := func(what string, id string) {
					t.Helper()
					h.checkTraffic(what, "lab", carried(sent, received), map[string]ipc.Bytes{id: carried(sent, received)})
				}
				carry := func() {
					dev.send(t, a, 2)
					h.sender("lab").receive([][]byte{append(make([]byte, network.ReceiveHeadroom), udp(a, "10.0.0.1")...)}, network.ReceiveHeadroom)
					dev.received(t)
					sent, received = sent+2, received+1
				}
				for i, s := range tt.steps {
					h.net("lab").SetStatus(withPeers("10.0.0.1", s.peers...))
					if i > 0 {
						check(fmt.Sprintf("step %d, before anything", i), s.id)
						carry()
						check(fmt.Sprintf("step %d, with the old tables", i), s.id)
					}
					settle()
					carry()
					check(fmt.Sprintf("step %d", i), s.id)
				}
			})
		})
	}

	// Here the new ID has a number of its own before it has an address, so this
	// must not jump, and what the device carried before is lost.
	t.Run("the address comes later, after traffic to a subnet", func(t *testing.T) {
		forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
			h.start(file(et("lab")))
			set := func(peers ...network.Peer) { h.net("lab").SetStatus(withPeers("10.0.0.1", peers...)) }
			set(peerAddr("1", a, subnet))
			settle()
			dev.send(t, a, 7)
			dev.send(t, behind, 7)
			h.checkTraffic("the old one", "lab", carried(14, 0), map[string]ipc.Bytes{"1": carried(14, 0)})
			set(noAddr("2", subnet), peerAddr("1", a, subnet))
			settle()
			dev.send(t, a, 1)
			dev.send(t, behind, 2)
			h.checkTraffic("both", "lab", carried(17, 0), map[string]ipc.Bytes{"1": carried(15, 0), "2": carried(2, 0)})
			set(peerAddr("2", a, subnet), peerAddr("1", a, subnet))
			h.checkTraffic("the address is there", "lab", carried(17, 0), map[string]ipc.Bytes{"2": carried(2, 0)})
			dev.send(t, a, 1)
			dev.send(t, behind, 1)
			h.checkTraffic("with the old tables", "lab", carried(19, 0), map[string]ipc.Bytes{"2": carried(4, 0)})
			settle()
			dev.send(t, a, 1)
			dev.send(t, behind, 1)
			h.checkTraffic("with new tables", "lab", carried(21, 0), map[string]ipc.Bytes{"2": carried(6, 0)})
			set(peerAddr("2", a, subnet))
			settle()
			dev.send(t, a, 1)
			dev.send(t, behind, 1)
			h.checkTraffic("only the new one", "lab", carried(23, 0), map[string]ipc.Bytes{"2": carried(8, 0)})
			// The same again, without traffic before the address.
			set(noAddr("3", subnet), peerAddr("2", a, subnet))
			settle()
			set(peerAddr("3", a, subnet), peerAddr("2", a, subnet))
			h.checkTraffic("another one", "lab", carried(23, 0), map[string]ipc.Bytes{"3": carried(8, 0)})
			dev.send(t, a, 1)
			dev.send(t, behind, 1)
			h.checkTraffic("another one, with the old tables", "lab", carried(25, 0), map[string]ipc.Bytes{"3": carried(10, 0)})
		})
	})
}

// TestTrafficNeverJumps has devices come, go, restart and move at random. No
// number may go up by more than what the network has carried since.
func TestTrafficNeverJumps(t *testing.T) {
	for seed := range uint64(10000) {
		rnd := rand.New(rand.NewPCG(seed, 0))
		tr := newTraffic()
		var tables []*router.Bytes // where the data plane counts
		var total uint64
		carry := func() (n uint64) {
			for _, b := range tables {
				size := rnd.Uint64N(3) * 100
				b.Sent.Add(size)
				n += size
			}
			total += n
			return n
		}
		last := make(map[string]ipc.Bytes)
		var history []string
		for range 12 {
			var peers []network.Peer
			for id := range 5 {
				switch at := rnd.IntN(8); {
				case at < 3:
					peers = append(peers, peerAddr(fmt.Sprint(id), fmt.Sprint("10.0.0.", at)))
				case at == 3:
					peers = append(peers, noAddr(fmt.Sprint(id)))
				}
			}
			since := carry()
			tr.setPeers(network.KindEasyTier, peers)
			since += carry() // still with the old tables
			now := tr.byID(peers)
			line := ""
			for _, p := range peers {
				line += fmt.Sprintf(" %s%v:%d", p.ID, p.Addrs, now[p.ID].Sent)
			}
			history = append(history, line)
			var sum uint64
			for id, b := range now {
				sum += b.Sent
				if was, ok := last[id]; ok && b.Sent > was.Sent+since {
					t.Fatalf("seed %d: %s went from %d to %d, but the network carried only %d: %q", seed, id, was.Sent, b.Sent, since, history)
				}
			}
			if sum > total {
				t.Fatalf("seed %d: the devices carried %d, but all of it only %d: %q", seed, sum, total, history)
			}
			last = now
			if rnd.IntN(3) > 0 {
				tables = nil
				for _, p := range peers {
					tables = append(tables, tr.ids[p.ID].device.counter)
				}
			}
		}
	}
}

// TestTrafficGone checks what is kept of devices that have left.
func TestTrafficGone(t *testing.T) {
	tr := newTraffic()
	set := func(peers ...network.Peer) { tr.setPeers(network.KindEasyTier, peers) }
	one := func(i int) network.Peer {
		return peerAddr(fmt.Sprint(i), netip.AddrFrom4([4]byte{10, 0, byte(i >> 8), byte(i)}).String())
	}
	// Device i carries i bytes, while all with even numbers are there too.
	const count = 3 * maxGone
	for i := 1; i <= count; i++ {
		set(one(i), one(0))
		tr.ids[fmt.Sprint(i)].device.counter.Received.Add(uint64(i))
		if n := len(tr.ids); n > maxGone+3 {
			t.Fatalf("%d devices are known after %d", n, i)
		}
	}
	set(one(0))
	known := func(i int) uint64 {
		if k := tr.ids[fmt.Sprint(i)]; k != nil {
			return k.device.bytes().Received
		}
		return 0
	}
	for i := 1; i <= count; i++ {
		want := uint64(0)
		if i > count-maxGone {
			want = uint64(i)
		}
		if got := known(i); got != want {
			t.Fatalf("%d has %d bytes, want %d", i, got, want)
		}
	}
	// Those that carried nothing do not push out others, nor do they stay.
	var idle []network.Peer
	for i := range 2 * maxGone {
		idle = append(idle, one(count+1+i))
	}
	set(idle...)
	set()
	if n := len(tr.ids); n != maxGone {
		t.Errorf("%d devices are known, want %d", n, maxGone)
	}
	// One comes back.
	set(one(count - maxGone + 1))
	tr.ids[fmt.Sprint(count-maxGone+1)].device.counter.Received.Add(1)
	for i := range 10 {
		set(one(count + 1 + i))
	}
	if got := known(count - maxGone + 1); got != count-maxGone+2 {
		t.Errorf("the one that was back has %d bytes", got)
	}
}

// minuteClock runs f with a harness whose clock for the traffic is ahead by
// what ahead adds up to, like the wall clock after the device has slept or the
// clock was set. The regular checks are at 17 and 47 seconds past the minute,
// so that they do not stand in for the timer at the start of it.
func minuteClock(t *testing.T, f func(t *testing.T, h *harness, dev *fakeTUN, ahead func(time.Duration), at func(clock string))) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(17 * time.Second)
		dev := newFakeTUN()
		h := newHarnessWith(t, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
		var mu sync.Mutex
		var offset time.Duration
		now := func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return time.Now().Add(offset)
		}
		h.c.trafficClock.mu.Lock()
		h.c.trafficClock.now = now
		h.c.trafficClock.mu.Unlock()
		h.start(file(open(ts("home"))))
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		dev.received(t)
		settle()
		f(t, h, dev, func(d time.Duration) {
			mu.Lock()
			defer mu.Unlock()
			offset += d
		}, func(clock string) { // waits until then on the first day
			t.Helper()
			until, err := time.Parse(time.DateTime, "2000-01-01 "+clock)
			if err != nil {
				t.Fatal(err)
			}
			d := until.Sub(now())
			if d < 0 {
				t.Fatalf("it is after %s", clock)
			}
			time.Sleep(d)
			synctest.Wait()
		})
	})
}

// checkMinutes checks how many packets were sent in which minutes of the last
// hour, which ends in the minute last.
func (h *harness) checkMinutes(what, last string, want map[string]int) {
	h.t.Helper()
	got := h.c.Traffic()
	if clock := got.Minute.UTC().Format(time.TimeOnly); clock != last+":00" {
		h.t.Errorf("%s: the last minute began at %s, want %s", what, clock, last)
	}
	sent := make(map[string]int)
	for i, m := range got.Networks[0].Minutes {
		if m != (ipc.Bytes{}) {
			at := got.Minute.Add(time.Duration(i-ipc.TrafficMinutes+1) * time.Minute)
			sent[at.UTC().Format("15:04")] = int(m.Sent / carried(1, 0).Sent)
		}
	}
	if !maps.Equal(sent, want) {
		h.t.Errorf("%s: packets by minute %v, want %v", what, sent, want)
	}
}

// TestTrafficMinutes checks which minute packets count for if nobody asks
// until later.
func TestTrafficMinutes(t *testing.T) {
	const db = "100.64.0.1"
	t.Run("minutes", func(t *testing.T) {
		minuteClock(t, func(t *testing.T, h *harness, dev *fakeTUN, _ func(time.Duration), at func(string)) {
			h.checkMinutes("at first", "00:00", map[string]int{})
			at("00:00:50")
			dev.send(t, db, 1)
			at("00:00:59")
			dev.send(t, db, 1)
			at("00:01:00")
			dev.send(t, db, 3)
			at("00:01:14")
			h.checkMinutes("after a minute", "00:01", map[string]int{"00:00": 2, "00:01": 3})
			at("00:01:59")
			dev.send(t, db, 4)
			at("00:04:59")
			dev.send(t, db, 5)
			at("00:05:01")
			dev.send(t, db, 6)
			at("00:05:02")
			want := map[string]int{"00:00": 2, "00:01": 7, "00:04": 5, "00:05": 6}
			h.checkMinutes("after some more", "00:05", want)

			// Everything goes after an hour, one minute after the other.
			at("00:59:59")
			h.checkMinutes("just before an hour", "00:59", want)
			at("01:00:00")
			delete(want, "00:00")
			h.checkMinutes("after an hour", "01:00", want)
			at("01:03:59")
			delete(want, "00:01")
			h.checkMinutes("a bit later", "01:03", want)
			at("01:04:30")
			delete(want, "00:04")
			h.checkMinutes("even later", "01:04", want)
			at("01:05:30")
			h.checkMinutes("much later", "01:05", map[string]int{})
			if got := h.traffic("home").Total; got != carried(20, 0) {
				t.Errorf("the total is %v, want %v", got, carried(20, 0))
			}
		})
	})

	t.Run("full", func(t *testing.T) {
		minuteClock(t, func(t *testing.T, h *harness, dev *fakeTUN, _ func(time.Duration), at func(string)) {
			want := make(map[string]int)
			for i := range 75 {
				minute := fmt.Sprintf("%02d:%02d", i/60, i%60)
				at(minute + ":55")
				n := 1 + i%4
				dev.send(t, db, n)
				if i >= 15 {
					want[minute] = n
				}
				for range n { // room for more
					<-h.sender("home").sent
				}
			}
			h.checkMinutes("75 minutes", "01:14", want)
		})
	})

	t.Run("sleep", func(t *testing.T) {
		minuteClock(t, func(t *testing.T, h *harness, dev *fakeTUN, ahead func(time.Duration), at func(string)) {
			sleep := func(d time.Duration) {
				ahead(d)
				dev.set(func() { dev.slept = true })
				dev.signal()
				synctest.Wait()
			}
			at("00:05:20")
			dev.send(t, db, 1)
			elapsed := h.c.Traffic().Elapsed
			dev.send(t, db, 1)
			sleep(10*time.Minute + 25*time.Second)
			dev.send(t, db, 3) // at 00:15:45
			at("00:15:55")
			dev.send(t, db, 1)
			// The timer has to fire earlier than if there had been no sleep, and
			// before the next regular check.
			at("00:16:05")
			dev.send(t, db, 5)
			at("00:16:30")
			want := map[string]int{"00:05": 2, "00:15": 4, "00:16": 5}
			h.checkMinutes("after a nap", "00:16", want)
			if got := h.c.Traffic().Elapsed - elapsed; got != 45*time.Second {
				t.Errorf("%v have passed without the sleep, want 45s", got)
			}

			sleep(20 * time.Second) // in the same minute
			dev.send(t, db, 1)
			want["00:16"]++
			h.checkMinutes("after a moment", "00:16", want)

			sleep(8 * time.Hour)
			h.checkMinutes("after eight hours", "08:16", map[string]int{})
			dev.send(t, db, 6)
			at("08:17:10")
			h.checkMinutes("then", "08:17", map[string]int{"08:16": 6})
			if got := h.traffic("home").Total; got != carried(18, 0) {
				t.Errorf("the total is %v, want %v", got, carried(18, 0))
			}
		})
	})

	t.Run("clock set", func(t *testing.T) {
		minuteClock(t, func(t *testing.T, h *harness, dev *fakeTUN, ahead func(time.Duration), at func(string)) {
			at("02:10:10")
			dev.send(t, db, 1)
			at("02:11:10")
			dev.send(t, db, 2)
			at("02:13:10")
			dev.send(t, db, 3)
			ahead(-30 * time.Second) // 02:12:40
			h.checkMinutes("a bit back", "02:12", map[string]int{"02:09": 1, "02:10": 2, "02:12": 3})
			dev.send(t, db, 1)
			at("02:13:10")
			dev.send(t, db, 1)
			h.checkMinutes("then", "02:13", map[string]int{"02:09": 1, "02:10": 2, "02:12": 4, "02:13": 1})
			ahead(-2 * time.Hour)
			at("00:14:10")
			h.checkMinutes("far back", "00:14", map[string]int{"00:09": 1, "00:10": 2, "00:12": 4, "00:13": 1})
			ahead(3 * time.Minute)
			dev.send(t, db, 5)
			at("00:18:10")
			h.checkMinutes("ahead", "00:18", map[string]int{"00:09": 1, "00:10": 2, "00:12": 4, "00:13": 1, "00:14": 5})
			ahead(-40 * 365 * 24 * time.Hour)
			h.c.Traffic()
			ahead(200 * 365 * 24 * time.Hour)
			dev.send(t, db, 1)
			for _, m := range h.c.Traffic().Networks[0].Minutes {
				if m != (ipc.Bytes{}) {
					t.Errorf("after centuries, a minute has %v", m)
				}
			}
			if got := h.traffic("home").Total; got != carried(14, 0) {
				t.Errorf("the total is %v, want %v", got, carried(14, 0))
			}
		})
	})
}

// TestTrafficTimer checks that nothing runs more often than once per minute if
// nobody asks, and nothing at all after Close.
func TestTrafficTimer(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		var at []string
		h.c.trafficClock.mu.Lock()
		h.c.trafficClock.now = func() time.Time { // called with mu held
			at = append(at, time.Since(h.c.startedAt).String())
			return time.Now()
		}
		h.c.trafficClock.mu.Unlock()
		take := func() []string {
			synctest.Wait()
			h.c.trafficClock.mu.Lock()
			defer h.c.trafficClock.mu.Unlock()
			taken := at
			at = nil
			return taken
		}
		h.start(file()) // no networks, so the regular checks do not ask either
		time.Sleep(3*time.Minute + 20*time.Second)
		if got, want := take(), []string{"1m0s", "2m0s", "3m0s"}; !slices.Equal(got, want) {
			t.Errorf("the clock was read at %q, want %q", got, want)
		}
		h.c.Traffic()
		time.Sleep(time.Minute)
		if got, want := take(), []string{"3m20s", "4m0s"}; !slices.Equal(got, want) {
			t.Errorf("after a client asked, the clock was read at %q, want %q", got, want)
		}
		if err := h.c.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		take()
		time.Sleep(5 * time.Minute)
		if got := take(); got != nil {
			t.Errorf("after Close, the clock was read at %q", got)
		}
		if got := h.c.Traffic(); got.Networks != nil {
			t.Errorf("after Close, there is traffic: %+v", got)
		}
		time.Sleep(5 * time.Minute)
		if got := take(); len(got) != 1 {
			t.Errorf("after Close and Traffic, the clock was read at %q", got)
		}
	})
}

// TestConcurrentTraffic has two networks with traffic in both directions, while
// devices come and go, one restarts with other IDs, and a client asks all the
// time. It runs in real time.
func TestConcurrentTraffic(t *testing.T) {
	dev := newFakeTUN()
	h := newHarnessWith(t, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
	h.start(file(open(ts("home")), open(et("lab"))))
	stay := map[string][]network.Peer{
		"home": {peerAddr("db", "100.64.0.2"), peerAddr("nas", "100.64.0.3", "10.1.0.0/24")},
		"lab":  {peerAddr("web", "10.0.0.3", "10.1.0.0/24")},
	}
	set := func(i int) {
		guest := peerAddr("guest", "10.1.0.50")
		home, lab := stay["home"], append(slices.Clone(stay["lab"]), peerAddr(fmt.Sprint("run-", i/2), "10.0.0.2"))
		if i%2 == 1 {
			home = append(slices.Clone(home), guest)
			lab = append(lab, peerAddr(fmt.Sprint("run-", i/2+1), "10.0.0.2"))
		}
		h.net("home").SetStatus(withPeers("100.64.0.9", home...))
		h.net("lab").SetStatus(withPeers("10.0.0.1", lab...))
	}
	set(0)
	routed := func(a string) func() bool {
		return func() bool { return h.c.fwd.routedToTUN(netip.MustParseAddr(a)) }
	}
	waitUntil(t, "the tables", func() bool {
		places, _ := h.c.Resolve(t.Context(), "10.1.0.7")
		return routed("100.64.0.2")() && routed("10.0.0.2")() && len(places) == 2
	})
	places, _ := h.c.Resolve(t.Context(), "10.1.0.7")
	labSubnet := places[1].Local.String()

	var background, traffic sync.WaitGroup
	stop := make(chan struct{})
	background.Go(func() {
		for {
			if _, err := dev.Receive(context.Background()); err != nil {
				return
			}
		}
	})
	background.Go(func() {
		for i := 1; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(coalesceDelay / 3):
				set(i)
			}
		}
	})
	background.Go(func() {
		last := make(map[string]ipc.Bytes)
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
			}
			for _, n := range h.c.Traffic().Networks {
				var peers ipc.Bytes
				for _, b := range n.Peers {
					peers = add(peers, b)
				}
				if peers.Sent > n.Total.Sent || peers.Received > n.Total.Received {
					t.Errorf("the devices in %s carried %v, but all of it only %v", n.Name, peers, n.Total)
				}
				if was := last[n.Name]; n.Total.Sent < was.Sent || n.Total.Received < was.Received {
					t.Errorf("%s carried %v after %v", n.Name, n.Total, was)
				}
				last[n.Name] = n.Total
			}
		}
	})
	for _, name := range []string{"home", "lab"} {
		n := h.sender(name)
		background.Go(func() {
			for {
				select {
				case <-n.sent:
				case <-stop:
					return
				}
			}
		})
	}

	const rounds, senders = 60, 4
	want := map[string]map[string]ipc.Bytes{"home": {}, "lab": {}}
	flows := []struct{ network, id, self, remote, local string }{
		{"home", "db", "100.64.0.9", "100.64.0.2", "100.64.0.2"},
		{"home", "nas", "100.64.0.9", "100.64.0.3", "100.64.0.3"},
		{"home", "nas", "100.64.0.9", "10.1.0.7", "10.1.0.7"},
		{"lab", "run", "10.0.0.1", "10.0.0.2", "10.0.0.2"},
		{"lab", "web", "10.0.0.1", "10.0.0.3", "10.0.0.3"},
		{"lab", "web", "10.0.0.1", "10.1.0.7", labSubnet},
	}
	for _, f := range flows {
		want[f.network][f.id] = add(want[f.network][f.id], carried(rounds, senders*rounds*2))
	}
	for range senders {
		for _, f := range flows {
			receive := h.sender(f.network).receive
			traffic.Go(func() {
				for range rounds {
					var bufs [][]byte
					for range 2 {
						bufs = append(bufs, append(make([]byte, network.ReceiveHeadroom), udp(f.remote, f.self)...))
					}
					receive(bufs, network.ReceiveHeadroom)
					time.Sleep(10 * time.Millisecond)
				}
			})
		}
	}
	traffic.Go(func() {
		for range rounds {
			for _, f := range flows {
				dev.inject(t, udp("198.19.0.1", f.local))
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	traffic.Wait()
	total := map[string]ipc.Bytes{}
	for name, peers := range want {
		for _, b := range peers {
			total[name] = add(total[name], b)
		}
	}
	waitUntil(t, "the last packet", func() bool {
		return h.traffic("home").Total == total["home"] && h.traffic("lab").Total == total["lab"]
	})
	close(stop)
	for _, name := range []string{"home", "lab"} {
		got := h.traffic(name)
		peers := make(map[string]ipc.Bytes)
		for id, b := range got.Peers {
			if len(id) > 4 && id[:4] == "run-" {
				id = "run"
			}
			peers[id] = b
		}
		if !reflect.DeepEqual(peers, want[name]) {
			t.Errorf("%s: the devices carried %v, want %v", name, peers, want[name])
		}
	}
	h.c.Close(context.Background())
	background.Wait()
}
