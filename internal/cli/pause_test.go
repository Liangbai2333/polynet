package cli

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// pauseBackend has two tailnets, home and work, which needs a login, and the
// EasyTier network lab. SetPaused and RemoveNetwork change them.
func pauseBackend() *ipctest.Backend {
	nets := []ipc.NetworkStatus{
		{Name: "home", Kind: network.KindTailscale, Status: network.Status{State: network.Connected}},
		{Name: "work", Kind: network.KindTailscale, Status: network.Status{State: network.NeedsLogin}},
		{Name: "lab", Kind: network.KindEasyTier, Status: network.Status{State: network.Connected}},
	}
	find := func(name string) (int, error) {
		i := slices.IndexFunc(nets, func(n ipc.NetworkStatus) bool { return n.Name == name })
		if i < 0 {
			return i, problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
		}
		return i, nil
	}
	refuse := func(name string) error {
		if i, err := find(name); err != nil {
			return err
		} else if nets[i].Paused {
			return problem.New(problem.NetworkPaused, map[string]string{problem.ParamNetwork: name})
		}
		return nil
	}
	return &ipctest.Backend{
		StatusFunc:    func() ipc.Status { return ipc.Status{Networks: slices.Clone(nets)} },
		SubscribeFunc: func() (<-chan struct{}, func()) { return nil, func() {} },
		PausedFunc: func(name string, paused bool) error {
			i, err := find(name)
			if err != nil {
				return err
			}
			nets[i].Paused, nets[i].State = paused, network.Starting
			if paused {
				nets[i].State = network.Stopped
			}
			return nil
		},
		RemoveFunc: func(name string) error {
			i, err := find(name)
			if err != nil {
				return err
			}
			nets = slices.Delete(nets, i, i+1)
			return nil
		},
		LoginFunc:  func(name, _ string) error { return refuse(name) },
		LogoutFunc: refuse,
	}
}

func TestPause(t *testing.T) {
	path := serve(t, pauseBackend())
	// states returns the third column of the table of networks.
	states := func(command string) string {
		t.Helper()
		r := run(t, path, "", strings.Fields(command)...)
		if r.code != 0 {
			t.Errorf("%s: %+v", command, r)
		}
		var out []string
		for line := range strings.Lines(r.out) {
			if f := strings.Fields(line); len(f) == 0 {
				break
			} else if f[0] != "NETWORK" {
				out = append(out, f[0]+" "+f[2])
			}
		}
		return strings.Join(out, ", ")
	}
	for _, tc := range []struct{ args, want, states string }{
		{
			"pause home", "Paused home. Its devices cannot be reached until you run 'polynet resume home'. You stay logged in.\n",
			"home PAUSED, work NEEDS_LOGIN, lab CONNECTED",
		},
		{ // it does not say that you are logged in
			"pause work", "Paused work. Its devices cannot be reached until you run 'polynet resume work'.\n",
			"home PAUSED, work PAUSED, lab CONNECTED",
		},
		{
			"pause lab", "Paused lab. Its devices cannot be reached until you run 'polynet resume lab'.\n",
			"home PAUSED, work PAUSED, lab PAUSED",
		},
		{
			"pause home", "Paused home. Its devices cannot be reached until you run 'polynet resume home'. You stay logged in.\n",
			"home PAUSED, work PAUSED, lab PAUSED",
		},
		{
			"resume home", "Resumed home. Run 'polynet status' to see whether it is connected.\n",
			"home STARTING, work PAUSED, lab PAUSED",
		},
		{
			"resume lab", "Resumed lab. Run 'polynet status' to see whether it is connected.\n",
			"home STARTING, work PAUSED, lab STARTING",
		},
	} {
		if r := run(t, path, "", strings.Fields(tc.args)...); r != (result{0, tc.want, ""}) {
			t.Errorf("%s: %+v, want %q", tc.args, r, tc.want)
		}
		for _, command := range []string{"status", "net list"} {
			if got := states(command); got != tc.states {
				t.Errorf("%s after %s has %q, want %q", command, tc.args, got, tc.states)
			}
		}
	}
}

// TestPausedLogin checks what login and logout say about a paused network,
// also if someone pauses it while the login is waiting.
func TestPausedLogin(t *testing.T) {
	path := serve(t, pauseBackend())
	run(t, path, "", "pause", "home")
	const text, object = "Network \"home\" is paused. Run 'polynet resume home' first.\n", `{"code":"network_paused","params":{"network":"home"}}`
	for _, command := range []string{"login home", "logout home"} {
		if r := run(t, path, "", strings.Fields(command)...); r != (result{1, "", text}) {
			t.Errorf("%s: %+v, want %q", command, r, text)
		}
		// protojson puts spaces in at random.
		r := run(t, path, "", strings.Fields(command+" --json")...)
		if got := strings.ReplaceAll(strings.TrimSpace(r.stderr), " ", ""); r.code != 1 || r.out != "" || got != object {
			t.Errorf("%s --json: %+v, want %s", command, r, object)
		}
	}

	var started atomic.Bool
	changed := make(chan struct{}, 1)
	path = serve(t, &ipctest.Backend{
		SubscribeFunc: func() (<-chan struct{}, func()) { return changed, func() {} },
		LoginFunc: func(string, string) error {
			started.Store(true)
			changed <- struct{}{}
			return nil
		},
		StatusFunc: func() ipc.Status {
			s := status()
			s.Networks[0].State = network.NeedsLogin
			if started.Load() {
				s.Networks[0].Paused, s.Networks[0].State = true, network.Stopped
			}
			return s
		},
	})
	if r := run(t, path, "", "login", "home"); r != (result{1, "", text}) {
		t.Errorf("paused while it waits: %+v, want %q", r, text)
	}
}

