package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// paused is a network in the configuration file, from ts or et, that is
// paused.
func paused(network string) string {
	return strings.Replace(network, "{", `{"paused": true, `, 1)
}

func (h *harness) setPaused(name string, paused bool) {
	h.t.Helper()
	if err := h.c.SetPaused(h.t.Context(), name, paused); err != nil {
		h.t.Fatal(err)
	}
}

// checkPaused checks that Status has the network at index i, and that all it
// says about it is that it is paused.
func (h *harness) checkPaused(what string, i int, name string, kind network.Kind) {
	h.t.Helper()
	want := ipc.NetworkStatus{Name: name, Kind: kind, Status: network.Status{State: network.Stopped}, Paused: true}
	if h.c.fwd != nil {
		want.Packets = &ipc.Packets{Dropped: map[string]uint64{}}
	}
	if got := h.c.Status().Networks[i]; !reflect.DeepEqual(got, want) {
		h.t.Errorf("%s: the status is\n%+v\nwant\n%+v", what, got, want)
	}
}

// checkEvents checks the events since the last call.
func (h *harness) checkEvents(what string, want ...string) {
	h.t.Helper()
	if got := h.takeEvents(); !slices.Equal(got, want) {
		h.t.Errorf("%s: events %q, want %q", what, got, want)
	}
}

