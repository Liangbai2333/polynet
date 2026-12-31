package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"tailscale.com/ipn"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// tsURL is a tailnet in the configuration file with a control server.
func tsURL(name, url string) string {
	return fmt.Sprintf(`{"name": %q, "tailscale": {"controlUrl": %q}}`, name, url)
}

func (h *harness) update(n config.Network) {
	h.t.Helper()
	if err := h.c.UpdateNetwork(h.t.Context(), n); err != nil {
		h.t.Fatal(err)
	}
}

// writeState puts a file into the state directory of each network, as if it had
// a login there.
func (h *harness) writeState(names ...string) {
	h.t.Helper()
	for _, name := range names {
		if err := os.MkdirAll(h.paths.NetworkState(name), 0o700); err != nil {
			h.t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(h.paths.NetworkState(name), "login"), nil, 0o600); err != nil {
			h.t.Fatal(err)
		}
	}
}

// hasState reports whether the file from writeState is there.
func (h *harness) hasState(name string) bool {
	_, err := os.Stat(filepath.Join(h.paths.NetworkState(name), "login"))
	return err == nil
}

// TestNetworkConfig checks that NetworkConfig returns what the file has, rather
// than what is running, without the secret, and the hostname that the network
// gets without one.
func TestNetworkConfig(t *testing.T) {
	h := newHarness(t)
	const machine = "An-Office-Mac-With-A-Name-That-Is-Too-Long-For-Any-Of-The-Networks.local"
	h.c.opts.DeviceName = func() (string, error) { return machine, nil }
	h.start(file(ts("a"), et("b")))
	h.takeEvents()
	h.write(`{"networks": [
		{"name": "a", "inbound": true, "paused": true, "tailscale": {"controlUrl": "https://hs.test", "hostname": "mac", "acceptRoutes": false}},
		{"name": "b", "easytier": {"networkName": "n", "networkSecret": "` + testSecret + `", "peers": ["tcp://a.test:1"], "ipv4": "10.0.0.2/24", "hostname": "box", "publicRoutes": ["203.0.113.0/24"]}},
		{"name": "c", "tailscale": {}},
	]}`)
	for _, want := range []config.Network{
		{Name: "a", Inbound: true, Paused: true, Tailscale: &config.Tailscale{ControlURL: "https://hs.test", Hostname: "mac", AcceptRoutes: new(false)}},
		{Name: "b", EasyTier: &config.EasyTier{
			NetworkName: "n", Peers: []string{"tcp://a.test:1"}, IPv4: "10.0.0.2/24", Hostname: "box", PublicRoutes: []string{"203.0.113.0/24"},
		}},
		{Name: "c", Tailscale: &config.Tailscale{}},
	} {
		got, hostname, err := h.c.NetworkConfig(want.Name)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v %+v %+v", want.Name, got, got.Tailscale, got.EasyTier)
		}
		var used string
		if got.Tailscale != nil {
			got.Tailscale.Hostname = ""
			c, _ := tailscaleSettings(got, h.c.env(nil))
			used = c.Hostname
		} else {
			got.EasyTier.Hostname = ""
			c, _ := easyTierSettings(got, h.c.env(nil))
			used = c.Hostname
		}
		if length := map[bool]int{true: 63, false: 32}[got.Tailscale != nil]; hostname != used || hostname != machine[:length] {
			t.Errorf("%s: hostname %q, want %q, which the network gets", want.Name, hostname, used)
		}
	}
	h.checkEvents("reading the settings")

	_, _, err := h.c.NetworkConfig("d")
	if p := problemOf(t, err); p.Code != problem.NetworkNotFound || p.Params[problem.ParamNetwork] != "d" {
		t.Errorf("a network that is not there: %v", err)
	}
	// However the file is broken, the error does not quote it.
	for _, content := range []string{
		`{"networks": [` + et("b"),
		`{"networks": [{"name": "b", "easytier": {"networkSecret": "` + testSecret,
		`{"networks": [{"name": "b", "easytier": {"networkSecret": ` + testSecret + `}}]}`,
		`{"networks": [{"name": "b", "easytier": {"networkSecret": "` + testSecret + `"}}]}`,
		`{"networks": [{"name": "b", "easytier": "` + testSecret + `"}]}`,
		strings.Replace(file(et("b")), `"10.0.0.1/24"`, `"`+testSecret+`"`, 1),
	} {
		h.write(content)
		n, hostname, err := h.c.NetworkConfig("b")
		var pe *problem.Error
		if !errors.As(err, &pe) || pe.Problems[0].Code != problem.InvalidConfig || !reflect.DeepEqual(n, config.Network{}) || hostname != "" {
			t.Errorf("a broken file: %+v, %q, %v", n, hostname, err)
		}
		if pe != nil && strings.Contains(fmt.Sprintf("%v %#v %v", pe, pe.Problems, pe.Err), testSecret) {
			t.Errorf("the error has the secret: %+v", err)
		}
	}
	if err := os.Remove(h.paths.Config); err != nil {
		t.Fatal(err)
	}
	if _, _, err = h.c.NetworkConfig("a"); problemOf(t, err).Code != problem.NetworkNotFound {
		t.Errorf("no file: %v", err)
	}
	if err := os.Mkdir(h.paths.Config, 0o700); err != nil {
		t.Fatal(err)
	}
	var pe *problem.Error
	if _, _, err = h.c.NetworkConfig("a"); err == nil || errors.As(err, &pe) {
		t.Errorf("a file that cannot be read: %v, want an internal error", err)
	}
}

