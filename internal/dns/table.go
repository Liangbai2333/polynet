// Package dns answers the DNS queries that the system passes to Polynet:
// those for names in the networks' domains (docs/decisions.md ADR-011,
// ADR-029).
//
// Polynet answers <host>.<network> itself. It passes names in the domains of
// a network's own resolver, like the MagicDNS suffix, to that resolver and
// replaces the addresses in the answer with the ones that lead to the same
// devices from here, so that no network's answers can lead to another
// network.
//
// Only IPv4 is forwarded, so there are no other addresses in answers.
package dns

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/idna"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

const (
	// maxDomains is how many domains the system gets of one network, besides
	// its name. With thousands of them, macOS gets so slow that the whole
	// computer loses its network for a while (ADR-029).
	maxDomains = 100

	// maxNamed is how many domains of one network count at all, whether or
	// not the system gets them. It does not depend on whether the network is
	// connected, so that none are free for others when that changes.
	maxNamed = 1000

	// maxAddrs is how many addresses an answer can have. A program tries a
	// few at most.
	maxAddrs = 64
)

// Net is one network in the configuration.
type Net struct {
	Name string

	// Port is nil if Polynet does not forward to the network. Then nothing
	// can be asked about it, but its name and Hosts are still kept from the
	// other networks.
	Port     *router.Port
	Status   network.Status
	Resolver network.Resolver // nil if the network has none

	// KeepHosts means that names of the network's hosts are still answered
	// from Status although it is not connected: it lost its connection only a
	// moment ago (ADR-032). Its other domains are held all the same.
	KeepHosts bool

	// Remembered are the domains that the network had when it was last
	// connected, in the order of Status.DNSDomains. They count instead of
	// those as long as it is not connected or has no address of its own yet:
	// the system does not get them, but no later network does either
	// (ADR-028).
	Remembered []string

	// RememberedHosts are the HostNames that the network had when it was last
	// connected. They count for short names as long as nobody can tell which
	// hosts there are now.
	RememberedHosts []string

	// Hosts are the names of the servers that the network needs to connect,
	// from its configuration. No domain that one of them is in belongs to
	// another network: that one could keep this one from connecting.
	Hosts []string
}

// Table is what queries are answered from. It is immutable.
type Table struct {
	snapshot *router.Snapshot
	nets     []*member // in configuration order
	members  map[*router.Port]*member
	zones    map[string]zone // by domain
	domains  []string
	problems []problem.Problem
	ignored  []claim
}

// member is a network in a Table.
type member struct {
	Net

	// ready means that the network is connected and in the snapshot.
	ready bool

	// hosts has the IPv4 addresses of every host in the network, by name, as
	// far as they fit into an answer. Hosts without any are in it too. It is
	// nil if nobody can tell which hosts there are now.
	hosts map[string][]Address

	// remembered has RememberedHosts while hosts is nil.
	remembered map[string]bool

	// servers has those of Net.Hosts that are names, in the form that Tables
	// use.
	servers []string

	shortNames map[string]bool // see Table.ShortNames
}

// zone is a domain in a Table. It has every name below the domain that is
// not in a longer one. A longer one belongs to the same network or to an
// earlier one.
type zone struct {
	*member

	// alias means that the domain is the network's name, so that the names
	// in it are hosts. Otherwise the network's resolver answers them.
	alias bool

	// held means that the domain is the network's, but that nobody can answer
	// for it now. The system does not get it. It may still ask about names in
	// it that are in a later network's larger domain, too. Those get an
	// error, so that the later network cannot answer for them.
	held bool
}

// claim is a domain that a network says it answers.
type claim struct{ network, domain string }