// TestLoginAfterResume checks a login whose first status is from before the
// network was resumed: it waits for the login.
func TestLoginAfterResume(t *testing.T) {
	var started atomic.Bool
	path := serve(t, &ipctest.Backend{
		SubscribeFunc: func() (<-chan struct{}, func()) { return nil, func() {} },
		LoginFunc:     func(string, string) error { started.Store(true); return nil },
		StatusFunc: func() ipc.Status {
			s := status()
			if !started.Load() {
				s.Networks[0].Paused, s.Networks[0].State = true, network.Stopped
			}
			return s
		},
	})
	if r := run(t, path, "", "login", "home"); r != (result{0, "Connected to home.\n", ""}) {
		t.Errorf("%+v", r)
	}
}

// TestRemovePaused checks that `net remove` says what it could not do for a
// paused tailnet, and only then.
func TestRemovePaused(t *testing.T) {
	const note = "Removed home. It was paused, so Polynet could not log out of it. This device may still be in the tailnet's " +
		"list of devices: remove it there yourself, in the admin console.\n"
	for _, tc := range []struct{ pause, remove, want string }{
		{"home", "home", note},
		{"home", "home --json", "{}\n"},
		{"home", "work", "Removed work.\n"},
		{"lab", "lab", "Removed lab.\n"},
		{"lab", "home", "Removed home.\n"},
	} {
		path := serve(t, pauseBackend())
		run(t, path, "", "pause", tc.pause)
		if r := run(t, path, "", strings.Fields("net remove "+tc.remove)...); r != (result{0, tc.want, ""}) {
			t.Errorf("%s paused, net remove %s: %+v, want %q", tc.pause, tc.remove, r, tc.want)
		}
	}
}

func TestPauseErrors(t *testing.T) {
	path := serve(t, pauseBackend())
	for _, command := range []string{"pause", "resume"} {
		for args, want := range map[string]string{
			"attic": "Network \"attic\" was not found.\n",
			"":      "accepts 1 arg(s), received 0\n",
			"a b":   "accepts 1 arg(s), received 2\n",
		} {
			if r := run(t, path, "", strings.Fields(command+" "+args)...); r.code == 0 || r.out != "" || r.stderr != want {
				t.Errorf("%s %s: %+v, want %q", command, args, r, want)
			}
		}
		r := run(t, path, "", command, "attic", "--json")
		if got := strings.ReplaceAll(r.stderr, " ", ""); r.code == 0 || r.out != "" || got != `{"code":"network_not_found","params":{"network":"attic"}}`+"\n" {
			t.Errorf("%s --json: %+v", command, r)
		}
		if r := run(t, ipctest.SocketPath(t), "", command, "home"); r.code == 0 || !strings.Contains(r.stderr, "Cannot connect to the Polynet daemon") {
			t.Errorf("%s without a daemon: %+v", command, r)
		}
	}
}

func TestPauseJSON(t *testing.T) {
	path := serve(t, pauseBackend())
	for _, tc := range []struct {
		command string
		paused  bool
	}{{"pause", true}, {"resume", false}} {
		if r := run(t, path, "", tc.command, "home", "--json"); r != (result{0, "{}\n", ""}) {
			t.Errorf("%s: %+v", tc.command, r)
		}
		var got pb.GetStatusResponse
		if r := run(t, path, "", "status", "--json"); r.code != 0 || protojson.Unmarshal([]byte(r.out), &got) != nil {
			t.Fatalf("status: %+v", r)
		}
		n := findNetwork(got.Status, "home")
		if n.GetPaused() != tc.paused || (n.GetState() == pb.NetworkState_NETWORK_STATE_STOPPED) != tc.paused {
			t.Errorf("after %s: %v", tc.command, n)
		}
	}
}

func TestPauseCompletion(t *testing.T) {
	path := serve(t, pauseBackend())
	for _, command := range []string{"pause", "resume"} {
		if r := run(t, path, "", "__complete", command, ""); r.code != 0 || !strings.HasPrefix(r.out, "home\nwork\nlab\n") {
			t.Errorf("%s: %+v", command, r)
		}
		if r := run(t, path, "", "__complete", command, "home", ""); r.code != 0 || !strings.HasPrefix(r.out, ":") {
			t.Errorf("%s with a name: %+v", command, r)
		}
	}
}

// TestResolveNotConnected: resolve says why it does not know a name, and what
// helps.
func TestResolveNotConnected(t *testing.T) {
	for code, text := range map[problem.Code]string{
		problem.NetworkPaused:       "Network \"home\" is paused. Run 'polynet resume home' first.\n",
		problem.NetworkNotConnected: "Network \"home\" is not connected, so names in it do not resolve. Run 'polynet status' to see its state.\n",
	} {
		path := serve(t, &ipctest.Backend{ResolveFunc: func(string) ([]ipc.Destination, error) {
			return nil, problem.New(code, map[string]string{problem.ParamNetwork: "home"})
		}})
		if r := run(t, path, "", "resolve", "nas.home"); r != (result{1, "", text}) {
			t.Errorf("%s: %+v, want %q", code, r, text)
		}
		r := run(t, path, "", "resolve", "nas.home", "--json")
		// protojson puts a space after some colons at random.
		if got, want := strings.ReplaceAll(r.stderr, " ", ""), fmt.Sprintf(`{"code":%q,"params":{"network":"home"}}`, code)+"\n"; r.code != 1 || r.out != "" || got != want {
			t.Errorf("%s --json: %+v, want %s", code, r, want)
		}
	}
}