// TestNetworkConfigDoesNotWait checks that NetworkConfig works during an
// operation, and after Close as Status does.
func TestNetworkConfigDoesNotWait(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), et("b")))
	began, release := block(h, "a")
	defer release()
	done := make(chan error, 1)
	go func() { done <- h.c.RemoveNetwork(context.Background(), "a") }()
	<-began
	read := make(chan error, 2)
	go func() {
		for _, name := range []string{"b", "a"} {
			_, _, err := h.c.NetworkConfig(name)
			read <- err
		}
	}()
	for _, want := range []problem.Code{"", problem.NetworkNotFound} { // the file has a no more
		select {
		case err := <-read:
			if want == "" && err != nil || want != "" && problemOf(t, err).Code != want {
				t.Errorf("during an operation: %v, want %q", err, want)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("NetworkConfig waits for the operation")
		}
	}
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := h.c.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, _, err := h.c.NetworkConfig("b"); err != nil || n.Name != "b" {
		t.Errorf("after Close: %+v, %v", n, err)
	}
}

// TestUpdateNetwork changes the settings of one network of several. Only that
// one restarts, with the new settings.
func TestUpdateNetwork(t *testing.T) {
	h := newHarness(t)
	made := make(map[string]config.Network)
	create := h.c.newNetwork
	h.c.newNetwork = func(n config.Network, port *router.Port) (network.Network, error) {
		made[n.Name] = n
		return create(n, port)
	}
	h.start("// Mine\n" + file(open(ts("a")), et("b"), ts("c"), paused(ts("d"))))
	h.writeState("a", "b", "c", "d")
	h.takeEvents()

	h.update(config.Network{Name: "a", Tailscale: &config.Tailscale{Hostname: "mac"}})
	h.checkEvents("another hostname", "Close a", "Start a")
	if n := made["a"]; n.Tailscale.Hostname != "mac" || !n.Inbound {
		t.Errorf("a runs with %+v %+v", n, n.Tailscale)
	}
	h.checkInbound("another hostname", "a")

	lab := config.EasyTier{NetworkName: "other", Peers: []string{"tcp://127.0.0.1:1"}, IPv4: "10.0.0.9/24"}
	h.update(config.Network{Name: "b", EasyTier: &lab})
	h.checkEvents("no new secret", "Close b", "Start b")
	if e := made["b"].EasyTier; e.NetworkName != "other" || e.IPv4 != "10.0.0.9/24" || e.NetworkSecret != testSecret {
		t.Error("b does not run with the new settings and the old secret")
	}
	lab.NetworkSecret = testSecret + "-2"
	h.update(config.Network{Name: "b", EasyTier: &lab})
	h.checkEvents("a new secret", "Close b", "Start b")
	if e := made["b"].EasyTier; e.NetworkSecret != testSecret+"-2" {
		t.Error("b does not run with the new secret")
	}
	if n, _, err := h.c.NetworkConfig("b"); err != nil || n.EasyTier.NetworkSecret != "" {
		t.Errorf("the new secret can be read: %v", err)
	}

	// A paused one stays paused, until it is resumed with the new settings.
	h.update(config.Network{Name: "d", Tailscale: &config.Tailscale{Hostname: "box"}})
	h.checkEvents("a paused network")
	h.checkPaused("a paused network", 3, "d", network.KindTailscale)
	h.setPaused("d", false)
	h.checkEvents("resuming", "Start d")
	if n := made["d"]; n.Tailscale.Hostname != "box" {
		t.Errorf("d runs with %+v", n.Tailscale)
	}

	// Nothing is different.
	content := readFile(t, h.paths.Config)
	h.update(config.Network{Name: "a", Tailscale: &config.Tailscale{ControlURL: ipn.DefaultControlURL, Hostname: "mac", AcceptRoutes: new(true)}})
	h.update(config.Network{Name: "b", EasyTier: &config.EasyTier{
		NetworkName: "other", Peers: []string{"tcp://127.0.0.1:1"}, IPv4: "10.0.0.9/24", AcceptRoutes: new(true), PublicRoutes: []string{},
	}})
	h.checkEvents("nothing is different")
	if got := readFile(t, h.paths.Config); got != content || !strings.HasPrefix(got, "// Mine\n") {
		t.Errorf("the file is\n%s\nwas\n%s", got, content)
	}
	if got := h.names(); !slices.Equal(got, []string{"a", "b", "c", "d"}) {
		t.Errorf("networks %q", got)
	}
	for _, name := range h.names() {
		if !h.hasState(name) {
			t.Errorf("the state of %s is gone", name)
		}
	}
}

