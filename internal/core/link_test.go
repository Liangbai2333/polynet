package core

import (
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

// in returns s in another state, with everything else as before.
func in(state network.State, s network.Status) network.Status {
	s.State = state
	return s
}

// TestLink checks when a network counts as having lost its connection.
func TestLink(t *testing.T) {
	const (
		starting   = network.Starting
		connecting = network.Connecting
		connected  = network.Connected
	)
	for _, tt := range []struct {
		name   string
		states []network.State // one per second
		want   int             // the second in which it lost the connection, -1 if it did not
	}{
		{"never connected", []network.State{starting, connecting, connecting}, -1},
		{"connected", []network.State{connecting, connected, connected}, -1},
		{"lost", []network.State{connected, connecting}, 1},
		{"still lost", []network.State{connected, connecting, connecting, connecting}, 1},
		{"back", []network.State{connected, connecting, connected}, -1},
		{"lost again", []network.State{connected, connecting, connecting, connected, connecting, connecting}, 4},
		{"login expired", []network.State{connected, network.NeedsLogin}, -1},
		{"login expired after that", []network.State{connected, connecting, network.NeedsLogin}, -1},
		{"logged in again", []network.State{connected, connecting, network.NeedsLogin, connecting}, -1},
		{"failed after that", []network.State{connected, connecting, network.Failed}, -1},
		{"stopped after that", []network.State{connected, connecting, network.Stopped}, -1},
		{"started again", []network.State{connected, starting, connecting}, -1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var l link
				var got network.Status
				var lost time.Time
				began := time.Now()
				for i, state := range tt.states {
					time.Sleep(time.Until(began.Add(time.Duration(i) * time.Second)))
					got, lost = l.look(func() network.Status { return network.Status{State: state, LoginURL: "x"} })
				}
				var want time.Time
				if tt.want >= 0 {
					want = began.Add(time.Duration(tt.want) * time.Second)
				}
				if !lost.Equal(want) {
					t.Errorf("lost at %v, want %v", lost, want)
				}
				if got.State != tt.states[len(tt.states)-1] || got.LoginURL != "x" {
					t.Errorf("status %+v is not the last one", got)
				}
			})
		})
	}
}

// TestHostsKept checks the names in a network that loses its connection. Its
// hosts are still there for 30 seconds, until exactly then and without any
// other change. The domains of its resolver go at once.
func TestHostsKept(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), ts("b")))
		a := named("100.64.0.9", "100.64.0.1", "a-net.ts.net", "corp.example.com")
		a.Self.Name = "laptop"
		h.sender("a").resolve = always("100.64.0.1")
		h.net("a").SetStatus(a)
		h.net("b").SetStatus(named("100.64.0.8", "100.64.0.2"))
		check := func(what string, pairs ...[2]string) {
			t.Helper()
			for _, p := range pairs {
				if got := dev.ask(p[0]); got != p[1] {
					t.Errorf("%s: the answer for %s is %q, want %q", what, p[0], got, p[1])
				}
			}
		}
		hosts := [][2]string{{"db.a", "100.64.0.1"}, {"laptop.a", "198.19.0.1"}, {"nobody.a", "RCodeNameError"}, {"db.b", "100.64.0.2"}}
		// Ten seconds after a check. Only the network changes from here on.
		time.Sleep(checkInterval + 10*time.Second)
		check("connected", hosts...)
		dev.takeCalls()
		dev.takeSyncs()

		began := time.Now()
		h.net("a").SetStatus(in(network.Connecting, a))
		settle()
		check("at once", hosts...)
		check("at once", [2]string{"db.a-net.ts.net", "RCodeServerFailure"}, [2]string{"www.corp.example.com", "RCodeServerFailure"})
		h.checkDomains("a", "b")
		if got, err := h.c.Resolve(t.Context(), "db.a"); err != nil || len(got) != 1 || got[0].Local != netip.MustParseAddr("100.64.0.1") {
			t.Errorf("Resolve(db.a) = %v, %v", got, err)
		}
		time.Sleep(29*time.Second - coalesceDelay)
		check("after 29 seconds", hosts...)
		time.Sleep(2 * time.Second)
		check("after 31 seconds", [2]string{"db.a", "RCodeServerFailure"}, [2]string{"laptop.a", "RCodeServerFailure"},
			[2]string{"nobody.a", "RCodeServerFailure"}, [2]string{"db.b", "100.64.0.2"})
		if _, err := h.c.Resolve(t.Context(), "db.a"); err == nil {
			t.Error("Resolve(db.a) knows it after 31 seconds")
		}

		// The names that were asked for are the same at first, so the system
		// keeps them. It must forget them in the end.
		dev.checkCalls(t, "until then", began, "100ms sync a b", "20s sync a b", "30s flush")
		var at []time.Duration
		for _, s := range dev.takeSyncs() {
			at = append(at, s.at.Sub(began))
			if !slices.Equal(s.want, prefixes("100.64.0.1/32", "100.64.0.2/32")) {
				t.Errorf("routes %v: the network's own must stay", s.want)
			}
		}
		if want := []time.Duration{100 * time.Millisecond, 20 * time.Second, 30 * time.Second}; !slices.Equal(at, want) {
			t.Errorf("computed after %v, want %v", at, want)
		}
		time.Sleep(2 * checkInterval)
		if n := len(dev.takeSyncs()); n != 2 {
			t.Errorf("computed %d times in the next minute, want twice", n)
		}
	})
}

