package core

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// found returns the code of the problem that a connectCheck added to the
// status of the network name, or "".
func (h *harness) found(name string) (code problem.Code) {
	h.t.Helper()
	for _, n := range h.c.Status().Networks {
		for _, p := range n.Problems {
			if n.Name != name || p.Code != problem.FakeIP && p.Code != problem.CannotConnect {
				continue
			}
			if code != "" {
				h.t.Errorf("both %s and %s", code, p.Code)
			}
			code = p.Code
			if want := map[string]string{"network": name}; code == problem.CannotConnect && !maps.Equal(p.Params, want) {
				h.t.Errorf("params %v, want %v", p.Params, want)
			}
		}
	}
	return code
}

// step is something that a test does at a time after its start: it sets the
// status of the network home, or calls a function.
type step struct {
	at time.Duration
	do any
}

// play does the steps and looks at the status every second until end. It
// returns when the problem that a connectCheck has found changed, and to what,
// like "30s cannot_connect". Each time the subscribers must have a signal, and
// at no other time, except in the second after a step.
func (h *harness) play(steps []step, end time.Duration) (changes []string) {
	h.t.Helper()
	changed, cancel := h.c.SubscribeStatus()
	defer cancel()
	signaled := func() bool {
		select {
		case <-changed:
			return true
		default:
			return false
		}
	}
	start, last := time.Now(), h.found("home")
	stepped := false
	for now := time.Duration(0); now <= end; now += time.Second {
		at(start, now)
		signals := signaled()
		if signals && !stepped && h.found("home") == last {
			h.t.Errorf("a signal at %v without a change", now)
		}
		stepped = false
		for len(steps) > 0 && steps[0].at == now {
			switch do := steps[0].do.(type) {
			case network.Status:
				h.net("home").SetStatus(do)
			case func():
				do()
			default:
				h.t.Fatalf("step %v", do)
			}
			steps, stepped = steps[1:], true
			synctest.Wait()
			signals = signaled() || signals
		}
		if code := h.found("home"); code != last {
			changes = append(changes, strings.TrimSpace(fmt.Sprintf("%v %s", now, code)))
			last = code
			if !signals {
				h.t.Errorf("no signal at %v", now)
			}
		}
	}
	return changes
}

// checkReports checks how often the log says that a network cannot connect,
// and that this is over.
func (h *harness) checkReports(came, went int) {
	h.t.Helper()
	const over = "no longer reporting that the network cannot connect"
	if c, w := h.logged("the network cannot connect")-h.logged(over), h.logged(over); c != came || w != went {
		h.t.Errorf("the log has the problem %d times and its end %d times, want %d and %d", c, w, came, went)
	}
}

