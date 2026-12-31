package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
	"github.com/liangbai2333/polynet/internal/problem"
)

// TestIntegration runs the whole daemon with real networks, a tailnet on
// the test control server and an EasyTier network with a node on the
// loopback interface, and drives it through the local API as the command
// line does. Nothing leaves the machine.
func TestIntegration(t *testing.T) {
	const (
		secret = "integration-secret-4a9e"
		etName = "polynet-integration"
	)
	keyCtl := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuthKey})
	webCtl := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	keyCtl.StartPeer(t, "home-peer")
	webCtl.StartPeer(t, "corp-peer")

	node := easytiertest.Start(t, easytiertest.Config{
		NetworkName: etName, NetworkSecret: secret, Hostname: "lab-node",
		IPv4: netip.MustParsePrefix("10.144.144.1/24"), Listen: easytiertest.AnyPort,
	})

	paths := testPaths(t)
	d := start(t, paths, Options{noSTUN: true})
	c := d.client()
	ctx := context.Background()

	// A tailnet, logged in with an auth key.
	add(t, c, &pb.NetworkConfig{Name: "home", Kind: &pb.NetworkConfig_Tailscale{Tailscale: &pb.TailscaleConfig{
		ControlUrl: keyCtl.URL, Hostname: "polynet-home",
	}}})
	waitFor(t, c, "home needs login", func(s *pb.Status) bool { return state(s, "home") == pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN })
	if _, err := c.Login(ctx, &pb.LoginRequest{Name: "home", AuthKey: keyCtl.AuthKey}); err != nil {
		t.Fatal(err)
	}
	s := waitFor(t, c, "home connected with its peer", func(s *pb.Status) bool {
		return state(s, "home") == pb.NetworkState_NETWORK_STATE_CONNECTED && hasPeer(s, "home", "home-peer")
	})
	if n := find(s, "home"); n.Self.Name != "polynet-home" || len(n.Self.Addrs) == 0 || n.LoginUrl != "" {
		t.Errorf("home: %v", n)
	}

	// Another tailnet, logged in interactively.
	add(t, c, &pb.NetworkConfig{Name: "corp", Kind: &pb.NetworkConfig_Tailscale{Tailscale: &pb.TailscaleConfig{
		ControlUrl: webCtl.URL, Hostname: "polynet-corp",
	}}})
	waitFor(t, c, "corp needs login", func(s *pb.Status) bool { return state(s, "corp") == pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN })
	if _, err := c.Login(ctx, &pb.LoginRequest{Name: "corp"}); err != nil {
		t.Fatal(err)
	}
	s = waitFor(t, c, "a login URL for corp", func(s *pb.Status) bool { return find(s, "corp").GetLoginUrl() != "" })
	webCtl.CompleteLogin(t, find(s, "corp").LoginUrl)
	waitFor(t, c, "corp connected with its peer", func(s *pb.Status) bool {
		n := find(s, "corp")
		return n.GetState() == pb.NetworkState_NETWORK_STATE_CONNECTED && n.LoginUrl == "" && hasPeer(s, "corp", "corp-peer")
	})

	// An EasyTier network.
	lab := func(hostname string) string {
		return fmt.Sprintf(`{"name": "lab", "easytier": {"networkName": %q, "networkSecret": %q, "peers": [%q], "ipv4": "10.144.144.2/24", "hostname": %q}}`,
			etName, secret, node.URL(), hostname)
	}
	add(t, c, &pb.NetworkConfig{Name: "lab", Kind: &pb.NetworkConfig_Easytier{Easytier: &pb.EasyTierConfig{
		NetworkName: etName, NetworkSecret: secret, Peers: []string{node.URL()}, Ipv4: "10.144.144.2/24", Hostname: "polynet-lab",
	}}})
	s = waitFor(t, c, "lab connected with its peer", func(s *pb.Status) bool {
		return state(s, "lab") == pb.NetworkState_NETWORK_STATE_CONNECTED && hasPeer(s, "lab", "lab-node")
	})
	if n := find(s, "lab"); n.Self.Name != "polynet-lab" || !slices.Equal(n.Self.Addrs, []string{"10.144.144.2"}) {
		t.Errorf("lab: %v", n)
	}
	if got := names(s); !slices.Equal(got, []string{"home", "corp", "lab"}) {
		t.Errorf("networks %q", got)
	}

	// Edit the file by hand: comments, a new hostname for lab, a new order.
	// Only lab restarts.
	tailnet := func(name, url string) string {
		return fmt.Sprintf(`{"name": %q, "tailscale": {"controlUrl": %q, "hostname": "polynet-%s"}}`, name, url, name)
	}
	edited := "// Edited by hand.\n{\n  \"networks\": [\n    // The lab comes first now.\n    " + lab("polynet-lab2") + ",\n    " +
		tailnet("home", keyCtl.URL) + ",\n    " + tailnet("corp", webCtl.URL) + ", // trailing comma\n  ],\n}\n"
	writeConfig(t, paths.Config, edited)
	if _, err := c.Reload(ctx, &pb.ReloadRequest{}); err != nil {
		t.Fatal(err)
	}
	s = waitFor(t, c, "lab connected under its new name", func(s *pb.Status) bool {
		n := find(s, "lab")
		return n.GetState() == pb.NetworkState_NETWORK_STATE_CONNECTED && n.Self.Name == "polynet-lab2" && hasPeer(s, "lab", "lab-node")
	})
	if got := names(s); !slices.Equal(got, []string{"lab", "home", "corp"}) {
		t.Errorf("networks after reload %q", got)
	}
	for _, name := range []string{"home", "corp"} {
		if state(s, name) != pb.NetworkState_NETWORK_STATE_CONNECTED {
			t.Errorf("%s after reload: %v", name, find(s, name))
		}
	}
	since := after(readLogs(t, c), "reloading the configuration file")
	for _, msg := range []string{"stopped network", "starting network"} {
		if got := networksLogging(since, msg); !slices.Equal(got, []string{"lab"}) {
			t.Errorf("%q logged for %q after reload, want only lab", msg, got)
		}
	}

	// AddNetwork keeps the comments. This EasyTier network's node is not
	// there, so it keeps trying.
	add(t, c, &pb.NetworkConfig{Name: "spare", Kind: &pb.NetworkConfig_Easytier{Easytier: &pb.EasyTierConfig{
		NetworkName: etName + "-spare", NetworkSecret: secret, Peers: []string{easytiertest.FreeURL(t)}, Ipv4: "10.144.145.2/24",
	}}})
	content := readConfig(t, paths.Config)
	for _, comment := range []string{"// Edited by hand.", "// The lab comes first now.", "// trailing comma", `"spare"`} {
		if !strings.Contains(content, comment) {
			t.Errorf("the file lost %q:\n%s", comment, content)
		}
	}
	s = waitFor(t, c, "spare connecting", func(s *pb.Status) bool { return state(s, "spare") == pb.NetworkState_NETWORK_STATE_CONNECTING })
	if n := find(s, "spare"); n.Self.Name == "" {
		t.Errorf("spare has no default hostname: %v", n)
	}

	// An invalid file is refused and nothing changes.
	writeConfig(t, paths.Config, strings.Replace(content, `"home"`, `"com"`, 1))
	_, err := c.Reload(ctx, &pb.ReloadRequest{})
	if ps := ipc.Problems(err); len(ps) != 1 || ps[0].Code != string(problem.InvalidConfig) || ps[0].Params[problem.ParamField] != "networks[1].name" {
		t.Errorf("reload of an invalid file: %v, problems %v", err, ps)
	}
	s = status(t, c)
	if got := names(s); !slices.Equal(got, []string{"lab", "home", "corp", "spare"}) {
		t.Errorf("networks after a refused reload %q", got)
	}
	for _, name := range []string{"lab", "home", "corp"} {
		if state(s, name) != pb.NetworkState_NETWORK_STATE_CONNECTED {
			t.Errorf("%s after a refused reload: %v", name, find(s, name))
		}
	}
	writeConfig(t, paths.Config, content)

	// The log: entries from the networks carry their name, and a follower
	// gets new entries.
	if got := networksLogging(readLogs(t, c), "tailscale: state changed"); !slices.Contains(got, "home") {
		t.Errorf("no entry from home with its name: %q", got)
	}
	followLogs(t, c, func() {
		if _, err := c.Reload(ctx, &pb.ReloadRequest{}); err != nil {
			t.Fatal(err)
		}
	}, "reloading the configuration file")

	// Restart with the same directories: the tailnets need no new login.
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
	if socketThere(paths.Socket) {
		t.Error("there is a socket after stopping")
	}
	d = launch(t, paths, Options{noSTUN: true})
	d.waitReady()
	c = d.client()
	waitFor(t, c, "corp and lab connected after a restart", func(s *pb.Status) bool {
		for _, name := range []string{"home", "corp"} {
			if n := find(s, name); n.GetState() == pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN || n.GetLoginUrl() != "" {
				t.Fatalf("%s needs a login after a restart: %v", name, n)
			}
		}
		// home stays connecting: in auth key mode, the test control server
		// refuses a known node that comes back without the key, which
		// Tailscale's does not.
		return state(s, "corp") == pb.NetworkState_NETWORK_STATE_CONNECTED && hasPeer(s, "corp", "corp-peer") &&
			state(s, "lab") == pb.NetworkState_NETWORK_STATE_CONNECTED && hasPeer(s, "lab", "lab-node")
	})
	if got := names(status(t, c)); !slices.Equal(got, []string{"lab", "home", "corp", "spare"}) {
		t.Errorf("networks after a restart %q", got)
	}

	// A second daemon cannot start while this one runs.
	second := launch(t, paths, Options{noSTUN: true})
	if err := second.wait(); err == nil || !strings.Contains(err.Error(), "another polynet daemon is running") {
		t.Errorf("second daemon: %v", err)
	}
	status(t, c)

	// Removing a network deletes its state; the tailnet is logged out
	// first.
	corpState := paths.NetworkState("corp")
	if _, err := os.Stat(corpState); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"corp", "spare"} {
		if _, err := c.RemoveNetwork(ctx, &pb.RemoveNetworkRequest{Name: name}); err != nil {
			t.Fatalf("remove %s: %v", name, err)
		}
	}
	if got := names(status(t, c)); !slices.Equal(got, []string{"lab", "home"}) {
		t.Errorf("networks after removing %q", got)
	}
	if _, err := os.Stat(corpState); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("state of corp after removing: %v", err)
	}
	if got := networksLogging(readLogs(t, c), "logged out before removing the network"); !slices.Equal(got, []string{"corp"}) {
		t.Errorf("logged out %q, want corp", got)
	}
	if content := readConfig(t, paths.Config); strings.Contains(content, "corp") || !strings.Contains(content, "// Edited by hand.") {
		t.Errorf("file after removing:\n%s", content)
	}

	if err := d.stop(); err != nil {
		t.Fatal(err)
	}

	// Neither the EasyTier secret nor the auth key was logged.
	for _, logged := range []string{readLog(t, paths), d.stderr.String()} {
		if strings.Contains(logged, secret) || strings.Contains(logged, keyCtl.AuthKey) {
			t.Error("a secret was logged")
		}
	}
}