// TestHostsKeptAgain checks a network that comes and goes. The 30 seconds
// start again whenever it was connected, however short that was, and the
// system's cache stays.
func TestHostsKeptAgain(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), et("lab")))
		status := map[string]network.Status{"a": named("100.64.0.9", "100.64.0.1"), "lab": named("10.0.0.1", "10.0.0.2")}
		want := map[string]string{"a": "100.64.0.1", "lab": "10.0.0.2"}
		for name, s := range status {
			h.net(name).SetStatus(s)
		}
		time.Sleep(10 * time.Second)
		check := func(what string, networks ...string) {
			t.Helper()
			for name, addr := range want {
				if !slices.Contains(networks, name) {
					addr = "RCodeServerFailure"
				}
				if got := dev.ask("db." + name); got != addr {
					t.Errorf("%s: db.%s is %q, want %q", what, name, got, addr)
				}
			}
		}
		check("connected", "a", "lab")
		dev.takeCalls()
		flushes := func() (n int) {
			for _, c := range dev.takeCalls() {
				if c.what == "flush" {
					n++
				}
			}
			return n
		}

		// Less than coalesceDelay, so that the forwarder does not see it.
		blip := func(name string) {
			h.net(name).SetStatus(status[name])
			synctest.Wait()
			time.Sleep(coalesceDelay / 10)
			h.net(name).SetStatus(in(network.Connecting, status[name]))
		}
		h.net("a").SetStatus(in(network.Connecting, status["a"]))
		h.net("lab").SetStatus(in(network.Connecting, status["lab"]))
		for range 5 {
			time.Sleep(25 * time.Second)
			check("connecting", "a", "lab")
			blip("a")
			blip("lab")
		}
		time.Sleep(10 * time.Second)
		check("ten seconds after the last time", "a", "lab")
		blip("lab")
		time.Sleep(19 * time.Second)
		check("29 seconds after a's last time", "a", "lab")
		if n := flushes(); n != 0 {
			t.Errorf("the system's cache was emptied %d times", n)
		}
		time.Sleep(2 * time.Second)
		check("31 seconds after a's last time", "lab")
		time.Sleep(7 * time.Second)
		check("28 seconds after lab's last time", "lab")
		h.net("lab").SetStatus(status["lab"])
		time.Sleep(time.Minute)
		check("lab is back", "lab")
		if n := flushes(); n != 1 {
			t.Errorf("the system's cache was emptied %d times, want once for db.a", n)
		}
	})
}

