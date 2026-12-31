package dns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

var (
	testLocal   = netip.MustParseAddr("198.19.0.1")
	testFakeips = netip.MustParsePrefix("198.19.0.0/18")
	quiet       = slog.New(slog.DiscardHandler)
)

// resolver is a network's resolver. It counts its calls.
type resolver struct {
	calls atomic.Int32
	f     func(ctx context.Context, query []byte) ([]byte, error)
}

func (r *resolver) QueryDNS(ctx context.Context, query []byte) ([]byte, error) {
	r.calls.Add(1)
	return r.f(ctx, query)
}

// respondWith returns a resolver that answers every query with what change
// makes of an empty reply to it.
func respondWith(change func(m *dnsmessage.Message)) *resolver {
	return &resolver{f: func(_ context.Context, query []byte) ([]byte, error) {
		var m dnsmessage.Message
		if err := m.Unpack(query); err != nil {
			return nil, err
		}
		m.Response = true
		change(&m)
		return m.Pack()
	}}
}

// respondRecords returns a resolver that answers every query with the same
// records.
func respondRecords(answers ...string) *resolver {
	return respondWith(func(m *dnsmessage.Message) { m.Answers = records(answers...) })
}

// failing returns a resolver without answers.
func failing() *resolver {
	return &resolver{f: func(context.Context, []byte) ([]byte, error) { return nil, errors.New("no answer") }}
}

// world has two connected networks. home comes first. Both have a peer
// called db with the address 100.64.0.1. corp has the domain example.com,
// except for home.example.com.
type world struct {
	home, corp Net
	others     []Net // after them, not in the snapshot

	// The addresses that the networks have in the snapshot.
	homeRanges, corpRanges []router.Range
}

func newWorld() *world {
	return &world{
		home: Net{
			Name: "home",
			Port: &router.Port{Name: "home"},
			Status: network.Status{
				State: network.Connected,
				Self:  network.Self{Name: "Laptop", Addrs: addrs("100.64.0.9", "fd7a::9")},
				Peers: []network.Peer{
					{ID: "1", Name: "db", Addrs: addrs("100.64.0.1", "fd7a::1"), Online: true},
					{ID: "2", Name: "nas", Addrs: addrs("100.64.0.2"), Routes: prefixes("10.0.5.0/24")},
				},
				DNSDomains: []string{"home-net.ts.net", "home.example.com"},
			},
			Resolver: failing(),
		},
		corp: Net{
			Name: "corp",
			Port: &router.Port{Name: "corp"},
			Status: network.Status{
				State: network.Connected,
				Self:  network.Self{Name: "laptop-1", Addrs: addrs("100.64.0.8")},
				Peers: []network.Peer{
					{ID: "1", Name: "DB", Addrs: addrs("fd7a::1", "100.64.0.1"), Routes: prefixes("10.0.0.0/16")},
					{ID: "2", Name: "db", Addrs: addrs("100.64.0.6")},
					{ID: "3", Name: "full", Addrs: addrs("100.64.0.5")},
					{ID: "4", Name: "laptop-1", Addrs: addrs("100.64.0.6")},
					{ID: "5", Name: "odd", Addrs: addrs("127.0.0.1", "203.0.113.7")},
					{ID: "6", Name: "six", Addrs: addrs("fd7a::6")},
					{ID: "7", Name: "two", Addrs: addrs("100.64.0.6", "100.64.0.7")},
				},
				DNSDomains: []string{"corp-net.ts.net", "example.com"},
			},
			Resolver: failing(),
		},
		homeRanges: []router.Range{
			same("100.64.0.1/32"), same("100.64.0.2/32"), same("10.0.5.0/24"),
		},
		corpRanges: []router.Range{
			{Remote: prefix("100.64.0.1/32"), Local: prefix("198.19.1.0/32")},
			{Remote: prefix("100.64.0.5/32")}, // no room for it
			same("100.64.0.6/32"),
			{Remote: prefix("100.64.0.7/32"), Local: prefix("198.19.1.1/32")},
			same("10.0.0.0/16"),
			{Remote: prefix("10.0.5.0/24"), Local: prefix("198.19.63.0/24")},
		},
	}
}

