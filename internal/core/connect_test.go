package core

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// testDNS stands in for the system's resolver.
type testDNS struct {
	mu      sync.Mutex
	answers map[string]any // []netip.Addr or an error; nil gives no answer
	asked   []query
	ended   []time.Time // when lookups without an answer gave up
}

type query struct {
	at   time.Time
	host string
}

func newTestDNS(h *harness) *testDNS {
	d := &testDNS{answers: make(map[string]any)}
	h.c.lookup = d.lookup
	return d
}

func (d *testDNS) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	d.mu.Lock()
	d.asked = append(d.asked, query{time.Now(), host})
	answer := d.answers[host]
	d.mu.Unlock()
	switch a := answer.(type) {
	case []netip.Addr:
		return a, nil
	case error:
		return nil, a
	}
	<-ctx.Done()
	d.mu.Lock()
	d.ended = append(d.ended, time.Now())
	d.mu.Unlock()
	return nil, ctx.Err()
}

// set makes host have these addresses.
func (d *testDNS) set(host string, addrs ...string) {
	as := []netip.Addr{}
	for _, a := range addrs {
		as = append(as, netip.MustParseAddr(a))
	}
	d.answer(host, as)
}

func (d *testDNS) answer(host string, a any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.answers[host] = a
}

// take returns the lookups since the last take.
func (d *testDNS) take() []query {
	d.mu.Lock()
	defer d.mu.Unlock()
	q := d.asked
	d.asked = nil
	return q
}

// hint returns the host and the address in the fake_ip problem of the network
// name, or "".
func (h *harness) hint(name string) string {
	h.t.Helper()
	hint := ""
	for _, n := range h.c.Status().Networks {
		for _, p := range n.Problems {
			if p.Code != problem.FakeIP {
				continue
			}
			if n.Name != name || hint != "" {
				h.t.Errorf("problem %v in %s", p, n.Name)
			}
			hint = p.Params["host"] + " " + p.Params["address"]
			want := map[string]string{"network": n.Name, "host": p.Params["host"], "address": p.Params["address"]}
			if !maps.Equal(p.Params, want) {
				h.t.Errorf("params %v, want %v", p.Params, want)
			}
		}
	}
	return hint
}

func etPeers(name, peers string) string {
	return `{"name": "` + name + `", "easytier": {"networkName": "n", "networkSecret": "` + testSecret + `", "peers": [` + peers + `], "ipv4": "10.0.0.1/24"}}`
}

func tsControl(name, url string) string {
	return `{"name": "` + name + `", "tailscale": {"controlUrl": "` + url + `"}}`
}

// at sleeps until d after start, and until core has dealt with that moment.
func at(start time.Time, d time.Duration) {
	time.Sleep(time.Until(start.Add(d)))
	synctest.Wait()
}

