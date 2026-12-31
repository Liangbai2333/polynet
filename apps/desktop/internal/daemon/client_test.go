package daemon_test

import (
	"errors"
	"log/slog"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/daemon"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// serve runs the real local API with a backend that is not there.
func serve(t *testing.T, b *ipctest.Backend) *daemon.Client {
	return daemon.New(ipctest.Serve(t, b, slog.New(slog.DiscardHandler)))
}

func kind(t *testing.T, err error) model.ErrorKind {
	t.Helper()
	e, ok := errors.AsType[*model.DaemonError](err)
	if !ok {
		t.Fatalf("%v is no DaemonError", err)
	}
	return e.Kind
}

func TestUnreachable(t *testing.T) {
	c := daemon.New(ipctest.SocketPath(t))
	if err := c.Login(t.Context(), "home"); kind(t, err) != model.Unreachable {
		t.Errorf("a call: %v", err)
	}
	for _, err := range c.WatchStatus(t.Context()) {
		if kind(t, err) != model.Unreachable {
			t.Errorf("watching: %v", err)
		}
	}
}

func TestRefused(t *testing.T) {
	c := serve(t, &ipctest.Backend{AddFunc: func(config.Network) error {
		return problem.New(problem.NetworkExists, map[string]string{problem.ParamNetwork: "home"})
	}})
	err := c.Add(t.Context(), "home", model.Settings{Tailscale: &model.TailscaleSettings{}})
	if kind(t, err) != model.Refused {
		t.Fatal(err)
	}
	want := []model.Problem{{Code: problem.NetworkExists, Params: map[string]string{problem.ParamNetwork: "home"}}}
	if got := model.AsDaemonError(err).Problems; !reflect.DeepEqual(got, want) {
		t.Errorf("problems %v, want %v", got, want)
	}
}

// TestMisconfigured: the same mistakes can be in the configuration file, for which
// the daemon waits, or in what the app asked for.
func TestMisconfigured(t *testing.T) {
	mistake := problem.Problem{Code: problem.InvalidConfig, Params: map[string]string{problem.ParamField: "networks[0].name", problem.ParamReason: problem.ReasonReservedName}}
	path := ipctest.SocketPath(t)
	ipctest.ServeWaiting(t, path, mistake)
	c := daemon.New(path)
	for _, err := range c.WatchStatus(t.Context()) {
		if e := model.AsDaemonError(err); e.Kind != model.Misconfigured || !reflect.DeepEqual(e.Problems, []model.Problem{mistake}) {
			t.Errorf("watching: %+v", e)
		}
	}
	c = serve(t, &ipctest.Backend{AddFunc: func(config.Network) error { return &problem.Error{Problems: []problem.Problem{mistake}} }})
	if err := c.Add(t.Context(), "com", model.Settings{Tailscale: &model.TailscaleSettings{}}); kind(t, err) != model.Refused {
		t.Errorf("a wrong setting: %v", err)
	}
}

func TestStatus(t *testing.T) {
	started := time.Unix(1_798_000_000, 0).UTC()
	offline := false
	changed := make(chan struct{}, 1)
	c := serve(t, &ipctest.Backend{
		SubscribeFunc: func() (<-chan struct{}, func()) { return changed, func() {} },
		StatusFunc: func() ipc.Status {
			return ipc.Status{StartedAt: started, Offline: offline, Networks: []ipc.NetworkStatus{{
				Name: "home", Kind: network.KindTailscale, Paused: false,
				Status: network.Status{State: network.Connected},
			}}}
		},
	})
	n := 0
	for s, err := range c.WatchStatus(t.Context()) {
		if err != nil {
			t.Fatal(err)
		}
		want := model.Connected
		if offline { // the tailnet goes on saying that it is connected
			want = model.Connecting
		}
		if !s.StartedAt.Equal(started) || s.Offline != offline || len(s.Networks) != 1 || s.Networks[0].State != want || s.Networks[0].Kind != model.Tailscale {
			t.Errorf("status %+v", s)
		}
		if n++; n == 2 {
			break
		}
		offline = true
		changed <- struct{}{}
	}
}

func TestSettings(t *testing.T) {
	var got config.Network
	c := serve(t, &ipctest.Backend{UpdateFunc: func(n config.Network) error { got = n; return nil }, ConfigFunc: func(string) (config.Network, string, error) {
		n := got
		return n, "my-pc", nil
	}})
	for _, s := range []model.Settings{
		{Tailscale: &model.TailscaleSettings{ControlURL: "https://headscale.example.com", HostName: "a", AcceptRoutes: true}},
		{EasyTier: &model.EasyTierSettings{NetworkName: "n", Secret: "s", Nodes: []string{"tcp://node.example.com:11010"}, Address: "10.1.2.3/24", PublicRoutes: []string{"1.1.1.0/24"}}},
	} {
		if err := c.Update(t.Context(), "x", s); err != nil {
			t.Fatal(err)
		}
		if s.EasyTier != nil {
			if got.EasyTier.NetworkSecret != "s" {
				t.Error("the daemon did not get the secret")
			}
			got.EasyTier.NetworkSecret = "" // as the daemon does
			s.EasyTier.Secret = ""
		}
		back, name, err := c.Settings(t.Context(), "x")
		if err != nil || name != "my-pc" || !reflect.DeepEqual(back, s) {
			t.Errorf("settings %+v, %q, %v; want %+v", back, name, err, s)
		}
	}
}

func TestTrafficAndPing(t *testing.T) {
	c := serve(t, &ipctest.Backend{
		TrafficFunc: func() ipc.Traffic { return ipc.Traffic{Elapsed: 3 * time.Second} },
		PingFunc: func(network, id string) (time.Duration, bool, error) {
			return 20 * time.Millisecond, network == "home" && id == "nas", nil
		},
	})
	for traffic, err := range c.WatchTraffic(t.Context()) {
		if err != nil || traffic.Elapsed != 3*time.Second {
			t.Errorf("traffic %+v, %v", traffic, err)
		}
		break
	}
	if d, ok, err := c.Ping(t.Context(), model.DeviceKey{Network: "home", Device: "nas"}); d != 20*time.Millisecond || !ok || err != nil {
		t.Errorf("ping %v, %v, %v", d, ok, err)
	}
	if _, ok, err := c.Ping(t.Context(), model.DeviceKey{Network: "home"}); ok || err != nil {
		t.Errorf("no answer: %v, %v", ok, err)
	}
}

func TestResolve(t *testing.T) {
	c := serve(t, &ipctest.Backend{ResolveFunc: func(string) ([]ipc.Destination, error) {
		return []ipc.Destination{{Network: "lab", Peer: "nas", Address: netip.MustParseAddr("10.0.0.2")}}, nil
	}})
	got, err := c.Resolve(t.Context(), "nas.lab")
	if err != nil || len(got) != 1 || got[0].Device != "nas" || got[0].Address != "10.0.0.2" || got[0].LocalAddress != "" {
		t.Errorf("destinations %+v, %v", got, err)
	}
}