func add(t *testing.T, c rpc.PolynetServiceClient, n *pb.NetworkConfig) {
	t.Helper()
	if _, err := c.AddNetwork(context.Background(), &pb.AddNetworkRequest{Network: n}); err != nil {
		t.Fatalf("add %s: %v", n.Name, err)
	}
}

func status(t *testing.T, c rpc.PolynetServiceClient) *pb.Status {
	t.Helper()
	res, err := c.GetStatus(context.Background(), &pb.GetStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return res.Status
}

// waitFor polls the status until cond holds.
func waitFor(t *testing.T, c rpc.PolynetServiceClient, what string, cond func(*pb.Status) bool) *pb.Status {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		s := status(t, c)
		if cond(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; status:\n%s", what, protojson.Format(s))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func find(s *pb.Status, name string) *pb.NetworkStatus {
	for _, n := range s.Networks {
		if n.Name == name {
			return n
		}
	}
	return nil
}

func state(s *pb.Status, name string) pb.NetworkState { return find(s, name).GetState() }

func hasPeer(s *pb.Status, network, peer string) bool {
	for _, p := range find(s, network).GetPeers() {
		if p.Name == peer && len(p.Addrs) > 0 {
			return true
		}
	}
	return false
}

func names(s *pb.Status) []string {
	var out []string
	for _, n := range s.Networks {
		out = append(out, n.Name)
	}
	return out
}

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readConfig(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// readLogs returns the last 1000 entries through the API.
func readLogs(t *testing.T, c rpc.PolynetServiceClient) []*pb.LogEntry {
	t.Helper()
	stream, err := c.ReadLogs(context.Background(), &pb.ReadLogsRequest{Lines: 1000})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	var entries []*pb.LogEntry
	for {
		res, err := stream.Receive()
		if errors.Is(err, io.EOF) {
			return entries
		}
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, res.Entries...)
	}
}

// after returns the entries after the last one with message msg.
func after(entries []*pb.LogEntry, msg string) []*pb.LogEntry {
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Message == msg {
			return entries[i+1:]
		}
	}
	return nil
}

// networksLogging returns the "network" attributes of the entries with
// message msg, sorted and without repeats.
func networksLogging(entries []*pb.LogEntry, msg string) []string {
	var out []string
	for _, e := range entries {
		if e.Message == msg && !slices.Contains(out, e.Attrs["network"]) {
			out = append(out, e.Attrs["network"])
		}
	}
	slices.Sort(out)
	return out
}

// followLogs follows the log, runs do, and waits for an entry with message
// msg.
func followLogs(t *testing.T, c rpc.PolynetServiceClient, do func(), msg string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := c.ReadLogs(ctx, &pb.ReadLogsRequest{Lines: 1, Follow: true})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	// The response headers arrive once the daemon follows the log.
	first, err := stream.Receive()
	if err != nil {
		t.Fatal(err)
	}
	found := make(chan bool, 1)
	go func() {
		for _, e := range first.Entries {
			if e.Message == msg {
				found <- false // from before do
				return
			}
		}
		for {
			res, err := stream.Receive()
			if err != nil {
				found <- false
				return
			}
			for _, e := range res.Entries {
				if e.Message == msg {
					found <- true
					return
				}
			}
		}
	}()
	do()
	select {
	case ok := <-found:
		if !ok {
			t.Errorf("following the log did not bring %q", msg)
		}
	case <-time.After(30 * time.Second):
		t.Errorf("following the log did not bring %q", msg)
	}
}