// The problem comes when a network has not connected for 20 seconds, follows
// what DNS says every 30 seconds, and goes when the network connects. Every
// difference signals the subscribers.
func TestFakeIPHint(t *testing.T) {
	for _, tt := range []struct {
		name  string
		file  string
		hosts []string // looked up
		fake  string   // the one with a fake IP
	}{
		{"tailnet", ts("home"), []string{"controlplane.tailscale.com"}, "controlplane.tailscale.com"},
		{"control server", tsControl("home", "https://hs.example.com:8443"), []string{"hs.example.com"}, "hs.example.com"},
		{
			"EasyTier", etPeers("home", `"tcp://a.example.com:11010", "udp://192.0.2.1:11010", "udp://b.example.com:11010", "tcp://b.example.com:11010"`),
			[]string{"a.example.com", "b.example.com"}, "b.example.com",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				d := newTestDNS(h)
				for _, host := range tt.hosts {
					d.set(host, "192.0.2.1", "2001:db8::1")
				}
				d.set(tt.fake, "198.18.0.5")
				h.start(file(tt.file))
				settle()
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

				start := time.Now()
				h.net("home").SetStatus(network.Status{State: network.Connecting})
				step := func(when time.Duration, lookups bool, hint string, signal bool) {
					t.Helper()
					at(start, when-time.Millisecond)
					signaled() // what was before does not count
					if got := d.take(); len(got) != 0 {
						t.Errorf("before %v: lookups %v", when, got)
					}
					at(start, when)
					var asked []string
					for _, q := range d.take() {
						asked = append(asked, q.host)
					}
					slices.Sort(asked)
					if want := tt.hosts; lookups && !slices.Equal(asked, want) || !lookups && asked != nil {
						t.Errorf("at %v: lookups %q", when, asked)
					}
					if got := h.hint("home"); got != hint {
						t.Errorf("at %v: %q, want %q", when, got, hint)
					}
					if got := signaled(); got != signal {
						t.Errorf("at %v: subscribers signaled = %v, want %v", when, got, signal)
					}
				}
				s := time.Second
				step(19*s, false, "", false)
				step(20*s, true, tt.fake+" 198.18.0.5", true)
				step(50*s, true, tt.fake+" 198.18.0.5", false)
				d.set(tt.fake, "198.19.255.9")
				step(80*s, true, tt.fake+" 198.19.255.9", true)
				d.answer(tt.fake, errors.New("the DNS server does not answer"))
				step(110*s, true, tt.fake+" 198.19.255.9", false)
				d.set(tt.fake, "192.0.2.1")
				step(140*s, true, "", true)
				d.answer(tt.fake, errors.New("the DNS server does not answer"))
				step(170*s, true, "", false)
				d.set(tt.fake, "::ffff:198.18.0.7") // some resolvers write IPv4 so
				step(200*s, true, tt.fake+" 198.18.0.7", true)
				d.answer(tt.fake, &net.DNSError{Err: "no such host", IsNotFound: true})
				step(230*s, true, "", true)
				d.set(tt.fake, "198.18.0.5")
				step(260*s, true, tt.fake+" 198.18.0.5", true)

				h.net("home").SetStatus(network.Status{State: network.Connected})
				if got := h.hint("home"); got != "" {
					t.Errorf("connected just now: %q", got)
				}
				synctest.Wait()
				if got := h.hint("home"); got != "" || !signaled() {
					t.Errorf("connected: %q", got)
				}
				step(320*s, false, "", false)

				// It takes 20 seconds again.
				start = time.Now()
				h.net("home").SetStatus(network.Status{State: network.Starting})
				step(20*s, true, tt.fake+" 198.18.0.5", true)
			})
		})
	}
}

// The first server in the configuration that has a fake IP is in the problem.
func TestFakeIPHintFirst(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		d := newTestDNS(h)
		d.set("a.example.com", "192.0.2.1")
		d.set("b.example.com", "198.18.0.2")
		d.set("c.example.com", "198.18.0.3")
		h.start(file(etPeers("home", `"tcp://a.example.com:1", "tcp://b.example.com:1", "tcp://c.example.com:1"`)))
		start := time.Now()
		h.net("home").SetStatus(network.Status{State: network.Connecting})
		check := func(when time.Duration, want string) {
			t.Helper()
			at(start, when)
			if got := h.hint("home"); got != want {
				t.Errorf("at %v: %q, want %q", when, got, want)
			}
		}
		check(20*time.Second, "b.example.com 198.18.0.2")
		d.set("a.example.com", "198.18.0.1")
		check(50*time.Second, "a.example.com 198.18.0.1")
		d.set("a.example.com", "192.0.2.1")
		d.set("b.example.com", "192.0.2.2")
		check(80*time.Second, "c.example.com 198.18.0.3")
	})
}

