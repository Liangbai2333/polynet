package tailscale

import (
	"log/slog"
	"net/netip"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/types/key"
	"tailscale.com/types/views"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

func running() *ipn.Prefs { return &ipn.Prefs{WantRunning: true} }

func TestBuildStatusState(t *testing.T) {
	approval := []problem.Problem{{Code: problem.NeedsApproval, Params: map[string]string{"network": "home"}}}
	expired := []problem.Problem{{Code: problem.LoginExpired, Params: map[string]string{"network": "home"}}}
	tests := []struct {
		name         string
		backendState string
		haveNodeKey  bool
		prefs        *ipn.Prefs
		want         network.State
		wantProblems []problem.Problem
	}{
		{"fresh start", "NoState", false, running(), network.Starting, nil},
		{"restart with a node key", "NoState", true, running(), network.Connecting, nil},
		{"needs login", "NeedsLogin", false, running(), network.NeedsLogin, nil},
		{"the login is no longer good", "NeedsLogin", true, running(), network.NeedsLogin, expired},
		{"needs approval", "NeedsMachineAuth", true, running(), network.Connecting, approval},
		{"starting", "Starting", true, running(), network.Connecting, nil},
		{"running", "Running", true, running(), network.Connected, nil},
		{"logging out", "Stopped", true, &ipn.Prefs{LoggedOut: true}, network.NeedsLogin, nil},
		{"after logout, default prefs", "NeedsLogin", false, &ipn.Prefs{}, network.NeedsLogin, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildStatus("home", backend{
				st:    &ipnstate.Status{BackendState: tt.backendState, HaveNodeKey: tt.haveNodeKey},
				prefs: tt.prefs,
			})
			if got.State != tt.want {
				t.Errorf("State = %v, want %v", got.State, tt.want)
			}
			if !reflect.DeepEqual(got.Problems, tt.wantProblems) {
				t.Errorf("Problems = %v, want %v", got.Problems, tt.wantProblems)
			}
		})
	}
}

// The backend stops itself by clearing WantRunning, for example when the
// tailnet requires log upload and it is off.
func TestBuildStatusBackendStopped(t *testing.T) {
	for _, state := range []string{"Running", "Stopped"} {
		for _, tt := range []struct {
			errMsg string
			health []string
			detail string
		}{
			{"tailnet requires logging", []string{"some warning"}, "tailnet requires logging"},
			{"", []string{"warning one", "warning two"}, "warning one; warning two"},
			{"", nil, "the Tailscale backend stopped"},
		} {
			got := buildStatus("home", backend{
				st:     &ipnstate.Status{BackendState: state, HaveNodeKey: true, Health: tt.health},
				prefs:  &ipn.Prefs{WantRunning: false},
				errMsg: tt.errMsg,
			})
			want := []problem.Problem{{
				Code:   problem.NetworkStartFailed,
				Params: map[string]string{"network": "home", "detail": tt.detail},
			}}
			if got.State != network.Failed || !reflect.DeepEqual(got.Problems, want) {
				t.Errorf("backend %s, errMsg %q, health %q: got %v %v, want failed %v",
					state, tt.errMsg, tt.health, got.State, got.Problems, want)
			}
		}
	}
}

func TestBuildStatusLoginURL(t *testing.T) {
	st := &ipnstate.Status{BackendState: "NeedsLogin", AuthURL: "https://login.example/a/123"}
	if got := buildStatus("home", backend{st: st, prefs: running()}); got.LoginURL != "" {
		t.Errorf("LoginURL = %q before Login asked for one", got.LoginURL)
	}
	if got := buildStatus("home", backend{st: st, prefs: running(), showLoginURL: true}); got.LoginURL != st.AuthURL {
		t.Errorf("LoginURL = %q, want %q", got.LoginURL, st.AuthURL)
	}
}