// A network that should have connected for 30 seconds without a break, or that
// has lost its servers for as long, has the problem until it is connected.
func TestCannotConnect(t *testing.T) {
	const s = time.Second
	state := func(s network.State) network.Status { return network.Status{State: s} }
	with := func(s network.State, code problem.Code) network.Status {
		return network.Status{State: s, Problems: []problem.Problem{{Code: code}}}
	}
	connecting, connected := state(network.Connecting), state(network.Connected)
	cutOff := network.Status{State: network.Connected, CutOff: true}
	withURL := network.Status{State: network.NeedsLogin, LoginURL: "https://login.example/"}
	const control = "controlplane.tailscale.com"

	for _, tt := range []struct {
		name  string
		steps func(h *harness, d *testDNS) []step
		want  []string
	}{
		{"connecting", func(*harness, *testDNS) []step {
			return []step{{0, connecting}, {70 * s, connected}}
		}, []string{"30s cannot_connect", "1m10s"}},
		{"starting, then connecting", func(*harness, *testDNS) []step {
			return []step{{0, state(network.Starting)}, {20 * s, connecting}}
		}, []string{"30s cannot_connect"}},
		{"connected just in time, then lost again", func(*harness, *testDNS) []step {
			return []step{{0, connecting}, {29 * s, connected}, {31 * s, connecting}}
		}, []string{"1m1s cannot_connect"}},
		{"connected in between", func(*harness, *testDNS) []step {
			return []step{{0, connecting}, {40 * s, connected}, {41 * s, connecting}}
		}, []string{"30s cannot_connect", "40s", "1m11s cannot_connect"}},

		{"cut off", func(*harness, *testDNS) []step {
			return []step{{0, connected}, {5 * s, cutOff}, {50 * s, connected}}
		}, []string{"35s cannot_connect", "50s"}},
		{"cut off for less", func(*harness, *testDNS) []step {
			return []step{{0, cutOff}, {29 * s, connected}, {32 * s, cutOff}}
		}, []string{"1m2s cannot_connect"}},
		{"cut off, then connecting", func(*harness, *testDNS) []step {
			return []step{{0, cutOff}, {20 * s, connecting}, {40 * s, cutOff}}
		}, []string{"30s cannot_connect"}},

		{"the user has to log in", func(*harness, *testDNS) []step {
			return []step{{0, connecting}, {29 * s, state(network.NeedsLogin)}}
		}, nil},
		{"the user has to log in later", func(*harness, *testDNS) []step {
			return []step{{0, connecting}, {40 * s, state(network.NeedsLogin)}}
		}, []string{"30s cannot_connect", "40s"}},
		{"an admin has to approve", func(*harness, *testDNS) []step {
			return []step{{0, connecting}, {40 * s, with(network.Connecting, problem.NeedsApproval)}, {50 * s, connecting}}
		}, []string{"30s cannot_connect", "40s", "1m20s cannot_connect"}},
		{"failed", func(*harness, *testDNS) []step {
			return []step{{0, connecting}, {40 * s, state(network.Failed)}}
		}, []string{"30s cannot_connect", "40s"}},
		{"login without an answer", func(h *harness, _ *testDNS) []step {
			return []step{{0, state(network.NeedsLogin)}, {5 * s, func() { h.c.Login(t.Context(), "home", "") }}, {50 * s, withURL}}
		}, []string{"35s cannot_connect", "50s"}},
		{"login failed", func(h *harness, _ *testDNS) []step {
			return []step{{0, state(network.NeedsLogin)}, {5 * s, func() { h.c.Login(t.Context(), "home", "") }}, {20 * s, with(network.NeedsLogin, problem.LoginFailed)}}
		}, nil},

		{"a fake IP all along", func(_ *harness, d *testDNS) []step {
			d.set(control, "198.18.0.5")
			return []step{{0, connecting}}
		}, []string{"20s fake_ip"}},
		{"cut off, with a fake IP", func(_ *harness, d *testDNS) []step {
			d.set(control, "198.18.0.5")
			return []step{{0, cutOff}, {70 * s, connected}}
		}, []string{"20s fake_ip", "1m10s"}},
		{"a fake IP that comes and goes", func(_ *harness, d *testDNS) []step {
			// DNS is asked after 20, 50, 80 and 110 seconds.
			return []step{
				{0, connecting},
				{40 * s, func() { d.set(control, "198.18.0.5") }},
				{70 * s, func() { d.set(control, "192.0.2.1") }},
			}
		}, []string{"30s cannot_connect", "50s fake_ip", "1m20s cannot_connect"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				d := newTestDNS(h)
				d.set(control, "192.0.2.1")
				h.start(file(ts("home"), ts("other")))
				h.net("other").SetStatus(connected)
				settle()
				if got := h.play(tt.steps(h, d), 2*time.Minute); !slices.Equal(got, tt.want) {
					t.Errorf("got %q, want %q", got, tt.want)
				}
				came, went := 0, 0
				for i, c := range tt.want {
					if strings.HasSuffix(c, " cannot_connect") {
						came++
						if i < len(tt.want)-1 {
							went++
						}
					}
				}
				h.checkReports(came, went)
			})
		})
	}
}

// The checks of networks without a server that DNS knows, and without
// forwarding, count too.
func TestCannotConnectWithoutNames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.start(file(et("home"))) // its peer is an address
		if got, want := h.play([]step{{0, network.Status{State: network.Connecting}}}, time.Minute), []string{"30s cannot_connect"}; !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}

// While this device has no network connection, no network can have one. Each
// gets the whole time again after that.
func TestCannotConnectOffline(t *testing.T) {
	const s = time.Second
	connecting, connected := network.Status{State: network.Connecting}, network.Status{State: network.Connected}
	cutOff := network.Status{State: network.Connected, CutOff: true}
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		newTestDNS(h).set("controlplane.tailscale.com", "192.0.2.1")
		dev.noRoute = true
		h.start(file(ts("home"), ts("other")))
		h.net("other").SetStatus(connecting)
		settle()
		route := func(there bool) func() {
			return func() {
				dev.set(func() { dev.noRoute = !there })
				dev.signal()
			}
		}
		other := func(st network.Status) func() { return func() { h.net("other").SetStatus(st) } }
		got := h.play([]step{
			{0, connecting},
			{40 * s, route(true)}, // on after 70s
			{80 * s, route(false)},
			{85 * s, route(true)}, // on after 115s
			{120 * s, connected},
			{130 * s, cutOff}, // on after 160s
			// Now the other network says whether there is a connection.
			{170 * s, other(connected)},
			{180 * s, route(false)},
			{190 * s, other(cutOff)},
			{200 * s, other(connected)}, // on after 230s
			{240 * s, other(connecting)},
			{250 * s, route(true)}, // on after 280s
		}, 5*time.Minute)
		want := []string{
			"1m10s cannot_connect", "1m20s", "1m55s cannot_connect", "2m0s",
			"2m40s cannot_connect", "3m10s", "3m50s cannot_connect", "4m0s", "4m40s cannot_connect",
		}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}

		// Status can know that this device is offline before the check does.
		check, st := h.c.find("home").servers, h.net("home").Status()
		if got := check.problems(st, false); len(got) != 1 {
			t.Errorf("problems %v", got)
		}
		if got := check.problems(st, true); len(got) != 0 {
			t.Errorf("problems %v while offline", got)
		}
	})
}