// Addresses that Polynet makes up itself are no reason, and neither are those
// next to where proxies take theirs from.
func TestFakeIPHintOtherAddresses(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		d := newTestDNS(h)
		d.set("hs.example.com", "198.19.0.5", "198.17.255.255", "198.20.0.0", "2001:db8::1")
		h.start(file(tsControl("home", "https://hs.example.com")))
		h.net("home").SetStatus(network.Status{State: network.Connecting})
		at(time.Now(), time.Minute)
		if got := h.hint("home"); got != "" || len(d.take()) == 0 {
			t.Errorf("%q", got)
		}
		if got := h.c.env(nil).fakeips; got != testFakeips {
			t.Errorf("the networks are told that Polynet's range is %v, want %v", got, testFakeips)
		}
	})
}

// Only a network that should have connected by now, for 20 seconds without a
// break, has its servers looked up.
func TestFakeIPHintStates(t *testing.T) {
	const s = time.Second
	approval := network.Status{State: network.Connecting, Problems: []problem.Problem{{Code: problem.NeedsApproval}}}
	rejected := network.Status{State: network.NeedsLogin, Problems: []problem.Problem{{Code: problem.LoginFailed}}}
	needsLogin := network.Status{State: network.NeedsLogin}
	withURL := network.Status{State: network.NeedsLogin, LoginURL: "https://login.example/"}
	state := func(s network.State) network.Status { return network.Status{State: s} }

	login := func(t *testing.T, h *harness) {
		if err := h.c.Login(t.Context(), "home", ""); err != nil {
			t.Error(err)
		}
	}
	logout := func(t *testing.T, h *harness) {
		if err := h.c.Logout(t.Context(), "home"); err != nil {
			t.Error(err)
		}
	}
	failLogin := func(t *testing.T, h *harness) {
		h.login("home").SetLoginError(errors.New("no"))
		if err := h.c.Login(t.Context(), "home", ""); err == nil {
			t.Error("Login did not fail")
		}
		h.login("home").SetLoginError(nil)
	}
	type step struct {
		at time.Duration
		do any // network.Status, or a func
	}
	for _, tt := range []struct {
		name  string
		steps []step
		want  time.Duration // when the first lookup is, 0 for never
	}{
		{"starting", []step{{0, state(network.Starting)}}, 20 * s},
		{"starting, then connecting", []step{{0, state(network.Starting)}, {15 * s, state(network.Connecting)}}, 20 * s},
		{"connected in between", []step{{0, state(network.Connecting)}, {15 * s, state(network.Connected)}, {16 * s, state(network.Connecting)}}, 36 * s},
		{"connected", []step{{0, state(network.Connected)}}, 0},
		{"stopped", []step{{0, state(network.Stopped)}}, 0},
		{"failed", []step{{0, state(network.Failed)}}, 0},
		{"waiting for an admin", []step{{0, approval}}, 0},

		{"nobody logs in", []step{{0, needsLogin}}, 0},
		{"login", []step{{0, needsLogin}, {5 * s, login}}, 25 * s},
		{"login twice", []step{{0, needsLogin}, {5 * s, login}, {10 * s, login}}, 25 * s},
		{"login, then starting", []step{{0, needsLogin}, {5 * s, login}, {10 * s, state(network.Starting)}}, 25 * s},
		{"login with a URL", []step{{0, needsLogin}, {5 * s, login}, {10 * s, withURL}}, 0},
		{"login rejected", []step{{0, needsLogin}, {5 * s, login}, {10 * s, rejected}}, 0},
		{"login does not start", []step{{0, needsLogin}, {5 * s, failLogin}}, 0},
		{"a second login does not start", []step{{0, needsLogin}, {5 * s, login}, {10 * s, failLogin}}, 25 * s},
		{"logout during a login", []step{{0, needsLogin}, {5 * s, login}, {10 * s, logout}}, 0},
		{"login expires later", []step{{0, needsLogin}, {5 * s, login}, {10 * s, state(network.Connected)}, {15 * s, needsLogin}}, 0},
		{"login again while connected", []step{{0, state(network.Connected)}, {5 * s, login}, {6 * s, needsLogin}}, 26 * s},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				d := newTestDNS(h)
				d.set("controlplane.tailscale.com", "198.18.0.5")
				h.start(file(ts("home")))
				settle()
				start := time.Now()
				for _, st := range tt.steps {
					at(start, st.at)
					switch do := st.do.(type) {
					case network.Status:
						h.net("home").SetStatus(do)
					case func(*testing.T, *harness):
						do(t, h)
					}
					synctest.Wait()
				}
				at(start, 45*s)
				var got time.Duration
				if asked := d.take(); len(asked) > 0 {
					got = asked[0].at.Sub(start)
				}
				if got != tt.want {
					t.Errorf("looked up after %v, want %v", got, tt.want)
				}
				if hint := h.hint("home"); (hint != "") != (tt.want != 0) {
					t.Errorf("problem %q", hint)
				}
			})
		})
	}
}

