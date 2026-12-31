package core

import (
	"errors"
	"log/slog"
	"net/netip"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/logs"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/tailscale"
)

// testDir returns an absolute path. Nothing is written there.
func testDir(elem ...string) string {
	root := "/"
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	return filepath.Join(append([]string{root, "polynet"}, elem...)...)
}

func testEnv(t *testing.T, machine string) env {
	t.Helper()
	return env{
		paths:   config.Paths{Config: testDir("config.json"), State: testDir("state")},
		host:    easytier.NewHost(nil, nil), // created lazily: New does not compile the core
		logger:  slog.New(slog.DiscardHandler),
		machine: machine,
	}
}

func TestTranslate(t *testing.T) {
	dir := t.TempDir()
	log, err := logs.Open(logs.Options{Path: filepath.Join(dir, "log")})
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	e := testEnv(t, "Office-Mac.local")
	e.logger = log.Logger()
	e.noSTUN = true
	e.fakeips = netip.MustParsePrefix("198.18.64.0/18")
	e.routedToTUN = func(a netip.Addr) bool { return a == netip.MustParseAddr("100.64.0.1") }
	e.owns = func(a netip.Addr) bool { return a == netip.MustParseAddr("10.0.0.2") }
	received := 0
	e.receive = func([][]byte, int) { received++ }

	tc, to := tailscaleSettings(config.Network{Name: "home", Tailscale: &config.Tailscale{ControlURL: "https://hs.example.com"}}, e)
	if want := (tailscale.Config{Name: "home", ControlURL: "https://hs.example.com", Hostname: "Office-Mac", AcceptRoutes: true}); tc != want {
		t.Errorf("tailscale config %+v, want %+v", tc, want)
	}
	if to.StateDir != testDir("state", "home") || to.UploadLogs || to.FakeIPs != e.fakeips {
		t.Errorf("tailscale options %+v", to)
	}
	if to.RoutedToTUN == nil || !to.RoutedToTUN(netip.MustParseAddr("100.64.0.1")) || to.RoutedToTUN(netip.MustParseAddr("100.64.0.2")) {
		t.Error("the tailnet does not hear what is routed to the TUN")
	}
	tc, _ = tailscaleSettings(config.Network{Name: "home", Tailscale: &config.Tailscale{Hostname: "laptop", AcceptRoutes: new(false)}}, e)
	if tc.Hostname != "laptop" || tc.ControlURL != "" || tc.AcceptRoutes {
		t.Errorf("tailscale config %+v, want the settings as written", tc)
	}

	peers := []string{"tcp://a.example.com:11010", "udp://[2001:db8::1]:11010"}
	ec, eo := easyTierSettings(config.Network{Name: "lab", EasyTier: &config.EasyTier{
		NetworkName: "lab-net", NetworkSecret: "s3cret", Peers: peers, IPv4: "10.144.144.5/24",
	}}, e)
	want := easytier.Config{Name: "lab", NetworkName: "lab-net", NetworkSecret: "s3cret", Peers: peers,
		IPv4: netip.MustParsePrefix("10.144.144.5/24"), Hostname: "Office-Mac"}
	if ec.Name != want.Name || ec.NetworkName != want.NetworkName || ec.NetworkSecret != want.NetworkSecret ||
		!slices.Equal(ec.Peers, want.Peers) || ec.IPv4 != want.IPv4 || ec.Hostname != want.Hostname {
		t.Errorf("easytier config %+v, want %+v", ec, want)
	}
	if eo.Host != e.host || !eo.NoSTUN {
		t.Errorf("easytier options %+v", eo)
	}
	if eo.Owns == nil || !eo.Owns(netip.MustParseAddr("10.0.0.2")) || eo.Owns(netip.MustParseAddr("100.64.0.1")) {
		t.Error("the EasyTier network does not hear which addresses are its own")
	}
	to.Receive(nil, 0)
	eo.Receive(nil, 0)
	if received != 2 {
		t.Errorf("%d packets received, want one from each network", received)
	}
	ec, _ = easyTierSettings(config.Network{Name: "lab", EasyTier: &config.EasyTier{Hostname: "et-box", IPv4: "10.0.0.1/8"}}, e)
	if ec.Hostname != "et-box" {
		t.Errorf("easytier hostname %q, want the one written", ec.Hostname)
	}

	// Each kind cuts a long device name to its own length.
	e.machine = strings.Repeat("m", 70)
	tc, _ = tailscaleSettings(config.Network{Name: "home", Tailscale: &config.Tailscale{}}, e)
	ec, _ = easyTierSettings(config.Network{Name: "lab", EasyTier: &config.EasyTier{IPv4: "10.0.0.1/8"}}, e)
	if len(tc.Hostname) != 63 || len(ec.Hostname) != 32 {
		t.Errorf("hostnames from a long device name: tailnet %q, EasyTier %q", tc.Hostname, ec.Hostname)
	}

	// Each network logs with its name.
	to.Logger.Info("from tailscale")
	eo.Logger.Info("from easytier")
	got := map[string]string{}
	for _, entry := range log.Recent(10) {
		got[entry.Message] = entry.Attrs["network"]
	}
	if got["from tailscale"] != "home" || got["from easytier"] != "lab" {
		t.Errorf("network attributes %v", got)
	}
}

