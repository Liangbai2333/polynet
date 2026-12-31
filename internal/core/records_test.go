package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/networktest"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// restart closes h's core and returns a harness with a new one for the same
// files.
func (h *harness) restart() (*harness, *fakeTUN) {
	h.t.Helper()
	if err := h.c.Close(context.Background()); err != nil {
		h.t.Fatal(err)
	}
	dev := newFakeTUN()
	return newHarnessIn(h.t, filepath.Dir(h.paths.Config), Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips}), dev
}

func (h *harness) recordsPath() string { return filepath.Join(h.paths.State, "mapping.json") }

// recorded returns the networks in the file, each with its addresses, like
// "a 100.64.0.1/32", then those with a fake IP, like
// "a 100.64.0.1/32=198.19.1.0/32", and then each with its domains, like
// "a a-net.ts.net".
func (h *harness) recorded() []string {
	h.t.Helper()
	var m struct {
		router.Memory
		Domains map[string][]string `json:"domains"`
	}
	if err := json.Unmarshal([]byte(readFile(h.t, h.recordsPath())), &m); err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(m.Claims)) {
		for _, c := range m.Claims[name] {
			out = append(out, fmt.Sprintf("%s %v", name, c.Prefix))
		}
	}
	for _, mapping := range m.Mappings {
		out = append(out, fmt.Sprintf("%s %v=%v", mapping.Network, mapping.Remote, mapping.Local))
	}
	for _, name := range slices.Sorted(maps.Keys(m.Domains)) {
		for _, d := range m.Domains[name] {
			out = append(out, name+" "+d)
		}
	}
	return out
}

func (h *harness) checkRecorded(what string, want ...string) {
	h.t.Helper()
	if got := h.recorded(); !slices.Equal(got, want) {
		h.t.Errorf("%s: the file has\n%q\nwant\n%q", what, got, want)
	}
}

// countWrites counts how often the file is written.
func countWrites(t *testing.T) *atomic.Int32 {
	var n atomic.Int32
	f := writeFile
	t.Cleanup(func() { writeFile = f })
	writeFile = func(path string, data []byte) error {
		n.Add(1)
		return f(path, data)
	}
	return &n
}

// remembered returns the networks in nets, each with the domains in
// Remembered, like recorded.
func remembered(nets []dns.Net) []string {
	var out []string
	for _, n := range nets {
		for _, d := range n.Remembered {
			out = append(out, n.Name+" "+d)
		}
	}
	return out
}

// Two tailnets whose peers called db have the same address.
var (
	statusA  = named("100.64.0.9", "100.64.0.1", "a-net.ts.net")
	statusB  = named("100.64.0.8", "100.64.0.1", "b-net.ts.net")
	bothNets = file(ts("a"), ts("b"))
	recsA    = []string{"a 100.64.0.1/32", "a a-net.ts.net"}
	recsB    = []string{"b 100.64.0.1/32", "b 100.64.0.1/32=198.19.1.0/32", "b b-net.ts.net"}
	bothRecs = []string{"a 100.64.0.1/32", "b 100.64.0.1/32", "b 100.64.0.1/32=198.19.1.0/32", "a a-net.ts.net", "b b-net.ts.net"}
)

// startBoth starts both networks and connects them.
func (h *harness) startBoth() {
	h.t.Helper()
	h.start(bothNets)
	h.net("a").SetStatus(statusA)
	h.net("b").SetStatus(statusB)
	settle()
	h.checkRecorded("after the start", bothRecs...)
}

// TestAddressesSurviveRestart checks that addresses are the same after a
// restart, whichever network connects first.
func TestAddressesSurviveRestart(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startBoth()
		dev.checkAnswer(t, "db.a", "100.64.0.1")
		dev.checkAnswer(t, "db.b", "198.19.1.0")

		h, dev = h.restart()
		h.start(bothNets)
		h.net("b").SetStatus(statusB)
		time.Sleep(time.Hour)
		dev.checkAnswer(t, "db.a", "RCodeServerFailure")
		dev.checkAnswer(t, "db.b", "198.19.1.0")
		h.net("a").SetStatus(statusA)
		settle()
		dev.checkAnswer(t, "db.a", "100.64.0.1")
		dev.checkAnswer(t, "db.b", "198.19.1.0")
	})
}