func TestUpdateNetworkErrors(t *testing.T) {
	h := newHarness(t)
	content := file(ts("a"), et("b"))
	h.start(content)
	h.takeEvents()
	invalid := func(field, reason string) problem.Problem {
		return problem.Problem{Code: problem.InvalidConfig, Params: map[string]string{problem.ParamField: field, problem.ParamReason: reason}}
	}
	for _, tt := range []struct {
		n    config.Network
		want problem.Problem
	}{
		{config.Network{Name: "c", Tailscale: &config.Tailscale{}}, problem.Problem{
			Code: problem.NetworkNotFound, Params: map[string]string{problem.ParamNetwork: "c"},
		}},
		{config.Network{Name: "b", Tailscale: &config.Tailscale{}}, invalid("networks[1]", problem.ReasonOtherKind)},
		{config.Network{Name: "b"}, invalid("networks[1]", problem.ReasonKindCount)},
		{config.Network{Name: "a", Tailscale: &config.Tailscale{Hostname: "my mac"}}, invalid("networks[0].tailscale.hostname", problem.ReasonInvalid)},
		{
			config.Network{Name: "b", EasyTier: &config.EasyTier{NetworkName: "b", NetworkSecret: testSecret, Peers: []string{"tcp://a.test:1"}, IPv4: testSecret}},
			invalid("networks[1].easytier.ipv4", problem.ReasonInvalid),
		},
	} {
		err := h.c.UpdateNetwork(t.Context(), tt.n)
		if p := problemOf(t, err); !reflect.DeepEqual(p, tt.want) {
			t.Errorf("%+v: %+v, want %+v", tt.n, p, tt.want)
		}
		if got := readFile(t, h.paths.Config); got != content {
			t.Errorf("%+v: the file is\n%s", tt.n, got)
		}
	}
	h.checkEvents("refused")

	// As with every change, the whole file must be right.
	h.write(`{"networks": [` + ts("a") + `], "colour": 1}`)
	err := h.c.UpdateNetwork(t.Context(), config.Network{Name: "a", Tailscale: &config.Tailscale{Hostname: "mac"}})
	if p := problemOf(t, err); !reflect.DeepEqual(p, invalid("colour", problem.ReasonUnknownField)) {
		t.Errorf("a file with another mistake: %+v", p)
	}
	h.checkEvents("a file with another mistake")
}

