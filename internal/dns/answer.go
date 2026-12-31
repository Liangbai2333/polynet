package dns

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/router"
)

// maxTTL is the longest time that clients may keep an answer, in seconds. An
// address in an old answer may lead to a device in another network by now.
const maxTTL = 5

// answer is what a Table says to a question.
type answer struct {
	rcode       dnsmessage.RCode
	truncated   bool // as the network's resolver got it
	answers     []dnsmessage.Resource
	authorities []dnsmessage.Resource

	// What the system may remember; see memory.
	from  *router.Port // the network whose resolver answered, if any
	none  bool         // there is no record of the type that was asked for
	addrs []Address    // the name's addresses, also those that cannot be used
}

// reply is what a network's resolver said to a question.
type reply struct {
	from *member             // when it was asked
	msg  *dnsmessage.Message // nil if there was no usable reply
}

// answer answers q. If that takes a reply from a network's resolver other
// than r, or a newer one, it returns the network to ask instead.
func (t *Table) answer(q dnsmessage.Question, r reply) (a answer, ask *member) {
	name := canonical(q.Name.String())
	z, sub, ok := t.zone(name)
	host, short := shortName(name)
	switch {
	case q.Class != dnsmessage.ClassINET:
		return answer{rcode: dnsmessage.RCodeRefused}, nil
	case name == "_dns.resolver.arpa":
		// macOS asks every DNS server whether it also speaks an encrypted
		// protocol (RFC 9462).
		return answer{rcode: dnsmessage.RCodeNameError}, nil
	case short:
		return t.short(q, host), nil
	case !ok:
		return answer{rcode: dnsmessage.RCodeRefused}, nil
	case strings.HasPrefix(name, "lb._dns-sd._udp."):
		// macOS asks this about every domain that it has a DNS server for,
		// to find services (RFC 6763). It should not have to wait for a
		// network's resolver.
		return answer{rcode: dnsmessage.RCodeNameError}, nil
	case z.held:
		return answer{rcode: dnsmessage.RCodeServerFailure, none: true}, nil
	case z.alias:
		return z.host(q, sub), nil
	case withheld(q.Type):
		return answer{}, nil
	case r.from == nil || r.from.Port != z.Port:
		return answer{}, z.member
	}
	a = t.rewrite(z.member, q, name, r.msg)
	if r.from != z.member && compare(r.from.Status, z.Status).outdates(a.none) {
		return answer{}, z.member
	}
	return a, nil
}

// host answers a question for the host called name.
func (m *member) host(q dnsmessage.Question, name string) answer {
	addrs, rcode := m.lookup(name)
	a := answer{rcode: rcode, none: !slices.ContainsFunc(addrs, Address.usable)}
	if q.Type != dnsmessage.TypeA {
		return a
	}
	a.addrs = addrs
	for _, addr := range addrs {
		if addr.usable() {
			a.answers = append(a.answers, addressRecord(q, addr.Local.As4()))
		}
	}
	return a
}

// rewrite turns the reply of m's resolver to q, a question for name, into an
// answer that is right on this device. The reply may contain anything. A nil
// one means that there was none.
func (t *Table) rewrite(m *member, q dnsmessage.Question, name string, msg *dnsmessage.Message) answer {
	if msg == nil {
		return answer{rcode: dnsmessage.RCodeServerFailure, from: m.Port, none: true}
	}
	a := answer{rcode: msg.RCode, truncated: msg.Truncated, from: m.Port}

	// Follow the aliases from name, and take only the records found on the
	// way: the system might also use others, for names that this network has
	// no say in.
	records := make(map[string][]dnsmessage.Resource)
	for _, r := range msg.Answers {
		if r.Header.Class == dnsmessage.ClassINET {
			owner := canonical(r.Header.Name.String())
			records[owner] = append(records[owner], r)
		}
	}
	zones := make(map[string]bool) // the names on the way and all above them
	found := false
	for at, more := name, true; more; {
		for z := at; !zones[z]; _, z, _ = strings.Cut(z, ".") {
			zones[z] = true
		}
		rs := records[at]
		delete(records, at) // ends loops
		more = false
		for _, r := range rs {
			if b, ok := r.Body.(*dnsmessage.CNAMEResource); ok {
				if at = canonical(b.CNAME.String()); t.foreign(m, at) {
					// The system would go on to ask Polynet for that name
					// and end up in the other network.
					more = false
					break
				}
				more = true
			}
			if b, ok := r.Body.(*dnsmessage.AResource); ok {
				if len(a.addrs) == maxAddrs {
					continue
				}
				addr := netip.AddrFrom4(b.A)
				a.addrs = append(a.addrs, Address{addr, t.local(m.Port, addr)})
			}
			if r, ok := t.record(m, r); ok {
				a.answers = append(a.answers, r)
				found = found || r.Header.Type == q.Type
			}
		}
	}
	a.none = !found || a.rcode != dnsmessage.RCodeSuccess

	for _, r := range msg.Authorities {
		// Only these two belong here, apart from DNSSEC, and only for a zone
		// that one of the names is in.
		owner := canonical(r.Header.Name.String())
		if r.Header.Type != dnsmessage.TypeSOA && r.Header.Type != dnsmessage.TypeNS ||
			!zones[owner] || t.foreign(m, owner) {
			continue
		}
		if r, ok := t.record(m, r); ok {
			a.authorities = append(a.authorities, r)
		}
	}
	return a
}

