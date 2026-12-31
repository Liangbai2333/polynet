package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/networktest"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// open is a network in the configuration file, from ts or et, that lets
// connections in.
func open(network string) string {
	return strings.Replace(network, "{", `{"inbound": true, `, 1)
}

// knock returns what a device sends that this one did not ask for.
func knock(src, dst string) [][]byte {
	return [][]byte{udp(src, dst), tcp(src, dst, tcpSYN), ping(src, dst, icmpEcho)}
}

// switches returns what the log says about switching connections from peers
// on and off, like "home true", since the last call.
func (h *harness) switches() []string {
	var out []string
	for _, e := range h.log.Recent(10000)[h.logRead:] {
		h.logRead++
		if e.Message == "switched inbound connections" {
			out = append(out, e.Attrs["network"]+" "+e.Attrs["inbound"])
		}
	}
	return out
}

func (h *harness) checkSwitches(what string, want ...string) {
	h.t.Helper()
	if got := h.switches(); !slices.Equal(got, want) {
		h.t.Errorf("%s: the log says %q, want %q", what, got, want)
	}
}

// checkInbound checks which networks let connections in, according to Status.
func (h *harness) checkInbound(what string, want ...string) {
	h.t.Helper()
	var got []string
	for _, n := range h.c.Status().Networks {
		if n.Inbound {
			got = append(got, n.Name)
		}
	}
	if !slices.Equal(got, want) {
		h.t.Errorf("%s: %q let connections in according to the status, want %q", what, got, want)
	}
}

func (h *harness) setInbound(name string, inbound bool) {
	h.t.Helper()
	if err := h.c.SetInbound(h.t.Context(), name, inbound); err != nil {
		h.t.Fatal(err)
	}
}

// TestSwitchInbound switches each network in turn, with the API and with the
// file. It takes effect at once and for that network only, and leaves the
// networks, their counters and addresses, and what this device started alone.
func TestSwitchInbound(t *testing.T) {
	// All peers have the same address, so corp's and attic's have others here.
	all := []struct{ name, plain, self, peer string }{
		{"home", ts("home"), "100.64.0.9", "100.64.0.1"},
		{"lab", et("lab"), "10.0.0.1", "10.0.0.2"},
		{"corp", ts("corp"), "100.64.0.8", "100.64.0.1"},
		{"attic", et("attic"), "10.0.0.1", "10.0.0.2"},
	}
	fileWith := func(name string) string { // name is the open network, if any
		var nets []string
		for _, n := range all {
			if n.name == name {
				n.plain = open(n.plain)
			}
			nets = append(nets, n.plain)
		}
		return file(nets...)
	}
	for how, set := range map[string]func(h *harness, name string, inbound bool){
		"API": func(h *harness, name string, inbound bool) { h.setInbound(name, inbound) },
		"file": func(h *harness, name string, inbound bool) {
			if !inbound {
				name = ""
			}
			h.reload(fileWith(name))
		},
	} {
		t.Run(how, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(fileWith(""))
				senders := make(map[string]*sendNetwork)
				for _, n := range all {
					h.net(n.name).SetStatus(named(n.self, n.peer))
					senders[n.name] = h.sender(n.name)
				}
				settle()
				received, recorded := dev.received(t), h.recorded()
				local := func(name string) netip.Addr {
					for _, n := range h.c.Status().Networks {
						if n.Name == name {
							return n.LocalAddrs[n.Peers[0].ID][0]
						}
					}
					return netip.Addr{}
				}
				addrs := make(map[string]netip.Addr)
				for _, n := range all {
					addrs[n.name] = local(n.name)
				}
				dev.takeSyncs()
				h.takeEvents()
				h.checkSwitches("the start")
				changed, cancel := h.c.SubscribeStatus()
				defer cancel()

				dropped := make(map[string]uint64)
				// check has every network's peer knock. Only that of the open one
				// gets in.
				check := func(what, open string) {
					t.Helper()
					for _, n := range all {
						want := 3
						if n.name != open {
							want = 0
							dropped[n.name] += 3
						}
						checkDelivered(t, what+", from "+n.name, received, senders[n.name], want, knock(n.peer, n.self)...)
						checkDropped(t, h, n.name, map[string]uint64{"inbound": dropped[n.name]})
					}
				}
				check("at first", "")
				for i, n := range all {
					set(h, n.name, true)
					h.checkInbound("on", n.name)
					check(n.name+" on", n.name)
					if !pending(changed) {
						t.Errorf("no signal after switching %s on", n.name)
					}

					// This device asks from another port, and the peer answers
					// after connections are kept out again.
					from, to := netip.AddrPortFrom(testLocal, uint16(3000+i)), netip.AddrPortFrom(addrs[n.name], 2000)
					dev.inject(t, udpPorts(from, to))
					synctest.Wait()
					set(h, n.name, false)
					h.checkInbound("off")
					check(n.name+" off", "")
					answer := udpPorts(netip.AddrPortFrom(netip.MustParseAddr(n.peer), 2000), netip.AddrPortFrom(netip.MustParseAddr(n.self), from.Port()))
					checkDelivered(t, "an answer from "+n.name, received, senders[n.name], 1, answer)
					if !pending(changed) {
						t.Errorf("no signal after switching %s off", n.name)
					}
					set(h, n.name, false) // nothing to do
					h.checkSwitches(n.name, n.name+" true", n.name+" false")
				}

				settle()
				if e := h.takeEvents(); len(e) != 0 {
					t.Errorf("networks restarted: %q", e)
				}
				for _, n := range all {
					if h.sender(n.name) != senders[n.name] {
						t.Errorf("%s is another network now", n.name)
					}
					if got := local(n.name); got != addrs[n.name] {
						t.Errorf("%s's peer is at %v, was at %v", n.name, got, addrs[n.name])
					}
					dev.checkAnswer(t, "db."+n.name, addrs[n.name].String())
				}
				h.checkRecorded("after switching", recorded...)
				syncs := dev.takeSyncs()
				if want := prefixes("10.0.0.0/24", "100.64.0.1/32"); !slices.Equal(syncs[len(syncs)-1].want, want) {
					t.Errorf("routes %v, want %v", syncs[len(syncs)-1].want, want)
				}
				if s := h.c.Status().Networks[0].Packets; s.Received != 4 || s.Sent != 1 {
					t.Errorf("home's traffic %+v, want one packet sent, and one answer and three others received", s)
				}
			})
		})
	}
}