// clone returns a copy with the same ports, for a later state of the same
// networks.
func (w *world) clone() *world {
	c := *w
	c.home.Status.Peers, c.corp.Status.Peers = slices.Clone(w.home.Status.Peers), slices.Clone(w.corp.Status.Peers)
	c.homeRanges, c.corpRanges = slices.Clone(w.homeRanges), slices.Clone(w.corpRanges)
	return &c
}

func (w *world) snapshot() *router.Snapshot {
	t := router.Tables{Local: testLocal, Fakeips: testFakeips}
	for _, n := range []struct {
		Net
		ranges []router.Range
	}{{w.home, w.homeRanges}, {w.corp, w.corpRanges}} {
		// A network without an IPv4 address is not in it, as with
		// router.Compute.
		if i := slices.IndexFunc(n.Status.Self.Addrs, netip.Addr.Is4); i >= 0 {
			t.Members = append(t.Members, router.Member{Port: n.Port, Self: n.Status.Self.Addrs[i], Ranges: n.ranges})
		}
	}
	return router.NewSnapshot(t)
}

func (w *world) table() *Table {
	return NewTable(w.snapshot(), append([]Net{w.home, w.corp}, w.others...))
}

// disconnect puts n into another state. Its domains are what is remembered of
// it, as far as there is room for them.
func disconnect(n *Net, state network.State) {
	n.Remembered = n.Status.DNSDomains
	n.Status = network.Status{State: state}
}

// server returns a Server that answers from w's table.
func (w *world) server() *Server {
	s := NewServer(quiet)
	s.SetTable(w.table())
	return s
}

func same(p string) router.Range { return router.Range{Remote: prefix(p), Local: prefix(p)} }

func prefix(s string) netip.Prefix { return netip.MustParsePrefix(s) }

func prefixes(s ...string) (ps []netip.Prefix) {
	for _, s := range s {
		ps = append(ps, prefix(s))
	}
	return ps
}

func addrs(s ...string) (as []netip.Addr) {
	for _, s := range s {
		as = append(as, netip.MustParseAddr(s))
	}
	return as
}

// The types that the tests use, by the name in a record.
var types = map[string]dnsmessage.Type{
	"A": dnsmessage.TypeA, "AAAA": dnsmessage.TypeAAAA, "CNAME": dnsmessage.TypeCNAME, "MX": dnsmessage.TypeMX,
	"NS": dnsmessage.TypeNS, "PTR": dnsmessage.TypePTR, "SOA": dnsmessage.TypeSOA, "SRV": dnsmessage.TypeSRV,
	"TXT": dnsmessage.TypeTXT, "HTTPS": dnsmessage.TypeHTTPS, "SVCB": dnsmessage.TypeSVCB, "OPT": dnsmessage.TypeOPT,
	"MD": 3, "MF": 4, "MB": 7, "MG": 8, "MR": 9, "WKS": 11, "MINFO": 14, "A6": 38, "DNAME": 39, "DS": 43, "RRSIG": 46, "NSEC": 47, "DNSKEY": 48, "NSEC3": 50, "NSEC3PARAM": 51, "CDS": 59, "CDNSKEY": 60,
	"CAA": 257, "AXFR": dnsmessage.TypeAXFR, "ANY": dnsmessage.TypeALL,
}

func typeName(t dnsmessage.Type) string {
	for name, typ := range types {
		if t == typ {
			return name
		}
	}
	return t.String()
}

