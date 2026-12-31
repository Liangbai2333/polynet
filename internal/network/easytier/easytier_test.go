package easytier_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/problem"
)

// secret is the secret of every test network; no log may contain it.
const secret = "polynet-test-secret-7c41"

var (
	// host is shared by all tests, so the core is compiled once.
	host *easytier.Host
	// logs collects every log line at debug level, the host's and the
	// networks'.
	logs syncBuffer
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

func logger(component string) *slog.Logger {
	h := slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})
	return slog.New(h).With("component", component)
}

func TestMain(m *testing.M) {
	easytier.SetPollInterval(300 * time.Millisecond)
	host = easytier.NewHost(logger("host"), nil)
	code := m.Run()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	if err := host.Close(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "closing the host:", err)
		code = 1
	}
	cancel()
	os.Exit(code)
}

// networkName gives each test its own EasyTier network.
func networkName(t testing.TB) string {
	return "polynet-" + strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())
}

func config(t testing.TB, ipv4, hostname string, peers ...string) easytier.Config {
	return easytier.Config{
		Name:          "net",
		NetworkName:   networkName(t),
		NetworkSecret: secret,
		Peers:         peers,
		IPv4:          netip.MustParsePrefix(ipv4),
		Hostname:      hostname,
		AcceptRoutes:  true,
	}
}