func TestBuildStatusSelfAndPeers(t *testing.T) {
	addr := netip.MustParseAddr
	pfx := netip.MustParsePrefix
	routes := views.SliceOf([]netip.Prefix{pfx("10.1.0.0/24"), pfx("10.0.0.0/16")})
	st := &ipnstate.Status{
		BackendState: "Running",
		HaveNodeKey:  true,
		TailscaleIPs: []netip.Addr{addr("fd7a:115c:a1e0::1"), addr("100.64.0.1")},
		Self:         &ipnstate.PeerStatus{DNSName: "mac.tailnet.test.", HostName: "Mac"},
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			key.NewNode().Public(): {
				ID: "n3", DNSName: "db.tailnet.test.", HostName: "DB Server",
				TailscaleIPs:  []netip.Addr{addr("fd7a:115c:a1e0::3"), addr("100.64.0.3")},
				PrimaryRoutes: &routes,
				Online:        true,
				CurAddr:       "192.0.2.1:41641", Relay: "test", Active: true,
				OS: "linux",
			},
			key.NewNode().Public(): {
				ID: "n2", DNSName: "db.other.example.", // same first label: sorted by ID
				TailscaleIPs: []netip.Addr{addr("100.64.0.2")},
			},
			key.NewNode().Public(): {
				ID: "n1", DNSName: "web.tailnet.test.",
				TailscaleIPs: []netip.Addr{addr("100.64.0.4")},
				Online:       true, Relay: "test", Active: true,
				OS: "macOS",
			},
		},
	}
	regions := map[string]string{"test": "Test Region"}
	got := buildStatus("home", backend{st: st, prefs: running(), routes: true, regions: regions})

	wantSelf := network.Self{Name: "mac", Addrs: []netip.Addr{addr("100.64.0.1"), addr("fd7a:115c:a1e0::1")}}
	if !reflect.DeepEqual(got.Self, wantSelf) {
		t.Errorf("Self = %+v, want %+v", got.Self, wantSelf)
	}
	wantPeers := []network.Peer{
		{ID: "n2", Name: "db", Addrs: []netip.Addr{addr("100.64.0.2")}, Path: network.PathUnknown},
		{
			ID: "n3", Name: "db",
			Addrs:  []netip.Addr{addr("100.64.0.3"), addr("fd7a:115c:a1e0::3")},
			Routes: []netip.Prefix{pfx("10.0.0.0/16"), pfx("10.1.0.0/24")},
			Online: true, Path: network.PathDirect, OS: "linux", Endpoint: "192.0.2.1:41641",
		},
		{ID: "n1", Name: "web", Addrs: []netip.Addr{addr("100.64.0.4")}, Online: true, Path: network.PathRelayed, OS: "macOS",
			Relay: network.Relay{Kind: network.RelayServer, Code: "test", Name: "Test Region"}},
	}
	if !reflect.DeepEqual(got.Peers, wantPeers) {
		t.Errorf("Peers:\n got %+v\nwant %+v", got.Peers, wantPeers)
	}

	// The subnets are left out if this device cannot reach them.
	got = buildStatus("home", backend{st: st, prefs: running(), regions: regions})
	wantPeers[1].Routes = nil
	if !reflect.DeepEqual(got.Peers, wantPeers) {
		t.Errorf("Peers without subnets:\n got %+v\nwant %+v", got.Peers, wantPeers)
	}
}

// Whatever the path is, Relay in PeerStatus is the region that the peer is at
// home in.
func TestPath(t *testing.T) {
	const at = "192.0.2.1:41641"
	names := map[string]string{"tok": "Tokyo"}
	tests := []struct {
		name     string
		ps       ipnstate.PeerStatus
		want     network.Path
		endpoint string
		relay    network.Relay
	}{
		{"direct", ipnstate.PeerStatus{CurAddr: at, Relay: "tok", Active: true}, network.PathDirect, at, network.Relay{}},
		{"direct, idle", ipnstate.PeerStatus{CurAddr: at, Relay: "tok"}, network.PathDirect, at, network.Relay{}},
		{"DERP", ipnstate.PeerStatus{Relay: "tok", Active: true}, network.PathRelayed, "",
			network.Relay{Kind: network.RelayServer, Code: "tok", Name: "Tokyo"}},
		{"DERP, region without a name", ipnstate.PeerStatus{Relay: "fra", Active: true}, network.PathRelayed, "",
			network.Relay{Kind: network.RelayServer, Code: "fra"}},
		{"peer relay", ipnstate.PeerStatus{PeerRelay: "192.0.2.9:7777:vni:5", Relay: "tok", Active: true}, network.PathRelayed, "",
			network.Relay{Kind: network.RelayPeer}},
		{"idle, home DERP only", ipnstate.PeerStatus{Relay: "tok"}, network.PathUnknown, "", network.Relay{}},
		{"nothing known", ipnstate.PeerStatus{}, network.PathUnknown, "", network.Relay{}},
	}
	for _, tt := range tests {
		got := peer(&tt.ps, true, names)
		if got.Path != tt.want || got.Endpoint != tt.endpoint || got.Relay != tt.relay {
			t.Errorf("%s: %v, Endpoint %q, Relay %+v; want %v, %q, %+v", tt.name, got.Path, got.Endpoint, got.Relay, tt.want, tt.endpoint, tt.relay)
		}
	}
}

func TestStateFromString(t *testing.T) {
	for st := ipn.NoState; st <= ipn.Running; st++ {
		if got := stateFromString(st.String()); got != st {
			t.Errorf("stateFromString(%q) = %v", st.String(), got)
		}
	}
	if got := stateFromString("bogus"); got >= ipn.NoState && got <= ipn.Running {
		t.Errorf("stateFromString(bogus) = %v, want no state", got)
	}
}

