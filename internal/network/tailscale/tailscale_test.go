package tailscale

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/envknob"
	"tailscale.com/ipn"
	"tailscale.com/logtail"
	"tailscale.com/tailcfg"
	"tailscale.com/tailcfg/nodecap"
	"tailscale.com/types/logger"
	"tailscale.com/types/logid"
	"tailscale.com/version"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
	"github.com/liangbai2333/polynet/internal/problem"
)

func TestNew(t *testing.T) {
	dir := t.TempDir()
	ok := []struct {
		cfg  Config
		opts Options
	}{
		{Config{Name: "home", Hostname: "mac"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "mac", ControlURL: "https://headscale.example.com"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "mac", ControlURL: "http://127.0.0.1:8080/"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "Liangs-MacBook.local"}, Options{StateDir: dir, UploadLogs: true}},
	}
	for _, tt := range ok {
		n, err := New(tt.cfg, tt.opts)
		if err != nil {
			t.Errorf("New(%+v, %+v) = %v, want ok", tt.cfg, tt.opts, err)
			continue
		}
		if n.Name() != tt.cfg.Name {
			t.Errorf("Name = %q, want %q", n.Name(), tt.cfg.Name)
		}
		if st := n.Status(); st.State != network.Stopped {
			t.Errorf("new network's state = %v, want stopped", st.State)
		}
	}

	bad := []struct {
		cfg  Config
		opts Options
	}{
		{Config{Hostname: "mac"}, Options{StateDir: dir}},
		{Config{Name: "home"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "mac", ControlURL: "ftp://example.com"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "mac", ControlURL: "https://"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "mac", ControlURL: "example.com"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "mac", ControlURL: "https://exa mple.com"}, Options{StateDir: dir}},
		{Config{Name: "home", Hostname: "mac"}, Options{}},
		{Config{Name: "home", Hostname: "mac"}, Options{StateDir: "relative/state"}},
	}
	for _, tt := range bad {
		if _, err := New(tt.cfg, tt.opts); err == nil {
			t.Errorf("New(%+v, %+v) succeeded, want error", tt.cfg, tt.opts)
		}
	}
}

func TestInteractiveLogin(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)

	// tsnet asks for a login URL as soon as it starts; it is not shown
	// until Login asks for one.
	st := n.waitState(t, network.NeedsLogin)
	if st.LoginURL != "" {
		t.Errorf("LoginURL = %q before Login", st.LoginURL)
	}

	if err := n.Login(testCtx(t), ""); err != nil {
		t.Fatal(err)
	}
	st = n.wait(t, "a login URL", func(st network.Status) bool { return st.LoginURL != "" }, nil)
	if st.State != network.NeedsLogin {
		t.Errorf("state with a login URL = %v, want needs_login", st.State)
	}
	if !strings.HasPrefix(st.LoginURL, c.URL+"/auth/") {
		t.Errorf("LoginURL = %q, want one from the test control server", st.LoginURL)
	}

	c.CompleteLogin(t, st.LoginURL)
	st = n.waitState(t, network.Connected)
	if st.LoginURL != "" {
		t.Errorf("LoginURL = %q after login", st.LoginURL)
	}
	if st.Problems != nil {
		t.Errorf("Problems = %v", st.Problems)
	}
	node := c.Node("mac")
	wantAddrs := addrsOf(node)
	if st.Self.Name != "mac" || !reflect.DeepEqual(st.Self.Addrs, wantAddrs) {
		t.Errorf("Self = %+v, want mac with %v", st.Self, wantAddrs)
	}
}