// newNetwork creates a network in the shared host and closes it when the
// test ends.
func newNetwork(t *testing.T, cfg easytier.Config) *easytier.Network {
	t.Helper()
	n, err := easytier.New(cfg, easytier.Options{Host: host, Logger: logger(t.Name()), NoSTUN: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	return n
}

func start(t testing.TB, n *easytier.Network) {
	t.Helper()
	if err := n.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// node starts an easytiertest node in the test's network.
func node(t testing.TB, hostname, ipv4 string, cfg easytiertest.Config) *easytiertest.Node {
	t.Helper()
	cfg.NetworkName = networkName(t)
	cfg.NetworkSecret = secret
	cfg.Hostname = hostname
	if ipv4 != "" {
		cfg.IPv4 = netip.MustParsePrefix(ipv4)
	}
	return easytiertest.Start(t, cfg)
}

// waitFor polls n's status until ok accepts it. The first network in a
// process compiles the EasyTier core, which takes a few seconds natively but
// about 40 under amd64 emulation with the race detector, hence the long
// deadline.
func waitFor(t testing.TB, n *easytier.Network, what string, ok func(network.Status) bool) network.Status {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for {
		s := n.Status()
		if ok(s) {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for %s: status is %+v", what, s)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitState(t *testing.T, n *easytier.Network, want network.State) network.Status {
	t.Helper()
	return waitFor(t, n, want.String(), func(s network.Status) bool { return s.State == want })
}

// stays checks that n's state stays want for d.
func stays(t *testing.T, n *easytier.Network, want network.State, d time.Duration) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if s := n.Status(); s.State != want || len(s.Problems) != 0 {
			t.Fatalf("status became %+v, want %v", s, want)
		}
	}
}

func samePeers(a, b []network.Peer) bool {
	return slices.EqualFunc(a, b, func(x, y network.Peer) bool {
		return x.ID == y.ID && x.Name == y.Name && slices.Equal(x.Addrs, y.Addrs) &&
			slices.Equal(x.Routes, y.Routes) && slices.Equal(x.RefusedRoutes, y.RefusedRoutes) &&
			x.Online == y.Online && x.Path == y.Path
	})
}

func addrs(s ...string) []netip.Addr {
	var out []netip.Addr
	for _, a := range s {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

func TestConnectsAndTracksPeers(t *testing.T) {
	t.Parallel()
	hubURL := easytiertest.FreeURL(t)
	n := newNetwork(t, config(t, "10.144.1.2/24", "me", hubURL))
	if s := n.Status(); s.State != network.Stopped {
		t.Fatalf("before Start: %+v", s)
	}
	start(t, n)

	// The node is not up yet.
	waitState(t, n, network.Connecting)
	stays(t, n, network.Connecting, time.Second)

	hub := node(t, "hub", "10.144.1.1/24", easytiertest.Config{
		Listen:     hubURL,
		ProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("10.200.1.0/24"), netip.MustParsePrefix("192.168.200.0/24")},
	})
	began := time.Now()
	waitState(t, n, network.Connected)
	t.Logf("connected %v after the node came up", time.Since(began).Round(time.Millisecond))

	// A member that reaches us through the hub.
	member := node(t, "member", "10.144.1.3/24", easytiertest.Config{Peers: []string{hub.URL()}})
	want := []network.Peer{
		{ID: hub.PeerID(), Name: "hub", Addrs: addrs("10.144.1.1"), Online: true, Path: network.PathDirect,
			Routes: []netip.Prefix{netip.MustParsePrefix("10.200.1.0/24"), netip.MustParsePrefix("192.168.200.0/24")}},
		{ID: member.PeerID(), Name: "member", Addrs: addrs("10.144.1.3"), Online: true, Path: network.PathRelayed},
	}
	s := waitFor(t, n, "both peers", func(s network.Status) bool { return samePeers(s.Peers, want) })
	if s.Self.Name != "me" || !slices.Equal(s.Self.Addrs, addrs("10.144.1.2")) || len(s.Problems) != 0 {
		t.Errorf("status = %+v", s)
	}

	// The network listens on no port.
	ls, err := easytier.Listeners(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		if !strings.HasPrefix(l, "ring://") { // in-process only
			t.Errorf("listening on %s", l)
		}
	}

	member.Close()
	want[1].Online, want[1].Path = false, network.PathUnknown
	waitFor(t, n, "the member to be offline", func(s network.Status) bool { return samePeers(s.Peers, want) })
	began = time.Now()
	waitFor(t, n, "the member to go", func(s network.Status) bool { return samePeers(s.Peers, want[:1]) })
	t.Logf("member gone from Peers after %v offline", time.Since(began).Round(time.Millisecond))
	if s := n.Status(); s.State != network.Connected {
		t.Errorf("after the member left: %+v", s)
	}

	// Without the configured node, the network is connecting again.
	hub.Close()
	want[0].Online, want[0].Path = false, network.PathUnknown
	waitFor(t, n, "connecting, with the hub offline", func(s network.Status) bool {
		return s.State == network.Connecting && samePeers(s.Peers, want[:1])
	})
}

// TestPublicAddresses joins a network in which two nodes claim addresses on the
// internet: the hub as a subnet, and the other as its own address too.
func TestPublicAddresses(t *testing.T) {
	t.Parallel()
	prefixes := func(ss ...string) []netip.Prefix {
		var ps []netip.Prefix
		for _, s := range ss {
			ps = append(ps, netip.MustParsePrefix(s))
		}
		return ps
	}
	hub := node(t, "hub", "10.144.13.1/24", easytiertest.Config{
		Listen: easytiertest.AnyPort, ProxyCIDRs: prefixes("10.200.14.0/24", "203.0.113.0/24"),
	})
	outside := node(t, "Outside", "198.51.100.9/24", easytiertest.Config{
		Peers: []string{hub.URL()}, ProxyCIDRs: prefixes("1.1.1.1/32", "10.200.15.0/24"),
	})
	cfg := config(t, "10.144.13.2/24", "me", hub.URL())
	for _, tt := range []struct {
		name, ipv4   string
		acceptRoutes bool
		publicRoutes []netip.Prefix
		hub, outside network.Peer // only the addresses, and the name of outside
		logs         int
	}{
		{"default", "10.144.13.2/24", true, nil,
			network.Peer{Routes: prefixes("10.200.14.0/24"), RefusedRoutes: prefixes("203.0.113.0/24")},
			network.Peer{Name: "Outside", Routes: prefixes("10.200.15.0/24"), RefusedRoutes: prefixes("1.1.1.1/32", "198.51.100.9/32")}, 2},
		{"no-routes", "10.144.13.3/24", false, nil,
			network.Peer{},
			network.Peer{Name: "Outside", RefusedRoutes: prefixes("198.51.100.9/32")}, 1},
		{"public-routes", "10.144.13.4/24", true, prefixes("203.0.112.0/23", "198.51.100.0/24"),
			network.Peer{Routes: prefixes("10.200.14.0/24", "203.0.113.0/24")},
			network.Peer{Name: "outside", Addrs: addrs("198.51.100.9"), Routes: prefixes("10.200.15.0/24"), RefusedRoutes: prefixes("1.1.1.1/32")}, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := cfg
			cfg.IPv4, cfg.Hostname = netip.MustParsePrefix(tt.ipv4), "me-"+tt.name
			cfg.AcceptRoutes, cfg.PublicRoutes = tt.acceptRoutes, tt.publicRoutes
			n := newNetwork(t, cfg)
			before := len(logs.String()) // with -count, the test has run before
			start(t, n)
			want := []network.Peer{tt.hub, tt.outside}
			want[0].ID, want[0].Name, want[0].Addrs, want[0].Online, want[0].Path = hub.PeerID(), "hub", addrs("10.144.13.1"), true, network.PathDirect
			want[1].ID, want[1].Online, want[1].Path = outside.PeerID(), true, network.PathRelayed
			waitFor(t, n, fmt.Sprintf("%+v", want), func(s network.Status) bool {
				// The other subtests are members too.
				nodes := slices.DeleteFunc(slices.Clone(s.Peers), func(p network.Peer) bool {
					return p.ID != hub.PeerID() && p.ID != outside.PeerID()
				})
				slices.SortFunc(nodes, func(a, b network.Peer) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
				return samePeers(nodes, want)
			})

			time.Sleep(time.Second) // for three more polls
			got := 0
			for line := range strings.Lines(logs.String()[before:]) {
				if strings.Contains(line, " component="+t.Name()+" ") && strings.Contains(line, "not using addresses") {
					got++
					if strings.Contains(strings.ToLower(line), "outside") || strings.Contains(line, "hub") {
						t.Errorf("the log names the device: %s", line)
					}
				}
			}
			if got != tt.logs {
				t.Errorf("logged %d times that addresses are not used, want once per device: %d", got, tt.logs)
			}
		})
	}
}

func TestStaysConnecting(t *testing.T) {
	t.Parallel()
	t.Run("node unreachable", func(t *testing.T) {
		t.Parallel()
		n := newNetwork(t, config(t, "10.144.2.2/24", "me", easytiertest.FreeURL(t)))
		start(t, n)
		waitState(t, n, network.Connecting)
		n.SystemChanged(false)
		stays(t, n, network.Connecting, 2*time.Second)
	})
	t.Run("wrong secret", func(t *testing.T) {
		t.Parallel()
		hub := node(t, "hub", "10.144.3.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
		cfg := config(t, "10.144.3.2/24", "me", hub.URL())
		cfg.NetworkSecret = "not-the-secret"
		n := newNetwork(t, cfg)
		start(t, n)
		waitState(t, n, network.Connecting)
		stays(t, n, network.Connecting, 2*time.Second)
		if s := n.Status(); len(s.Peers) != 0 {
			t.Errorf("peers with the wrong secret: %+v", s.Peers)
		}
	})
	t.Run("no nodes configured", func(t *testing.T) {
		t.Parallel()
		n := newNetwork(t, config(t, "10.144.4.2/24", "me"))
		start(t, n)
		waitState(t, n, network.Connected)
	})
}

func TestNetworksShareHost(t *testing.T) {
	t.Parallel()
	hubA := node(t, "hub-a", "10.144.5.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	cfgB := config(t, "10.144.6.2/24", "me", "")
	cfgB.NetworkName += "-b"
	nodeB := func(hostname, ipv4 string, cfg easytiertest.Config) *easytiertest.Node {
		cfg.NetworkName, cfg.NetworkSecret, cfg.Hostname, cfg.IPv4 = cfgB.NetworkName, secret, hostname, netip.MustParsePrefix(ipv4)
		return easytiertest.Start(t, cfg)
	}
	hubB := nodeB("hub-b", "10.144.6.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	cfgB.Peers = []string{hubB.URL()}

	a := newNetwork(t, config(t, "10.144.5.2/24", "me", hubA.URL()))
	b := newNetwork(t, cfgB)
	start(t, a)
	start(t, b)
	waitState(t, a, network.Connected)
	waitState(t, b, network.Connected)

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	if s := a.Status(); s.State != network.Stopped {
		t.Errorf("closed network: %+v", s)
	}
	// b keeps working: it sees a member that joins now.
	member := nodeB("member-b", "10.144.6.3/24", easytiertest.Config{Peers: []string{hubB.URL()}})
	waitFor(t, b, "the new member", func(s network.Status) bool {
		return s.State == network.Connected && slices.ContainsFunc(s.Peers, func(p network.Peer) bool { return p.ID == member.PeerID() })
	})
}

func TestClose(t *testing.T) {
	t.Parallel()
	t.Run("twice, then silent", func(t *testing.T) {
		t.Parallel()
		hub := node(t, "hub", "10.144.7.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
		n := newNetwork(t, config(t, "10.144.7.2/24", "me", hub.URL()))
		start(t, n)
		waitFor(t, n, "the hub", func(s network.Status) bool { return s.State == network.Connected && len(s.Peers) == 1 })
		for i := range 2 {
			if err := n.Close(); err != nil {
				t.Fatalf("Close #%d: %v", i+1, err)
			}
		}
		s := n.Status()
		if s.State != network.Stopped || len(s.Peers) != 0 || len(s.Problems) != 0 {
			t.Errorf("after Close: %+v", s)
		}
		if err := n.Start(t.Context()); err == nil {
			t.Error("Start after Close succeeded")
		}
		// A member joins; a running network would report it.
		node(t, "member", "10.144.7.3/24", easytiertest.Config{Peers: []string{hub.URL()}})
		select {
		case <-n.Changed():
			t.Error("signal after Close")
		case <-time.After(2 * time.Second):
		}
	})
	t.Run("never started", func(t *testing.T) {
		t.Parallel()
		n := newNetwork(t, config(t, "10.144.8.2/24", "me"))
		if err := n.Close(); err != nil {
			t.Fatal(err)
		}
		if s := n.Status(); s.State != network.Stopped {
			t.Errorf("status = %+v", s)
		}
		if err := n.Start(t.Context()); err == nil {
			t.Error("Start after Close succeeded")
		}
	})
}

func TestChangedCoalesces(t *testing.T) {
	t.Parallel()
	hub := node(t, "hub", "10.144.9.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	n := newNetwork(t, config(t, "10.144.9.2/24", "me", hub.URL()))
	start(t, n)
	// Nobody reads Changed while the network goes through Starting,
	// Connecting and Connected and finds the hub; it must not block.
	waitFor(t, n, "the hub", func(s network.Status) bool { return s.State == network.Connected && len(s.Peers) == 1 })
	if got := len(n.Changed()); got != 1 {
		t.Fatalf("%d signals waiting, want 1", got)
	}
	<-n.Changed()
	select {
	case <-n.Changed():
		t.Error("a second signal")
	default:
	}
}

func TestLogsHideSecret(t *testing.T) {
	t.Parallel()
	hub := node(t, "hub", "10.144.10.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	n := newNetwork(t, config(t, "10.144.10.2/24", "me", hub.URL()))
	start(t, n)
	node(t, "member", "10.144.10.3/24", easytiertest.Config{Peers: []string{hub.URL()}})
	s := waitFor(t, n, "both peers", func(s network.Status) bool { return len(s.Peers) == 2 })
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	out := logs.String()
	if strings.Contains(out, secret) {
		t.Error("the logs contain the secret")
	}
	if strings.Contains(out, "network_secret_digest: [") || strings.Contains(out, "network_secret_digest: Some([") {
		t.Error("the logs contain the secret's digest")
	}
	// The core printed them at debug level, so redaction was needed.
	if !strings.Contains(out, "<redacted>") {
		t.Error("nothing was redacted; did the core stop logging the secret?")
	}
	if st := fmt.Sprintf("%+v %#v", s, s); strings.Contains(st, secret) {
		t.Errorf("the status contains the secret: %s", st)
	}
}

func TestStartFails(t *testing.T) {
	t.Parallel()
	closed := easytier.NewHost(nil, nil)
	if err := closed.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	cfg := config(t, "10.144.11.2/24", "me")
	cfg.Name = "lab"
	n, err := easytier.New(cfg, easytier.Options{Host: closed, NoSTUN: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	// Start does not wait for the instance, so it succeeds.
	start(t, n)
	s := waitState(t, n, network.Failed)
	n.SystemChanged(true)
	checkFailed(t, s, "lab")
	if len(s.Peers) != 0 {
		t.Errorf("peers = %+v", s.Peers)
	}
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	if s := n.Status(); s.State != network.Stopped || len(s.Problems) != 0 {
		t.Errorf("after Close: %+v", s)
	}
}

// TestFailsWhenInstanceEnds closes the Host under a running network, which
// ends its instance with an error from easytier-go.
func TestFailsWhenInstanceEnds(t *testing.T) {
	t.Parallel()
	subnet := []netip.Prefix{netip.MustParsePrefix("10.200.12.0/24"), netip.MustParsePrefix("10.200.13.7/32")}
	hub := node(t, "hub", "10.144.12.1/24", easytiertest.Config{Listen: easytiertest.AnyPort, ProxyCIDRs: subnet})
	other := easytier.NewHost(nil, nil)
	defer other.Close(context.Background())
	var n *easytier.Network
	pkt := udpPacket("10.144.12.2:1", "10.144.12.1:1", nil)
	log := slog.New(&onLog{Handler: slog.DiscardHandler, f: func(msg string) {
		if s := n.Status(); s.State == network.Failed && n.Send(pkt) {
			t.Errorf("Send = true in Failed, when %q is logged", msg)
		}
	}})
	n, err := easytier.New(config(t, "10.144.12.2/24", "me", hub.URL()), easytier.Options{Host: other, Logger: log, NoSTUN: true})
	if err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	start(t, n)
	waitFor(t, n, "the hub", func(s network.Status) bool { return s.State == network.Connected && len(s.Peers) == 1 })
	if err := other.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	s := waitState(t, n, network.Failed)
	checkFailed(t, s, "net")
	if want := []network.Peer{{ID: hub.PeerID(), Name: "hub", Addrs: addrs("10.144.12.1"), Routes: subnet}}; !samePeers(s.Peers, want) {
		t.Errorf("peers = %+v, want %+v", s.Peers, want)
	}
	if n.Send(pkt) {
		t.Error("Send = true after the instance has ended")
	}
	// The detail is easytier-go's error.
	if d := s.Problems[0].Params[problem.ParamDetail]; !strings.Contains(d, "instance is closed") {
		t.Errorf("detail = %q", d)
	}
}

// onLog calls f with every message that is logged.
type onLog struct {
	slog.Handler
	f func(msg string)
}

func (h *onLog) Enabled(context.Context, slog.Level) bool { return true }
func (h *onLog) Handle(_ context.Context, r slog.Record) error {
	h.f(r.Message)
	return nil
}

func checkFailed(t *testing.T, s network.Status, name string) {
	t.Helper()
	if len(s.Problems) != 1 {
		t.Fatalf("status = %+v", s)
	}
	p := s.Problems[0]
	if p.Code != problem.NetworkStartFailed || len(p.Params) != 2 || p.Params[problem.ParamNetwork] != name || p.Params[problem.ParamDetail] == "" {
		t.Errorf("problem = %v", p)
	}
}

func TestHostCreatesOnce(t *testing.T) {
	t.Parallel()
	h := easytier.NewHost(nil, nil)
	got := make([]any, 4)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			c, err := easytier.Get(t.Context(), h)
			if err != nil {
				t.Error(err)
			}
			got[i] = c
		})
	}
	wg.Wait()
	for _, c := range got[1:] {
		if c != got[0] {
			t.Fatal("get returned different hosts")
		}
	}
	for i := range 2 {
		if err := h.Close(t.Context()); err != nil {
			t.Fatalf("Close #%d: %v", i+1, err)
		}
	}
	if _, err := easytier.Get(t.Context(), h); err == nil {
		t.Error("get after Close succeeded")
	}
}
