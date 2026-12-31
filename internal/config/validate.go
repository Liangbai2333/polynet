package config

import (
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/liangbai2333/polynet/internal/problem"
)

// maxEasyTierHostname is the longest EasyTier hostname easytier-go accepts,
// shorter than a DNS label.
const maxEasyTierHostname = 32

// cgnat is the block that tailnet addresses come from.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// specialRanges are the blocks whose addresses no device in a network has:
// "this network", loopback, link-local, and multicast together with the
// reserved block above it.
var specialRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("224.0.0.0/3"),
}

// Validate checks c against the validation rules in docs/architecture.md.
// It returns nil or a *problem.Error with one invalid_config problem per
// bad setting, in the order the settings appear in c.
func (c *Config) Validate() error {
	var ps problems
	c.validate(&ps)
	return ps.err()
}

func (c *Config) validate(ps *problems) {
	for i, op := range c.Operators {
		field := index("operators", i)
		switch {
		case op == "":
			ps.add(field, problem.ReasonMissing)
		case !IsUserName(op):
			ps.add(field, problem.ReasonInvalid)
		}
	}
	var fakeips netip.Prefix // zero if invalid
	if c.FakeipRange == "" || isFakeipRange(c.FakeipRange) {
		fakeips = c.FakeipPrefix()
	} else {
		ps.add("fakeipRange", problem.ReasonInvalid)
	}
	var servers []string
	for i := range c.Networks {
		servers = append(servers, c.Networks[i].ServerHosts()...)
	}
	seen := make(map[string]bool, len(c.Networks))
	for i := range c.Networks {
		n := &c.Networks[i]
		field := index("networks", i)
		if reason := nameProblem(n.Name, seen, servers); reason != "" {
			ps.add(field+".name", reason)
		}
		seen[n.Name] = true
		if (n.Tailscale == nil) == (n.EasyTier == nil) {
			ps.add(field, problem.ReasonKindCount)
		}
		if n.Tailscale != nil {
			n.Tailscale.validate(ps, field+".tailscale")
		}
		if n.EasyTier != nil {
			n.EasyTier.validate(ps, field+".easytier", fakeips)
		}
	}
}

// nameProblem returns the reason name is not a valid network name, or "".
// seen holds the names of the networks before this one, and servers those of
// all networks' servers.
func nameProblem(name string, seen map[string]bool, servers []string) string {
	switch {
	case name == "":
		return problem.ReasonMissing
	case !isLabel(name, false):
		return problem.ReasonInvalid
	case ReservedDomain(name):
		return problem.ReasonReservedName
	case !filepath.IsLocal(name):
		// The network has a folder with its name in the state directory. On
		// Windows, some names stand for devices, like nul.
		return problem.ReasonReservedName
	case seen[name]:
		return problem.ReasonDuplicate
	case slices.ContainsFunc(servers, func(s string) bool { return s == name || strings.HasSuffix(s, "."+name) }):
		return problem.ReasonHasServer
	}
	return ""
}

func (t *Tailscale) validate(ps *problems, field string) {
	if t.ControlURL != "" && !isControlURL(t.ControlURL) {
		ps.add(field+".controlUrl", problem.ReasonInvalid)
	}
	if t.Hostname != "" && !isLabel(t.Hostname, true) {
		ps.add(field+".hostname", problem.ReasonInvalid)
	}
}

func (e *EasyTier) validate(ps *problems, field string, fakeips netip.Prefix) {
	for _, s := range []struct{ name, value string }{{"networkName", e.NetworkName}, {"networkSecret", e.NetworkSecret}} {
		switch {
		case s.value == "":
			ps.add(field+"."+s.name, problem.ReasonMissing)
		case strings.Contains(s.value, "\x7f"):
			// easytier-go hands this on to the core as it is, unlike other
			// control characters. The core cannot read it then, and its error
			// quotes the line.
			ps.add(field+"."+s.name, problem.ReasonInvalid)
		}
	}
	if len(e.Peers) == 0 {
		ps.add(field+".peers", problem.ReasonMissing)
	}
	seen := make(map[string]bool, len(e.Peers))
	for i, p := range e.Peers {
		key, ok := peerKey(p)
		switch {
		case p == "":
			ps.add(index(field+".peers", i), problem.ReasonMissing)
		case !ok:
			ps.add(index(field+".peers", i), problem.ReasonInvalid)
		case seen[key]:
			ps.add(index(field+".peers", i), problem.ReasonDuplicate)
		}
		seen[key] = true
	}
	switch {
	case e.IPv4 == "":
		ps.add(field+".ipv4", problem.ReasonMissing)
	case !isDevicePrefix(e.IPv4, fakeips):
		ps.add(field+".ipv4", problem.ReasonInvalid)
	}
	if e.Hostname != "" && (!isLabel(e.Hostname, true) || len(e.Hostname) > maxEasyTierHostname) {
		ps.add(field+".hostname", problem.ReasonInvalid)
	}
	seen = make(map[string]bool, len(e.PublicRoutes))
	for i, r := range e.PublicRoutes {
		switch {
		case r == "":
			ps.add(index(field+".publicRoutes", i), problem.ReasonMissing)
		case !isPublicRoute(r, fakeips):
			ps.add(index(field+".publicRoutes", i), problem.ReasonInvalid)
		case seen[r]: // there is only one way to write a range
			ps.add(index(field+".publicRoutes", i), problem.ReasonDuplicate)
		}
		seen[r] = true
	}
}

