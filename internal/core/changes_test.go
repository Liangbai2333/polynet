package core

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/networktest"
	"github.com/liangbai2333/polynet/internal/problem"
)

// This file tests what core does when the TUN reports changes in the system.

// heard returns what the latest network called name was told about changes in
// the system so far: "awake" or "slept" for each time.
func (h *harness) heard(name string) []string {
	h.t.Helper()
	return heard(h.net(name))
}

func heard(n *networktest.Network) []string {
	var out []string
	for _, c := range n.Calls() {
		switch {
		case c.Method != "SystemChanged":
		case c.Slept:
			out = append(out, "slept")
		default:
			out = append(out, "awake")
		}
	}
	return out
}

func (h *harness) checkHeard(what, name string, want ...string) {
	h.t.Helper()
	if got := h.heard(name); !slices.Equal(got, want) {
		h.t.Errorf("%s: %s heard %q, want %q", what, name, got, want)
	}
}

// startQuiet starts a tailnet and an EasyTier network, connects both and
// waits until nothing happens for a while, ten seconds after a check.
func (h *harness) startQuiet(dev *fakeTUN) {
	h.t.Helper()
	h.start(file(ts("a"), et("lab")))
	h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
	h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2", "10.0.0.3"))
	time.Sleep(checkInterval + 10*time.Second)
	dev.takeSyncs()
	dev.takeCalls()
}

// TestSignal checks what one signal causes: one check at once, and then one
// call to each network, which finds the new LAN and routes.
func TestSignal(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startQuiet(dev)
		lab := h.sender("lab")
		began := time.Now()
		var steps []string
		step := func(what string) {
			steps = append(steps, fmt.Sprintf("%v %s, lab owns 10.0.0.2: %v", time.Since(began), what, lab.owns(netip.MustParseAddr("10.0.0.2"))))
		}
		dev.set(func() {
			dev.lan = prefixes("10.0.0.0/25")
			dev.onSync = func(want []netip.Prefix) ([]problem.Problem, error) {
				step(fmt.Sprintf("routes %v", want))
				time.Sleep(time.Second)
				return nil, nil
			}
			dev.onSyncDNS = func(domains []string) ([]string, error) {
				step(fmt.Sprintf("domains %q", domains))
				time.Sleep(time.Second)
				return nil, nil
			}
		})
		for _, name := range []string{"a", "lab"} {
			h.net(name).OnCall(func(c networktest.Call) { step(fmt.Sprintf("%s to %s, slept: %v", c.Method, name, c.Slept)) })
		}
		dev.signal()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		for _, name := range []string{"a", "lab"} {
			h.net(name).OnCall(nil)
		}
		want := []string{
			`0s routes [10.0.0.128/25 100.64.0.1/32 198.19.0.0/18], lab owns 10.0.0.2: false`,
			`1s domains ["a" "lab"], lab owns 10.0.0.2: false`,
			`2s SystemChanged to a, slept: false, lab owns 10.0.0.2: false`,
			`2s SystemChanged to lab, slept: false, lab owns 10.0.0.2: false`,
		}
		if !slices.Equal(steps, want) {
			t.Errorf("steps\n%s\nwant\n%s", strings.Join(steps, "\n"), strings.Join(want, "\n"))
		}
	})
}