// TestInboundWithOtherChanges checks which networks a new file restarts, and
// that each of them has its setting from before its first packet on.
func TestInboundWithOtherChanges(t *testing.T) {
	for _, tt := range []struct {
		name     string
		old, new string
		events   []string
		created  map[string]bool // whether each new network lets connections in
		inbound  []string        // the networks that do, at the end
		switches []string
	}{
		{
			"at the start",
			"", file(ts("a"), open(et("b")), open(ts("c"))),
			[]string{"Start a", "Start b", "Start c"}, map[string]bool{"a": false, "b": true, "c": true}, []string{"b", "c"}, nil,
		},
		{
			"only inbound",
			file(ts("a"), open(et("b"))), file(open(ts("a")), et("b")),
			nil, nil, []string{"a"}, []string{"b false", "a true"},
		},
		{
			"written out",
			file(ts("a"), et("b")), strings.Replace(file(ts("a"), et("b")), "{", `{"operators": ["alice"], `, 1),
			nil, nil, nil, nil,
		},
		{
			"moved too",
			file(ts("a"), et("b")), file(et("b"), open(ts("a"))),
			nil, nil, []string{"a"}, []string{"a true"},
		},
		{
			"on with another setting",
			file(ts("a"), et("b")), file(open(tsHost("a", "x")), open(etIPv4("b", "10.0.0.2/24"))),
			[]string{"Close a", "Close b", "Start a", "Start b"}, map[string]bool{"a": true, "b": true}, []string{"a", "b"}, []string{"a true", "b true"},
		},
		{
			"off with another setting",
			file(open(ts("a")), open(et("b"))), file(tsHost("a", "x"), etIPv4("b", "10.0.0.2/24")),
			[]string{"Close a", "Close b", "Start a", "Start b"}, map[string]bool{"a": false, "b": false}, nil, []string{"a false", "b false"},
		},
		{
			"only another setting",
			file(open(ts("a")), et("b")), file(open(tsHost("a", "x")), et("b")),
			[]string{"Close a", "Start a"}, map[string]bool{"a": true}, []string{"a"}, nil,
		},
		{
			"another kind",
			file(open(ts("a"))), file(open(et("a"))),
			[]string{"Close a", "Start a"}, map[string]bool{"a": true}, []string{"a"}, nil,
		},
		{
			"removed and added",
			file(open(ts("a"))), file(open(ts("b"))),
			[]string{"Close a", "Start b"}, map[string]bool{"b": true}, []string{"b"}, nil,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				var created map[string]bool
				create := h.c.newNetwork
				h.c.newNetwork = func(n config.Network, port *router.Port) (network.Network, error) {
					port.WithInbound(func(open bool) { created[n.Name] = open })
					return create(n, port)
				}
				if tt.old != "" {
					created = make(map[string]bool)
					h.start(tt.old)
					h.takeEvents()
					h.switches()
				}
				created = make(map[string]bool)
				if tt.old == "" {
					h.start(tt.new)
				} else {
					h.reload(tt.new)
				}
				events := h.takeEvents()
				slices.Sort(events)
				if !slices.Equal(events, tt.events) {
					t.Errorf("events %q, want %q", events, tt.events)
				}
				if !maps.Equal(created, tt.created) {
					t.Errorf("created, and letting connections in: %v, want %v", created, tt.created)
				}
				h.checkInbound("then", tt.inbound...)
				h.checkSwitches("then", tt.switches...)

				// The packets agree.
				received := dev.received(t)
				for i, n := range h.c.Status().Networks {
					self, peer := fmt.Sprintf("100.64.%d.9", i), fmt.Sprintf("100.64.%d.1", i)
					if n.Kind == network.KindEasyTier {
						self, peer = n.Self.Addrs[0].String(), "10.0.0.7"
					}
					h.net(n.Name).SetStatus(joined(self, peer))
					settle()
					want := 0
					if n.Inbound {
						want = 3
					}
					checkDelivered(t, "from "+n.Name, received, h.sender(n.Name), want, knock(peer, self)...)
				}
			})
		})
	}
}