func TestTranslateEasyTierRoutes(t *testing.T) {
	e := testEnv(t, "mac")
	for _, tt := range []struct {
		accept *bool
		public []string
		want   bool
		routes []string
	}{
		{nil, nil, true, nil},
		{new(true), []string{"203.0.113.0/24"}, true, []string{"203.0.113.0/24"}},
		{new(false), []string{"203.0.113.0/24", "10.0.0.0/8", "1.1.1.1/32"}, false, []string{"203.0.113.0/24", "10.0.0.0/8", "1.1.1.1/32"}},
		// Validation rejects these. They must not allow anything.
		{nil, []string{"", "1.1.1.1", "203.0.113.0/24", "198.51.100.0/99", "any"}, true, []string{"203.0.113.0/24"}},
	} {
		ec, _ := easyTierSettings(config.Network{Name: "lab", EasyTier: &config.EasyTier{
			IPv4: "10.144.144.5/24", AcceptRoutes: tt.accept, PublicRoutes: tt.public,
		}}, e)
		var routes []string
		for _, r := range ec.PublicRoutes {
			routes = append(routes, r.String())
		}
		if ec.AcceptRoutes != tt.want || !slices.Equal(routes, tt.routes) {
			t.Errorf("publicRoutes %q: AcceptRoutes %v and PublicRoutes %q, want %v and %q", tt.public, ec.AcceptRoutes, routes, tt.want, tt.routes)
		}
	}
}

// TestDeviceName checks that the names come from Options.DeviceName, also when
// it could only find a second choice.
func TestDeviceName(t *testing.T) {
	for _, err := range []error{nil, errors.New("test failure")} {
		h := newHarness(t)
		h.c.opts.DeviceName = func() (string, error) { return "Test-Mac", err }
		got, _ := tailscaleSettings(config.Network{Name: "home", Tailscale: &config.Tailscale{}}, h.c.env(nil))
		if got.Hostname != "Test-Mac" {
			t.Errorf("hostname %q with error %v", got.Hostname, err)
		}
	}
}

// TestDefaultHostname checks the hostname made from this device's name.
func TestDefaultHostname(t *testing.T) {
	long := strings.Repeat("abcdefghij", 10)
	for _, tt := range []struct {
		machine            string
		tailscale, easyTie string
	}{
		{"mac", "mac", "mac"},
		{"Office-Mac.local", "Office-Mac", "Office-Mac"},
		{"MYMAC.example.com", "MYMAC", "MYMAC"},
		{"José's MacBook Pro", "Jos-s-MacBook-Pro", "Jos-s-MacBook-Pro"},
		{"李的Mac", "Mac", "Mac"},
		{"李", "polynet", "polynet"},
		{"my_mac--2", "my-mac--2", "my-mac--2"},
		{"-mac-", "mac", "mac"},
		{" (mac) ", "mac", "mac"},
		{"", "polynet", "polynet"},
		{".local", "polynet", "polynet"},
		{"---", "polynet", "polynet"},
		{long, long[:63], long[:32]},
		{"x" + long + ".local", ("x" + long)[:63], ("x" + long)[:32]},
		// The cut ends at a '-', which is removed.
		{strings.Repeat("a", 31) + "-b" + strings.Repeat("c", 30) + "-d", strings.Repeat("a", 31) + "-b" + strings.Repeat("c", 30), strings.Repeat("a", 31)},
		// Leading characters removed before cutting do not count.
		{"__" + strings.Repeat("a", 40), strings.Repeat("a", 40), strings.Repeat("a", 32)},
	} {
		if got := defaultHostname(tt.machine, maxTailscaleHostname); got != tt.tailscale {
			t.Errorf("tailnet hostname for %q = %q, want %q", tt.machine, got, tt.tailscale)
		}
		if got := defaultHostname(tt.machine, maxEasyTierHostname); got != tt.easyTie {
			t.Errorf("EasyTier hostname for %q = %q, want %q", tt.machine, got, tt.easyTie)
		}
	}
}