// record rewrites one record of a reply from m's resolver. It reports false
// if the record must be left out.
func (t *Table) record(m *member, r dnsmessage.Resource) (dnsmessage.Resource, bool) {
	if r.Header.Class != dnsmessage.ClassINET || withheld(r.Header.Type) {
		return r, false
	}
	r.Header.TTL = min(r.Header.TTL, maxTTL)
	var target dnsmessage.Name // that programs go on to ask for, as with an alias
	// The reply may be rewritten again for another table, so leave it as it is.
	switch b := r.Body.(type) {
	case *dnsmessage.AResource:
		local := t.local(m.Port, netip.AddrFrom4(b.A))
		if !local.IsValid() {
			return r, false
		}
		r.Body = &dnsmessage.AResource{A: local.As4()}
	case *dnsmessage.SOAResource:
		soa := *b
		soa.MinTTL = min(soa.MinTTL, maxTTL)
		r.Body = &soa
	case *dnsmessage.SRVResource:
		target = b.Target
	case *dnsmessage.MXResource:
		target = b.MX
	case *dnsmessage.NSResource:
		target = b.NS
	case *dnsmessage.PTRResource:
		target = b.PTR
	}
	return r, !t.foreign(m, canonical(target.String()))
}

// local returns what stands on this device for addr in an answer from p's
// network, or the zero Addr if it must not be used.
func (t *Table) local(p *router.Port, addr netip.Addr) netip.Addr {
	if local, ok := t.snapshot.Answer(p, addr); ok {
		return local
	}
	return netip.Addr{}
}

// withheld reports whether records of type t never appear in answers.
// Questions for them get an empty answer without asking the network.
func withheld(t dnsmessage.Type) bool {
	switch t {
	case dnsmessage.TypeAAAA, dnsmessage.TypeSVCB, dnsmessage.TypeHTTPS:
		// They contain addresses that rewriting does not cover.
		return true
	case 43, 46, 47, 48, 50, 51, 59, 60:
		// DNSSEC: DS, RRSIG, NSEC, DNSKEY, NSEC3, NSEC3PARAM, CDS, CDNSKEY.
		// Signatures do not match rewritten records.
		return true
	case 3, 4, 7, 8, 9, dnsmessage.TypeMINFO:
		// MD, MF, MB, MG, MR and MINFO are obsolete. The names in them may
		// be compressed, and dnsmessage would copy them without noticing.
		return true
	case dnsmessage.TypeWKS, 38, 39:
		// WKS, A6 and DNAME. The first two are obsolete and contain
		// addresses. A resolver sends an alias along with a DNAME.
		return true
	}
	// Not records, but parts of the protocol, and questions like ANY and
	// AXFR (RFC 6895).
	return t == dnsmessage.TypeOPT || 128 <= t && t <= 255
}

// ask asks m's resolver q.
func (m *member) ask(ctx context.Context, id uint16, q dnsmessage.Question) (*dnsmessage.Message, error) {
	query := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{q},
	}
	raw, err := query.Pack()
	if err != nil {
		return nil, err
	}
	if raw, err = m.Resolver.QueryDNS(ctx, raw); err != nil {
		return nil, err
	}
	return parseReply(raw, id, q)
}

// parseReply parses a resolver's reply to q and checks that it is one.
func parseReply(raw []byte, id uint16, q dnsmessage.Question) (*dnsmessage.Message, error) {
	var m dnsmessage.Message
	if err := m.Unpack(raw); err != nil {
		return nil, err
	}
	if !m.Response || m.OpCode != 0 || m.ID != id {
		return nil, errors.New("not a reply to this query")
	}
	if len(m.Questions) != 1 || m.Questions[0].Type != q.Type || m.Questions[0].Class != q.Class ||
		canonical(m.Questions[0].Name.String()) != canonical(q.Name.String()) {
		return nil, errors.New("a reply to another question")
	}
	for _, rs := range [][]dnsmessage.Resource{m.Answers, m.Authorities} {
		for _, r := range rs {
			// dnsmessage does not check this.
			if r.Header.Type == dnsmessage.TypeA && r.Header.Length != 4 {
				return nil, errors.New("an address with a wrong length")
			}
		}
	}
	return &m, nil
}