func addrsOf(n *tailcfg.Node) []netip.Addr {
	var addrs []netip.Addr
	for _, p := range n.Addresses {
		addrs = append(addrs, p.Addr())
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	return addrs
}

func TestAuthKeyLogin(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuthKey})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.NeedsLogin)

	if err := n.Login(testCtx(t), c.AuthKey); err != nil {
		t.Fatal(err)
	}
	var urls []string
	st := n.wait(t, "connected", func(st network.Status) bool { return st.State == network.Connected },
		func(st network.Status) {
			if st.LoginURL != "" {
				urls = append(urls, st.LoginURL)
			}
		})
	if len(urls) > 0 {
		t.Errorf("login URLs appeared during an auth key login: %q", urls)
	}
	if len(st.Self.Addrs) == 0 {
		t.Errorf("Self has no addresses: %+v", st.Self)
	}
	if logs := n.logs.String(); !strings.Contains(logs, "RegisterReq") {
		t.Error("expected tsnet's debug logs to be captured; the key check below would prove nothing")
	} else if strings.Contains(logs, c.AuthKey) {
		t.Error("the auth key appears in the logs")
	}
}

// TestLoginFailed has the control server reject a wrong auth key.
func TestLoginFailed(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuthKey})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.NeedsLogin)

	// The control server also rejects the keyless login tsnet starts by
	// itself. That is not a failed Login.
	n.waitLog(t, "tailscale: backend error")
	time.Sleep(3 * n.pollInterval)
	if st := n.Status(); st.Problems != nil {
		t.Errorf("Problems before Login = %v", st.Problems)
	}

	badKey := "tskey-auth-wrong-" + rand.Text()
	login := func(key string) {
		t.Helper()
		if err := n.Login(testCtx(t), key); err != nil {
			t.Fatalf("Login: %v", err)
		}
	}
	failed := func(st network.Status) bool {
		return st.State == network.NeedsLogin && hasProblem(st, problem.LoginFailed)
	}

	login(badKey)
	st := n.wait(t, "login_failed", failed, nil)
	if len(st.Problems) != 1 {
		t.Fatalf("Problems = %v, want only login_failed", st.Problems)
	}
	p := st.Problems[0]
	detail := p.Params[problem.ParamDetail]
	t.Logf("detail: %q", detail)
	if p.Params[problem.ParamNetwork] != "home" || detail == "" || len(p.Params) != 2 {
		t.Errorf("Params = %v, want network=home and a detail", p.Params)
	}
	// The detail would hide the key, but the backend's error does not even
	// contain it: no "[auth key]" either.
	if strings.Contains(detail, badKey) || strings.Contains(detail, "[auth key]") {
		t.Errorf("detail mentions the key: %q", detail)
	}

	// Logout clears the problem before it returns, and it stays away.
	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if st := n.Status(); st.Problems != nil || st.LoginURL != "" {
		t.Errorf("Status right after Logout: %s", describe(st))
	}
	time.Sleep(3 * n.pollInterval)
	if st := n.Status(); st.State != network.NeedsLogin || st.Problems != nil {
		t.Errorf("Status after Logout: %s", describe(st))
	}

	login(badKey)
	n.wait(t, "login_failed after Logout", failed, nil)

	// The next Login clears the problem before it returns.
	login(c.AuthKey)
	if st := n.Status(); hasProblem(st, problem.LoginFailed) {
		t.Errorf("Status right after Login with the right key: %s", describe(st))
	}
	st = n.waitState(t, network.Connected)
	if st.Problems != nil {
		t.Errorf("Problems after logging in = %v", st.Problems)
	}

	logs := n.logs.String()
	if strings.Contains(logs, badKey) || strings.Contains(logs, c.AuthKey) {
		t.Error("an auth key appears in the logs")
	}
}

func hasProblem(st network.Status, code problem.Code) bool {
	return slices.ContainsFunc(st.Problems, func(p problem.Problem) bool { return p.Code == code })
}

func TestLogout(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuthKey})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	if err := n.Login(testCtx(t), c.AuthKey); err != nil {
		t.Fatal(err)
	}
	n.waitState(t, network.Connected)

	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	st := n.waitState(t, network.NeedsLogin)
	if st.LoginURL != "" || st.Problems != nil {
		t.Errorf("after logout: %s", describe(st))
	}

	// Logging out resets the backend's prefs. The next login must still go
	// to this control server (newTestNetwork fails the test on any other
	// dial) under this hostname.
	if err := n.Login(testCtx(t), c.AuthKey); err != nil {
		t.Fatal(err)
	}
	st = n.waitState(t, network.Connected)
	if st.Self.Name != "mac" {
		t.Errorf("Self.Name after logging in again = %q, want mac", st.Self.Name)
	}
}

