package config

import (
	"slices"
	"testing"
)

func TestServerHosts(t *testing.T) {
	tailnet := func(url string) Network {
		return Network{Name: "a", Tailscale: &Tailscale{ControlURL: url}}
	}
	easyTier := func(peers ...string) Network {
		return Network{Name: "a", EasyTier: &EasyTier{Peers: peers}}
	}
	for _, tt := range []struct {
		name string
		net  Network
		want []string
	}{
		{"default control server", tailnet(""), nil},
		{"control server", tailnet("https://hs.example.com"), []string{"hs.example.com"}},
		{"with a port and a path", tailnet("http://hs.example.com:8080/x"), []string{"hs.example.com"}},
		{"other ways to write it", tailnet("https://HS.Example.COM.:443"), []string{"hs.example.com"}},
		{"by address", tailnet("http://127.0.0.1:8080"), nil},
		{"by IPv6 address", tailnet("https://[fe80::1%25en0]:8080"), nil},
		{
			"EasyTier peers",
			easyTier("tcp://node.example.com:11010", "udp://203.0.113.5:11010", "udp://[2001:db8::1]:11010", "UDP://Node2.example.org:11010"),
			[]string{"node.example.com", "node2.example.org"},
		},
	} {
		if got := tt.net.ServerHosts(); !slices.Equal(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}