// TestPause pauses and resumes a network of each kind, with the API and with
// the file. Meanwhile the next network of that kind, which has the same
// addresses, gets the real ones. All others keep running.
func TestPause(t *testing.T) {
	names := []string{"home", "lab", "corp", "attic"}
	plain := map[string]string{"home": ts("home"), "lab": et("lab"), "corp": ts("corp"), "attic": et("attic")}
	statuses := map[string]network.Status{
		"home": named("100.64.0.9", "100.64.0.1", "home-net.ts.net"), "corp": named("100.64.0.8", "100.64.0.1", "corp-net.ts.net"),
		"lab": named("10.0.0.1", "10.0.0.2"), "attic": named("10.0.0.1", "10.0.0.2"),
	}
	routes := prefixes("10.0.0.0/24", "100.64.0.1/32")
	for _, tt := range []struct {
		name  string // the network to pause
		index int
		kind  network.Kind
		self  string // this device in it
		db    string // its device db
		heir  string // the network with the same addresses
		heirs string // this device in that one

		during  []string // records while it is paused; the heir keeps its fake IP for later
		domains []string // of the system, then
	}{
		{
			"home", 0, network.KindTailscale, "100.64.0.9", "100.64.0.1", "corp", "100.64.0.8",
			[]string{
				"attic 10.0.0.2/32", "corp 100.64.0.1/32", "lab 10.0.0.2/32",
				"corp 100.64.0.1/32=198.19.1.0/32", "attic 10.0.0.2/32=198.19.1.1/32", "corp corp-net.ts.net",
			},
			[]string{"attic", "corp", "corp-net.ts.net", "home", "lab"},
		},
		{
			"lab", 1, network.KindEasyTier, "10.0.0.1", "10.0.0.2", "attic", "10.0.0.1",
			[]string{
				"attic 10.0.0.2/32", "corp 100.64.0.1/32", "home 100.64.0.1/32",
				"corp 100.64.0.1/32=198.19.1.0/32", "attic 10.0.0.2/32=198.19.1.1/32", "corp corp-net.ts.net", "home home-net.ts.net",
			},
			[]string{"attic", "corp", "corp-net.ts.net", "home", "home-net.ts.net", "lab"},
		},
	} {
		fileWith := func(on bool) string {
			var nets []string
			for _, name := range names {
				n := plain[name]
				if on && name == tt.name {
					n = paused(n)
				}
				nets = append(nets, n)
			}
			return file(nets...)
		}
		for how, set := range map[string]func(h *harness, on bool){
			"API":  func(h *harness, on bool) { h.setPaused(tt.name, on) },
			"file": func(h *harness, on bool) { h.reload(fileWith(on)) },
		} {
			t.Run(tt.name+", "+how, func(t *testing.T) {
				forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
					h.start(fileWith(false))
					senders := make(map[string]*sendNetwork)
					for _, name := range names {
						h.net(name).SetStatus(statuses[name])
						senders[name] = h.sender(name)
					}
					received, old, heir := dev.received(t), senders[tt.name], senders[tt.heir]
					running := func(what string) {
						t.Helper()
						settle()
						dev.checkAnswer(t, "db."+tt.name, tt.db)
						dev.inject(t, udp("198.19.0.1", tt.db))
						checkPacket(t, what+", to db."+tt.name, h.sender(tt.name).sent, tt.self, tt.db)
						checkNoPacket(t, what+", to "+tt.heir, heir.sent)
						h.sender(tt.name).deliver(udp(tt.db, tt.self))
						checkPacket(t, what+", from db."+tt.name, received, tt.db, "198.19.0.1")

						fake := dev.ask("db." + tt.heir)
						if !strings.HasPrefix(fake, "198.19.1.") {
							t.Fatalf("%s: db.%s is at %s, want a fake IP", what, tt.heir, fake)
						}
						dev.inject(t, udp("198.19.0.1", fake))
						checkPacket(t, what+", to db."+tt.heir, heir.sent, tt.heirs, tt.db)
						h.checkDomains("attic", "corp", "corp-net.ts.net", "home", "home-net.ts.net", "lab")
					}
					running("at first")
					h.takeEvents()
					changed, cancel := h.c.SubscribeStatus()
					defer cancel()

					set(h, true)
					h.checkEvents("pausing", "Close "+tt.name)
					if !pending(changed) {
						t.Error("no signal after pausing")
					}
					h.checkPaused("at once", tt.index, tt.name, tt.kind)
					settle()
					for _, what := range []string{"paused", "later"} {
						h.checkPaused(what, tt.index, tt.name, tt.kind)
						if got := h.names(); !slices.Equal(got, names) {
							t.Errorf("%s: networks %q, want %q", what, got, names)
						}
						dev.checkAnswer(t, "db."+tt.name, "RCodeServerFailure")
						h.checkDomains(tt.domains...)
						h.checkRecorded(what, tt.during...)

						dev.checkAnswer(t, "db."+tt.heir, tt.db)
						dev.inject(t, udp("198.19.0.1", tt.db))
						checkPacket(t, what+", to db."+tt.heir, heir.sent, tt.heirs, tt.db)
						checkNoPacket(t, what+", to db."+tt.name, old.sent)
						heir.deliver(udp(tt.db, tt.heirs))
						checkPacket(t, what+", from db."+tt.heir, received, tt.db, "198.19.0.1")
						checkDelivered(t, what+", from db."+tt.name, received, old, 0, udp(tt.db, tt.self))
						time.Sleep(2 * checkInterval)
					}
					h.checkEvents("paused for a while")

					pending(changed)
					set(h, false)
					h.checkEvents("resuming", "Start "+tt.name)
					if !pending(changed) {
						t.Error("no signal after resuming")
					}
					if s := h.c.Status().Networks[tt.index]; s.Name != tt.name || s.Paused {
						t.Errorf("resumed: %+v", s)
					}
					h.net(tt.name).SetStatus(statuses[tt.name])
					running("resumed")
					h.checkEvents("then")
					for _, name := range names {
						if name != tt.name && h.sender(name) != senders[name] {
							t.Errorf("%s is another network now", name)
						}
					}
					syncs := dev.takeSyncs()
					if got := syncs[len(syncs)-1].want; !slices.Equal(got, routes) {
						t.Errorf("routes %v, want %v", got, routes)
					}
				})
			})
		}
	}
}

// TestPausedDomains checks what corp gets of the domains of a paused network
// if it has them too: its MagicDNS suffix, but not its name or one below it.
func TestPausedDomains(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), et("lab"), ts("corp")))
		check := h.setTrap(dev)
		h.setHome(homeStatus)
		h.net("lab").SetStatus(named("10.0.0.1", "10.0.0.2"))
		h.net("corp").SetStatus(claiming("home-net.ts.net", "home", "db.home", "lab", "db.lab"))
		settle()
		names := []problem.Problem{lost("db.home", "corp", "home"), lost("db.lab", "corp", "lab"), lost("home", "corp", "home")}
		running := append(slices.Clone(names), lost("home-net.ts.net", "corp", "home"), lost("lab", "corp", "lab"))
		domains := []string{"corp", "corp-net.ts.net", "home", "home-net.ts.net", "lab"}
		check("running", domains, "db.home-net.ts.net "+homeDB, "db.home "+homeDB, "db.lab 10.0.0.2")
		h.checkProblems(running...)

		h.setPaused("home", true)
		h.setPaused("lab", true)
		settle()
		check("paused", domains, "db.home-net.ts.net "+trap, "db.home RCodeServerFailure", "nas.home RCodeServerFailure",
			"db.lab RCodeServerFailure", "nas.lab RCodeServerFailure")
		h.checkProblems(append(names, lost("lab", "corp", "lab"))...)

		h.setPaused("home", false)
		h.setPaused("lab", false)
		check = h.setTrap(dev)
		h.setHome(homeStatus)
		h.net("lab").SetStatus(named("10.0.0.1", "10.0.0.2"))
		settle()
		check("resumed", domains, "db.home-net.ts.net "+homeDB, "db.home "+homeDB, "db.lab 10.0.0.2")
		h.checkProblems(running...)
	})
}