// holdLogins makes c hold or reject what nodes send it to log in or out.
// Call it before any node starts.
type holdLogins struct {
	hold, reject atomic.Bool
	held         chan struct{} // gets a value when a request is held
	release      chan struct{} // close it to let the held ones go on
}

func newHoldLogins(t *testing.T, c *tailscaletest.Control) *holdLogins {
	h := &holdLogins{held: make(chan struct{}, 100), release: make(chan struct{})}
	c.Server.MaybeRejectRequest = func(r *http.Request) (int, string, string) {
		if r.URL.Path != "/machine/register" {
			return 0, "", ""
		}
		if h.hold.Load() {
			h.held <- struct{}{}
			select {
			case <-h.release:
			case <-t.Context().Done(): // the test has failed
			}
		}
		if h.reject.Load() {
			return http.StatusInternalServerError, "", "the test says no"
		}
		return 0, "", ""
	}
	return h
}

// startAccount gives c's tailnet a peer that is a subnet router, and a DNS
// record.
func startAccount(t *testing.T, c *tailscaletest.Control) {
	t.Helper()
	startRouter(t, c, "peer")
	c.SetDNS(tailscaletest.DNS{MagicDNS: true, Records: map[string]netip.Addr{"wiki." + tailscaletest.MagicDNSSuffix: inSubnet}})
}

// waitAccount waits until the status has everything that comes with an
// account: addresses, the peer of startAccount and its subnet, a DNS domain
// and a DNS version.
func (n *testNetwork) waitAccount(t *testing.T) network.Status {
	t.Helper()
	return n.wait(t, "everything of the account", func(st network.Status) bool {
		return st.State == network.Connected && len(st.Self.Addrs) == 2 && routesOf(st, "peer") != nil &&
			len(st.DNSDomains) == 1 && st.DNSVersion != ""
	}, nil)
}

// When Logout returns, nothing of the account is left in the status, and no
// refresh brings it back: not even one that read the backend's status before
// it had logged out.
func TestLogoutClearsStatus(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuthKey})
	server := newHoldLogins(t, c)
	startAccount(t, c)
	n := newTestNetwork(t, c, "mac", "")

	// While holding is set, the refresh loop stops each time it wants to turn
	// RouteAll on, which is after it has read the backend's status, and goes
	// on, without having done so, once it gets something from goOn.
	var holding atomic.Bool
	reading, goOn := make(chan struct{}, 1), make(chan struct{})
	n.editPrefs = func(ctx context.Context, mp *ipn.MaskedPrefs) (*ipn.Prefs, error) {
		if holding.Load() {
			reading <- struct{}{}
			select {
			case <-goOn:
			case <-t.Context().Done(): // the test has failed
			}
		}
		if holding.Load() {
			return nil, errors.New("the test says no")
		}
		return n.lc.EditPrefs(ctx, mp)
	}
	n.start(t)
	if err := n.Login(testCtx(t), c.AuthKey); err != nil {
		t.Fatal(err)
	}
	n.waitAccount(t)

	server.hold.Store(true)
	loggedOut := make(chan error, 1)
	go func() { loggedOut <- n.Logout(testCtx(t)) }()
	<-server.held
	// While the backend logs out, it has stopped but still has the account.
	// Once that shows, every later read started after Logout did. The state
	// is NeedsLogin, or Failed: a network map that arrives now makes tsnet
	// forget that it is logging out.
	n.wait(t, "the peer, while logging out", func(st network.Status) bool {
		return st.State != network.Connected && routesOf(st, "peer") != nil
	}, nil)
	holding.Store(true)
	if _, err := n.lc.EditPrefs(testCtx(t), &ipn.MaskedPrefs{RouteAllSet: true}); err != nil {
		t.Fatal(err)
	}
	<-reading
	server.hold.Store(false)
	close(server.release)
	if err := <-loggedOut; err != nil {
		t.Fatal(err)
	}

	check := func(when string) {
		t.Helper()
		if st := n.Status(); !reflect.DeepEqual(st, network.Status{State: network.NeedsLogin}) {
			t.Fatalf("Status %s: %s domains=%q version=%q", when, describe(st), st.DNSDomains, st.DNSVersion)
		}
	}
	check("right after Logout")
	// Where tsnet does not turn RouteAll off by itself, as on Windows, the
	// refresh loop would have nothing to do.
	if _, err := n.lc.EditPrefs(testCtx(t), &ipn.MaskedPrefs{RouteAllSet: true}); err != nil {
		t.Fatal(err)
	}
	goOn <- struct{}{}
	<-reading // the next read; what it finds cannot hide the last one yet
	check("after a read from before the backend logged out")
	holding.Store(false)
	goOn <- struct{}{}
	for deadline := time.Now().Add(5 * n.pollInterval); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		check("some time after Logout")
	}

	if err := n.Login(testCtx(t), c.AuthKey); err != nil {
		t.Fatal(err)
	}
	n.waitAccount(t)
}