// NewTable builds the table for nets, which are in configuration order and
// have the ports that s was built with.
func NewTable(s *router.Snapshot, nets []Net) *Table {
	t := &Table{
		snapshot: s,
		members:  make(map[*router.Port]*member, len(nets)),
		zones:    make(map[string]zone),
	}
	for _, n := range nets {
		m := newMember(s, n)
		if m.hosts == nil {
			m.remembered = make(map[string]bool, len(n.RememberedHosts))
			for _, h := range n.RememberedHosts {
				m.remembered[h] = true
			}
		}
		t.nets = append(t.nets, m)
		t.zones[n.Name] = zone{member: m, alias: true, held: n.Port == nil}
		if n.Port != nil {
			t.members[n.Port] = m
		}
	}
	for _, m := range t.nets {
		t.claim(m)
		if m.Port != nil {
			t.setShortNames(m)
		}
	}
	for d, z := range t.zones {
		if !z.held {
			t.domains = append(t.domains, d)
		}
	}
	slices.Sort(t.domains)
	return t
}

// claim gives m's domains to its resolver. It holds those that the resolver
// cannot answer for now, or that are too many for the system. The networks
// before m have had their turn. As with addresses, they keep what they have,
// whether that is all of a domain or a part of it (ADR-028).
func (t *Table) claim(m *member) {
	// The system does not get the domains of a network that is not connected.
	// One of them may have its control server in it, and then the network
	// could never connect again.
	answers := m.ready && m.Resolver != nil
	domains := m.Remembered
	// A connected network that does not know its own address yet may not know
	// its domains either. One with only an IPv6 address does, even though it
	// is never in the snapshot.
	if m.Status.State == network.Connected && len(m.Status.Self.Addrs) > 0 {
		domains = m.Status.DNSDomains
	}
	domains = t.usable(m, domains)
	if answers && len(domains) > maxDomains {
		t.problems = append(t.problems, problem.Problem{Code: problem.DNSTooManyDomains, Params: map[string]string{
			problem.ParamNetwork: m.Name,
			problem.ParamCount:   strconv.Itoa(len(domains)),
			problem.ParamLimit:   strconv.Itoa(maxDomains),
		}})
	}
	// The first ones are the most important.
	domains = domains[:min(len(domains), maxNamed)]
	slices.Sort(domains[:min(len(domains), maxDomains)])
	for i, d := range domains {
		held := !answers || i >= maxDomains
		if p, lost := t.lost(m, d); lost {
			if i < maxDomains { // the rest is in the problem above
				t.problems = append(t.problems, p)
			}
		} else if _, _, ok := t.zone(d); !ok || !held { // otherwise it is in one of m's other domains
			t.zones[d] = zone{member: m, held: held}
		}
	}
}

// lost reports whether domain cannot be m's, and why. That does not depend on
// which networks are connected.
func (t *Table) lost(m *member, domain string) (p problem.Problem, lost bool) {
	// The names of all networks are there already, so they come first.
	if z, _, ok := t.zone(domain); ok && (z.alias || z.member != m) {
		return problem.Problem{Code: problem.DNSConflict, Params: map[string]string{
			problem.ParamDomain:  domain,
			problem.ParamNetwork: m.Name,
			problem.ParamWinner:  z.Name,
		}}, true
	}
	// This goes for domains that are only held, too. Otherwise, a network
	// that has a larger domain with its own server in it could not look up
	// the server.
	for _, o := range t.nets {
		if o == m {
			continue
		}
		for _, server := range o.servers {
			if server == domain || strings.HasSuffix(server, "."+domain) {
				return problem.Problem{Code: problem.DNSServerInDomain, Params: map[string]string{
					problem.ParamDomain:  domain,
					problem.ParamNetwork: m.Name,
					problem.ParamWinner:  o.Name,
					problem.ParamServer:  server,
				}}, true
			}
		}
	}
	return problem.Problem{}, false
}