// TestPausedPrefix checks that nothing is routed for a paused EasyTier
// network, unlike for one that failed.
func TestPausedPrefix(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(et("lab")))
		h.net("lab").SetStatus(named("10.0.0.1", "10.0.0.2"))
		for _, tt := range []struct {
			paused bool
			routes []string
		}{{false, []string{"10.0.0.0/24"}}, {true, nil}, {false, []string{"10.0.0.0/24"}}} {
			h.setPaused("lab", tt.paused)
			settle()
			syncs := dev.takeSyncs()
			if got := syncs[len(syncs)-1].want; !slices.Equal(got, prefixes(tt.routes...)) {
				t.Errorf("paused %v: routes %v, want %v", tt.paused, got, tt.routes)
			}
		}
	})
}

// TestPausedAtStart checks a network that the file pauses when the daemon
// starts: it stays paused, and the records that it has from before go.
func TestPausedAtStart(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		h.startBoth()
		h, dev := h.restart()
		h.checkRecorded("before the start", bothRecs...)
		h.start(file(paused(ts("a")), ts("b")))
		h.checkEvents("the start", "Start b")
		h.net("b").SetStatus(statusB)
		settle()
		h.checkRecorded("after the start", recsB...)
		h.checkPaused("after the start", 0, "a", network.KindTailscale)
		h.checkDomains("a", "b", "b-net.ts.net")
		dev.checkAnswer(t, "db.a", "RCodeServerFailure")
		dev.checkAnswer(t, "db.b", "100.64.0.1")
		dev.checkAnswer(t, "db."+dns.ShortNames, "100.64.0.1") // it does not wait for a

		// Once more, now that nothing is left to delete.
		h, dev = h.restart()
		h.start(readFile(t, h.paths.Config))
		h.net("b").SetStatus(statusB)
		settle()
		h.checkEvents("the second start", "Start b")
		h.checkRecorded("after the second start", recsB...)
		dev.checkAnswer(t, "db.b", "100.64.0.1")

		h.setPaused("a", false)
		h.checkEvents("resuming", "Start a")
		h.net("a").SetStatus(statusA)
		settle()
		dev.checkAnswer(t, "db.a", "100.64.0.1")
	})
	// Even if the daemon stops before it computes anything.
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		h.startBoth()
		h, _ = h.restart()
		h.start(file(paused(ts("a")), ts("b")))
		h, _ = h.restart()
		h.checkRecorded("after closing right away", recsB...)
	})
}

// TestPauseNothingToDo checks that pausing a paused network and resuming one
// that runs changes nothing, not even the file, and that no other operation
// makes Polynet write its records again.
func TestPauseNothingToDo(t *testing.T) {
	writes := countWrites(t)
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		content := "// Two networks\n" + file(paused(ts("a")), ts("b"))
		h.start(content)
		h.net("b").SetStatus(statusB)
		settle()
		b := h.sender("b")
		h.takeEvents()
		writes.Store(0)
		h.setPaused("a", true)
		h.setPaused("b", false)
		if got := readFile(t, h.paths.Config); got != content {
			t.Errorf("the file is\n%s", got)
		}
		h.setInbound("b", true)
		settle()
		h.checkEvents("then")
		h.checkPaused("then", 0, "a", network.KindTailscale)
		if h.sender("b") != b {
			t.Error("b is another network now")
		}
		h.c.mu.Lock()
		forget := h.c.forget
		h.c.mu.Unlock()
		if n := writes.Load(); n != 0 || len(forget) != 0 {
			t.Errorf("the records were written %d times, and those of %q are to go", n, forget)
		}
	})
}

