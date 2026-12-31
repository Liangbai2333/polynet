package easytier

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
)

const testSecret = "unit-test-secret-93ad"

func validConfig() Config {
	return Config{
		Name:          "lab",
		NetworkName:   "lab-net",
		NetworkSecret: testSecret,
		Peers:         []string{"tcp://node.example.com:11010", "udp://192.0.2.1:11010"},
		IPv4:          netip.MustParsePrefix("10.144.144.5/24"),
		Hostname:      "mac",
		AcceptRoutes:  true,
		PublicRoutes:  []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")},
	}
}

func TestNewChecksConfig(t *testing.T) {
	opts := Options{Host: NewHost(nil, nil)}
	tests := []struct {
		name   string
		change func(*Config, *Options)
		ok     bool
	}{
		{"valid", func(*Config, *Options) {}, true},
		{"no peers", func(c *Config, _ *Options) { c.Peers = nil }, true},
		{"IPv6 peer", func(c *Config, _ *Options) { c.Peers = []string{"tcp://[2001:db8::1]:11010"} }, true},
		{"no STUN", func(_ *Config, o *Options) { o.NoSTUN = true }, true},
		{"empty name", func(c *Config, _ *Options) { c.Name = "" }, false},
		{"no host", func(_ *Config, o *Options) { o.Host = nil }, false},
		{"empty network name", func(c *Config, _ *Options) { c.NetworkName = "" }, false},
		{"empty secret", func(c *Config, _ *Options) { c.NetworkSecret = "" }, false},
		{"no address", func(c *Config, _ *Options) { c.IPv4 = netip.Prefix{} }, false},
		{"/32", func(c *Config, _ *Options) { c.IPv4 = netip.MustParsePrefix("10.144.144.5/32") }, false},
		{"IPv6 address", func(c *Config, _ *Options) { c.IPv4 = netip.MustParsePrefix("fd00::5/64") }, false},
		{"empty hostname", func(c *Config, _ *Options) { c.Hostname = "" }, false},
		{"hostname over 32", func(c *Config, _ *Options) { c.Hostname = strings.Repeat("h", 33) }, false},
		{"peer without port", func(c *Config, _ *Options) { c.Peers = []string{"tcp://node.example.com"} }, false},
		{"peer without host", func(c *Config, _ *Options) { c.Peers = []string{"tcp://:11010"} }, false},
		{"peer with another scheme", func(c *Config, _ *Options) { c.Peers = []string{"ws://node.example.com:11010"} }, false},
		{"peer with credentials", func(c *Config, _ *Options) { c.Peers = []string{"tcp://u:p@node.example.com:11010"} }, false},
		{"duplicate peer", func(c *Config, _ *Options) { c.Peers = []string{"tcp://192.0.2.1:1", "tcp://192.0.2.1:1"} }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, o := validConfig(), opts
			tt.change(&c, &o)
			n, err := New(c, o)
			if tt.ok != (err == nil) {
				t.Fatalf("New: err = %v, want ok = %v", err, tt.ok)
			}
			if err != nil && strings.Contains(err.Error(), testSecret) {
				t.Errorf("error shows the secret: %v", err)
			}
			if n != nil {
				if s := n.Status(); s.State.String() != "stopped" || s.Self.Name != c.Hostname || len(s.Self.Addrs) != 1 || s.Self.Addrs[0] != c.IPv4.Addr() {
					t.Errorf("new network's status = %+v", s)
				}
			}
		})
	}
}

func TestConfigHidesSecret(t *testing.T) {
	c := validConfig()
	var out []string
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
		out = append(out, fmt.Sprintf(verb, c), fmt.Sprintf(verb, &c))
	}
	out = append(out, fmt.Sprint(c), fmt.Sprintln(&c), fmt.Sprintf("%v", []Config{c}))
	for _, h := range []func(*bytes.Buffer) slog.Handler{
		func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
		func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
	} {
		var b bytes.Buffer
		slog.New(h(&b)).Info("config", "value", c, "pointer", &c)
		out = append(out, b.String())
	}
	for _, s := range out {
		if strings.Contains(s, testSecret) {
			t.Errorf("printed the secret: %s", s)
		}
	}
	// The rest still shows.
	if s := fmt.Sprintf("%+v", c); !strings.Contains(s, "NetworkSecret:<redacted>") ||
		!strings.Contains(s, "Hostname:mac AcceptRoutes:true PublicRoutes:[203.0.113.0/24]}") {
		t.Errorf("%%+v = %s", s)
	}
	if s := out[len(out)-2]; !strings.Contains(s, "value.hostname=mac value.accept_routes=true value.public_routes=[203.0.113.0/24]") {
		t.Errorf("logged %s", s)
	}
	if s := fmt.Sprintf("%#v", c); !strings.HasPrefix(s, "easytier.Config{") {
		t.Errorf("%%#v = %s", s)
	}
}

func TestParseNodeURL(t *testing.T) {
	tests := []struct {
		a, b string
		same bool
	}{
		{"tcp://127.0.0.1:11010", "tcp://127.0.0.1:11010", true},
		{"TCP://Node.Example.com:11010", "tcp://node.example.com:11010", true},
		{"tcp://[0:0:0:0:0:0:0:1]:11010", "tcp://[::1]:11010", true},
		{"tcp://127.0.0.1:011010", "tcp://127.0.0.1:11010", true},
		{"tcp://127.0.0.1:11010", "udp://127.0.0.1:11010", false},
		{"tcp://127.0.0.1:11010", "tcp://127.0.0.1:11011", false},
		{"tcp://localhost:11010", "tcp://127.0.0.1:11010", false},
	}
	for _, tt := range tests {
		a, okA := parseNodeURL(tt.a)
		b, okB := parseNodeURL(tt.b)
		if !okA || !okB || (a == b) != tt.same {
			t.Errorf("%q vs %q: %v %v, same = %v, want %v", tt.a, tt.b, okA, okB, a == b, tt.same)
		}
	}
	for _, s := range []string{"tcp://127.0.0.1", "tcp://:11010", "127.0.0.1:11010", "tcp://127.0.0.1:99999", ""} {
		if _, ok := parseNodeURL(s); ok {
			t.Errorf("parseNodeURL(%q) accepted", s)
		}
	}
}

func TestTOML(t *testing.T) {
	c := validConfig()
	c.NetworkSecret = `a"b\c]` + "\n"
	want := `hostname = "mac"
ipv4 = "10.144.144.5/24"
listeners = []
stun_servers = []
stun_servers_v6 = []

[network_identity]
network_name = "lab-net"
network_secret = "a\"b\\c]\n"

[[peer]]
uri = "tcp://node.example.com:11010"

[[peer]]
uri = "udp://192.0.2.1:11010"

[flags]
socket_mark = 7
disable_kcp_input = true
disable_quic_input = true
`
	if got := c.toml(7, true); got != want {
		t.Errorf("toml:\n%s\nwant:\n%s", got, want)
	}
	// Without the servers in it, EasyTier uses its default ones.
	want = strings.Replace(want, "stun_servers = []\nstun_servers_v6 = []\n", "", 1)
	if got := c.toml(7, false); got != want {
		t.Errorf("toml with STUN:\n%s\nwant:\n%s", got, want)
	}
}