// TestInboundOffFirstOnLast checks that a network's connections are kept out
// before anything that can take long, stopping and starting networks, this one
// included, and let in only after it, when Status is about to show it.
func TestInboundOffFirstOnLast(t *testing.T) {
	opened, closed := file(open(ts("a")), open(et("b"))), file(ts("a"), open(et("b")))
	for name, tt := range map[string]struct {
		old, new, waits string // what the new file waits for
		on              bool   // whether the new file lets connections to a in
	}{
		"off, another network stops":       {opened, file(ts("a"), open(etIPv4("b", "10.0.0.2/24"))), "Close b", false},
		"off, another network starts":      {opened, file(ts("a"), open(et("b")), et("c")), "Start c", false},
		"off, another network is removed":  {opened, file(ts("a")), "Close b", false},
		"off, it restarts":                 {opened, file(tsHost("a", "x"), open(et("b"))), "Close a", false},
		"off, it is removed":               {opened, file(open(et("b"))), "Close a", false},
		"off, it is removed after another": {opened, file(open(etIPv4("b", "10.0.0.2/24"))), "Close b", false},
		"off, it is paused":                {opened, file(paused(open(ts("a"))), open(et("b"))), "Close a", false},
		"off, it is paused after another":  {opened, file(paused(open(ts("a"))), open(etIPv4("b", "10.0.0.2/24"))), "Close b", false},
		"off, it becomes another kind":     {opened, file(et("a"), open(et("b"))), "Close a", false},
		"on, another network stops":        {closed, file(open(ts("a")), open(etIPv4("b", "10.0.0.2/24"))), "Close b", true},
		"on, another network restarts":     {closed, file(open(ts("a")), open(etIPv4("b", "10.0.0.2/24"))), "Start b", true},
		"on, another network starts":       {closed, file(open(ts("a")), open(et("b")), et("c")), "Start c", true},
		"on, another network is removed":   {closed, file(open(ts("a"))), "Close b", true},
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				reloading, waiting, release := false, false, make(chan struct{})
				h.onMade = func(name string, n *networktest.Network) {
					n.OnCall(func(c networktest.Call) {
						if reloading && c.Method+" "+name == tt.waits {
							waiting = true
							<-release
						}
					})
				}
				h.start(tt.old)
				h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1"))
				settle()
				a, received := h.sender("a"), dev.received(t)
				before, after := 3, 0
				if tt.on {
					before, after = 0, 3
				}
				checkDelivered(t, "before", received, a, before, knock("100.64.0.1", "100.64.0.9")...)
				reloading = true

				done := make(chan struct{})
				go func() {
					defer close(done)
					h.reload(tt.new)
				}()
				synctest.Wait()
				if !waiting {
					t.Fatalf("nothing waits for %q", tt.waits)
				}
				// Not with deliver, which a network that is closing does not
				// return from.
				var bufs [][]byte
				for _, pkt := range knock("100.64.0.1", "100.64.0.9") {
					bufs = append(bufs, append(make([]byte, network.ReceiveHeadroom), pkt...))
				}
				a.receive(bufs, network.ReceiveHeadroom)
				checkNoPacket(t, "while the file is applied", received)
				close(release)
				<-done
				if n := h.c.Status().Networks[0]; tt.on && (n.Name != "a" || !n.Inbound) {
					t.Errorf("then: the status shows inbound = %v for %s", n.Inbound, n.Name)
				}
				checkDelivered(t, "then", received, a, after, knock("100.64.0.1", "100.64.0.9")...)
			})
		})
	}
}

