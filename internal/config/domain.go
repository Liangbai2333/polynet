package config

import (
	"strings"

	"golang.org/x/net/publicsuffix"
)

// reservedNames are names that are not public top-level domains but still
// must not be taken over (docs/architecture.md): "local" belongs to mDNS.
var reservedNames = map[string]bool{
	"local":     true,
	"localhost": true,
	"invalid":   true,
	"onion":     true,
}

// ReservedDomain reports whether no network may take over the DNS queries for
// domain and everything below it, because it is not a network's own: a public
// suffix like "com", "co.uk" or "ts.net", one of the names above, a domain
// for reverse lookups (ADR-011), or "tailscale.com", which has the servers
// that tailnets need to connect (ADR-028). domain is in lower case without a
// trailing dot. Domains below a reserved one, like "corp.local", are not
// reserved, except for reverse lookups and below "tailscale.com".
func ReservedDomain(domain string) bool {
	if domain == "" || reservedNames[domain] {
		return true
	}
	if domain == "tailscale.com" || strings.HasSuffix(domain, ".tailscale.com") {
		return true
	}
	if domain == "arpa" || strings.HasSuffix(domain, ".arpa") {
		// home.arpa is for home networks (RFC 8375).
		return domain != "home.arpa" && !strings.HasSuffix(domain, ".home.arpa")
	}
	// PublicSuffix(domain) is not enough: a name the list does not mention
	// matches the default rule "*" and comes back as its own suffix, and a
	// domain that the list has only wildcard rules for, like "ck" in "*.ck",
	// comes back the same way. Asking about a name one label below tells them
	// apart. All rules for top-level domains are in the ICANN section.
	suffix, icann := publicsuffix.PublicSuffix("_." + domain)
	if !strings.Contains(domain, ".") {
		return icann
	}
	return suffix == domain
}