// record parses a record like "db.home 5 A 100.64.0.1". Names have no
// trailing dot, so the root is "". SOA has only its MinTTL; types without a case here have any
// text. A type like "CH/A" is one of another class.
func record(s string) dnsmessage.Resource {
	f := strings.Split(s, " ")
	ttl, err := strconv.ParseUint(f[1], 10, 32)
	if err != nil {
		panic(err)
	}
	h := dnsmessage.ResourceHeader{Name: fqdn(f[0]), Class: dnsmessage.ClassINET, TTL: uint32(ttl)}
	typ, chaos := strings.CutPrefix(f[2], "CH/")
	if chaos {
		h.Class = dnsmessage.ClassCHAOS
	}
	data := f[3]
	var b dnsmessage.ResourceBody
	switch typ {
	case "A":
		b = &dnsmessage.AResource{A: netip.MustParseAddr(data).As4()}
	case "AAAA":
		b = &dnsmessage.AAAAResource{AAAA: netip.MustParseAddr(data).As16()}
	case "CNAME":
		b = &dnsmessage.CNAMEResource{CNAME: fqdn(data)}
	case "NS":
		b = &dnsmessage.NSResource{NS: fqdn(data)}
	case "PTR":
		b = &dnsmessage.PTRResource{PTR: fqdn(data)}
	case "MX":
		b = &dnsmessage.MXResource{Pref: 10, MX: fqdn(data)}
	case "SRV":
		b = &dnsmessage.SRVResource{Port: 22, Target: fqdn(data)}
	case "TXT":
		b = &dnsmessage.TXTResource{TXT: []string{data}}
	case "SOA":
		min, err := strconv.ParseUint(data, 10, 32)
		if err != nil {
			panic(err)
		}
		b = &dnsmessage.SOAResource{NS: fqdn("ns.invalid"), MBox: fqdn("root.invalid"), Serial: 7, Refresh: 3600, MinTTL: uint32(min)}
	case "HTTPS":
		b = &dnsmessage.HTTPSResource{SVCBResource: dnsmessage.SVCBResource{Priority: 1, Target: fqdn(data)}}
	case "SVCB":
		b = &dnsmessage.SVCBResource{Priority: 1, Target: fqdn(data)}
	case "OPT":
		b = &dnsmessage.OPTResource{}
	default:
		t, ok := types[typ]
		if !ok {
			panic("no such type: " + typ)
		}
		b = &dnsmessage.UnknownResource{Type: t, Data: []byte(data)}
	}
	return dnsmessage.Resource{Header: h, Body: b}
}

func records(s ...string) (rs []dnsmessage.Resource) {
	for _, s := range s {
		rs = append(rs, record(s))
	}
	return rs
}

// show is the opposite of record.
func show(r dnsmessage.Resource) string {
	var data string
	switch b := r.Body.(type) {
	case *dnsmessage.AResource:
		data = netip.AddrFrom4(b.A).String()
	case *dnsmessage.AAAAResource:
		data = netip.AddrFrom16(b.AAAA).String()
	case *dnsmessage.CNAMEResource:
		data = plain(b.CNAME)
	case *dnsmessage.NSResource:
		data = plain(b.NS)
	case *dnsmessage.PTRResource:
		data = plain(b.PTR)
	case *dnsmessage.MXResource:
		data = plain(b.MX)
	case *dnsmessage.SRVResource:
		data = plain(b.Target)
	case *dnsmessage.TXTResource:
		data = strings.Join(b.TXT, " ")
	case *dnsmessage.SOAResource:
		data = strconv.Itoa(int(b.MinTTL))
	case *dnsmessage.UnknownResource:
		data = string(b.Data)
	default:
		data = r.Body.GoString()
	}
	return fmt.Sprintf("%s %d %s %s", plain(r.Header.Name), r.Header.TTL, typeName(r.Header.Type), data)
}

func showAll(rs []dnsmessage.Resource) []string {
	var s []string
	for _, r := range rs {
		s = append(s, show(r))
	}
	return s
}

func fqdn(s string) dnsmessage.Name { return dnsmessage.MustNewName(s + ".") }

func plain(n dnsmessage.Name) string { return strings.TrimSuffix(n.String(), ".") }

func question(name string, typ string) dnsmessage.Question {
	t, ok := types[typ]
	if !ok {
		panic("no such type: " + typ)
	}
	return dnsmessage.Question{Name: fqdn(name), Type: t, Class: dnsmessage.ClassINET}
}