// TestHostsKeptWithNewPeers checks that what is answered while a network
// connects again is what it knows now, not what it knew before.
func TestHostsKeptWithNewPeers(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		time.Sleep(10 * time.Second)
		dev.checkAnswer(t, "db.a", "100.64.0.1")
		dev.checkAnswer(t, "nas.a", "RCodeNameError")
		began := time.Now()
		dev.takeCalls()
		h.net("a").SetStatus(in(network.Connecting, named("100.64.0.9", "100.64.0.1")))
		time.Sleep(5 * time.Second)
		dev.checkCalls(t, "the same peers", began)

		s := in(network.Connecting, named("100.64.0.9", "100.64.0.4"))
		s.Peers = append(s.Peers, network.Peer{ID: "nas", Name: "nas", Addrs: []netip.Addr{netip.MustParseAddr("100.64.0.5")}})
		h.net("a").SetStatus(s)
		settle()
		dev.checkAnswer(t, "db.a", "100.64.0.4")
		dev.checkAnswer(t, "nas.a", "100.64.0.5")
		dev.checkCalls(t, "other peers", began, "5.1s flush")
		time.Sleep(24 * time.Second) // this is no new connection
		dev.checkAnswer(t, "db.a", "100.64.0.4")
		time.Sleep(time.Second)
		dev.checkAnswer(t, "db.a", "RCodeServerFailure")
	})
}

// TestHostsNotKept checks the cases in which the names of a network that was
// connected are not answered any more at once.
func TestHostsNotKept(t *testing.T) {
	a := named("100.64.0.9", "100.64.0.1")
	for name, tt := range map[string]struct {
		do   func(h *harness)
		want string
	}{
		"connecting, which is not one of them": {func(h *harness) { h.net("a").SetStatus(in(network.Connecting, a)) }, "100.64.0.1"},
		"needs login":                          {func(h *harness) { h.net("a").SetStatus(in(network.NeedsLogin, a)) }, "RCodeServerFailure"},
		"failed":                               {func(h *harness) { h.net("a").SetStatus(in(network.Failed, a)) }, "RCodeServerFailure"},
		"stopped":                              {func(h *harness) { h.net("a").SetStatus(in(network.Stopped, a)) }, "RCodeServerFailure"},
		"starting":                             {func(h *harness) { h.net("a").SetStatus(in(network.Starting, a)) }, "RCodeServerFailure"},
		"failed while connecting": {func(h *harness) {
			h.net("a").SetStatus(in(network.Connecting, a))
			settle()
			h.net("a").SetStatus(in(network.Failed, a))
		}, "RCodeServerFailure"},
		"logged in again": {func(h *harness) {
			h.net("a").SetStatus(in(network.NeedsLogin, a))
			settle()
			h.net("a").SetStatus(in(network.Connecting, a))
		}, "RCodeServerFailure"},
		"another instance": {func(h *harness) {
			old := h.net("a")
			h.reload(file(tsHost("a", "renamed")))
			if h.net("a") == old {
				h.t.Error("a did not restart")
			}
			h.net("a").SetStatus(in(network.Connecting, a))
		}, "RCodeServerFailure"},
		"not in the configuration": {func(h *harness) { h.reload(file(ts("b"))) }, "RCodeRefused"},
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(file(ts("a")))
				h.net("a").SetStatus(a)
				settle()
				dev.checkAnswer(t, "db.a", "100.64.0.1")
				tt.do(h)
				settle()
				dev.checkAnswer(t, "db.a", tt.want)
			})
		})
	}
}

// TestHostsKeptWithSwitch checks that switching inbound connections, which
// replaces the entry of the network but not the network, changes nothing.
func TestHostsKeptWithSwitch(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		a := named("100.64.0.9", "100.64.0.1")
		h.net("a").SetStatus(a)
		settle()
		h.setInbound("a", true)
		h.net("a").SetStatus(in(network.Connecting, a))
		settle()
		h.setInbound("a", false)
		time.Sleep(20 * time.Second)
		dev.checkAnswer(t, "db.a", "100.64.0.1")
		time.Sleep(11 * time.Second)
		dev.checkAnswer(t, "db.a", "RCodeServerFailure")
	})
}

// TestLossSeenByForwarder checks that the names stay even if the forwarder is
// the first to see that the network is not connected any more, because it
// looks right after that.
func TestLossSeenByForwarder(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		a := named("100.64.0.9", "100.64.0.1")
		h.net("a").SetStatus(a)
		time.Sleep(10 * time.Second)
		dev.checkAnswer(t, "db.a", "100.64.0.1")
		dev.takeCalls()
		lose := func() { h.net("a").SetStatus(in(network.Connecting, a)) }
		h.sender("a").onStatus.Store(&lose)
		began := time.Now()
		dev.signal()
		synctest.Wait()
		dev.checkAnswer(t, "db.a", "100.64.0.1")
		time.Sleep(time.Second)
		dev.checkCalls(t, "after that", began, "0s sync a")
	})
}
