package daemon

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// logouts are the nodes that logged out of a control server.
type logouts struct {
	mu   sync.Mutex
	keys []key.NodePublic
}

func (l *logouts) has(k key.NodePublic) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.keys, k)
}

// startLogoutControl starts a control server that takes interactive logins, and
// records who logs out: the server itself only acknowledges that.
func startLogoutControl(t *testing.T, suffix string) (*tailscaletest.Control, *logouts) {
	t.Helper()
	c, l := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive, MagicDNSSuffix: suffix}), new(logouts)
	c.Server.MaybeRejectRequest = func(r *http.Request) (status int, retryAfter, msg string) {
		if r.URL.Path != "/machine/register" {
			return 0, "", ""
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return http.StatusBadRequest, "", err.Error()
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		var req tailcfg.RegisterRequest
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("a register request: %v", err)
		} else if !req.Expiry.IsZero() && req.Expiry.Before(time.Now()) {
			l.mu.Lock()
			l.keys = append(l.keys, req.NodeKey)
			l.mu.Unlock()
		}
		return 0, "", ""
	}
	return c, l
}

// TestChangeControlServer moves a tailnet to another control server, with the
// API, and back, by editing the file. Each time, the device logs out of the
// server that it leaves and has nothing left from there: it needs a login, and
// is a new device for the other server. corp is connected all the time.
func TestChangeControlServer(t *testing.T) {
	t.Parallel()
	type server struct {
		*tailscaletest.Control
		name string
		out  *logouts
	}
	var servers []server
	for _, name := range []string{"one", "two"} {
		c, out := startLogoutControl(t, name+".test")
		c.StartPeer(t, name+"-peer")
		servers = append(servers, server{c, name, out})
	}
	one, two := servers[0], servers[1]
	corp := startEchoPeer(t, "corp")

	paths := testPaths(t)
	// lab is there for its secret. It is paused, so that EasyTier need not start.
	lab := strings.Replace(etConfig("lab", "tcp://127.0.0.1:1", atSelf), "{", `{"paused": true, `, 1)
	first := "// Mine\n" + configOf(networkConfig("home", one.URL), corp.config(), lab)
	writeFirstConfig(t, paths, first)
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	c, out := d.client(), recordOutput(t, dev)

	port := uint16(42000)
	reachCorp := func(when string) {
		t.Helper()
		s := waitFor(t, c, "corp, "+when, func(s *pb.Status) bool { return hasPeer(s, "corp", "corp-peer") })
		port++
		checkEcho(t, dev, out, corp, netip.MustParseAddr(find(s, "corp").Self.Addrs[0]), dev.lookup(t, "corp-peer.corp"), port)
	}
	needsLogin := func(s *pb.Status) bool { return state(s, "home") == pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN }
	// login logs home in to the server at, and returns this device there.
	login := func(at server) *tailcfg.Node {
		t.Helper()
		if _, err := c.Login(t.Context(), &pb.LoginRequest{Name: "home"}); err != nil {
			t.Fatal(err)
		}
		s := waitFor(t, c, "a login URL for home", func(s *pb.Status) bool { return find(s, "home").GetLoginUrl() != "" })
		at.CompleteLogin(t, find(s, "home").LoginUrl)
		peer := at.name + "-peer"
		waitFor(t, c, "home at server "+at.name, func(s *pb.Status) bool {
			return state(s, "home") == pb.NetworkState_NETWORK_STATE_CONNECTED && hasPeer(s, "home", peer) &&
				slices.Contains(s.Forwarding.DnsDomains, at.name+".test")
		})
		dev.lookup(t, peer+".home")
		return at.Node("polynet")
	}
	waitFor(t, c, "home needs a login", needsLogin)
	node := login(one)
	reachCorp("at first")

	marker := filepath.Join(paths.NetworkState("home"), "marker")
	for _, move := range []struct {
		how      string
		from, to server
		change   func()
		logs     string // at the start of the change
	}{
		{"API", one, two, func() {
			res, err := c.GetNetworkConfig(t.Context(), &pb.GetNetworkConfigRequest{Name: "home"})
			if err != nil {
				t.Fatal(err)
			}
			settings := res.Network.GetTailscale()
			if settings.GetControlUrl() != one.URL || settings.GetHostname() != "polynet" {
				t.Errorf("home has the settings %v", settings)
			}
			settings.ControlUrl = two.URL
			req := &pb.UpdateNetworkRequest{Name: "home", Kind: &pb.UpdateNetworkRequest_Tailscale{Tailscale: settings}}
			if _, err := c.UpdateNetwork(t.Context(), req); err != nil {
				t.Fatal(err)
			}
			if got, want := readConfig(t, paths.Config), strings.Replace(first, one.URL, two.URL, 1); got != want {
				t.Errorf("the file is\n%s\nwant\n%s", got, want)
			}
		}, "set the network's settings in the configuration file"},
		{"file", two, one, func() {
			writeConfig(t, paths.Config, first)
			if _, err := c.Reload(t.Context(), &pb.ReloadRequest{}); err != nil {
				t.Fatal(err)
			}
		}, "reloading the configuration file"},
	} {
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		stop := watchStates(t, c)
		if move.from.out.has(node.Key) {
			t.Fatalf("%s: the device has logged out already", move.how)
		}
		move.change()

		// All of this holds when the call returns, or soon after.
		if !move.from.out.has(node.Key) {
			t.Errorf("%s: the device did not log out of server %s", move.how, move.from.name)
		}
		if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: the state is still there: %v", move.how, err)
		}
		s := waitFor(t, c, "home needs a new login", func(s *pb.Status) bool {
			return needsLogin(s) && !slices.Contains(s.Forwarding.DnsDomains, move.from.name+".test")
		})
		if n := find(s, "home"); len(n.Self.GetAddrs())+len(n.Peers)+len(n.Mappings) != 0 || n.LoginUrl != "" || len(n.Problems) != 0 {
			t.Errorf("%s: home has the status %v", move.how, n)
		}
		if got := s.Forwarding.DnsDomains; !slices.Equal(got, []string{"corp", "corp.test", "home", "lab"}) {
			t.Errorf("%s: the system asks about %q", move.how, got)
		}
		for _, name := range []string{move.from.name + "-peer.home", move.to.name + "-peer.home"} {
			if got := dev.rcode(t, name); got != dnsmessage.RCodeServerFailure {
				t.Errorf("%s: the answer for %s is %v", move.how, name, got)
			}
		}
		reachCorp("without home, " + move.how)

		old := node
		node = login(move.to)
		if node.Key == old.Key || node.Machine == old.Machine {
			t.Errorf("%s: server %s knows the keys that the device had at server %s", move.how, move.to.name, move.from.name)
		}
		reachCorp("with home, " + move.how)
		states := stop()
		if got := states["corp"]; !slices.Equal(got, []pb.NetworkState{pb.NetworkState_NETWORK_STATE_CONNECTED}) {
			t.Errorf("%s: corp had the states %v", move.how, got)
		}
		since := after(readLogs(t, c), move.logs)
		for _, msg := range []string{"logged out before changing the control server", "stopped network", "starting network"} {
			if got := networksLogging(since, msg); !slices.Equal(got, []string{"home"}) {
				t.Errorf("%s: %q logged for %q, want home", move.how, msg, got)
			}
		}
	}

	// No answer has the secret.
	res, err := c.GetNetworkConfig(t.Context(), &pb.GetNetworkConfigRequest{Name: "lab"})
	if err != nil || res.Network.GetEasytier().GetNetworkName() != "lab" || res.Network.GetEasytier().GetNetworkSecret() != "" {
		t.Errorf("the settings of lab have the name %q, and maybe the secret: %v", res.GetNetwork().GetEasytier().GetNetworkName(), err)
	}
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
	for _, logged := range []string{readLog(t, paths), d.stderr.String()} {
		if strings.Contains(logged, etSecret) {
			t.Error("the secret was logged")
		}
	}
}