// TestApplyingKeepsRecords checks that nothing is computed from a part of the
// configuration, however long it takes to apply: that would delete the
// records of the networks that are missing.
func TestApplyingKeepsRecords(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		h.startBoth()

		// Each network takes longer to start than it takes to the next
		// check, and has changes meanwhile.
		h, dev := h.restart()
		slow := func(name string, n *networktest.Network) {
			n.SetStatus(statusA)
			time.Sleep(2 * checkInterval)
			h.checkRecorded("while "+name+" starts", bothRecs...)
		}
		h.mu.Lock()
		h.onMade = slow
		h.mu.Unlock()
		h.start(bothNets)
		for _, s := range dev.takeSyncs() {
			if len(s.want) == 0 {
				t.Errorf("synced at %v without the networks", s.at)
			}
		}
		h.net("b").SetStatus(statusB)
		settle()
		h.checkRecorded("after a slow start", bothRecs...)

		// One restarts, and one is new.
		h.reload(file(tsHost("a", "renamed"), ts("b"), ts("c")))
		h.net("c").SetStatus(network.Status{})
		settle()
		h.checkRecorded("after a slow reload", bothRecs...)

		// Closing takes networks away too.
		for _, name := range []string{"a", "b"} {
			h.net(name).OnCall(func(networktest.Call) { time.Sleep(2 * checkInterval) })
		}
		h.net("a").SetStatus(statusA)
		if err := h.c.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		h.checkRecorded("after closing", bothRecs...)
	})
}

// TestRecordsFile checks when the file is written, and who can read it.
func TestRecordsFile(t *testing.T) {
	writes := countWrites(t)
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		time.Sleep(2 * checkInterval)
		if n := writes.Load(); n != 0 {
			t.Errorf("%d writes before the start", n)
		}
		h.startBoth()
		if n := writes.Load(); n != 1 {
			t.Errorf("%d writes for the start, want 1", n)
		}
		for _, path := range []string{h.recordsPath(), h.paths.State} {
			filestest.Private(t, path)
		}
		if n := h.logged("saved addresses"); n != 0 {
			t.Error("a missing file was logged")
		}

		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(readFile(t, h.recordsPath())), &fields); err != nil {
			t.Fatal(err)
		}
		if got, want := slices.Sorted(maps.Keys(fields)), []string{"claims", "domains", "fakeipRange", "hosts", "mappings"}; !slices.Equal(got, want) {
			t.Errorf("the file has the fields %q, want %q", got, want)
		}

		// Checks and other changes do not write.
		s := statusA
		s.DNSVersion = "2"
		h.net("a").SetStatus(s)
		time.Sleep(10 * checkInterval)
		s.State, s.DNSDomains = network.Connecting, []string{"other.ts.net"}
		h.net("a").SetStatus(s)
		time.Sleep(10 * checkInterval)
		if n := writes.Load(); n != 1 {
			t.Errorf("%d writes without a change", n-1)
		}
		for i, s := range []network.Status{
			named("100.64.0.9", "100.64.0.7", "a-net.ts.net"),
			named("100.64.0.9", "100.64.0.7", "a-net.ts.net", "example.com"),
			named("100.64.0.9", "100.64.0.7", "example.com", "a-net.ts.net"),
			named("100.64.0.9", "100.64.0.7"),
		} {
			h.net("a").SetStatus(s)
			settle()
			if n := int(writes.Load()); n != 2+i {
				t.Errorf("%d writes after change %d, want 1", n-1-i, i)
			}
		}

		// Nor does a network without anything to remember, or a restart.
		h.reload(file(ts("a"), ts("b"), ts("c"), et("lab")))
		settle()
		if n := writes.Load(); n != 5 {
			t.Errorf("%d writes for new networks", n-5)
		}
		h, _ = h.restart()
		h.start(bothNets)
		settle()
		if n := writes.Load(); n != 5 {
			t.Errorf("%d writes for a restart", n-5)
		}
	})
}