func TestLoginErrorHidesKey(t *testing.T) {
	const key = "tskey-auth-secret123"
	err := loginError(errorString("bad request: key "+key+" rejected"), key)
	if strings.Contains(err.Error(), key) {
		t.Errorf("error contains the auth key: %v", err)
	}
	if !strings.Contains(err.Error(), "rejected") {
		t.Errorf("error lost its text: %v", err)
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestBuildStatusLoginFailed(t *testing.T) {
	failed := []problem.Problem{{Code: problem.LoginFailed, Params: map[string]string{
		"network": "home",
		"detail":  "invalid authkey",
	}}}
	tests := []struct {
		name         string
		backendState string
		haveNodeKey  bool
		loggingIn    bool
		errMsg       string
		want         network.State
		wantProblems []problem.Problem
	}{
		{"rejected after Login", "NeedsLogin", false, true, "invalid authkey", network.NeedsLogin, failed},
		{"rejected after another login expired", "NeedsLogin", true, true, "invalid authkey", network.NeedsLogin, failed},
		{"rejected before Login", "NeedsLogin", false, false, "invalid authkey", network.NeedsLogin, nil},
		{"Login without an error", "NeedsLogin", false, true, "", network.NeedsLogin, nil},
		{"logged in after an error", "Running", true, true, "invalid authkey", network.Connected, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildStatus("home", backend{
				st:        &ipnstate.Status{BackendState: tt.backendState, HaveNodeKey: tt.haveNodeKey},
				prefs:     running(),
				loggingIn: tt.loggingIn,
				errMsg:    tt.errMsg,
			})
			if got.State != tt.want {
				t.Errorf("State = %v, want %v", got.State, tt.want)
			}
			if !reflect.DeepEqual(got.Problems, tt.wantProblems) {
				t.Errorf("Problems = %v, want %v", got.Problems, tt.wantProblems)
			}
		})
	}
}

func newUnstartedNetwork(t *testing.T) (*Network, *logBuffer) {
	t.Helper()
	logs := new(logBuffer)
	n, err := New(Config{Name: "home", Hostname: "mac"}, Options{
		StateDir: filepath.Join(t.TempDir(), "state"),
		Logger:   slog.New(slog.NewTextHandler(logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	n.dev.Store(newMemTUN(nil))
	return n, logs
}

func TestBackendErrorHidesKey(t *testing.T) {
	const key = "tskey-auth-secret123"
	n, logs := newUnstartedNetwork(t)
	n.beginLogin(true, key)
	n.backendError("key " + key + " rejected")

	n.mu.Lock()
	errMsg := n.errMsg
	n.mu.Unlock()
	if strings.Contains(errMsg, key) || !strings.Contains(errMsg, "rejected") {
		t.Errorf("errMsg = %q, want the text without the key", errMsg)
	}
	if !strings.Contains(logs.String(), "rejected") || strings.Contains(logs.String(), key) {
		t.Errorf("logs = %q, want the error without the key", logs.String())
	}

	n.beginLogin(false, "")
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.errMsg != "" || n.authKey != "" {
		t.Errorf("after Logout: errMsg = %q, authKey = %q, want both empty", n.errMsg, n.authKey)
	}
}

// TestBeginLoginClearsSnapshot checks that Login and Logout remove the last
// login's problem and URL from the published snapshot themselves, without
// waiting for the next status read.
func TestBeginLoginClearsSnapshot(t *testing.T) {
	approval := problem.Problem{Code: problem.NeedsApproval, Params: map[string]string{"network": "home"}}
	stale := network.Status{
		State:    network.NeedsLogin,
		LoginURL: "http://control.test/a/old",
		Problems: []problem.Problem{
			{Code: problem.LoginFailed, Params: map[string]string{"network": "home", "detail": "invalid authkey"}},
			approval, // not a state buildStatus makes; here to check only login_failed goes
		},
	}
	resets := []struct {
		name  string
		reset func(n *Network)
	}{
		{"Login", func(n *Network) { n.beginLogin(true, "tskey-auth-k") }},
		{"Login after Start", func(n *Network) { n.loginStarted(true) }},
		{"Logout", func(n *Network) { n.beginLogin(false, "") }},
	}
	for _, r := range resets {
		t.Run(r.name, func(t *testing.T) {
			n, _ := newUnstartedNetwork(t)
			n.mu.Lock()
			n.phase = phaseStarted
			n.publishLocked(stale)
			n.mu.Unlock()
			<-n.Changed()
			before := n.Status()

			r.reset(n)
			got := n.Status()
			want := network.Status{State: network.NeedsLogin, Problems: []problem.Problem{approval}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Status = %s, want %s", describe(got), describe(want))
			}
			select {
			case <-n.Changed():
			default:
				t.Error("no Changed signal")
			}
			if !reflect.DeepEqual(before, stale) {
				t.Errorf("the earlier snapshot changed: %s", describe(before))
			}
		})
	}
}

func TestCloseForgetsKey(t *testing.T) {
	n, _ := newUnstartedNetwork(t)
	n.beginLogin(true, "tskey-auth-secret123")
	n.Close()
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.authKey != "" {
		t.Error("Close kept the auth key")
	}
}