// TestConformance is ADR-027's test: whatever passes the configuration's
// validation, translated, is accepted by the network package's New. For
// EasyTier peers it also checks the other way: peers that validation
// rejects make New fail.
func TestConformance(t *testing.T) {
	machines := []string{
		"mac",
		"Office-Mac.local",
		"ALL-CAPS-MAC",
		"José's MacBook Pro",
		"李的Mac.local",
		strings.Repeat("long-name-", 20),
		strings.Repeat("a", 31) + "-b" + strings.Repeat("c", 40),
		"",
		"___",
	}
	tsNets := []config.Tailscale{
		{},
		{Hostname: strings.Repeat("h", 63)},
		{Hostname: "Mixed-Case-1"},
		{Hostname: "a"},
		{ControlURL: "http://127.0.0.1:8080"},
		{ControlURL: "https://hs.example.com:443/path"},
		{ControlURL: "HTTPS://hs.example.com"},
		{ControlURL: "http://[fd00::1]:8080", Hostname: "x"},
	}
	etNets := []config.EasyTier{
		{},
		{Hostname: strings.Repeat("h", 32)},
		{Hostname: "Mixed-Case-1"},
		{IPv4: "10.0.0.1/31"},
		{IPv4: "10.0.0.0/31"},
		{IPv4: "10.1.2.3/8"},
		{IPv4: "10.144.144.0/24"},
		{IPv4: "100.64.0.1/8"},
		{Peers: []string{"udp://192.0.2.1:11010"}},
		{Peers: []string{"tcp://[2001:db8::1]:11010", "udp://[2001:db8::1]:11010"}},
		{Peers: []string{"TCP://node.example.com:1", "tcp://Node.example.com:1"}},
		{Peers: []string{"tcp://node.example.com:65535", "tcp://node.example.com:01"}},
		{NetworkName: "any name, even with spaces", NetworkSecret: "\"quoted\" secret 密码"},
		{AcceptRoutes: new(false)},
		{PublicRoutes: []string{"1.0.0.0/8", "1.1.1.1/32", "10.0.0.0/8"}},
	}
	fill := func(e config.EasyTier) config.EasyTier {
		if e.NetworkName == "" {
			e.NetworkName = "lab"
		}
		if e.NetworkSecret == "" {
			e.NetworkSecret = "secret"
		}
		if e.Peers == nil {
			e.Peers = []string{"tcp://node.example.com:11010"}
		}
		if e.IPv4 == "" {
			e.IPv4 = "10.144.144.5/24"
		}
		return e
	}

	for _, machine := range machines {
		e := testEnv(t, machine)
		for _, s := range tsNets {
			n := config.Network{Name: "home", Tailscale: &s}
			if err := (&config.Config{Networks: []config.Network{n}}).Validate(); err != nil {
				t.Fatalf("test case %+v is invalid: %v", s, err)
			}
			cfg, opts := tailscaleSettings(n, e)
			if _, err := tailscale.New(cfg, opts); err != nil {
				t.Errorf("machine %q, %+v: tailscale.New: %v", machine, s, err)
			}
		}
		for _, s := range etNets {
			s := fill(s)
			n := config.Network{Name: "lab", EasyTier: &s}
			if err := (&config.Config{Networks: []config.Network{n}}).Validate(); err != nil {
				t.Fatalf("test case %+v is invalid: %v", s, err)
			}
			cfg, opts := easyTierSettings(n, e)
			if _, err := easytier.New(cfg, opts); err != nil {
				t.Errorf("machine %q, %+v: easytier.New: %v", machine, s, err)
			}
		}
	}

	// The default hostnames would pass validation too.
	for _, machine := range machines {
		ts := config.Network{Name: "home", Tailscale: &config.Tailscale{Hostname: defaultHostname(machine, maxTailscaleHostname)}}
		et := fill(config.EasyTier{Hostname: defaultHostname(machine, maxEasyTierHostname)})
		if err := (&config.Config{Networks: []config.Network{ts, {Name: "lab", EasyTier: &et}}}).Validate(); err != nil {
			t.Errorf("default hostnames for %q are invalid: %v", machine, err)
		}
	}

	e := testEnv(t, "mac")
	for _, peers := range [][]string{
		{""},
		{"tcp://node.example.com"},
		{"node.example.com:11010"},
		{"tcp://node.example.com:0"},
		{"ws://node.example.com:80"},
		{"wss://[2001:db8::1]:443"},
		{"quic://node.example.com:1"},
		{"tcp://node.example.com:1/"},
		{"tcp://node.example.com:1/path"},
		{"tcp://node.example.com:1?x=1"},
		{"tcp://node.example.com:1?"},
		{"tcp://node.example.com:1#f"},
		{"tcp://user@node.example.com:1"},
		{"tcp:node.example.com:1"},
		{"tcp://node.example.com:1", "tcp://node.example.com:1"},
		{"tcp://node.example.com:1", "TCP://node.example.com:1"},
	} {
		s := fill(config.EasyTier{Peers: peers})
		n := config.Network{Name: "lab", EasyTier: &s}
		if err := (&config.Config{Networks: []config.Network{n}}).Validate(); err == nil {
			t.Errorf("peers %q pass validation", peers)
		}
		cfg, opts := easyTierSettings(n, e)
		if _, err := easytier.New(cfg, opts); err == nil {
			t.Errorf("peers %q: easytier.New accepts them, but validation does not", peers)
		}
	}
}