// If Logout fails, the device is still in the tailnet, and the account stays
// in the status. (The backend has stopped, though, so the state changes and
// the DNS domains go.)
func TestLogoutFails(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuthKey})
	server := newHoldLogins(t, c)
	startAccount(t, c)
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	if err := n.Login(testCtx(t), c.AuthKey); err != nil {
		t.Fatal(err)
	}
	want := n.waitAccount(t)

	server.reject.Store(true)
	if err := n.Logout(testCtx(t)); err == nil {
		t.Fatal("Logout succeeded")
	}
	for deadline := time.Now().Add(3 * n.pollInterval); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if st := n.Status(); !reflect.DeepEqual(st.Self, want.Self) || routesOf(st, "peer") == nil {
			t.Fatalf("Status after Logout failed: %s", describe(st))
		}
	}
}

func TestPeers(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.Connected) // LoginAuto logs tsnet in when it starts

	pb := c.StartPeer(t, "peer-b")
	pa := c.StartPeer(t, "peer-a")
	routes := []netip.Prefix{netip.MustParsePrefix("10.1.0.0/24"), netip.MustParsePrefix("10.0.0.0/16")}
	c.SetRoutes(t, "peer-b", routes...)

	want := []network.Peer{
		{ID: string(pa.ID), Name: "peer-a", Addrs: sorted(pa.Addrs), Online: true, OS: version.OS()},
		{ID: string(pb.ID), Name: "peer-b", Addrs: sorted(pb.Addrs), Online: true, OS: version.OS(), Routes: []netip.Prefix{routes[1], routes[0]}},
	}
	withoutPath := func(peers []network.Peer) []network.Peer {
		peers = slices.Clone(peers)
		for i := range peers {
			peers[i].Path, peers[i].Endpoint, peers[i].Relay = network.PathUnknown, "", network.Relay{}
		}
		return peers
	}
	n.wait(t, "both peers", func(st network.Status) bool {
		return reflect.DeepEqual(withoutPath(st.Peers), want)
	}, nil)
}

