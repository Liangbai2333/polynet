package core

import (
	"log/slog"
	"net/netip"
	"strings"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/tailscale"
)

// Translation turns a network's settings in the configuration file, plus
// what only the running daemon knows, into the settings of the network's
// package (ADR-027). Defaults are filled in here, not written to the file.

// Longest hostnames each kind of network takes: a DNS label for a tailnet,
// and easytier-go's limit for EasyTier.
const (
	maxTailscaleHostname = 63
	maxEasyTierHostname  = 32
)

// fallbackHostname is the hostname when this device's name gives nothing
// usable.
const fallbackHostname = "polynet"

// env is what translation adds to the configuration file's settings.
type env struct {
	paths   config.Paths
	host    *easytier.Host // shared by every EasyTier network
	logger  *slog.Logger   // gets a "network" attribute per network
	machine string         // this device's name, from Options.DeviceName
	noSTUN  bool
	fakeips netip.Prefix // what Polynet takes its own fake IPs from

	// What connects the network to the forwarder: Receive in the Options of
	// both kinds, tailscale.Options.RoutedToTUN and easytier.Options.Owns. All
	// are nil without a TUN.
	receive     network.Receiver
	routedToTUN func(netip.Addr) bool
	owns        func(netip.Addr) bool
}

// tailscaleSettings translates a tailnet's settings. Log upload is off:
// its default for releases is not decided yet (docs/roadmap.md).
func tailscaleSettings(n config.Network, e env) (tailscale.Config, tailscale.Options) {
	ts := n.Tailscale
	hostname := ts.Hostname
	if hostname == "" {
		hostname = hostnameFor(n, e.machine)
	}
	return tailscale.Config{
		Name:         n.Name,
		ControlURL:   ts.ControlURL,
		Hostname:     hostname,
		AcceptRoutes: ts.AcceptsRoutes(),
	}, tailscale.Options{
		StateDir:    e.paths.NetworkState(n.Name),
		Receive:     e.receive,
		RoutedToTUN: e.routedToTUN,
		FakeIPs:     e.fakeips,
		Logger:      e.logger.With("network", n.Name),
		UploadLogs:  false,
	}
}

// easyTierSettings translates an EasyTier network's settings.
func easyTierSettings(n config.Network, e env) (easytier.Config, easytier.Options) {
	et := n.EasyTier
	hostname := et.Hostname
	if hostname == "" {
		hostname = hostnameFor(n, e.machine)
	}
	return easytier.Config{
		Name:          n.Name,
		NetworkName:   et.NetworkName,
		NetworkSecret: et.NetworkSecret,
		Peers:         et.Peers,
		IPv4:          easyTierIPv4(n),
		Hostname:      hostname,
		AcceptRoutes:  et.AcceptsRoutes(),
		PublicRoutes:  easyTierPublicRoutes(et),
	}, easytier.Options{
		Host:    e.host,
		Logger:  e.logger.With("network", n.Name),
		Receive: e.receive,
		Owns:    e.owns,
		NoSTUN:  e.noSTUN,
	}
}

// easyTierIPv4 returns this device's address in the EasyTier network n, with
// the length of the network's prefix. It is the zero Prefix for tailnets.
//
// Validation checked the address. If it did not parse, the zero Prefix would
// make easytier.New fail rather than run with a wrong address.
func easyTierIPv4(n config.Network) netip.Prefix {
	if n.EasyTier == nil {
		return netip.Prefix{}
	}
	p, _ := netip.ParsePrefix(n.EasyTier.IPv4)
	return p
}

// easyTierPublicRoutes returns the ranges that peers may have or advertise
// besides those that they always may.
//
// Validation checked them. One that did not parse is left out, so that peers
// may use less rather than more.
func easyTierPublicRoutes(et *config.EasyTier) []netip.Prefix {
	var routes []netip.Prefix
	for _, s := range et.PublicRoutes {
		if p, err := netip.ParsePrefix(s); err == nil {
			routes = append(routes, p)
		}
	}
	return routes
}

// hostnameFor returns the hostname that the device called machine has in the
// network n if n's settings have none.
func hostnameFor(n config.Network, machine string) string {
	if n.EasyTier != nil {
		return defaultHostname(machine, maxEasyTierHostname)
	}
	return defaultHostname(machine, maxTailscaleHostname)
}

// defaultHostname makes a hostname of at most max characters from this
// device's name, machine: a DNS label, which both kinds of network accept
// and which would pass validation had the user written it.
//
//   - Only the first label counts: "mac.local" gives "mac".
//   - Letters (in either case), digits and '-' are kept; every run of other
//     characters, like spaces, '_' or non-ASCII letters, becomes one '-'.
//   - Leading and trailing '-' are removed, before and after cutting the
//     name to max characters.
//   - If nothing is left, it is fallbackHostname.
func defaultHostname(machine string, max int) string {
	label, _, _ := strings.Cut(machine, ".")
	var b strings.Builder
	other := false
	for _, r := range label {
		if 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '-' {
			b.WriteRune(r)
			other = false
		} else if !other {
			b.WriteByte('-')
			other = true
		}
	}
	s := strings.Trim(b.String(), "-")
	s = strings.TrimRight(s[:min(len(s), max)], "-")
	if s == "" {
		return fallbackHostname
	}
	return s
}