// TestNoRecordsWithoutTUN checks that the file is not touched if nothing is
// forwarded.
func TestNoRecordsWithoutTUN(t *testing.T) {
	writes := countWrites(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "state", "mapping.json"), 0o700); err != nil { // reading would warn
		t.Fatal(err)
	}
	h := newHarnessIn(t, dir, Options{})
	h.start(bothNets)
	h.net("a").SetStatus(statusA)
	if err := h.c.RemoveNetwork(t.Context(), "a"); err != nil {
		t.Fatal(err)
	}
	if err := h.c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 0 || h.logged("addresses") != 0 {
		t.Errorf("%d writes; logged %v", writes.Load(), h.log.Recent(100))
	}
}

// TestSaveFails checks that forwarding goes on if the file cannot be
// written, and that writing is tried again until it works.
func TestSaveFails(t *testing.T) {
	writes := countWrites(t)
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		// Not even root can replace a directory with a file.
		path := filepath.Join(dir, "state", "mapping.json")
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		dev := newFakeTUN()
		h := newHarnessIn(t, dir, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
		h.start(bothNets)
		h.net("a").SetStatus(statusA)
		h.net("b").SetStatus(statusB)
		time.Sleep(3*checkInterval + time.Second)
		dev.checkAnswer(t, "db.b", "198.19.1.0")
		dev.inject(t, udp("198.19.0.1", "198.19.1.0"))
		checkPacket(t, "to b", h.sender("b").sent, "100.64.0.8", "100.64.0.1")
		h.checkProblems()
		if n := writes.Load(); n != 4 {
			t.Errorf("tried to write %d times, want once and at 3 checks", n)
		}
		if n := h.logged("cannot save the networks' addresses"); n != 1 {
			t.Errorf("logged %d times, want once", n)
		}

		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * checkInterval)
		h.checkRecorded("after it works again", bothRecs...)
		if n := writes.Load(); n != 5 {
			t.Errorf("%d writes after it works again, want 1", n-4)
		}
	})
}