// Nothing counts on for a network that has gone or is paused.
func TestCannotConnectStops(t *testing.T) {
	remove := func(h *harness) error { return h.c.RemoveNetwork(h.t.Context(), "home") }
	pause := func(h *harness) error { return h.c.SetPaused(h.t.Context(), "home", true) }
	closeCore := func(h *harness) error { return h.c.Close(h.t.Context()) }
	for _, tt := range []struct {
		name string
		stop func(h *harness) error
		at   time.Duration
		came int
	}{
		{"removed", remove, 10 * time.Second, 0},
		{"removed later", remove, 40 * time.Second, 1},
		{"paused", pause, 10 * time.Second, 0},
		{"paused later", pause, 40 * time.Second, 1},
		{"closed", closeCore, 10 * time.Second, 0},
		{"closed later", closeCore, 40 * time.Second, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				h.start(file(ts("home")))
				start := time.Now()
				h.net("home").SetStatus(network.Status{State: network.Connecting})
				at(start, tt.at)
				h.checkReports(tt.came, 0)
				if err := tt.stop(h); err != nil {
					t.Fatal(err)
				}
				at(start, 5*time.Minute)
				if got := h.found("home"); got != "" {
					t.Errorf("problem %s", got)
				}
				h.checkReports(tt.came, tt.came)
			})
		})
	}
}

// TestOffline checks when Status says that this device has no network
// connection, and that the subscribers hear of it.
func TestOffline(t *testing.T) {
	connected, cutOff := network.Status{State: network.Connected}, network.Status{State: network.Connected, CutOff: true}
	connecting := network.Status{State: network.Connecting}
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), et("lab"), paused(ts("corp"))))
		settle()
		changed, cancel := h.c.SubscribeStatus()
		defer cancel()
		check := func(what string, want bool) {
			t.Helper()
			settle()
			if got := h.c.Status().Offline; got != want {
				t.Errorf("%s: offline = %v, want %v", what, got, want)
			}
		}
		signaled := func(what string, want bool) {
			t.Helper()
			select {
			case <-changed:
				if !want {
					t.Errorf("%s: a signal", what)
				}
			default:
				if want {
					t.Errorf("%s: no signal", what)
				}
			}
		}
		route := func(there bool, err error) {
			dev.set(func() { dev.noRoute, dev.routeErr = !there, err })
			dev.signal()
		}
		h.net("home").SetStatus(connecting)
		h.net("lab").SetStatus(connecting)
		check("a default route", false)
		signaled("the networks connect", true)

		route(false, nil)
		check("none", true)
		signaled("none", true)
		dev.signal()
		check("still none", true)
		signaled("still none", false)
		route(true, nil)
		check("it is back", false)
		signaled("it is back", true)

		h.net("home").SetStatus(connected)
		check("connected", false)
		signaled("connected", true)
		route(false, nil)
		check("a network is connected", false)
		signaled("a network is connected", false)
		h.net("home").SetStatus(cutOff)
		check("it has lost its servers", true)
		signaled("it has lost its servers", true)
		h.net("lab").SetStatus(connected)
		check("another one has connected", false)
		signaled("another one has connected", true)
		h.net("lab").SetStatus(connecting)
		check("neither", true)
		signaled("neither", true)

		route(false, errors.New("no memory"))
		check("the routes cannot be read", false)
		signaled("the routes cannot be read", true)
		dev.set(func() { dev.routeErr = nil })
		time.Sleep(retryDelay)
		check("tried again", true)
		signaled("tried again", true)
	})

	// Without the TUN, nobody looks.
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t)
		h.start(file(ts("home")))
		h.net("home").SetStatus(connecting)
		synctest.Wait()
		if h.c.Status().Offline {
			t.Error("offline without a TUN")
		}
	})
}