// TestSignalAmongOthers checks that one update does for a signal, a change in
// a network and a regular check that come at the same time, and that only the
// signal reaches the networks.
func TestSignalAmongOthers(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startQuiet(dev)
		change := func() { h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1")) }
		updates := func(what string, want ...time.Duration) {
			t.Helper()
			var got []time.Duration
			for _, s := range dev.takeSyncs() {
				got = append(got, s.at.Sub(h.c.startedAt))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: updates at %v, want %v", what, got, want)
			}
		}
		at := func(d time.Duration) { time.Sleep(time.Until(h.c.startedAt.Add(d))) }

		at(checkInterval*3 + time.Second)
		updates("regular checks", checkInterval*2, checkInterval*3)
		h.checkHeard("regular checks", "a")
		h.checkHeard("regular checks", "lab")

		// The signal cuts the wait for more changes short.
		at(100 * time.Second)
		change()
		synctest.Wait()
		time.Sleep(coalesceDelay / 2)
		dev.signal()
		time.Sleep(time.Second)
		updates("a signal after a change", 100*time.Second+coalesceDelay/2)
		h.checkHeard("a signal after a change", "a", "awake")

		// While an update takes long, everything comes at once. Go picks one
		// of them at random, so one time would not show much.
		want := []string{"awake"}
		for i := range 10 {
			began := time.Duration(i)*2*checkInterval + 110*time.Second
			at(began)
			dev.takeSyncs()
			dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
				dev.setSync(nil)
				time.Sleep(15 * time.Second) // beyond the next check
				return nil, nil
			})
			change()
			at(began + 5*time.Second)
			change()
			dev.signal()
			at(began + 25*time.Second)
			updates("all at once", began+coalesceDelay, began+15*time.Second+coalesceDelay)
			want = append(want, "awake")
			for _, name := range []string{"a", "lab"} {
				h.checkHeard("all at once", name, want...)
			}
		}
		if n := h.logged("the device has slept"); n != 0 {
			t.Errorf("logged %d times that the device has slept", n)
		}
	})
}

// TestManySignals checks signals that come faster than they are dealt with:
// they do not pile up, and what the last one was about is not missed.
func TestManySignals(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startQuiet(dev)
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
			time.Sleep(3 * time.Second)
			return nil, nil
		})
		// The check in the middle joins one of them.
		began := time.Now()
		for i := range 20 {
			if i == 19 {
				dev.set(func() { dev.lan = prefixes("10.0.0.0/25") })
			}
			dev.signal()
			time.Sleep(time.Second)
		}
		time.Sleep(checkInterval - 21*time.Second) // before the check after that
		syncs := dev.takeSyncs()
		// One every three seconds, and one after the last.
		if n := len(syncs); n < 6 || n > 8 {
			t.Errorf("20 signals in 20 seconds caused %d updates of 3 seconds", n)
		}
		if last := syncs[len(syncs)-1]; !slices.Equal(last.want, prefixes("10.0.0.128/25", "100.64.0.1/32")) || last.at.Sub(began) > 22*time.Second {
			t.Errorf("the last update came after %v with %v", last.at.Sub(began), last.want)
		}
		if got := h.heard("lab"); len(got) != len(syncs) {
			t.Errorf("lab heard %d times of %d updates", len(got), len(syncs))
		}
	})
}

// TestSlept checks that the networks hear once that the device has slept.
func TestSlept(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startQuiet(dev)
		dev.signal()
		time.Sleep(5 * time.Second)
		dev.set(func() { dev.slept = true })
		dev.signal()
		time.Sleep(5 * time.Second)
		dev.signal()
		time.Sleep(5 * time.Second)
		for _, name := range []string{"a", "lab"} {
			h.checkHeard("after three signals", name, "awake", "slept", "awake")
		}
		if n := h.logged("the device has slept"); n != 1 {
			t.Errorf("logged %d times, want once", n)
		}

		// Two signals for one update: it was one of them.
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
			dev.setSync(nil)
			time.Sleep(3 * time.Second)
			return nil, nil
		})
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		time.Sleep(time.Second)
		dev.set(func() { dev.slept = true })
		dev.signal()
		time.Sleep(time.Second)
		dev.signal()
		time.Sleep(5 * time.Second)
		h.checkHeard("after that", "a", "awake", "slept", "awake", "slept")
	})
}

