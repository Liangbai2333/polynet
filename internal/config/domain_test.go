package config

import "testing"

func TestReservedDomain(t *testing.T) {
	for domain, want := range map[string]bool{
		"":          true,
		"com":       true,
		"work":      true,
		"ck":        true, // only the rule "*.ck" is in the list
		"co.uk":     true,
		"ts.net":    true, // in the list's private section
		"github.io": true,
		"local":     true,
		"localhost": true,
		"onion":     true,

		"home":            false,
		"internal":        false,
		"corp.local":      false,
		"corp.internal":   false,
		"example.com":     false,
		"tail1234.ts.net": false,

		"arpa":            true,
		"10.in-addr.arpa": true,
		"ip6.arpa":        true,
		"home.arpa":       false,
		"nas.home.arpa":   false,

		"tailscale.com":              true,
		"controlplane.tailscale.com": true,
		"a.b.tailscale.com":          true,
		"nottailscale.com":           false,
		"tailscale.com.example.org":  false,
		"tailscale.example.com":      false,
	} {
		if got := ReservedDomain(domain); got != want {
			t.Errorf("ReservedDomain(%q) = %v, want %v", domain, got, want)
		}
	}
}