// TestReloadSameSettings checks that a network does not restart when the file
// says the same in other words.
func TestReloadSameSettings(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), et("b")))
	h.writeState("a")
	h.takeEvents()
	h.reload(file(strings.Replace(et("b"), `"ipv4"`, `"publicRoutes": [], "acceptRoutes": true, "ipv4"`, 1),
		`{"name": "a", "tailscale": {"controlUrl": "https://login.tailscale.com/", "hostname": "", "acceptRoutes": true}}`))
	h.checkEvents("the same settings")
	if got := h.names(); !slices.Equal(got, []string{"b", "a"}) || !h.hasState("a") {
		t.Errorf("networks %q", got)
	}
	h.reload(file(et("b"), `{"name": "a", "tailscale": {"acceptRoutes": false}}`))
	h.checkEvents("other settings", "Close a", "Start a")
}

// TestChangeControlServer gives a another control server, with the API and with
// the file. It starts without anything from the old tailnet: its login, its
// addresses or its domains. b keeps running.
func TestChangeControlServer(t *testing.T) {
	const url = "https://hs.test"
	for how, change := range map[string]func(h *harness){
		"API": func(h *harness) {
			h.update(config.Network{Name: "a", Tailscale: &config.Tailscale{ControlURL: url}})
		},
		"file": func(h *harness) { h.reload(file(tsURL("a", url), ts("b"))) },
	} {
		t.Run(how, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.startBoth()
				h.writeState("a", "b")
				created := h.c.newNetwork
				h.c.newNetwork = func(n config.Network, port *router.Port) (network.Network, error) {
					if _, err := os.Stat(h.paths.NetworkState("a")); !errors.Is(err, os.ErrNotExist) {
						t.Errorf("%s is created with the old state of a: %v", n.Name, err)
					}
					return created(n, port)
				}
				a, b := h.sender("a"), h.sender("b")
				h.takeEvents()
				change(h)
				h.checkEvents("the change", "Logout a", "Close a", "Start a")
				if h.sender("a") == a || h.sender("b") != b {
					t.Error("a must be a new network, and b the same as before")
				}
				if !h.hasState("b") {
					t.Error("the state of b is gone")
				}
				settle()
				h.checkRecorded("after the change", recsB...)
				h.checkDomains("a", "b", "b-net.ts.net")
				dev.checkAnswer(t, "db.a", "RCodeServerFailure")
				dev.checkAnswer(t, "db.b", "100.64.0.1") // a does not have it any more

				// The new login stays when something else changes.
				h.c.newNetwork = created
				h.writeState("a")
				h.update(config.Network{Name: "a", Tailscale: &config.Tailscale{ControlURL: url, Hostname: "mac"}})
				h.checkEvents("another hostname", "Close a", "Start a")
				// So it does with the same URL in other words.
				h.reload(file(tsURL("a", "https://HS.test/"), ts("b")))
				h.checkEvents("the same server", "Close a", "Start a")
				if !h.hasState("a") {
					t.Error("the login is gone, but the server is the same")
				}
			})
		})
	}
}

// TestChangeControlServerPaused changes the control server of a tailnet that is
// paused, and of one that is paused at the same time.
func TestChangeControlServerPaused(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), paused(ts("b"))))
	h.writeState("a", "b")
	h.takeEvents()
	h.update(config.Network{Name: "b", Tailscale: &config.Tailscale{ControlURL: "https://hs.test"}})
	h.checkEvents("b is paused already")
	h.checkPaused("b is paused already", 1, "b", network.KindTailscale)
	if h.hasState("b") || !h.hasState("a") {
		t.Errorf("b has its login: %v, a has: %v", h.hasState("b"), h.hasState("a"))
	}
	h.reload(file(paused(tsURL("a", "https://hs.test")), paused(tsURL("b", "https://hs.test"))))
	h.checkEvents("a pauses now", "Logout a", "Close a")
	h.checkPaused("a pauses now", 0, "a", network.KindTailscale)
	if h.hasState("a") {
		t.Error("a has its login")
	}
	h.writeState("a", "b")
	h.setPaused("a", false)
	h.setPaused("b", false)
	h.checkEvents("resuming", "Start a", "Start b")
	if !h.hasState("a") || !h.hasState("b") {
		t.Error("resuming deleted a login")
	}
}