// TestChangesWhilePaused changes the settings of a paused network. They take
// effect when it is resumed.
func TestChangesWhilePaused(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		var made []config.Network
		create := h.c.newNetwork
		h.c.newNetwork = func(n config.Network, port *router.Port) (network.Network, error) {
			made = append(made, n)
			return create(n, port)
		}
		h.start(file(ts("home"), et("lab"), ts("corp")))
		received := dev.received(t)
		h.setPaused("home", true)
		h.setPaused("lab", true)
		h.takeEvents()
		h.switches()
		made = nil

		h.setInbound("home", true)
		h.checkInbound("home open", "home")
		h.checkSwitches("home open", "home true")
		h.setInbound("lab", true)
		h.setInbound("lab", false)
		h.checkInbound("lab closed", "home")
		h.checkSwitches("lab open and closed", "lab true", "lab false")
		h.reload(file(ts("corp"), paused(open(tsHost("home", "renamed"))), paused(etIPv4("lab", "10.0.0.9/24"))))
		h.checkEvents("changing the settings")
		h.checkInbound("other settings", "home")
		if got := h.names(); !slices.Equal(got, []string{"corp", "home", "lab"}) {
			t.Errorf("networks %q", got)
		}
		h.checkPaused("other settings", 2, "lab", network.KindEasyTier)

		h.setPaused("home", false)
		h.setPaused("lab", false)
		h.checkEvents("resuming", "Start home", "Start lab")
		if len(made) != 2 || made[0].Tailscale.Hostname != "renamed" || made[1].EasyTier.IPv4 != "10.0.0.9/24" {
			t.Errorf("created %+v, want both with the new settings", made)
		}
		h.checkInbound("resumed", "home")
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		h.net("lab").SetStatus(joined("10.0.0.9", "10.0.0.2"))
		settle()
		checkDelivered(t, "from home", received, h.sender("home"), 3, knock("100.64.0.1", "100.64.0.9")...)
		checkDelivered(t, "from lab", received, h.sender("lab"), 0, knock("10.0.0.2", "10.0.0.9")...)

		// One of the other kind is paused as well.
		h.setPaused("lab", true)
		h.takeEvents()
		h.reload(file(ts("corp"), open(tsHost("home", "renamed")), paused(ts("lab"))))
		h.checkEvents("another kind")
		h.checkPaused("another kind", 2, "lab", network.KindTailscale)
	})
}

// TestPauseClosesInbound checks that pausing a network that lets connections
// in does not count as switching them off: they are on after it is resumed.
func TestPauseClosesInbound(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(open(ts("home"))))
		received := dev.received(t)
		h.setPaused("home", true)
		h.checkInbound("paused", "home")
		h.setPaused("home", false)
		h.checkInbound("resumed", "home")
		h.checkSwitches("paused and resumed")
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		settle()
		checkDelivered(t, "resumed", received, h.sender("home"), 3, knock("100.64.0.1", "100.64.0.9")...)
	})
}

// TestLoginWhilePaused checks that a paused tailnet can be neither logged in
// nor out, also if it could not be created before.
func TestLoginWhilePaused(t *testing.T) {
	h := newHarness(t)
	h.newErr["broken"] = errors.New("test failure")
	h.start(file(ts("home"), et("lab"), ts("broken")))
	for _, name := range h.names() {
		h.setPaused(name, true)
	}
	h.takeEvents()
	for name, code := range map[string]problem.Code{
		"home": problem.NetworkPaused, "broken": problem.NetworkPaused, "lab": problem.LoginNotSupported,
	} {
		for op, err := range map[string]error{
			"login": h.c.Login(t.Context(), name, "tskey-123"), "logout": h.c.Logout(t.Context(), name),
		} {
			if p := problemOf(t, err); p.Code != code || p.Params[problem.ParamNetwork] != name {
				t.Errorf("%s %s: %v, want %s", op, name, p, code)
			}
		}
	}
	h.checkEvents("logging in and out")

	h.setPaused("home", false)
	if err := h.c.Login(t.Context(), "home", ""); err != nil {
		t.Error(err)
	}
	h.checkEvents("after resuming it", "Start home", "Login home")
}