func TestRestartKeepsLogin(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	dir := filepath.Join(t.TempDir(), "state")

	n1 := newTestNetwork(t, c, "mac", dir)
	n1.start(t)
	n1.waitState(t, network.NeedsLogin)
	if err := n1.Login(testCtx(t), ""); err != nil {
		t.Fatal(err)
	}
	st := n1.wait(t, "a login URL", func(st network.Status) bool { return st.LoginURL != "" }, nil)
	c.CompleteLogin(t, st.LoginURL)
	addrs := n1.waitState(t, network.Connected).Self.Addrs
	// Older versions left ShieldsUp enabled in the node's state directory.
	prefs, err := n1.lc.EditPrefs(testCtx(t), &ipn.MaskedPrefs{
		Prefs: ipn.Prefs{ShieldsUp: true}, ShieldsUpSet: true,
	})
	if err != nil || !prefs.ShieldsUp {
		t.Fatalf("could not enable ShieldsUp before restart: %v", err)
	}
	if err := n1.Close(); err != nil {
		t.Fatal(err)
	}

	// A new Network with the same state directory, as after a restart of
	// the daemon. The control server would want a new login URL visited
	// for a new node key.
	n2 := newTestNetwork(t, c, "mac", dir)
	n2.start(t)
	var bad []string
	st = n2.wait(t, "connected", func(st network.Status) bool { return st.State == network.Connected },
		func(st network.Status) {
			if st.State == network.NeedsLogin || st.LoginURL != "" {
				bad = append(bad, describe(st))
			}
		})
	if len(bad) > 0 {
		t.Errorf("asked for a login after a restart: %q", bad)
	}
	prefs, err = n2.lc.GetPrefs(testCtx(t))
	if err != nil || prefs.ShieldsUp {
		t.Errorf("expected ShieldsUp off after restart, error: %v", err)
	}
	if !reflect.DeepEqual(st.Self.Addrs, addrs) {
		t.Errorf("Self.Addrs after restart = %v, want %v (same node)", st.Self.Addrs, addrs)
	}
}

// A login that has expired is different from none, after a restart too.
func TestLoginExpired(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	dir := filepath.Join(t.TempDir(), "state")
	login := func(n *testNetwork) {
		t.Helper()
		if err := n.Login(testCtx(t), ""); err != nil {
			t.Fatal(err)
		}
		st := n.wait(t, "a login URL", func(st network.Status) bool { return st.LoginURL != "" }, nil)
		c.CompleteLogin(t, st.LoginURL)
	}
	check := func(n *testNetwork, when string, want bool) {
		t.Helper()
		if st := n.waitState(t, network.NeedsLogin); hasProblem(st, problem.LoginExpired) != want {
			t.Errorf("%s: %s, want login_expired: %t", when, describe(st), want)
		}
	}

	n := newTestNetwork(t, c, "mac", dir)
	n.start(t)
	check(n, "before the first login", false)
	login(n)
	n.waitState(t, network.Connected)
	c.SetKeyExpiry(t, "mac", time.Now().Add(-time.Hour))
	check(n, "expired", true)
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}

	n = newTestNetwork(t, c, "mac", dir)
	n.start(t)
	check(n, "expired, after a restart", true)
	c.SetKeyExpiry(t, "mac", time.Time{}) // the test server copies it to the new key
	login(n)
	if st := n.waitState(t, network.Connected); st.Problems != nil {
		t.Errorf("logged in again: %s", describe(st))
	}
	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	check(n, "logged out", false)
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	n = newTestNetwork(t, c, "mac", dir)
	n.start(t)
	check(n, "logged out, after a restart", false)
}

func TestNeedsApproval(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, RequireApproval: true})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)

	want := []problem.Problem{{Code: problem.NeedsApproval, Params: map[string]string{problem.ParamNetwork: "home"}}}
	n.wait(t, "needs_approval", func(st network.Status) bool {
		return st.State == network.Connecting && reflect.DeepEqual(st.Problems, want)
	}, nil)

	c.Approve(t, "mac")
	st := n.waitState(t, network.Connected)
	if st.Problems != nil {
		t.Errorf("Problems after approval = %v", st.Problems)
	}
}