// TestChangeControlServerLogoutFails checks that networks change the control
// server even if logging out fails or takes too long, all at once.
func TestChangeControlServerLogoutFails(t *testing.T) {
	defer func(d time.Duration) { logoutTimeout = d }(logoutTimeout)
	logoutTimeout = 500 * time.Millisecond

	h := newHarness(t)
	h.start(file(ts("a"), ts("b"), ts("c"), ts("d")))
	h.writeState(h.names()...)
	h.login("a").SetLogoutError(errors.New("control server unreachable"))
	for _, name := range []string{"b", "c"} {
		h.login(name).SetLogout(func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		})
	}
	start := time.Now()
	h.reload(file(tsURL("a", "https://hs.test"), tsURL("b", "https://hs.test"), tsURL("c", "https://hs.test"), ts("d")))
	if d := time.Since(start); d < logoutTimeout || d >= 2*logoutTimeout {
		t.Errorf("it took %v, want a little more than %v", d, logoutTimeout)
	}
	for _, name := range h.names() {
		if h.hasState(name) != (name == "d") {
			t.Errorf("%s has its login: %v", name, h.hasState(name))
		}
		if h.net(name).Closed() || slices.Contains(h.net(name).Methods(), "Logout") {
			t.Errorf("%s does not run anew", name)
		}
	}
	if n := h.logged("logging out before changing the control server failed"); n != 3 {
		t.Errorf("%d warnings, want 3", n)
	}
}

// TestChangeControlServerStateStays checks that a tailnet does not start with
// the login for another control server if that cannot be deleted, however often
// and in whatever way it could start, and starts once it can be.
func TestChangeControlServerStateStays(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("a"), ts("b")))
	h.writeState("a")
	state := h.paths.NetworkState("a")
	allow := filestest.ReadOnly(t, state)
	h.takeEvents()
	failed := func(what string) {
		t.Helper()
		s := h.c.Status().Networks[0]
		if s.Name != "a" || s.State != network.Failed || len(s.Problems) != 1 || s.Problems[0].Code != problem.NetworkStartFailed ||
			!strings.Contains(s.Problems[0].Params[problem.ParamDetail], state) {
			t.Errorf("%s: status %+v", what, s)
		}
		if !h.hasState("a") {
			t.Fatal("test: the login is gone")
		}
		if err := h.c.Login(t.Context(), "a", ""); problemOf(t, err).Code != problem.NetworkStartFailed {
			t.Errorf("%s: login: %v", what, err)
		}
	}
	moved := config.Network{Name: "a", Tailscale: &config.Tailscale{ControlURL: "https://hs.test"}}
	h.update(moved)
	h.checkEvents("the change", "Logout a", "Close a")
	failed("the change")
	h.update(moved)
	failed("the same again")
	h.reload(file(tsURL("a", "https://hs.test"), ts("b")))
	failed("reload")
	h.reload(file(tsURL("a", "https://hs2.test"), ts("b")))
	failed("a third server")
	h.setPaused("a", true)
	h.checkPaused("paused", 0, "a", network.KindTailscale)
	h.setPaused("a", false)
	failed("resumed")
	h.checkEvents("not started")
	h.reload(file(et("a"), ts("b")))
	h.checkEvents("EasyTier", "Start a")
	h.reload(file(tsURL("a", "https://hs.test"), ts("b")))
	h.checkEvents("a tailnet again", "Close a")
	failed("a tailnet again")

	// Back at the old server, the login is of use.
	h.reload(file(ts("a"), ts("b")))
	h.checkEvents("the old server", "Start a")
	h.update(moved)
	h.checkEvents("the change again", "Logout a", "Close a")
	failed("the change again")
	allow()
	h.reload(readFile(t, h.paths.Config))
	h.checkEvents("the login can be deleted", "Start a")
	if s := h.c.Status().Networks[0]; h.hasState("a") || s.State == network.Failed {
		t.Errorf("after the login could be deleted: %+v", s)
	}
}

// TestOwnControlServer checks that config, which cannot import Tailscale's code
// (ADR-027), knows the same URLs of Tailscale's own control server.
func TestOwnControlServer(t *testing.T) {
	for _, url := range []string{
		"", ipn.DefaultControlURL, "https://login.tailscale.com", "https://controlplane.tailscale.com", "https://tailscale.com",
		"http://login.tailscale.com", "https://api.tailscale.com", "https://hs.test",
	} {
		own := url == "" || ipn.IsLoginServerSynonym(url)
		if got := (&config.Tailscale{ControlURL: url}).ControlServer(); (got == "") != own {
			t.Errorf("%q: control server %q, but Tailscale's own is %v", url, got, own)
		}
	}
}