// newQuery returns a query as a stub resolver sends it.
func newQuery(name, typ string, change ...func(*dnsmessage.Message)) []byte {
	m := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: 4242, RecursionDesired: true},
		Questions: []dnsmessage.Question{question(name, typ)},
	}
	for _, f := range change {
		f(&m)
	}
	return pack(m)
}

// edns adds an OPT record to a query.
func edns(size int, dnssecOK bool) func(*dnsmessage.Message) {
	return func(m *dnsmessage.Message) {
		opt := dnsmessage.Resource{Body: &dnsmessage.OPTResource{Options: []dnsmessage.Option{{Code: 10, Data: []byte("a cookie")}}}}
		opt.Header.SetEDNS0(size, dnsmessage.RCodeSuccess, dnssecOK)
		m.Additionals = append(m.Additionals, opt)
	}
}

func pack(m dnsmessage.Message) []byte {
	raw, err := m.Pack()
	if err != nil {
		panic(err)
	}
	return raw
}

// unpack parses a response and checks what is true for all of them.
func unpack(t testing.TB, query, resp []byte) dnsmessage.Message {
	t.Helper()
	var m dnsmessage.Message
	if err := m.Unpack(resp); err != nil {
		t.Fatalf("the response cannot be parsed: %v", err)
	}
	var q dnsmessage.Parser
	h, err := q.Start(query)
	if err != nil {
		t.Fatalf("a response to %x", query)
	}
	if m.ID != h.ID || !m.Response || m.OpCode != h.OpCode || m.RecursionDesired != h.RecursionDesired ||
		!m.RecursionAvailable || m.Authoritative || m.AuthenticData || m.CheckingDisabled {
		t.Errorf("response header %v to a query with %v", m.Header.GoString(), h.GoString())
	}
	if qs, err := q.AllQuestions(); err == nil && len(qs) == 1 && !slices.Equal(m.Questions, qs) {
		t.Errorf("response with questions %v to a query with %v", m.Questions, qs)
	}
	return m
}

// exchange sends a query for name through s without sockets, over TCP.
func exchange(t testing.TB, s *Server, name, typ string) dnsmessage.Message {
	t.Helper()
	q := newQuery(name, typ)
	return unpack(t, q, s.respond(t.Context(), q, false, new(atomic.Int32)))
}

// checkLookup checks that Lookup agrees with m, the response to a question for
// name's addresses.
func checkLookup(t testing.TB, table *Table, name string, m dnsmessage.Message) {
	t.Helper()
	from, addrs, err := table.Lookup(t.Context(), name)
	compareLookup(t, table, name, m, from, addrs, err)
}

// compareLookup is checkLookup for what Lookup has returned.
func compareLookup(t testing.TB, table *Table, name string, m dnsmessage.Message, from *router.Port, addrs []Address, err error) {
	t.Helper()
	owner := ""
	if from != nil {
		owner = from.Name
	}
	want := table.Owner(canonical(name))
	if slices.ContainsFunc(table.nets, func(n *member) bool { return n.Name == want && n.Port == nil }) {
		want = ""
	}
	if owner != want {
		t.Errorf("Lookup(%q) is from %q, want %q", name, owner, want)
	}
	if known := m.RCode == dnsmessage.RCodeSuccess || m.RCode == dnsmessage.RCodeNameError; from != nil && known != (err == nil) {
		t.Errorf("Lookup(%q): error %v, but the response is %v", name, err, m.RCode)
	}
	var got []string
	for _, a := range addrs {
		if a.Local.IsValid() {
			got = append(got, a.Local.String())
		}
	}
	var given []string
	if m.RCode == dnsmessage.RCodeSuccess {
		given = addresses(m)
	}
	if !slices.Equal(got, given) {
		t.Errorf("Lookup(%q) = %v, but the response has %v", name, addrs, given)
	}
}

// addresses returns the addresses in m's answers.
func addresses(m dnsmessage.Message) []string {
	var as []string
	for _, r := range m.Answers {
		if a, ok := r.Body.(*dnsmessage.AResource); ok {
			as = append(as, netip.AddrFrom4(a.A).String())
		}
	}
	return as
}
