package osnet

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// Only validated domains may appear in scutil input, including in store keys.
// scutil runs as root and interprets its own command language.
func validDomain(domain string) bool {
	if len(domain) > 253 {
		return false
	}
	for label := range strings.SplitSeq(domain, ".") {
		if len(label) < 1 || len(label) > 63 {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
				return false
			}
		}
	}
	return true
}

type domains map[string]bool

func checkedDomains(input []string) (domains, error) {
	want := make(domains)
	bad := 0
	for _, d := range input {
		if !validDomain(d) {
			bad++
			continue
		}
		want[d] = true
	}
	if bad > 0 {
		return want, fmt.Errorf("rejected %d invalid DNS domains", bad)
	}
	return want, nil
}

// servicePrefix starts the IDs of our services in the dynamic store.
const servicePrefix = "polynet-"

// Use one temporary key per domain. scutil truncates long input lines.
// The service ID includes both the daemon and the scutil session.
// The system puts match domains into its search list, in an order that depends
// on a hash and before the LAN's, unless told not to. Only search belongs there.
func dnsCommands(service string, server netip.AddrPort, search string, add, remove domains) string {
	var b strings.Builder
	for _, d := range slices.Sorted(maps.Keys(add)) {
		b.WriteString("d.init\n")
		fmt.Fprintf(&b, "d.add ServerAddresses * %s\n", server.Addr())
		fmt.Fprintf(&b, "d.add ServerPort # %d\n", server.Port())
		fmt.Fprintf(&b, "d.add SupplementalMatchDomains * %s\n", d)
		noSearch := 1
		if d == search {
			noSearch = 0
		}
		fmt.Fprintf(&b, "d.add SupplementalMatchDomainsNoSearch # %d\n", noSearch)
		fmt.Fprintf(&b, "add State:/Network/Service/%s-%s/DNS temporary\n", service, d)
	}
	for _, d := range slices.Sorted(maps.Keys(remove)) {
		fmt.Fprintf(&b, "remove State:/Network/Service/%s-%s/DNS\n", service, d)
	}
	return b.String()
}

type resolver struct {
	server netip.AddrPort // zero unless there is exactly one server, like ours
	order  int            // /etc/resolver entries have no order and precede supplemental DNS.
}

type dnsConfig map[string][]resolver

// The rest of scutil --dns, after this line, is about sockets that are bound
// to an interface.
const scopedDNS = "DNS configuration ("

// resolverBlocks splits the output of scutil --dns before each resolver.
func resolverBlocks(output string) []string {
	var blocks []string
	start, pos := 0, 0
	for line := range strings.Lines(output) {
		if pos > start && (strings.HasPrefix(line, "resolver #") || strings.HasPrefix(line, scopedDNS)) {
			blocks = append(blocks, output[start:pos])
			start = pos
		}
		pos += len(line)
	}
	return append(blocks, output[start:])
}

func parseResolver(block string) (domain string, r resolver) {
	var addr netip.Addr
	port := uint64(53)
	for line := range strings.Lines(block) {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "domain":
			domain = strings.ToLower(strings.TrimSuffix(value, "."))
		case "nameserver[0]":
			addr, _ = netip.ParseAddr(value)
		case "nameserver[1]":
			addr = netip.Addr{}
		case "port":
			port, _ = strconv.ParseUint(value, 10, 16)
		case "order":
			r.order, _ = strconv.Atoi(value)
		}
	}
	if addr.IsValid() {
		r.server = netip.AddrPortFrom(addr, uint16(port))
	}
	return domain, r
}

// parseDNS reads the unscoped section of scutil --dns. A search domain
// isn't a match domain. Keep resolvers in display order to break ties.
func parseDNS(output string) dnsConfig {
	config := make(dnsConfig)
	for _, block := range resolverBlocks(output) {
		if strings.HasPrefix(block, scopedDNS) {
			break
		}
		if domain, r := parseResolver(block); domain != "" {
			config[domain] = append(config[domain], r)
		}
	}
	return config
}

// othersDNS returns the output of scutil --dns without our resolvers and search
// domain, and without what may depend on them in the others: their numbers and
// orders, which the system assigns. Reachability is left out because it follows the
// routes, which have messages of their own.
func othersDNS(output string, ours func(netip.AddrPort) bool, ourSearch string) string {
	var b strings.Builder
	for _, block := range resolverBlocks(output) {
		if _, r := parseResolver(block); ours(r.server) {
			continue
		}
		for line := range strings.Lines(block) {
			key, value, _ := strings.Cut(line, ":")
			switch key = strings.TrimSpace(key); {
			case key == "", key == "order", key == "reach":
			case strings.HasPrefix(key, "resolver #"):
				b.WriteString("resolver\n")
			case strings.HasPrefix(key, "search domain["):
				if strings.TrimSpace(value) != ourSearch {
					b.WriteString("search" + value)
				}
			default:
				b.WriteString(line)
			}
		}
	}
	return b.String()
}

func (c dnsConfig) has(domain string, server netip.AddrPort) bool {
	return slices.ContainsFunc(c[domain], func(r resolver) bool {
		return r.server == server
	})
}

func (c dnsConfig) matches(server netip.AddrPort, want, removed domains) bool {
	for d := range want {
		if !c.has(d, server) {
			return false
		}
	}
	for d := range removed {
		if c.has(d, server) {
			return false
		}
	}
	return true
}

// Changes are relative to this session. Only remove keys it created, and
// re-add missing resolvers even if the requested domains haven't changed.
func (c dnsConfig) changes(server netip.AddrPort, owned, want domains) (add, remove domains) {
	add, remove = make(domains), make(domains)
	for d := range want {
		if !owned[d] || !c.has(d, server) {
			add[d] = true
		}
	}
	for d := range owned {
		if !want[d] {
			remove[d] = true
		}
	}
	return add, remove
}

func (c dnsConfig) taken(server netip.AddrPort, want domains, logger *slog.Logger) []string {
	var taken []string
	for d := range want {
		entries := c[d]
		if len(entries) == 0 {
			continue
		}
		first := slices.MinFunc(entries, func(a, b resolver) int { return cmp.Compare(a.order, b.order) })
		if first.server != server {
			taken = append(taken, d)
		}
		if !logger.Enabled(context.Background(), slog.LevelDebug) {
			continue
		}
		for other := range c {
			if (strings.HasSuffix(other, "."+d) || strings.HasSuffix(d, "."+other)) && !c.has(other, server) {
				logger.Debug("another resolver matches a parent or child domain", "domain", d, "other", other)
			}
		}
	}
	slices.Sort(taken)
	return taken
}