// TestSignalWithoutConfiguration checks that signals wait for the
// configuration, so that the networks know that the device has slept while
// they were starting.
func TestSignalWithoutConfiguration(t *testing.T) {
	for name, tt := range map[string]struct {
		slept []bool // by signal
		want  string
	}{
		"awake":                {[]bool{false}, "awake"},
		"slept":                {[]bool{true}, "slept"},
		"slept and then awake": {[]bool{true, false, false}, "slept"},
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				for _, slept := range tt.slept {
					dev.set(func() { dev.slept = slept })
					dev.signal()
					time.Sleep(checkInterval)
				}
				if n := len(dev.takeSyncs()); n != 0 {
					t.Errorf("%d updates without a configuration", n)
				}
				h.start(file(ts("a"), et("lab")))
				time.Sleep(time.Second)
				h.checkHeard("after the start", "a", tt.want)
				h.checkHeard("after the start", "lab", tt.want)
				time.Sleep(3 * checkInterval)
				h.checkHeard("much later", "a", tt.want)
				dev.signal()
				time.Sleep(time.Second)
				h.checkHeard("after another signal", "a", tt.want, "awake")
			})
		})
	}
}

// TestSignalWhileStopping checks that a network that takes five seconds to
// stop does not hold up what a signal causes, and that everything that runs
// hears of it: networks that are stopping, starting and staying.
func TestSignalWhileStopping(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startQuiet(dev)
		a := h.net("a")
		sender := h.sender("a")
		sender.busy <- struct{}{} // Close waits
		h.onMade = func(name string, n *networktest.Network) {
			n.OnCall(func(c networktest.Call) {
				if c.Method == "Start" {
					time.Sleep(5 * time.Second)
				}
			})
		}
		h.write(file(et("lab"), ts("b")))
		done := make(chan error, 1)
		go func() { done <- h.c.Reload(context.Background()) }()
		signal := func(what string) {
			t.Helper()
			dev.takeSyncs()
			began := time.Now()
			dev.signal()
			time.Sleep(time.Second)
			if syncs := dev.takeSyncs(); len(syncs) != 1 || syncs[0].at.Sub(began) != 0 {
				t.Errorf("%s: updates %v, want one at once", what, syncs)
			}
		}

		time.Sleep(time.Second)
		if !sender.closing.Load() || a.Closed() {
			t.Fatal("a is not stopping")
		}
		signal("a is stopping")
		if got := heard(a); !slices.Equal(got, []string{"awake"}) {
			t.Errorf("a heard %q while it was stopping", got)
		}
		h.checkHeard("a is stopping", "lab", "awake")
		time.Sleep(3 * time.Second)
		<-sender.busy

		time.Sleep(time.Second)
		if !slices.Equal(h.net("b").Methods(), []string{"Start"}) || len(done) != 0 {
			t.Fatal("b is not starting")
		}
		signal("b is starting")
		h.checkHeard("b is starting", "b", "awake")
		h.checkHeard("b is starting", "lab", "awake", "awake")
		if err := <-done; err != nil {
			t.Fatal(err)
		}

		signal("afterwards")
		h.checkHeard("afterwards", "b", "awake", "awake")
		if got := heard(a); len(got) != 1 {
			t.Errorf("a heard %q after it was closed", got)
		}
	})
}

// TestSignalWithoutNetwork checks a signal with a network that could not be
// created.
func TestSignalWithoutNetwork(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.newErr["broken"] = context.DeadlineExceeded
		h.start(file(ts("broken"), ts("a")))
		time.Sleep(time.Second)
		dev.signal()
		time.Sleep(time.Second)
		h.checkHeard("a signal", "a", "awake")
	})
}