// TestInboundOffWhileOtherStuck checks that connections are kept out at once
// although an earlier network, whose connections are kept out already, is stuck
// writing to the TUN, because no program takes the packets.
//
// It runs in real time, like TestCloseReleasesOperation.
func TestInboundOffWhileOtherStuck(t *testing.T) {
	dev := newFakeTUN()
	h := newHarnessWith(t, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
	h.start(file(ts("a"), open(et("b")), open(et("c"))))
	h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1"))
	h.net("b").SetStatus(joined("10.0.0.1", "10.0.0.2"))
	h.net("c").SetStatus(joined("10.0.0.1", "10.0.0.2"))
	waitUntil(t, "the routes", func() bool {
		syncs := dev.takeSyncs()
		return len(syncs) > 0 && len(syncs[len(syncs)-1].want) == 2
	})
	pkts := make([][]byte, 65) // one more than fits
	for i := range pkts {
		pkts[i] = tcp("100.64.0.1", "100.64.0.9", tcpACK)
	}
	go h.sender("a").deliver(pkts...)
	defer dev.received(t) // take the packets, so that the cleanup can close
	waitUntil(t, "a full TUN", func() bool { return h.c.Status().Networks[0].Packets.Received == 64 })

	for i, tt := range []struct {
		name string
		off  func() error
	}{
		{"b", func() error { return h.c.SetInbound(context.Background(), "b", false) }},
		{"c", func() error {
			h.write(file(ts("a"), et("b"), et("c")))
			return h.c.Reload(context.Background())
		}},
	} {
		done := make(chan error, 1)
		go func() {
			err := tt.off()
			// If these are not refused, they wait for the full TUN.
			h.sender(tt.name).deliver(knock("10.0.0.2", "10.0.0.1")...)
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: switching it off waits for a, or does not work", tt.name)
		}
		if tr := h.c.Status().Networks[1+i].Packets; tr.Received != 0 || tr.Dropped["inbound"] != 3 {
			t.Errorf("%s: its traffic is %+v, want three packets that were refused", tt.name, tr)
		}
	}
}

// TestInboundStays checks that the setting is the same after a restart of the
// daemon.
func TestInboundStays(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		h.start(file(ts("home"), open(et("lab"))))
		h.setInbound("home", true)
		h.setInbound("lab", false)
		h, dev := h.restart()
		h.start(readFile(t, h.paths.Config))
		h.checkInbound("after a restart", "home")
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2"))
		settle()
		received := dev.received(t)
		checkDelivered(t, "from home", received, h.sender("home"), 3, knock("100.64.0.1", "100.64.0.9")...)
		checkDelivered(t, "from lab", received, h.sender("lab"), 0, knock("10.0.0.2", "10.0.0.1")...)
	})
}