// isLabel reports whether s is a DNS label: 1 to 63 letters, digits and
// hyphens, not starting or ending with a hyphen. Upper-case letters are
// allowed only if upper is set.
func isLabel(s string, upper bool) bool {
	if len(s) == 0 || len(s) > 63 || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case 'a' <= c && c <= 'z', '0' <= c && c <= '9', c == '-':
		case upper && 'A' <= c && c <= 'Z':
		default:
			return false
		}
	}
	return true
}

// IsUserName reports whether s can be an operator, going by how it is written.
func IsUserName(s string) bool { return isUserName(s) }

// isControlURL reports whether s is an http or https URL with a host.
func isControlURL(s string) bool {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	return u.Port() == "" || isPort(u.Port())
}

// peerKey reports whether s is a peer EasyTier accepts, with the port
// the easytier package requires: a tcp or udp URL, the scheme in any case,
// with a host and a port and nothing else. It also returns the form
// easytier-go compares peers in to reject duplicates: the URL with its
// scheme lowercased, which net/url does. This follows normalizeEndpoint in
// easytier-go's internal/host/instance_config.go; its check for
// surrounding whitespace is left out because net/url rejects such URLs.
func peerKey(s string) (string, bool) {
	u, err := url.ParseRequestURI(s)
	if err != nil || u.Hostname() == "" || !isPort(u.Port()) {
		return "", false
	}
	if u.Scheme != "tcp" && u.Scheme != "udp" {
		return "", false
	}
	// ParseRequestURI already rejects opaque URLs and keeps a fragment in
	// the port or the path.
	if u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery {
		return "", false
	}
	// easytier-go takes an IPv6 address with a zone, but the EasyTier core does
	// not start with one.
	if strings.Contains(u.Hostname(), "%") {
		return "", false
	}
	return u.String(), true
}

func isPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && 1 <= n && n <= 65535
}

// isDevicePrefix reports whether s is an IPv4 address with a prefix length
// shorter than 32, like "10.144.144.5/24". The address is this device's,
// so its host bits may be set. easytier-go needs a network around it, so
// /32 is not allowed. The whole network is routed to the local TUN (ADR-030),
// so it must not be larger than a /8, contain addresses that no device can
// have, or overlap fakeips.
func isDevicePrefix(s string, fakeips netip.Prefix) bool {
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() || p.Bits() < 8 || p.Bits() >= 32 || p.Overlaps(fakeips) {
		return false
	}
	return !slices.ContainsFunc(specialRanges, p.Overlaps)
}

// isPublicRoute reports whether s is an IPv4 network, without host bits, that
// the user can let peers have addresses in (ADR-031): a /8 or smaller, outside
// specialRanges and fakeips. Ranges for LANs are accepted too, but peers may
// have addresses in those anyway.
func isPublicRoute(s string, fakeips netip.Prefix) bool {
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() || p.Bits() < 8 || p != p.Masked() || p.Overlaps(fakeips) {
		return false
	}
	return !slices.ContainsFunc(specialRanges, p.Overlaps)
}

// isFakeipRange reports whether s is an IPv4 network, without host bits,
// with a prefix length from 8 to 24 and outside cgnat and specialRanges.
func isFakeipRange(s string) bool {
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() || p.Bits() < 8 || p.Bits() > 24 || p != p.Masked() {
		return false
	}
	return !p.Overlaps(cgnat) && !slices.ContainsFunc(specialRanges, p.Overlaps)
}

// index returns the path of element i of the list at path.
func index(path string, i int) string {
	return path + "[" + strconv.Itoa(i) + "]"
}

// member returns the path of the setting name in the object at path.
func member(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// problems collects invalid_config problems.
type problems []problem.Problem

func (ps *problems) add(field, reason string) {
	*ps = append(*ps, problem.Problem{
		Code:   problem.InvalidConfig,
		Params: map[string]string{problem.ParamField: field, problem.ParamReason: reason},
	})
}

func (ps *problems) addSyntax(detail string) {
	*ps = append(*ps, problem.Problem{
		Code: problem.InvalidConfig,
		Params: map[string]string{
			problem.ParamField:  "",
			problem.ParamReason: problem.ReasonSyntax,
			problem.ParamDetail: detail,
		},
	})
}

// err returns nil if there are no problems. It never returns a typed nil.
func (ps problems) err() error {
	if len(ps) == 0 {
		return nil
	}
	return &problem.Error{Problems: ps}
}

// isUnder reports whether the setting at path is the one at parent or
// inside it.
func isUnder(path, parent string) bool {
	if !strings.HasPrefix(path, parent) {
		return false
	}
	rest := path[len(parent):]
	return rest == "" || rest[0] == '.' || rest[0] == '['
}