// TestPausedState checks that nobody touches the state directory of a network
// that is paused and resumed, and that it goes when the network is removed,
// which cannot log out of a tailnet then.
func TestPausedState(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), et("lab"), ts("corp")))
		names := []string{"home", "lab"}
		check := func(what string) {
			t.Helper()
			for _, name := range names {
				if got := readFile(t, filepath.Join(h.paths.NetworkState(name), "key")); got != name {
					t.Errorf("%s: %s's state is %q", what, name, got)
				}
			}
		}
		for _, name := range names {
			if err := os.MkdirAll(h.paths.NetworkState(name), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(h.paths.NetworkState(name), "key"), []byte(name), 0o600); err != nil {
				t.Fatal(err)
			}
			h.setPaused(name, true)
		}
		settle()
		check("paused")
		for _, name := range names {
			h.setPaused(name, false)
		}
		settle()
		check("resumed")

		for _, name := range names {
			h.setPaused(name, true)
		}
		settle()
		h.takeEvents()
		for _, name := range names {
			if err := h.c.RemoveNetwork(t.Context(), name); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(h.paths.NetworkState(name)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("state of %s: %v, want it deleted", name, err)
			}
		}
		settle()
		h.checkEvents("removing them")
		h.checkDomains("corp")
		dev.checkAnswer(t, "db.home", "RCodeRefused")
		if got := h.names(); !slices.Equal(got, []string{"corp"}) {
			t.Errorf("networks %q", got)
		}
	})
}

// TestPauseWithoutTUN checks that networks can be paused although no packets
// are forwarded, and that one that failed has no problems while it is.
func TestPauseWithoutTUN(t *testing.T) {
	h := newHarness(t)
	h.newErr["broken"] = errors.New("test failure")
	h.start(file(ts("home"), et("lab"), ts("broken")))
	h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
	h.takeEvents()
	for i, tt := range []struct {
		name string
		kind network.Kind
	}{{"home", network.KindTailscale}, {"lab", network.KindEasyTier}, {"broken", network.KindTailscale}} {
		h.setPaused(tt.name, true)
		h.checkPaused("paused", i, tt.name, tt.kind)
		if cfg, err := config.Load(h.paths.Config); err != nil || !findNetwork(cfg, tt.name).Paused {
			t.Errorf("%s: the file has %+v, %v", tt.name, cfg, err)
		}
		h.setPaused(tt.name, false)
	}
	h.checkEvents("then", "Close home", "Start home", "Close lab", "Start lab")
	if s := h.c.Status().Networks[2]; s.Paused || s.State != network.Failed || len(s.Problems) != 1 {
		t.Errorf("broken, resumed: %+v", s)
	}
}

// TestSetPausedErrors checks that nothing changes if SetPaused fails.
func TestSetPausedErrors(t *testing.T) {
	h := newHarness(t)
	content := file(paused(ts("home")), et("lab"))
	h.start(content)
	h.takeEvents()
	if p := problemOf(t, h.c.SetPaused(t.Context(), "nowhere", true)); p.Code != problem.NetworkNotFound || p.Params[problem.ParamNetwork] != "nowhere" {
		t.Errorf("another name: %v", p)
	}
	h.write(strings.Replace(content, `"lab"`, `"com"`, 1))
	for _, on := range []bool{true, false} {
		if p := problemOf(t, h.c.SetPaused(t.Context(), "home", on)); p.Code != problem.InvalidConfig || p.Params[problem.ParamField] != "networks[1].name" {
			t.Errorf("an invalid file: %v", p)
		}
	}
	h.checkEvents("then")
	h.checkPaused("then", 0, "home", network.KindTailscale)
}

// TestStatusWhilePausing reads the status while a network is paused and
// resumed, for the race detector.
func TestStatusWhilePausing(t *testing.T) {
	h := newHarnessWith(t, Options{TUN: newFakeTUN(), LocalAddr: testLocal, FakeipRange: testFakeips})
	h.start(file(ts("home"), et("lab")))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if s := h.c.Status().Networks; len(s) != 2 || s[0].Name != "home" || s[1].Paused {
				t.Errorf("the status has %+v", s)
				return
			}
		}
	}()
	for i := range 20 {
		h.setPaused("home", i%2 == 0)
	}
	cancel()
	<-done
}