// What a login leaves behind if others, or a connection, come while it runs.
func TestLoginMark(t *testing.T) {
	state := network.NeedsLogin
	s := &connectCheck{
		status:  func() network.Status { return network.Status{State: state} },
		offline: func() bool { return true },
	}
	check := func(what string, want bool) {
		t.Helper()
		if s.loggingIn != want {
			t.Errorf("%s: logging in = %v, want %v", what, s.loggingIn, want)
		}
	}
	reset := func(st network.State) {
		state = st
		s.endLogin()
	}

	undo := s.beginLogin()
	check("started", true)
	undo()
	check("failed", false)

	reset(network.NeedsLogin)
	undo = s.beginLogin()
	s.beginLogin()
	undo()
	check("failed after another one has started", true)

	reset(network.NeedsLogin)
	s.beginLogin()
	undo = s.beginLogin()
	undo()
	check("failed while an earlier one goes on", true)

	undo = s.beginLogin()
	s.endLogin()
	undo()
	check("failed after a logout", false)

	s.beginLogin()
	undo = s.beginLogin()
	state = network.Connected
	s.update()
	undo()
	check("failed after the network has connected", false)

	reset(network.NeedsLogin)
	state = network.Connected // not noticed yet
	s.beginLogin()
	state = network.NeedsLogin
	s.update()
	check("started just after the network has connected", true)
}

// The problem goes with what it was about. A lookup in progress ends then, and
// nothing waits for its answer.
func TestFakeIPHintEnds(t *testing.T) {
	const host = "hs.example.com"
	conf := tsControl("home", "https://"+host)
	for _, tt := range []struct {
		name  string
		state network.State // before
		end   func(t *testing.T, h *harness)
		takes time.Duration // for something else than the lookup
	}{
		{"connected", network.Connecting, func(t *testing.T, h *harness) {
			h.net("home").SetStatus(network.Status{State: network.Connected})
		}, 0},
		{"logout", network.NeedsLogin, func(t *testing.T, h *harness) {
			// The state is NeedsLogin before and after, so the network itself
			// has no change to report.
			if err := h.c.Logout(t.Context(), "home"); err != nil {
				t.Error(err)
			}
		}, 0},
		{"removed", network.Connecting, func(t *testing.T, h *harness) {
			if err := h.c.RemoveNetwork(t.Context(), "home"); err != nil {
				t.Error(err)
			}
		}, 0},
		{"restarted", network.Connecting, func(t *testing.T, h *harness) {
			h.reload(file(tsControl("home", "https://"+host+"/other")))
		}, 0},
		{"closed", network.Connecting, func(t *testing.T, h *harness) {
			if err := h.c.Close(t.Context()); err != nil {
				t.Error(err)
			}
		}, lateQueries}, // the forwarder stops first
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				d := newTestDNS(h)
				d.set(host, "198.18.0.5")
				h.start(file(conf))
				start := time.Now()
				h.net("home").SetStatus(network.Status{State: tt.state})
				if tt.state == network.NeedsLogin {
					if err := h.c.Login(t.Context(), "home", ""); err != nil {
						t.Fatal(err)
					}
				}
				at(start, 49*time.Second)
				if got := h.hint("home"); got == "" {
					t.Fatal("no problem")
				}
				d.take()
				d.answer(host, nil) // no answer from now on
				at(start, 55*time.Second)
				if len(d.take()) != 1 || len(d.ended) != 0 {
					t.Fatal("no lookup in progress")
				}
				changed, cancel := h.c.SubscribeStatus()
				defer cancel()

				tt.end(t, h)
				synctest.Wait()
				if took := time.Since(start) - 55*time.Second; took != tt.takes {
					t.Errorf("it took %v, want %v", took, tt.takes)
				}
				if got := h.hint("home"); got != "" {
					t.Errorf("problem %q", got)
				}
				select {
				case <-changed:
				default:
					t.Error("the subscribers were not signaled")
				}
				if len(d.ended) != 1 || d.ended[0].Sub(start) != 55*time.Second+tt.takes {
					t.Errorf("the lookup did not end: %v", d.ended)
				}
				at(start, 74*time.Second)
				if got := d.take(); len(got) != 0 {
					t.Errorf("lookups %v", got)
				}
			})
		})
	}
}