// usable returns those of domains, which are m's, that a network may have,
// without repeats.
func (t *Table) usable(m *member, domains []string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, d := range domains {
		if _, short := shortName(d); short || !validDomain(d) || config.ReservedDomain(d) {
			t.ignored = append(t.ignored, claim{m.Name, d})
			continue
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

func newMember(s *router.Snapshot, n Net) *member {
	m := &member{Net: n}
	for _, h := range n.Hosts {
		h = canonical(h)
		if _, err := netip.ParseAddr(h); err == nil {
			continue
		}
		// This is the form in which programs look up names that are not ASCII.
		if a, err := idna.Lookup.ToASCII(h); err == nil {
			h = a
		}
		m.servers = append(m.servers, h)
	}
	connected := n.Status.State == network.Connected
	if n.Port == nil || !connected && !n.KeepHosts {
		return m
	}
	in := s.Net(n.Port)
	if in == nil {
		return m
	}
	m.ready = connected
	m.hosts = make(map[string][]Address, len(n.Status.Peers)+1)
	m.hosts[canonical(n.Status.Self.Name)] = []Address{{netip.AddrFrom4(in.Self()), netip.AddrFrom4(s.Local())}}
	for _, p := range n.Status.Peers {
		name := canonical(p.Name)
		if len(m.hosts[name]) > 0 {
			// The first one with an address keeps the name. In an EasyTier
			// network, a node without an address can have the hostname of a
			// device.
			continue
		}
		var addrs []Address
		for _, a := range p.Addrs {
			if !isIPv4(a) || len(addrs) == maxAddrs {
				continue
			}
			addr := Address{Remote: a}
			// Unlike Snapshot.Answer, this does not allow addresses that the
			// network does not have in the snapshot, like 127.0.0.1.
			if local, ok := in.Local(a.As4()); ok {
				addr.Local = netip.AddrFrom4(local)
			}
			addrs = append(addrs, addr)
		}
		m.hosts[name] = addrs
	}
	return m
}

// Domains returns the domains that the system should ask Polynet about,
// sorted. Callers must not modify it.
func (t *Table) Domains() []string { return t.domains }

// Owner returns the name of the network that domain, which can be any name,
// belongs to, or "" if there is none. No other network answers questions
// about it, but that one may not be able to now.
func (t *Table) Owner(domain string) string {
	if z, _, ok := t.zone(domain); ok {
		return z.Name
	}
	return ""
}

// Problems returns a problem for each network that has too many domains, and
// one for each of the first domains of a network that it did not get: because
// an earlier network has it or a domain around it, because it is the name of
// a network or below one, or because another network needs a server in it.
// The latter are the same whether or not the networks are connected. The
// problems are in configuration order; what a network has too many of comes
// before what it did not get. Callers must not modify it.
func (t *Table) Problems() []problem.Problem { return t.problems }

// zone returns the longest domain that name is in, and the part of name
// before it.
func (t *Table) zone(name string) (z zone, sub string, ok bool) {
	for i := 0; ; {
		if z, ok := t.zones[name[i:]]; ok {
			return z, strings.TrimSuffix(name[:i], "."), true
		}
		n := strings.IndexByte(name[i:], '.')
		if n < 0 {
			return zone{}, "", false
		}
		i += n + 1
	}
}

// foreign reports whether name belongs to another network than m, or may lead
// to one.
func (t *Table) foreign(m *member, name string) bool {
	if _, short := shortName(name); short {
		return true
	}
	z, _, ok := t.zone(name)
	return ok && z.member != m
}

// lookup returns the addresses of the host called name, or of the network
// itself for "".
func (m *member) lookup(name string) ([]Address, dnsmessage.RCode) {
	if name == "" {
		return nil, dnsmessage.RCodeSuccess
	}
	if m.hosts == nil {
		return nil, dnsmessage.RCodeServerFailure
	}
	addrs, ok := m.hosts[name]
	if !ok || strings.Contains(name, ".") {
		return nil, dnsmessage.RCodeNameError
	}
	return addrs, dnsmessage.RCodeSuccess
}

func isIPv4(a netip.Addr) bool { return a.Is4() }

// validDomain reports whether domain is a domain name in the form that
// Tables use. Domains come from other people's servers and end up in the
// system's settings.
func validDomain(domain string) bool {
	if len(domain) > 253 {
		return false
	}
	for label := range strings.SplitSeq(domain, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for _, c := range []byte(label) {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
				return false
			}
		}
	}
	return true
}

// canonical returns name in the form that Tables use: in lower case and
// without a trailing dot. Only ASCII letters have a case in DNS.
func canonical(name string) string {
	b := []byte(strings.TrimSuffix(name, "."))
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c - 'A' + 'a'
		}
	}
	return string(b)
}