func TestStartFailure(t *testing.T) {
	corrupt := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(corrupt, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corrupt, "tailscaled.state"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	reason := errors.Unwrap(os.MkdirAll(notDir, 0o700)) // in the words of the system

	for _, tt := range []struct {
		name, dir, detail string
	}{
		{"corrupt state file", corrupt, "invalid character"},
		{"state directory is a file", notDir, reason.Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n, err := New(Config{Name: "home", ControlURL: "http://127.0.0.1:1", Hostname: "mac"}, Options{StateDir: tt.dir})
			if err != nil {
				t.Fatal(err)
			}
			defer n.Close()

			err = n.Start(testCtx(t))
			var perr *problem.Error
			if !errors.As(err, &perr) {
				t.Fatalf("Start = %v, want a *problem.Error", err)
			}
			p := perr.Problems[0]
			if p.Code != problem.NetworkStartFailed || p.Params[problem.ParamNetwork] != "home" ||
				!strings.Contains(p.Params[problem.ParamDetail], tt.detail) {
				t.Errorf("Start's problem = %v, want network_start_failed for home with %q in the detail", p, tt.detail)
			}

			select {
			case <-n.Changed():
			default:
				t.Error("no signal on Changed")
			}
			st := n.Status()
			if st.State != network.Failed || !reflect.DeepEqual(st.Problems, perr.Problems) {
				t.Errorf("Status = %s, want failed with %v", describe(st), perr.Problems)
			}
			if err := n.Login(testCtx(t), ""); err == nil {
				t.Error("Login succeeded after a failed start")
			}
			if err := n.Close(); err != nil {
				t.Fatal(err)
			}
			if st := n.Status(); st.State != network.Stopped || st.Problems != nil {
				t.Errorf("Status after Close = %s, want stopped", describe(st))
			}
		})
	}
}

// After starting, the backend can stop itself. Here the tailnet requires
// log upload, which is off.
func TestBackendStopsItself(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.Connected)

	c.Server.SetNodeCapMap(c.Node("mac").Key, tailcfg.NodeCapMap{nodecap.DataPlaneAuditLogs: nil})
	// The reason, from the backend's error message or its health warnings,
	// can show up after the state that says it stopped; until then the
	// detail is generic. Wait for the reason.
	st := n.wait(t, "failed saying the tailnet requires logging", func(st network.Status) bool {
		return st.State == network.Failed && len(st.Problems) == 1 &&
			strings.Contains(st.Problems[0].Params[problem.ParamDetail], "requires logging")
	}, nil)
	if st.Problems[0].Code != problem.NetworkStartFailed || st.Problems[0].Params[problem.ParamNetwork] != "home" {
		t.Errorf("Problems = %v, want network_start_failed for home", st.Problems)
	}
}

func TestLogUploadOff(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "") // UploadLogs is false
	n.start(t)
	n.waitState(t, network.Connected)

	if !envknob.NoLogsNoSupport() {
		t.Error("TS_NO_LOGS_NO_SUPPORT is not set")
	}
	if node := c.Node("mac"); !node.Hostinfo.NoLogsNoSupport() {
		t.Error("the control server was not told that log upload is off (Hostinfo.NoLogsNoSupport)")
	}

	// tsnet does not start logtail in test binaries, so check the switch
	// every logtail.Logger obeys with one of our own.
	buf := new(countingBuffer)
	lg := logtail.NewLogger(logtail.Config{
		Collection: "polynet-test.log.tailscale.io",
		PrivateID:  logid.PrivateID{1},
		BaseURL:    "http://127.0.0.1:1",
		HTTPC:      &http.Client{Transport: failTransport{t}},
		Buffer:     buf,
		Stderr:     io.Discard,
	}, logger.Discard)
	lg.Logf("this line must not be buffered or uploaded")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lg.Shutdown(ctx)
	if w := buf.writes.Load(); w != 0 {
		t.Errorf("logtail buffered %d lines for upload", w)
	}
}

type countingBuffer struct{ writes atomic.Int64 }

func (b *countingBuffer) TryReadLine() ([]byte, error) { return nil, nil }
func (b *countingBuffer) Write(p []byte) (int, error) {
	b.writes.Add(1)
	return len(p), nil
}

type failTransport struct{ t *testing.T }

