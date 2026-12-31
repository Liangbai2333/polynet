package config

import (
	"net/netip"
	"net/url"
	"strings"
)

// ServerHosts returns the names of the servers that n needs to connect, in
// lower case without a trailing dot. It leaves out servers given by address,
// because nobody asks DNS about those. A tailnet without a controlUrl has none:
// no network gets the domain of Tailscale's own servers anyway (ADR-028).
func (n *Network) ServerHosts() []string {
	var urls []string
	switch {
	case n.Tailscale != nil:
		urls = []string{n.Tailscale.ControlURL}
	case n.EasyTier != nil:
		urls = n.EasyTier.Peers
	}
	var hosts []string
	for _, s := range urls {
		u, err := url.Parse(s)
		if err != nil {
			continue // Validate reports it
		}
		host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		if _, err := netip.ParseAddr(host); err != nil && host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// ControlServer returns the URL of the tailnet's control server, or "" for
// Tailscale's own, whether or not it is written out. It is the same for all ways
// to write one URL that tsnet takes for the same.
func (t *Tailscale) ControlServer() string {
	u, err := url.Parse(t.ControlURL)
	if err != nil {
		return t.ControlURL // Validate reports it
	}
	u.Host = strings.ToLower(u.Host)
	server := strings.TrimRight(u.String(), "/")
	// As in ipn.IsLoginServerSynonym, which is not for this package to import
	// (ADR-027).
	if server == "https://controlplane.tailscale.com" || server == "https://login.tailscale.com" {
		return ""
	}
	return server
}