// TestBadRecords checks that a file that cannot be used does not keep
// anything from starting.
func TestBadRecords(t *testing.T) {
	for name, content := range map[string]string{
		"empty":      "",
		"cut off":    `{"fakeipRange": "198.19.0.0/18", "claims": {"b": [{"pre`,
		"wrong type": `{"fakeipRange": 7}`,
		"wrong domains": `{"fakeipRange": "198.19.0.0/18", "mappings": [{"network": "b", "remote": "100.64.0.1/32",
			"local": "198.19.7.0/32"}], "domains": {"b": "b-net.ts.net"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dir := t.TempDir()
				if err := files.WriteFile(filepath.Join(dir, "state", "mapping.json"), []byte(content)); err != nil {
					t.Fatal(err)
				}
				dev := newFakeTUN()
				h := newHarnessIn(t, dir, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
				h.startBoth() // checks the new content
				time.Sleep(3 * checkInterval)
				if n := h.logged("cannot read the networks' saved addresses"); n != 1 {
					t.Errorf("logged %d times, want once", n)
				}
				dev.checkAnswer(t, "db.b", "198.19.1.0")
			})
		})
	}
}

// TestForget checks what deletes a network's records and what does not.
func TestForget(t *testing.T) {
	nets := netsForDNS(t)
	checkRemembered := func(t *testing.T, records []string) {
		t.Helper()
		want := slices.DeleteFunc(slices.Clone(records), func(r string) bool { return strings.Contains(r, "/") })
		if got := remembered(nets()); !slices.Equal(got, want) {
			t.Errorf("the table was made with the remembered domains %q, want %q", got, want)
		}
	}
	loggedOut := network.Status{State: network.NeedsLogin}
	add := func(t *testing.T, h *harness, name string) {
		t.Helper()
		if err := h.c.AddNetwork(t.Context(), config.Network{Name: name, Tailscale: &config.Tailscale{}}); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(t *testing.T, h *harness, name string) {
		t.Helper()
		if err := h.c.RemoveNetwork(t.Context(), name); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct {
		name string
		do   func(t *testing.T, h *harness)
		want []string
	}{
		{"logout", func(t *testing.T, h *harness) {
			h.login("a").SetLogout(func(context.Context) error {
				h.net("a").SetStatus(loggedOut)
				return nil
			})
			if err := h.c.Logout(t.Context(), "a"); err != nil {
				t.Fatal(err)
			}
		}, recsB},
		{"failed logout", func(t *testing.T, h *harness) {
			h.login("a").SetLogoutError(errors.New("no answer"))
			if h.c.Logout(t.Context(), "a") == nil {
				t.Error("no error")
			}
		}, bothRecs},
		{"expired login", func(t *testing.T, h *harness) { h.net("a").SetStatus(loggedOut) }, bothRecs},
		{"disconnected", func(t *testing.T, h *harness) {
			s := statusA
			s.State = network.Connecting
			h.net("a").SetStatus(s)
		}, bothRecs},
		{"failed", func(t *testing.T, h *harness) { h.net("a").SetStatus(network.Status{State: network.Failed}) }, bothRecs},
		{"other settings", func(t *testing.T, h *harness) { h.reload(file(tsHost("a", "renamed"), ts("b"))) }, bothRecs},
		{"removed", func(t *testing.T, h *harness) { remove(t, h, "a") }, recsB},
		{"removed from the file", func(t *testing.T, h *harness) { h.reload(file(ts("b"))) }, recsB},
		{"removed and added at once", func(t *testing.T, h *harness) {
			remove(t, h, "a")
			add(t, h, "a")
		}, recsB},
		{"removed and added at once, in the file", func(t *testing.T, h *harness) {
			h.reload(file(ts("b")))
			h.reload(bothNets)
		}, recsB},
		{"another kind of network", func(t *testing.T, h *harness) { h.reload(file(et("a"), ts("b"))) }, recsB},
		{"another kind of network, and back at once", func(t *testing.T, h *harness) {
			h.reload(file(et("a"), ts("b")))
			h.reload(bothNets)
		}, recsB},
		{"paused", func(t *testing.T, h *harness) { h.setPaused("a", true) }, recsB},
		{"paused in the file", func(t *testing.T, h *harness) { h.reload(file(paused(ts("a")), ts("b"))) }, recsB},
		{"paused with other settings", func(t *testing.T, h *harness) {
			h.reload(file(paused(tsHost("a", "renamed")), ts("b")))
		}, recsB},
		{"paused and resumed at once", func(t *testing.T, h *harness) {
			h.setPaused("a", true)
			h.setPaused("a", false)
		}, recsB},
		{"the one with a fake IP, paused", func(t *testing.T, h *harness) { h.setPaused("b", true) }, recsA},
		{"the one with a fake IP", func(t *testing.T, h *harness) {
			remove(t, h, "b")
			add(t, h, "b")
		}, recsA},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				h.startBoth()
				tt.do(t, h)
				settle()
				h.checkRecorded("after it", tt.want...)
				checkRemembered(t, tt.want)
				time.Sleep(2 * checkInterval)
				h.checkRecorded("later", tt.want...)
				checkRemembered(t, tt.want)
			})
			forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
				h.startBoth()
				tt.do(t, h)
				h, _ = h.restart()
				h.checkRecorded("after closing right away", tt.want...)
			})
		})
	}
}

// TestForgetWhileComputing checks that logging out also deletes the records
// if the tables are being computed from the old status at that moment.
func TestForgetWhileComputing(t *testing.T) {
	nets := netsForDNS(t)
	for name, during := range map[string]func(h *harness, dev *fakeTUN, logout func()){
		"reading the other status": func(h *harness, _ *fakeTUN, logout func()) { h.sender("b").onStatus.Store(&logout) },
		"changing the routes": func(_ *harness, dev *fakeTUN, logout func()) {
			dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
				dev.setSync(nil)
				logout()
				return nil, nil
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.startBoth()
				h.login("a").SetLogout(func(context.Context) error {
					h.net("a").SetStatus(network.Status{State: network.NeedsLogin})
					return nil
				})
				logouts := 0
				during(h, dev, func() {
					logouts++
					if err := h.c.Logout(t.Context(), "a"); err != nil {
						t.Error(err)
					}
				})
				h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1", "a.example.com"))
				settle()
				settle()
				if logouts != 1 {
					t.Errorf("logged out %d times", logouts)
				}
				h.checkRecorded("after it", recsB...)
				if got, want := remembered(nets()), []string{"b b-net.ts.net"}; !slices.Equal(got, want) {
					t.Errorf("remembered domains %q, want %q", got, want)
				}
			})
		})
	}
}

// TestRememberedDomains checks which domains are remembered for a network as
// its state changes: those from the last time it was connected.
func TestRememberedDomains(t *testing.T) {
	nets := netsForDNS(t)
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		many := make([]string, 1500)
		for i := range many {
			many[i] = fmt.Sprintf("d%d.example.com", len(many)-i)
		}
		status := func(state network.State, self string, domains ...string) network.Status {
			s := joined(self)
			s.State, s.DNSDomains = state, domains
			return s
		}
		h.start(file(ts("a"), ts("b")))
		h.net("b").SetStatus(statusB)
		for _, tt := range []struct {
			what   string
			status network.Status
			want   []string
		}{
			{"never connected", status(network.Connecting, "100.64.0.9", "x.ts.net"), nil},
			{"connected", status(network.Connected, "100.64.0.9", "a-net.ts.net", "example.org", "example.com"),
				[]string{"a-net.ts.net", "example.org", "example.com"}},
			{"connecting again", status(network.Connecting, "100.64.0.9", "a-net.ts.net"),
				[]string{"a-net.ts.net", "example.org", "example.com"}},
			{"login expired", status(network.NeedsLogin, ""), []string{"a-net.ts.net", "example.org", "example.com"}},
			{"connected, but still without addresses", status(network.Connected, ""),
				[]string{"a-net.ts.net", "example.org", "example.com"}},
			{"connected with others", status(network.Connected, "100.64.0.9", "example.com", "a-net.ts.net"),
				[]string{"example.com", "a-net.ts.net"}},
			{"failed", status(network.Failed, ""), []string{"example.com", "a-net.ts.net"}},
			{"connected with too many", status(network.Connected, "100.64.0.9", many...), many[:1000]},
			{"connected without any", status(network.Connected, "100.64.0.9"), nil},
			{"connected only with IPv6", status(network.Connected, "fd7a:115c:a1e0::9", "a-net.ts.net"), []string{"a-net.ts.net"}},
		} {
			h.net("a").SetStatus(tt.status)
			settle()
			if got := nets()[0].Remembered; !slices.Equal(got, tt.want) {
				t.Errorf("%s: %d domains %.80q, want %d domains %.80q", tt.what, len(got), got, len(tt.want), tt.want)
			}
			if got := nets()[1].Remembered; !slices.Equal(got, statusB.DNSDomains) {
				t.Errorf("%s: the other network has %q", tt.what, got)
			}
			var want []string
			for _, d := range tt.want {
				want = append(want, "a "+d)
			}
			got := slices.DeleteFunc(h.recorded(), func(r string) bool { return strings.Contains(r, "/") })
			if !slices.Equal(got, append(want, "b b-net.ts.net")) {
				t.Errorf("%s: the file has %d domains %.80q", tt.what, len(got), got)
			}
		}
	})
}

// TestDomainsSurviveRestart checks that the domains of a network that is not
// connected yet are remembered after a restart, even if it cannot be created
// or the fake IP range is another one, but not if it is not in the
// configuration any more.
func TestDomainsSurviveRestart(t *testing.T) {
	nets := netsForDNS(t)
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		check := func(what string, want ...string) {
			t.Helper()
			if got := remembered(nets()); !slices.Equal(got, want) {
				t.Errorf("%s: remembered domains %q, want %q", what, got, want)
			}
		}
		h.startBoth()

		h, _ = h.restart()
		h.start(bothNets)
		settle()
		check("before any is connected", "a a-net.ts.net", "b b-net.ts.net")
		h.net("b").SetStatus(statusB)
		time.Sleep(time.Hour)
		check("only the later one connected", "a a-net.ts.net", "b b-net.ts.net")

		h, _ = h.restart()
		h.newErr["a"] = errors.New("no such directory")
		h.start(bothNets)
		settle()
		check("one cannot be created", "a a-net.ts.net", "b b-net.ts.net")

		if err := h.c.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		// As if the fake IP range had been 198.18.0.0/18 before.
		saved := strings.ReplaceAll(readFile(t, h.recordsPath()), "198.19.1.0", "198.18.7.0")
		if err := files.WriteFile(h.recordsPath(), []byte(strings.ReplaceAll(saved, "198.19.", "198.18."))); err != nil {
			t.Fatal(err)
		}
		h, _ = h.restart()
		h.start(bothNets)
		h.net("b").SetStatus(statusB)
		settle()
		check("another fake IP range", "a a-net.ts.net", "b b-net.ts.net")
		h.checkRecorded("another fake IP range", bothRecs...)

		h, _ = h.restart()
		h.start(file(ts("b")))
		settle()
		check("one is gone", "b b-net.ts.net")
		h.checkRecorded("one is gone", recsB...)
	})
}

// TestShortNamesStay checks that a short name does not lead to a later network
// while the first one with the name is away, also after a restart, but does
// once the first one is given up.
func TestShortNamesStay(t *testing.T) {
	const name, a, b, nowhere = "db." + dns.ShortNames, "100.64.0.1", "198.19.1.0", "198.19.0.2"
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.startBoth()
		dev.checkAnswer(t, name, a)
		away := statusA
		away.State = network.Connecting
		h.net("a").SetStatus(away)
		time.Sleep(keepHostsFor + time.Second)
		dev.checkAnswer(t, name, nowhere)

		h, dev = h.restart()
		h.start(bothNets)
		h.net("b").SetStatus(statusB)
		settle()
		dev.checkAnswer(t, "db.b", b)
		dev.checkAnswer(t, name, nowhere)

		// The device has another name now.
		renamed := named("100.64.0.9", "100.64.0.1", "a-net.ts.net")
		renamed.Peers[0].Name = "nas"
		h.net("a").SetStatus(renamed)
		settle()
		dev.checkAnswer(t, name, b)
		if text := readFile(t, h.recordsPath()); !strings.Contains(text, `"hosts":{"a":["nas"]`) {
			t.Errorf("the file has %s, want the new name", text)
		}
		h.net("a").SetStatus(statusA)
		settle()
		dev.checkAnswer(t, name, a)

		h.login("a").SetLogout(func(context.Context) error {
			h.net("a").SetStatus(network.Status{State: network.NeedsLogin})
			return nil
		})
		if err := h.c.Logout(t.Context(), "a"); err != nil {
			t.Fatal(err)
		}
		settle()
		// With the name, b has got the address that was only a's before.
		dev.checkAnswer(t, name, a)
		if got, err := h.c.Resolve(t.Context(), "db"); err != nil || len(got) != 1 || got[0].Network != "b" {
			t.Errorf("after the logout, db is %v, %v; want the one in b", got, err)
		}
		if text := readFile(t, h.recordsPath()); strings.Contains(text, `"hosts":{"a"`) || !strings.Contains(text, `"hosts":{"b":["db"`) {
			t.Errorf("the file has %s, want only the hosts of b", text)
		}
	})
}

// TestFileWithoutDomains checks that a file from before domains were in it can
// still be used.
func TestFileWithoutDomains(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		if err := files.WriteFile(filepath.Join(dir, "state", "mapping.json"), []byte(`{"fakeipRange":"198.19.0.0/18",`+
			`"claims":{"a":[{"prefix":"100.64.0.1/32"}],"b":[{"prefix":"100.64.0.1/32"}]},`+
			`"mappings":[{"network":"b","remote":"100.64.0.1/32","local":"198.19.7.0/32"}]}`)); err != nil {
			t.Fatal(err)
		}
		dev := newFakeTUN()
		h := newHarnessIn(t, dir, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
		h.start(bothNets)
		h.net("b").SetStatus(statusB)
		settle()
		dev.checkAnswer(t, "db.b", "198.19.7.0")
		h.checkRecorded("after the start", "a 100.64.0.1/32", "b 100.64.0.1/32", "b 100.64.0.1/32=198.19.7.0/32", "b b-net.ts.net")
		if n := h.logged("saved addresses"); n != 0 {
			t.Error("the file was not accepted")
		}
	})
}

// TestDomainsSavedFirst checks that new domains are in the file before a table
// has them.
func TestDomainsSavedFirst(t *testing.T) {
	nets := netsForDNS(t)
	forwarding(t, func(t *testing.T, h *harness, _ *fakeTUN) {
		h.startBoth()
		defer func(f func(string, []byte) error) { writeFile = f }(writeFile)
		write, wrote := writeFile, false
		writeFile = func(path string, data []byte) error {
			if got := nets()[0].Remembered; !slices.Equal(got, statusA.DNSDomains) {
				t.Errorf("a table has %q before the file does", got)
			}
			wrote = true
			return write(path, data)
		}
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1", "a-net.ts.net", "example.com"))
		settle()
		if got, want := nets()[0].Remembered, []string{"a-net.ts.net", "example.com"}; !wrote || !slices.Equal(got, want) {
			t.Errorf("wrote the file: %v; the table has %q, want %q", wrote, got, want)
		}
	})
}

// TestWallClock checks that remembered times are those of the wall clock: the
// monotonic one stops while the device sleeps, and then a week would take
// longer. It runs in real time, because times in a synctest bubble have no
// monotonic part.
func TestWallClock(t *testing.T) {
	h := newHarnessWith(t, Options{TUN: newFakeTUN(), LocalAddr: testLocal, FakeipRange: testFakeips})
	h.start(file(ts("a")))
	h.net("a").SetStatus(statusA)
	saved := func(text string) func() bool {
		return func() bool {
			b, err := os.ReadFile(h.recordsPath())
			return err == nil && strings.Contains(string(b), text)
		}
	}
	waitUntil(t, "the address in the file", saved("100.64.0.1"))
	h.net("a").SetStatus(joined("100.64.0.9"))
	waitUntil(t, "the time in the file", saved("missingSince"))
	h.c.Close(context.Background()) // memory is not in use any more
	claims := h.c.fwd.records.now.Claims["a"]
	if len(claims) != 1 || claims[0].MissingSince.IsZero() || claims[0].MissingSince != claims[0].MissingSince.Round(0) {
		t.Errorf("claims %v, want one that is missing since a time without a monotonic part", claims)
	}
}

func TestWithoutPath(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(dir, "x"),              // the rename fails
		filepath.Join(dir, "x", "\x00", "y"), // no such directory can exist
	} {
		var texts []string
		for range 2 {
			err := files.WriteFile(path, nil)
			short := withoutPath(err)
			if err == nil || strings.Contains(short.Error(), dir) || errors.Unwrap(short) == nil {
				t.Errorf("withoutPath(%v) = %v", err, short)
			}
			texts = append(texts, short.Error())
		}
		if texts[0] != texts[1] {
			t.Errorf("the same error twice gives %q", texts)
		}
	}
	other := errors.New("other")
	if withoutPath(other) != other || withoutPath(nil) != nil {
		t.Error("withoutPath changes other errors")
	}
}
