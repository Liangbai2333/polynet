package dns

import (
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// ShortNames is the domain that the system puts behind a name without a dot:
// for "nas", it asks Polynet about "nas.polynet.internal"
// (docs/decisions.md ADR-036).
//
// Network names have no dot, so none is the same, and "internal" will never be
// a public top-level domain.
const ShortNames = "polynet.internal"

// neverShort are names that programs look up by themselves, whoever has a
// device with that name: localhost is this device, wpad tells every program
// which proxy to use, and the others install software as root.
var neverShort = map[string]bool{"localhost": true, "wpad": true, "munki": true, "puppet": true, "salt": true}

// shortName returns the part of name before ShortNames. ok is false if name is
// not in that domain.
func shortName(name string) (host string, ok bool) {
	if name == ShortNames {
		return "", true
	}
	return strings.CutSuffix(name, "."+ShortNames)
}

// shortOwner returns the first network that has a host called name, or nil.
//
// A network whose hosts are not known now keeps the names that it had.
// Otherwise, while the first network is away, a name would lead to another
// device in a later one.
func (t *Table) shortOwner(name string) *member {
	if name == "" || strings.Contains(name, ".") || neverShort[name] {
		return nil
	}
	for _, m := range t.nets {
		// It could not connect if one of its own devices, or one in another
		// network, seemed to be its server.
		if slices.Contains(m.servers, name) {
			return nil
		}
	}
	for _, m := range t.nets {
		if len(m.hosts[name]) > 0 || m.remembered[name] {
			return m
		}
	}
	return nil
}

// setShortNames finds the names for ShortNames.
func (t *Table) setShortNames(m *member) {
	add := func(name string, addrs []netip.Addr) {
		if slices.ContainsFunc(addrs, isIPv4) && t.shortOwner(canonical(name)) == m {
			if m.shortNames == nil {
				m.shortNames = make(map[string]bool)
			}
			m.shortNames[name] = true
		}
	}
	add(m.Status.Self.Name, m.Status.Self.Addrs)
	for _, p := range m.Status.Peers {
		add(p.Name, p.Addrs)
	}
}

// ShortNames returns the names of the hosts in the network with port p, this
// device included, that belong to it in ShortNames too, so that they lead there
// without the network's name. They are written as in its Status. It is nil if
// there are none. Callers must not modify it.
func (t *Table) ShortNames(p *router.Port) map[string]bool {
	if m := t.members[p]; m != nil {
		return m.shortNames
	}
	return nil
}

// short answers a question for the host that is called host in ShortNames.
//
// Whenever there is no address in an answer, whatever else it says, macOS goes
// on to ask about the name in the LAN's domain. So if the name is a network's,
// it always gets an address:
//
//   - If the host has none now, because its network is away for example, it is
//     one that leads nowhere.
//   - IPv6 is asked for separately, and what the LAN says to that would even
//     come first. The answer is the IPv4 address in its IPv6 form, which
//     getaddrinfo leaves out.
//   - There is no alias for the host's full name. The system would go on with
//     another question, about that name.
func (t *Table) short(q dnsmessage.Question, host string) answer {
	m := t.shortOwner(host)
	switch {
	case host == "":
		return answer{none: true}
	case m == nil:
		return answer{rcode: dnsmessage.RCodeNameError, none: true}
	case q.Type != dnsmessage.TypeA && q.Type != dnsmessage.TypeAAAA:
		return answer{}
	}
	addrs, _ := m.lookup(host)
	a := answer{addrs: addrs}
	for _, addr := range addrs {
		if addr.usable() {
			a.answers = append(a.answers, addressRecord(q, addr.Local.As4()))
		}
	}
	if len(a.answers) > 0 {
		return a
	}
	a.none = true
	nowhere, ok := t.snapshot.Nowhere()
	if !ok {
		a.rcode = dnsmessage.RCodeServerFailure
		return a
	}
	a.answers = append(a.answers, addressRecord(q, nowhere))
	return a
}

// addressRecord returns the record with addr that answers q, which asks for
// IPv4 or for IPv6 addresses.
func addressRecord(q dnsmessage.Question, addr [4]byte) dnsmessage.Resource {
	r := dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: maxTTL}}
	if q.Type == dnsmessage.TypeAAAA {
		r.Body = &dnsmessage.AAAAResource{AAAA: netip.AddrFrom4(addr).As16()}
	} else {
		r.Body = &dnsmessage.AResource{A: addr}
	}
	return r
}

// HostNames returns the names in s that have an IPv4 address, sorted and in the
// form that Tables use.
func HostNames(s network.Status) []string {
	var names []string
	add := func(name string, addrs4 bool) {
		if addrs4 && name != "" {
			names = append(names, canonical(name))
		}
	}
	add(s.Self.Name, slices.ContainsFunc(s.Self.Addrs, isIPv4))
	for _, p := range s.Peers {
		add(p.Name, slices.ContainsFunc(p.Addrs, isIPv4))
	}
	slices.Sort(names)
	return slices.Compact(names)
}