// TestCloseDuringSignals checks that closing does not wait for the signals,
// nor they for it, whatever the networks and the TUN are doing. It runs in
// real time, like TestCloseReleasesOperation.
func TestCloseDuringSignals(t *testing.T) {
	ctx := context.Background()
	for i := range 20 {
		dev := newFakeTUN()
		h := newHarnessWith(t, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
		h.start(file(ts("a"), et("lab"), ts("b")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		stop := make(chan struct{})
		signalled := make(chan struct{})
		go func() {
			defer close(signalled)
			for {
				select {
				case <-stop:
					return
				default:
					dev.set(func() { dev.slept = true })
					dev.signal()
				}
			}
		}()
		waitUntil(t, "a signal", func() bool { return len(h.heard("lab")) > 0 })
		h.write(file(tsHost("a", "x"), ts("c")))
		reloaded := make(chan error, 1)
		go func() { reloaded <- h.c.Reload(ctx) }()
		time.Sleep(time.Duration(i) * 100 * time.Microsecond)
		closed := make(chan error, 1)
		go func() { closed <- h.c.Close(ctx) }()
		select {
		case err := <-closed:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Close waits for the signals")
		}
		<-reloaded // whether it was in time does not matter
		after := len(h.heard("lab"))
		time.Sleep(time.Millisecond)
		close(stop)
		<-signalled
		if n := len(h.heard("lab")); n != after {
			t.Errorf("lab heard %d more signals after Close", n-after)
		}
	}
}

// TestWakeAfterEightDays checks the moment after a sleep that was longer than
// addresses are remembered (ADR-028). The networks have not noticed anything,
// so their statuses are from before.
func TestWakeAfterEightDays(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		nas := network.Peer{ID: "nas", Name: "nas", Addrs: []netip.Addr{netip.MustParseAddr("100.64.0.2")}}
		db := network.Peer{ID: "db", Name: "db", Addrs: []netip.Addr{netip.MustParseAddr("100.64.0.1")}}
		statusA, statusB := statusA, statusB
		statusA.Peers = []network.Peer{db, nas}
		h.start(bothNets)
		h.net("a").SetStatus(statusA)
		// b's nas is there first, so that it has the first fake IP. If that
		// were forgotten, db would get it.
		statusB.Peers = []network.Peer{nas}
		h.net("b").SetStatus(statusB)
		settle()
		statusB.Peers = []network.Peer{db, nas}
		h.net("b").SetStatus(statusB)
		time.Sleep(10 * time.Second)
		recs := []string{
			"a 100.64.0.1/32", "a 100.64.0.2/32", "b 100.64.0.1/32", "b 100.64.0.2/32",
			"b 100.64.0.2/32=198.19.1.0/32", "b 100.64.0.1/32=198.19.1.1/32", "a a-net.ts.net", "b b-net.ts.net",
		}
		check := func(what string) {
			t.Helper()
			synctest.Wait()
			dev.checkAnswer(t, "db.a", "100.64.0.1")
			dev.checkAnswer(t, "db.b", "198.19.1.1")
			dev.checkAnswer(t, "nas.b", "198.19.1.0")
			h.checkRecorded(what, recs...)
			h.checkProblems()
			for _, s := range dev.takeSyncs() {
				if !slices.Equal(s.want, prefixes("100.64.0.1/32", "100.64.0.2/32")) {
					t.Errorf("%s: routes %v", what, s.want)
				}
			}
		}
		dev.takeSyncs()
		check("before")
		h.checkDomains("a", "a-net.ts.net", "b", "b-net.ts.net")
		dev.takeCalls()

		// Nothing in core runs while the device sleeps. Here, that is while
		// Sync waits.
		began := time.Now()
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
			dev.setSync(nil)
			time.Sleep(8 * 24 * time.Hour)
			dev.set(func() { dev.slept = true })
			dev.signal()
			return nil, nil
		})
		dev.signal()
		time.Sleep(8*24*time.Hour + time.Second)
		h.checkHeard("after waking", "a", "awake", "slept")
		check("after waking")
		h.checkDomains("a", "a-net.ts.net", "b", "b-net.ts.net")

		// Then they notice, one after the other.
		h.net("b").SetStatus(in(network.Connecting, statusB))
		time.Sleep(5 * time.Second)
		check("b connects again")
		h.net("a").SetStatus(in(network.Connecting, statusA))
		time.Sleep(5 * time.Second)
		check("a connects again")
		h.net("a").SetStatus(statusA)
		time.Sleep(5 * time.Second)
		h.net("b").SetStatus(statusB)
		time.Sleep(5 * time.Second)
		check("connected again")
		h.checkDomains("a", "a-net.ts.net", "b", "b-net.ts.net")
		for _, c := range dev.takeCalls() {
			if c.what == "flush" {
				t.Errorf("the system's cache was emptied after %v", c.at.Sub(began))
			}
		}
	})
}