// TestInboundWithoutTUN checks that the setting can change although there are
// no packets to let in.
func TestInboundWithoutTUN(t *testing.T) {
	h := newHarness(t)
	h.mu.Lock()
	h.newErr["broken"] = errors.New("test failure")
	h.mu.Unlock()
	h.start(file(ts("home"), et("lab"), ts("broken")))
	h.takeEvents()
	for _, name := range []string{"home", "lab", "broken"} {
		h.setInbound(name, true)
		h.checkInbound("on", name)
		if cfg, err := config.Load(h.paths.Config); err != nil || !findNetwork(cfg, name).Inbound {
			t.Errorf("%s on: the file has %+v, %v", name, cfg, err)
		}
		h.reload(file(ts("home"), et("lab"), ts("broken")))
		h.checkInbound("off")
		h.checkSwitches(name, name+" true", name+" false")
	}
	if e := h.takeEvents(); len(e) != 0 {
		t.Errorf("networks restarted: %q", e)
	}
	if s := h.c.Status().Networks[2]; s.State != network.Failed || len(s.Problems) != 1 {
		t.Errorf("broken: %+v", s)
	}
}

// TestInboundFirewall checks that the system's firewall lets connections in as
// long as some network does, and is only told when that changes.
func TestInboundFirewall(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		check := func(what string, want ...bool) {
			t.Helper()
			settle()
			if got := dev.takeInbound(); !slices.Equal(got, want) {
				t.Errorf("%s: SetInbound with %v, want %v", what, got, want)
			}
		}
		h.start(file(ts("home"), et("lab")))
		check("the start")
		h.setInbound("home", true)
		check("home on", true)
		h.setInbound("lab", true)
		check("lab on too")
		h.setInbound("home", false)
		check("home off")
		time.Sleep(checkInterval)
		check("a check")
		h.setPaused("lab", true)
		check("lab paused", false)
		h.setPaused("lab", false)
		check("lab goes on", true)
		h.reload(file(ts("home")))
		check("lab removed", false)
		h.reload(file(open(ts("home"))))
		check("home on in the file", true)

		failed := problem.Problem{Code: problem.FirewallUpdateFailed, Params: map[string]string{"detail": "the firewall is off"}}
		dev.set(func() { dev.onInbound = func(bool) error { return errors.New("the firewall is off") } })
		h.checkProblems()
		h.setInbound("home", false)
		check("home off, which fails", false)
		h.checkProblems(failed)
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		check("a change that is not a check")
		time.Sleep(retryDelay)
		check("the first retry", false)
		h.setInbound("home", true)
		check("home on, which fails", true)
		h.checkProblems(failed)
		dev.set(func() { dev.onInbound = nil })
		time.Sleep(checkInterval)
		check("another retry", true)
		h.checkProblems()
		time.Sleep(checkInterval)
		check("another check")
	})
}

// TestSetInboundErrors checks that nothing changes if SetInbound fails.
func TestSetInboundErrors(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		content := file(open(ts("home")), et("lab"))
		h.start(content)
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		settle()
		h.takeEvents()
		if p := problemOf(t, h.c.SetInbound(t.Context(), "nowhere", true)); p.Code != problem.NetworkNotFound || p.Params[problem.ParamNetwork] != "nowhere" {
			t.Errorf("another name: %v", p)
		}
		h.write(strings.Replace(content, `"lab"`, `"com"`, 1))
		if p := problemOf(t, h.c.SetInbound(t.Context(), "home", false)); p.Code != problem.InvalidConfig || p.Params[problem.ParamField] != "networks[1].name" {
			t.Errorf("an invalid file: %v", p)
		}
		h.checkInbound("then", "home")
		h.checkSwitches("then")
		if e := h.takeEvents(); len(e) != 0 {
			t.Errorf("events %q", e)
		}
		checkDelivered(t, "from home", dev.received(t), h.sender("home"), 3, knock("100.64.0.1", "100.64.0.9")...)
	})
}

// TestStatusWhileSwitching reads the status while the setting changes, for the
// race detector.
func TestStatusWhileSwitching(t *testing.T) {
	h := newHarnessWith(t, Options{TUN: newFakeTUN(), LocalAddr: testLocal, FakeipRange: testFakeips})
	h.start(file(ts("home"), et("lab")))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if s := h.c.Status().Networks; s[1].Inbound {
				t.Error("lab lets connections in")
				return
			}
		}
	}()
	for i := range 20 {
		h.setInbound("home", i%2 == 0)
	}
	cancel()
	<-done
}
