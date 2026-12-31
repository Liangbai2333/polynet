package config

import (
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/liangbai2333/polynet/internal/problem"
)

// validEasyTier returns EasyTier settings that pass validation.
func validEasyTier() *EasyTier {
	return &EasyTier{
		NetworkName:   "lab",
		NetworkSecret: "secret",
		Peers:         []string{"tcp://node.example.com:11010"},
		IPv4:          "10.144.144.5/24",
	}
}

// checkValue validates a configuration with one setting changed and
// compares the problems with want, "" meaning none.
func checkValue(t *testing.T, field string, values []string, want string, set func(c *Config, v string)) {
	t.Helper()
	for _, v := range values {
		c := &Config{Networks: []Network{{Name: "lab", EasyTier: validEasyTier()}}}
		set(c, v)
		var wantList []string
		if want != "" {
			wantList = []string{field + " " + want}
		}
		got := fieldReasons(problemsOf(t, c.Validate()))
		if !slices.Equal(got, wantList) {
			t.Errorf("%s = %q: problems %q, want %q", field, v, got, wantList)
		}
	}
}

func TestValidateName(t *testing.T) {
	set := func(c *Config, v string) { c.Networks[0].Name = v }
	const f = "networks[0].name"
	checkValue(t, f, []string{"home", "lab", "a", "a-b", "x1", "0", "corp", "internal", strings.Repeat("a", 63)}, "", set)
	checkValue(t, f, []string{""}, problem.ReasonMissing, set)
	checkValue(t, f, []string{"Home", "-a", "a-", "a_b", "a.b", "a b", "é", strings.Repeat("a", 64)}, problem.ReasonInvalid, set)
	// Public TLDs, including "ck" and "np", which the list has only
	// wildcard rules for, and the names reserved besides them.
	checkValue(t, f, []string{"com", "app", "work", "dev", "uk", "co", "ck", "np", "xn--p1ai", "local", "localhost", "invalid", "onion"}, problem.ReasonReservedName, set)
	// Windows cannot make folders with these names.
	devices := ""
	if runtime.GOOS == "windows" {
		devices = problem.ReasonReservedName
	}
	checkValue(t, f, []string{"nul", "con", "aux", "prn", "com1", "lpt9"}, devices, set)
	checkValue(t, f, []string{"null", "com10", "lpt"}, "", set)
}

func TestValidateNameHasServer(t *testing.T) {
	for _, tt := range []struct {
		name, controlURL, peer string
		want                   []string
	}{
		{"home", "https://hs.home:8443", "tcp://node.example.com:11010", []string{"networks[0].name has_server"}},
		{"home", "https://A.B.HOME.", "tcp://node.example.com:11010", []string{"networks[0].name has_server"}},
		{"home", "http://home", "tcp://node.example.com:11010", []string{"networks[0].name has_server"}},
		{"home", "https://hs.lab", "tcp://node.lab:11010", []string{"networks[1].name has_server"}},
		{"home", "https://hs.example.com", "tcp://node.home:11010", []string{"networks[0].name has_server"}},
		{"home", "https://hs.athome", "tcp://home.example.com:11010", nil},
		{"home", "", "tcp://203.0.113.5:11010", nil},
	} {
		e := validEasyTier()
		e.Peers = []string{tt.peer}
		c := &Config{Networks: []Network{
			{Name: tt.name, Tailscale: &Tailscale{ControlURL: tt.controlURL}},
			{Name: "lab", EasyTier: e},
		}}
		if got := fieldReasons(problemsOf(t, c.Validate())); !slices.Equal(got, tt.want) {
			t.Errorf("%q and %q: problems %q, want %q", tt.controlURL, tt.peer, got, tt.want)
		}
	}
}

func TestValidateDuplicateName(t *testing.T) {
	c := &Config{Networks: []Network{
		{Name: "lab", EasyTier: validEasyTier()},
		{Name: "home", Tailscale: &Tailscale{}},
		{Name: "lab", Tailscale: &Tailscale{}},
	}}
	got := fieldReasons(problemsOf(t, c.Validate()))
	if want := []string{"networks[2].name duplicate"}; !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}