// TestDNSServerStatus checks that the status says where the DNS server
// answers, and that subscribers hear when that changes.
func TestDNSServerStatus(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		ch, cancel := h.c.SubscribeStatus()
		defer cancel()
		check := func(what, want string, signal bool) {
			t.Helper()
			synctest.Wait()
			got := ""
			if a := h.c.Status().Forwarding.DNSServer; a != (netip.AddrPort{}) {
				got = a.String()
			}
			if got != want {
				t.Errorf("%s: the DNS server is at %q, want %q", what, got, want)
			}
			if pending(ch) != signal {
				t.Errorf("%s: signal %v, want %v", what, !signal, signal)
			}
		}
		check("no configuration", "", false)
		h.start(file())
		check("just started", "", true)
		settle()
		check("listening", "127.0.0.1:15353", true) // nothing else changed
		h.reload(file(ts("a")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		settle()
		check("with a network", "127.0.0.1:15353", true)
		time.Sleep(3 * checkInterval)
		check("still listening", "127.0.0.1:15353", false)

		// It stops, and the port is taken by the time of the next try.
		dev.set(func() { dev.listenErr = context.DeadlineExceeded })
		dev.sockets.close()
		check("stopped", "", true)
		time.Sleep(checkInterval)
		check("tried again", "", true) // there is another problem now
		time.Sleep(3 * checkInterval)
		check("still stopped", "", false)
		dev.set(func() { dev.listenErr, dev.dnsAddr = nil, netip.MustParseAddrPort("127.0.0.1:15354") })
		time.Sleep(checkInterval)
		check("another port", "127.0.0.1:15354", true)

		if err := h.c.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		check("closed", "", true)
	})
}

// TestRetry checks that what fails right after a signal is tried again soon,
// so that a system that is still busy when the device wakes up does not cost
// half a minute, and that the networks hear of the signal only once.
func TestRetry(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startQuiet(dev)
		busy := errors.New("busy")
		var began time.Time
		updates := func(what string, want ...time.Duration) {
			t.Helper()
			var got []time.Duration
			for _, s := range dev.takeSyncs() {
				got = append(got, s.at.Sub(began))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: updates at %v, want %v", what, got, want)
			}
		}
		for what, set := range map[string]func(err error){
			"routes": func(err error) { dev.onSync = func([]netip.Prefix) ([]problem.Problem, error) { return nil, err } },
			"LAN":    func(err error) { dev.lanErr = err },
			"DNS":    func(err error) { dev.onSyncDNS = func([]string) ([]string, error) { return nil, err } },
		} {
			dev.set(func() { set(busy) })
			before := len(h.heard("a"))
			began = time.Now() // ten seconds after a check
			dev.signal()
			time.Sleep(time.Second)
			// A change in a network does not put the next try off.
			h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
			time.Sleep(2 * time.Second)
			dev.set(func() { set(nil) })
			time.Sleep(checkInterval - 3*time.Second)
			updates(what, 0, 1100*time.Millisecond, 2*time.Second, 6*time.Second, 20*time.Second)
			h.checkProblems()
			if n := len(h.heard("a")) - before; n != 1 {
				t.Errorf("%s: the network heard of the signal %d times", what, n)
			}
		}

		dev.set(func() { dev.lanErr = busy })
		began = time.Now()
		dev.signal()
		time.Sleep(checkInterval * 2)
		updates("failing all the time", 0, 2*time.Second, 6*time.Second, 14*time.Second, 20*time.Second, 50*time.Second)
	})
}