func (f failTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.t.Errorf("logtail tried to upload to %v", r.URL)
	return nil, errors.New("no uploads in tests")
}

func TestClose(t *testing.T) {
	t.Run("before Start", func(t *testing.T) {
		n, err := New(Config{Name: "home", Hostname: "mac"}, Options{StateDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if err := n.Close(); err != nil {
			t.Fatal(err)
		}
		if err := n.Start(testCtx(t)); err == nil {
			t.Error("Start after Close succeeded")
		}
		if st := n.Status(); st.State != network.Stopped {
			t.Errorf("state = %v, want stopped", st.State)
		}
	})

	t.Run("after Start", func(t *testing.T) {
		c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
		n := newTestNetwork(t, c, "mac", "")
		n.start(t)
		n.waitState(t, network.Connected)
		if err := n.Start(testCtx(t)); err == nil {
			t.Error("second Start succeeded")
		}

		// Leave a signal unread, as a slow consumer would.
		n.mu.Lock()
		n.publishLocked(network.Status{State: network.Connecting})
		n.mu.Unlock()

		if err := n.Close(); err != nil {
			t.Fatal(err)
		}
		if err := n.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		if st := n.Status(); st.State != network.Stopped || st.Problems != nil || st.Peers != nil {
			t.Errorf("Status after Close = %s, want stopped and empty", describe(st))
		}
		select {
		case <-n.Changed():
			t.Error("signal received after Close")
		case <-time.After(3 * n.pollInterval):
		}
		if err := n.Login(testCtx(t), ""); err == nil {
			t.Error("Login after Close succeeded")
		}
		if err := n.Logout(testCtx(t)); err == nil {
			t.Error("Logout after Close succeeded")
		}
	})
}

func TestChangedCoalesces(t *testing.T) {
	n, err := New(Config{Name: "home", Hostname: "mac"}, Options{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	n.phase = phaseStarted

	done := make(chan struct{})
	go func() {
		defer close(done)
		n.mu.Lock()
		defer n.mu.Unlock()
		for _, s := range []network.State{network.Starting, network.NeedsLogin, network.Connecting, network.Connected} {
			n.publishLocked(network.Status{State: s}) // nobody is reading
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("publishing blocked without a reader")
	}
	if got := len(n.changed); got != 1 {
		t.Fatalf("%d signals pending, want 1", got)
	}
	<-n.Changed()
	if st := n.Status(); st.State != network.Connected {
		t.Errorf("Status = %v, want the last one published", st.State)
	}

	n.mu.Lock()
	n.publishLocked(network.Status{State: network.Connected}) // no change
	n.mu.Unlock()
	if got := len(n.changed); got != 0 {
		t.Errorf("signal sent for an unchanged status")
	}
}

func TestStatusDoesNotBlock(t *testing.T) {
	n, err := New(Config{Name: "home", Hostname: "mac"}, Options{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	n.mu.Lock() // as while Start runs tsnet's Start
	defer n.mu.Unlock()
	done := make(chan network.Status)
	go func() { done <- n.Status() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Status blocked on the network's lock")
	}
}

func sorted(addrs []netip.Addr) []netip.Addr {
	addrs = slices.Clone(addrs)
	slices.SortFunc(addrs, netip.Addr.Compare)
	return addrs
}

// With ShieldsUp off, this optional extension can upload listening ports.
// Check the actual program, including imports outside the tailscale package.
func TestNoPortList(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("needs the go command; it checks the program for every system wherever it runs")
	}
	for _, system := range []string{"darwin", "linux", "windows"} {
		cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "../../../cmd/polynet")
		cmd.Env = append(os.Environ(), "GOPROXY=off", "GOOS="+system, "CGO_ENABLED=0")
		deps, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: go list -deps: %v", system, err)
		}
		if slices.Contains(strings.Fields(string(deps)), "tailscale.com/feature/portlist") {
			t.Errorf("%s: polynet includes Tailscale's port reporting extension", system)
		}
	}
}