func TestValidateKind(t *testing.T) {
	for _, tt := range []struct {
		n    Network
		want []string
	}{
		{Network{Name: "home", Tailscale: &Tailscale{}}, nil},
		{Network{Name: "lab", EasyTier: validEasyTier()}, nil},
		{Network{Name: "home"}, []string{"networks[0] kind_count"}},
		{Network{Name: "home", Tailscale: &Tailscale{}, EasyTier: validEasyTier()}, []string{"networks[0] kind_count"}},
	} {
		c := &Config{Networks: []Network{tt.n}}
		if got := fieldReasons(problemsOf(t, c.Validate())); !slices.Equal(got, tt.want) {
			t.Errorf("%+v: problems %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestValidateControlURL(t *testing.T) {
	set := func(c *Config, v string) {
		c.Networks[0] = Network{Name: "home", Tailscale: &Tailscale{ControlURL: v}}
	}
	const f = "networks[0].tailscale.controlUrl"
	checkValue(t, f, []string{"", "https://hs.example.com", "http://127.0.0.1:8080", "https://hs.example.com/path", "https://[fd00::1]:443"}, "", set)
	checkValue(t, f, []string{"hs.example.com", "ftp://hs.example.com", "https://", "https://:443", "https:hs.example.com", "https://hs.example.com:0", "https://hs.example.com:65536", "https://hs.example.com:x", "http//hs.example.com", " https://hs.example.com"}, problem.ReasonInvalid, set)
}

func TestValidateHostname(t *testing.T) {
	good := []string{"", "my-mac", "MyMac", "m1"}
	bad := []string{"-mac", "mac-", "my.mac", "my_mac", "my mac", "mäc"}
	// A tailnet hostname is a DNS label, up to 63 characters.
	setTS := func(c *Config, v string) {
		c.Networks[0] = Network{Name: "home", Tailscale: &Tailscale{Hostname: v}}
	}
	checkValue(t, "networks[0].tailscale.hostname", append(good, strings.Repeat("a", 63)), "", setTS)
	checkValue(t, "networks[0].tailscale.hostname", append(bad, strings.Repeat("a", 64)), problem.ReasonInvalid, setTS)
	// easytier-go takes at most 32.
	setET := func(c *Config, v string) { c.Networks[0].EasyTier.Hostname = v }
	checkValue(t, "networks[0].easytier.hostname", append(good, strings.Repeat("a", 32)), "", setET)
	checkValue(t, "networks[0].easytier.hostname", append(bad, strings.Repeat("a", 33), strings.Repeat("a", 63)), problem.ReasonInvalid, setET)
}

func TestValidateNetworkNameAndSecret(t *testing.T) {
	for name, set := range map[string]func(c *Config, v string){
		"networkName":   func(c *Config, v string) { c.Networks[0].EasyTier.NetworkName = v },
		"networkSecret": func(c *Config, v string) { c.Networks[0].EasyTier.NetworkSecret = v },
	} {
		field := "networks[0].easytier." + name
		checkValue(t, field, []string{"s", "any words", `"quotes" and \`, "网络", "a\nb\t\x00\u0085"}, "", set)
		checkValue(t, field, []string{""}, problem.ReasonMissing, set)
		checkValue(t, field, []string{"\x7f", "a\x7fb"}, problem.ReasonInvalid, set)
	}
}

func TestValidatePeers(t *testing.T) {
	set := func(c *Config, v string) { c.Networks[0].EasyTier.Peers = []string{"tcp://a.example.com:1", v} }
	const f = "networks[0].easytier.peers[1]"
	// easytier-go takes tcp and udp URLs with a host and a port, the scheme
	// in any case, and compares the host as written.
	checkValue(t, f, []string{"tcp://node.example.com:11010", "udp://192.0.2.1:65535", "udp://[2001:db8::1]:443", "TCP://n.example.com:1", "Udp://n.example.com:1", "tcp://A.example.com:1", "tcp://a.example.com:2", "udp://a.example.com:1", "tcp://n.example.com:01"}, "", set)
	checkValue(t, f, []string{""}, problem.ReasonMissing, set)
	checkValue(t, f, []string{
		"tcp://node.example.com", "node.example.com:11010", "tcp://:11010", "tcp://node.example.com:0", "tcp://node.example.com:65536", "://node.example.com:1", "tcp:/node.example.com:1", "//node.example.com:11010",
		// Other schemes.
		"wss://[2001:db8::1]:443", "ws://n.example.com:80", "quic://n.example.com:1", "faketcp://n.example.com:1", "http://n.example.com:1",
		// Anything besides the host and port.
		"tcp://n.example.com:1/", "tcp://n.example.com:1/path", "tcp://n.example.com:1?x=1", "tcp://n.example.com:1?", "tcp://n.example.com:1#f", "tcp://n.example.com:1#", "tcp://u@n.example.com:1", "tcp://u:p@n.example.com:1", "tcp:n.example.com:1",
		" tcp://n.example.com:1", "tcp://n.example.com:1 ", "tcp://n.example.com:1\n",
		// The core does not start with these.
		"tcp://[fe80::1%25en0]:1", "udp://[fe80::1%25en0]:1",
	}, problem.ReasonInvalid, set)
	// The same as easytier-go's comparison: the scheme in any case.
	checkValue(t, f, []string{"tcp://a.example.com:1", "TCP://a.example.com:1", "tCp://a.example.com:1"}, problem.ReasonDuplicate, set)

	for _, peers := range [][]string{nil, {}} {
		c := &Config{Networks: []Network{{Name: "lab", EasyTier: validEasyTier()}}}
		c.Networks[0].EasyTier.Peers = peers
		got := fieldReasons(problemsOf(t, c.Validate()))
		if want := []string{"networks[0].easytier.peers missing"}; !slices.Equal(got, want) {
			t.Errorf("peers %#v: problems %q, want %q", peers, got, want)
		}
	}
}

func TestValidateIPv4(t *testing.T) {
	set := func(c *Config, v string) { c.Networks[0].EasyTier.IPv4 = v }
	const f = "networks[0].easytier.ipv4"
	checkValue(t, f, []string{"10.144.144.5/24", "10.0.0.1/31", "10.0.0.0/8", "100.64.0.1/10"}, "", set)
	checkValue(t, f, []string{""}, problem.ReasonMissing, set)
	// easytier-go needs a network prefix, so /32 is out.
	checkValue(t, f, []string{"10.0.0.1/32", "10.144.144.5", "fd00::1/64", "::ffff:10.0.0.1/120", "10.0.0.1/33", "010.0.0.1/24", "10.0.0.1/24 ", "lab/24"}, problem.ReasonInvalid, set)
	// The whole network is routed to the local TUN.
	checkValue(t, f, []string{"10.0.0.1/7", "0.0.0.1/8", "127.0.0.2/24", "169.254.1.1/16", "169.254.1.1/24", "169.1.1.1/8", "224.0.0.1/24", "240.0.0.1/24"}, problem.ReasonInvalid, set)
	// Nor may it overlap the fake IP range, the default one or another.
	checkValue(t, f, []string{"198.19.63.1/24", "198.18.0.1/15", "198.1.1.1/8"}, problem.ReasonInvalid, set)
	other := func(c *Config, v string) { set(c, v); c.FakeipRange = "10.200.0.0/16" }
	checkValue(t, f, []string{"198.19.63.1/24", "10.201.0.1/16"}, "", other)
	checkValue(t, f, []string{"10.200.1.1/24", "10.1.1.1/8"}, problem.ReasonInvalid, other)
}

func TestValidatePublicRoutes(t *testing.T) {
	set := func(c *Config, v string) { c.Networks[0].EasyTier.PublicRoutes = []string{"203.0.113.0/24", v} }
	const f = "networks[0].easytier.publicRoutes[1]"
	// Any IPv4 network from /8 to /32, also inside or around another one, a
	// private one, and the ones right next to the reserved blocks and the fake
	// IP range.
	checkValue(t, f, []string{
		"198.51.100.0/24", "1.0.0.0/8", "1.1.1.1/32", "203.0.113.0/25", "203.0.112.0/23",
		"10.0.0.0/8", "192.168.1.0/24", "100.64.0.0/10", "10.144.144.0/24",
		"126.0.0.0/8", "128.0.0.0/8", "169.253.0.0/16", "169.255.0.0/16", "223.0.0.0/8", "198.18.0.0/16", "198.19.64.0/18",
	}, "", set)
	checkValue(t, f, []string{""}, problem.ReasonMissing, set)
	checkValue(t, f, []string{
		"1.1.1.1", "1.1.1.0", "1.1.1.1/24", "2.0.0.0/7", "0.0.0.0/0", "1.1.1.0/33", "1.1.1.0/", "1.1.1.0/024", "01.1.1.0/24", "1.1.1/24", "/24",
		" 1.1.1.0/24", "1.1.1.0/24 ", "any", "2001:db8::/32", "::ffff:1.1.1.0/24", "::ffff:1.1.1.0/120",
	}, problem.ReasonInvalid, set)
	// Overlapping each reserved block: the same, inside it or around it.
	checkValue(t, f, []string{
		"0.0.0.0/8", "0.1.0.0/16", "127.0.0.0/8", "127.0.0.1/32", "169.254.0.0/16", "169.254.1.0/24", "169.0.0.0/8",
		"224.0.0.0/8", "239.1.1.1/32", "240.0.0.0/8", "255.255.255.255/32",
	}, problem.ReasonInvalid, set)
	// Overlapping the fake IP range, the default one or another.
	checkValue(t, f, []string{"198.19.0.0/18", "198.19.63.0/24", "198.19.0.1/32", "198.18.0.0/15", "198.0.0.0/8"}, problem.ReasonInvalid, set)
	other := func(c *Config, v string) { set(c, v); c.FakeipRange = "10.200.0.0/16" }
	checkValue(t, f, []string{"198.19.0.0/18", "10.201.0.0/16"}, "", other)
	checkValue(t, f, []string{"10.200.0.0/16", "10.200.1.0/24", "10.0.0.0/8"}, problem.ReasonInvalid, other)
	checkValue(t, f, []string{"203.0.113.0/24"}, problem.ReasonDuplicate, set)

	// Every bad one is reported, after the settings before publicRoutes.
	e := validEasyTier()
	e.Hostname, e.PublicRoutes = "-", []string{"1.1.1.1", "9.9.9.0/24", "", "9.9.9.0/24", "9.9.9.0/24"}
	want := []string{
		"networks[0].easytier.hostname invalid",
		"networks[0].easytier.publicRoutes[0] invalid",
		"networks[0].easytier.publicRoutes[2] missing",
		"networks[0].easytier.publicRoutes[3] duplicate",
		"networks[0].easytier.publicRoutes[4] duplicate",
	}
	c := &Config{Networks: []Network{{Name: "lab", EasyTier: e}}}
	if got := fieldReasons(problemsOf(t, c.Validate())); !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}

func TestValidateOperators(t *testing.T) {
	set := func(c *Config, v string) { c.Operators = []string{"alice", v} }
	const f = "operators[1]"
	checkValue(t, f, []string{"bob", "Bob", "a.b_c-d", "_svc", "1000", strings.Repeat("a", maxUserName)}, "", set)
	checkValue(t, f, []string{""}, problem.ReasonMissing, set)
	checkValue(t, f, []string{"-bob", "bob@example", "b/ob", "b\nob", strings.Repeat("a", maxUserName+1)}, problem.ReasonInvalid, set)
	// These are for Windows only.
	want := problem.ReasonInvalid
	if runtime.GOOS == "windows" {
		want = ""
	}
	checkValue(t, f, []string{"b ob", "bøb", `PC\bob`, `corp.example.com\bob`, `CORP\b ob`}, want, set)
	checkValue(t, f, []string{`\bob`, ` \bob`, `PC\`, `PC\\bob`, `a\b\bob`, `PC\bo:b`, ". .", " ", "bob\xff"}, problem.ReasonInvalid, set)
}

func TestValidateFakeipRange(t *testing.T) {
	set := func(c *Config, v string) {
		c.FakeipRange = v
		c.Networks[0].EasyTier.IPv4 = "192.0.2.5/24" // in none of these
	}
	const f = "fakeipRange"
	// Empty, the default, other ranges, the shortest and longest prefixes,
	// and ranges right next to the reserved blocks.
	checkValue(t, f, []string{
		"", DefaultFakeipRange, "10.0.0.0/8", "10.200.30.0/24", "192.168.0.0/16",
		"1.0.0.0/8", "100.0.0.0/10", "100.63.255.0/24", "100.128.0.0/10", "126.0.0.0/8", "128.0.0.0/8",
		"169.253.0.0/16", "169.255.0.0/16", "223.0.0.0/8", "223.255.255.0/24",
	}, "", set)
	// Not an IPv4 network with a prefix from /8 to /24 and no host bits.
	checkValue(t, f, []string{
		"10.0.0.0/7", "198.19.0.0/25", "198.19.0.0/32", "198.19.0.1/18", "198.19.64.1/24",
		"fd00::/18", "::ffff:198.19.0.0/114", "::ffff:198.19.0.0/18",
		"198.19.0.0", "198.19.0.0/", "198.19.0.0/33", "198.19.0.0/018", "198.19/18",
		" 198.19.0.0/18", "198.19.0.0/18 ", "fakeip", "/18",
	}, problem.ReasonInvalid, set)
	// Overlapping each reserved block: the same, around it or inside it.
	// Around 0.0.0.0/8, 127.0.0.0/8 and 224.0.0.0/3, and 224.0.0.0/3 itself,
	// the prefix length alone is already out of range.
	checkValue(t, f, []string{
		"0.0.0.0/8", "0.0.0.0/7", "0.1.0.0/16", "0.255.255.0/24",
		"100.64.0.0/10", "100.0.0.0/8", "100.0.0.0/9", "100.64.0.0/11", "100.100.0.0/16", "100.127.255.0/24",
		"127.0.0.0/8", "126.0.0.0/7", "127.0.0.0/24", "127.1.0.0/16",
		"169.254.0.0/16", "169.254.0.0/15", "169.0.0.0/8", "169.254.1.0/24",
		"224.0.0.0/3", "192.0.0.0/2", "224.0.0.0/8", "239.255.255.0/24", "240.0.0.0/8", "255.255.255.0/24",
	}, problem.ReasonInvalid, set)
}

// The fake IP range is reported between the operators and the networks.
func TestValidateFakeipRangeOrder(t *testing.T) {
	c := &Config{Operators: []string{""}, FakeipRange: "x", Networks: []Network{{Name: "home"}}}
	got := fieldReasons(problemsOf(t, c.Validate()))
	if want := []string{"operators[0] missing", "fakeipRange invalid", "networks[0] kind_count"}; !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}

func TestFakeipPrefix(t *testing.T) {
	for _, tt := range []struct{ value, prefix, local string }{
		{"", "198.19.0.0/18", "198.19.0.1"},
		{"10.200.0.0/16", "10.200.0.0/16", "10.200.0.1"},
		{"192.168.200.0/24", "192.168.200.0/24", "192.168.200.1"},
	} {
		c := &Config{FakeipRange: tt.value}
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
		if got := c.FakeipPrefix(); got != netip.MustParsePrefix(tt.prefix) {
			t.Errorf("FakeipPrefix with %q = %v, want %s", tt.value, got, tt.prefix)
		}
		if got := c.LocalAddr(); got != netip.MustParseAddr(tt.local) {
			t.Errorf("LocalAddr with %q = %v, want %s", tt.value, got, tt.local)
		}
	}
}

func TestValidateReportsAll(t *testing.T) {
	c := &Config{
		Operators: []string{"bad/user", "alice"},
		Networks: []Network{
			{Name: "home", Tailscale: &Tailscale{}},
			{Name: "lab", EasyTier: &EasyTier{NetworkName: "lab", Peers: []string{"tcp://a.example.com"}, IPv4: "10.144.144.0"}},
			{Name: "com"},
		},
	}
	want := []string{
		"operators[0] invalid",
		"networks[1].easytier.networkSecret missing",
		"networks[1].easytier.peers[0] invalid",
		"networks[1].easytier.ipv4 invalid",
		"networks[2].name reserved_name",
		"networks[2] kind_count",
	}
	if got := fieldReasons(problemsOf(t, c.Validate())); !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}

func TestValidateEmpty(t *testing.T) {
	if err := new(Config).Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}