// Nothing waits for a lookup without an answer. It ends after 10 seconds, and
// the next one comes as usual.
func TestFakeIPHintDoesNotBlock(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		d := newTestDNS(h)
		h.start(file(ts("home")))
		start := time.Now()
		h.net("home").SetStatus(network.Status{State: network.Connecting})
		at(start, 21*time.Second)
		if len(d.take()) != 1 {
			t.Fatal("no lookup in progress")
		}
		h.reload(file(ts("home"), ts("other")))
		h.net("home").SetStatus(network.Status{State: network.Starting})
		if err := h.c.Login(t.Context(), "home", ""); err != nil {
			t.Error(err)
		}
		if got := h.names(); !slices.Equal(got, []string{"home", "other"}) {
			t.Errorf("networks %q", got)
		}
		if took := time.Since(start); took != 21*time.Second {
			t.Errorf("it took %v", took-21*time.Second)
		}
		dev.takeSyncs()
		h.net("other").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		settle()
		if len(dev.takeSyncs()) == 0 {
			t.Error("the forwarder waits")
		}

		at(start, 51*time.Second)
		if len(d.ended) != 1 || d.ended[0].Sub(start) != 30*time.Second {
			t.Errorf("lookups gave up at %v, want one 10s after it began", d.ended)
		}
		if got := d.take(); len(got) != 1 || got[0].at.Sub(start) != 50*time.Second {
			t.Errorf("lookups %v, want one after 50s", got)
		}
	})
}

func TestServerNames(t *testing.T) {
	for _, tt := range []struct {
		n    config.Network
		want []string
	}{
		{config.Network{Tailscale: &config.Tailscale{}}, []string{"controlplane.tailscale.com"}},
		{config.Network{Tailscale: &config.Tailscale{ControlURL: "https://HS.example.com:8443"}}, []string{"hs.example.com"}},
		{config.Network{Tailscale: &config.Tailscale{ControlURL: "http://192.0.2.1:8080"}}, nil},
		{config.Network{Tailscale: &config.Tailscale{ControlURL: "http://[2001:db8::1]:8080"}}, nil},
		{config.Network{EasyTier: &config.EasyTier{}}, nil},
		{config.Network{EasyTier: &config.EasyTier{Peers: []string{
			"tcp://192.0.2.1:1", "tcp://b.example.com:1", "udp://A.example.com:1", "udp://b.example.com:1", "tcp://b\u00fccher.example:1",
		}}}, []string{"b.example.com", "a.example.com", "xn--bcher-kva.example"}},
	} {
		if got := serverNames(tt.n); !slices.Equal(got, tt.want) {
			t.Errorf("%+v%+v: %q, want %q", tt.n.Tailscale, tt.n.EasyTier, got, tt.want)
		}
	}
}
