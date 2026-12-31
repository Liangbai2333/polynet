package dns

import (
	"bytes"
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// checkAnswer checks what must be true for every answer to a question that
// from answers, whatever its resolver said. from is nil if nobody can answer.
func checkAnswer(t *testing.T, table *Table, from *router.Port, m dnsmessage.Message) {
	t.Helper()
	for _, r := range m.Additionals {
		if r.Header.Type != dnsmessage.TypeOPT {
			t.Errorf("an additional record: %s", show(r))
		}
	}
	records := append(slices.Clip(m.Answers), m.Authorities...)
	if from == nil {
		if len(records) > 0 {
			t.Errorf("an answer from nobody: %q", showAll(records))
		}
		return
	}
	for _, r := range records {
		if r.Header.TTL > 5 {
			t.Errorf("TTL too long: %s", show(r))
		}
		names := []dnsmessage.Name{r.Header.Name}
		switch b := r.Body.(type) {
		case *dnsmessage.AResource:
			checkAddress(t, table.snapshot, from, b.A)
		case *dnsmessage.CNAMEResource:
			names = append(names, b.CNAME)
		case *dnsmessage.SRVResource:
			names = append(names, b.Target)
		case *dnsmessage.MXResource:
			names = append(names, b.MX)
		case *dnsmessage.NSResource:
			names = append(names, b.NS)
		case *dnsmessage.PTRResource:
			names = append(names, b.PTR)
		case *dnsmessage.SOAResource:
			if b.MinTTL > 5 {
				t.Errorf("negative TTL too long: %s", show(r))
			}
		}
		if slices.Contains([]string{
			"AAAA", "HTTPS", "SVCB", "OPT", "MD", "MF", "MB", "MG", "MR", "MINFO", "WKS", "A6", "DNAME",
			"DS", "RRSIG", "NSEC", "DNSKEY", "NSEC3", "NSEC3PARAM", "CDS", "CDNSKEY",
		}, typeName(r.Header.Type)) {
			t.Errorf("a record that must be left out: %s", show(r))
		}
		for _, n := range names {
			if owner := table.Owner(canonical(n.String())); owner != "" && owner != from.Name {
				t.Errorf("an answer from %s about a name in %s: %s", from.Name, owner, show(r))
			}
		}
	}
	if n := len(addresses(m)); n > 64 {
		t.Errorf("%d addresses", n)
	}

	// Every record is about the name, or about one that it is an alias of.
	about := []string{canonical(m.Questions[0].Name.String())}
	for _, r := range m.Answers {
		if !slices.Contains(about, canonical(r.Header.Name.String())) {
			t.Errorf("a record that nobody asked for: %s", show(r))
		}
		if b, ok := r.Body.(*dnsmessage.CNAMEResource); ok {
			about = append(about, canonical(b.CNAME.String()))
		}
	}
	for _, r := range m.Authorities {
		zone := canonical(r.Header.Name.String())
		if !slices.ContainsFunc(about, func(n string) bool { return n == zone || zone == "" || strings.HasSuffix(n, "."+zone) }) {
			t.Errorf("an authority that nobody asked for: %s", show(r))
		}
	}
}

// checkAddress checks where packets to a, an address in an answer from the
// network of from, go.
func checkAddress(t *testing.T, s *router.Snapshot, from *router.Port, a [4]byte) {
	t.Helper()
	ip := netip.AddrFrom4(a)
	if target, ok := s.Target(a); ok {
		if target.Port != from {
			t.Errorf("%s from %s leads to %s", ip, from.Name, target.Port.Name)
		}
	} else if testFakeips.Contains(ip) && a != s.Local() {
		t.Errorf("%s from %s is a fake IP that leads nowhere", ip, from.Name)
	}
}

// FuzzQuery sends any bytes as a query.
func FuzzQuery(f *testing.F) {
	for _, q := range [][]byte{
		nil,
		newQuery("db.home", "A"),
		newQuery("db.corp", "AAAA", edns(1232, true)),
		newQuery("x.corp.example.com", "A", edns(4096, false)),
		newQuery("X.home.example.com", "TXT", func(m *dnsmessage.Message) { m.Additionals = records("a.home 5 TXT x") }),
		newQuery("lb._dns-sd._udp.home", "PTR"),
		newQuery("db.lab", "A"),
		newQuery("www.lab.example.com", "A"),
		newQuery("db.home", "SOA", func(m *dnsmessage.Message) { m.OpCode = 4 }),
		newQuery("db.home", "A", func(m *dnsmessage.Message) { m.Response = true }),
	} {
		f.Add(q)
		if len(q) > 13 {
			f.Add(q[:len(q)-1])
			f.Add(q[:13])
		}
	}
	w := newWorld()
	reply := func(m *dnsmessage.Message) {
		m.Answers = records("x 60 A 100.64.0.1", "x 60 A 100.64.0.2", "x 60 TXT text", "x 60 CNAME db.home")
		for i := range m.Answers {
			m.Answers[i].Header.Name = m.Questions[0].Name
		}
	}
	w.home.Resolver, w.corp.Resolver = respondWith(reply), respondWith(reply)
	lab := Net{Name: "lab", Remembered: []string{"lab.example.com"}}
	s := NewServer(quiet)
	s.SetTable(NewTable(w.snapshot(), []Net{lab, w.home, w.corp}))
	f.Fuzz(func(t *testing.T, raw []byte) {
		for _, udp := range []bool{true, false} {
			resp := s.respond(t.Context(), bytes.Clone(raw), udp, new(atomic.Int32))
			var p dnsmessage.Parser
			h, err := p.Start(raw)
			if ignore := err != nil || h.Response; ignore || resp == nil {
				if !ignore || resp != nil {
					t.Fatalf("query %x: response %x", raw, resp)
				}
				continue
			}
			m := unpack(t, raw, resp)
			if udp && len(resp) > 1232 {
				t.Errorf("%d bytes over UDP", len(resp))
			}
			if len(m.Questions) == 0 {
				if m.RCode == dnsmessage.RCodeSuccess || len(m.Answers) > 0 {
					t.Errorf("an answer without a question: %s", m.GoString())
				}
				continue
			}
			var from *router.Port
			switch s.table.Owner(canonical(m.Questions[0].Name.String())) {
			case "home":
				from = w.home.Port
			case "corp":
				from = w.corp.Port
			}
			checkAnswer(t, s.table, from, m)
		}
	})
}

// FuzzReply lets corp's resolver reply with any bytes. The flag says to make
// the start of the reply right, because hardly anything gets further than
// the checks otherwise.
func FuzzReply(f *testing.F) {
	const name = "x.corp.example.com"
	query := newQuery(name, "A")
	var many []string
	for i := range 70 {
		many = append(many, fmt.Sprintf("%s 60 A 203.0.113.%d", name, i))
	}
	for _, answers := range [][]string{
		nil,
		{name + " 60 A 100.64.0.1", name + " 60 A 100.64.0.2", name + " 60 A 198.19.1.0", name + " 60 A 198.19.7.7"},
		{name + " 60 CNAME db.home", "db.home 60 A 100.64.0.1"},
		{name + " 60 CNAME y.corp", "y.corp 60 CNAME " + name},
		{name + " 60 AAAA fd7a::1", name + " 60 HTTPS db.home", name + " 60 SVCB db.home", name + " 60 OPT x"},
		{name + " 60 TXT a", name + " 60 MX db.home", name + " 60 SRV db.home", name + " 60 NS db.home", name + " 60 CAA x"},
		{name + " 60 PTR db.home", name + " 60 DNAME home", name + " 60 A6 x", name + " 60 WKS x"},
		{name + " 60 A 203.0.113.5", "www.bank.test 60 A 203.0.113.6"},
		{name + " 60 CNAME cdn.example.org", "cdn.example.org 60 A 203.0.113.5", "www.example.org 60 A 203.0.113.6"},
		{name + " 60 CH/CNAME cdn.example.org", "cdn.example.org 60 A 203.0.113.5"},
		many,
	} {
		raw, _ := respondWith(func(m *dnsmessage.Message) {
			m.Answers = records(answers...)
			m.Authorities = records("corp.example.com 60 SOA 60", "home 60 NS db.home", name+" 60 CNAME db.home",
				"www.bank.test 60 SOA 60", "corp.example.com 60 NS db.home")
			m.Additionals = records("db.home 60 A 100.64.0.1")
		}).f(f.Context(), query)
		f.Add(raw, false)
		start := append([]byte{raw[7], raw[9], raw[11]}, raw[len(query):]...)
		f.Add(start, true)
		f.Add(start[:len(start)-1], true)
	}
	w := newWorld()
	var reply []byte
	var id [2]byte // of the last query
	w.corp.Resolver = &resolver{f: func(_ context.Context, q []byte) ([]byte, error) {
		copy(id[:], q)
		r := bytes.Clone(reply)
		if bytes.HasPrefix(r, query[:2]) {
			copy(r, id[:])
		}
		return r, nil
	}}
	s := w.server()
	f.Fuzz(func(t *testing.T, data []byte, start bool) {
		reply = bytes.Clone(data)
		if start {
			// The question. The data starts with the numbers of records.
			reply = append(bytes.Clone(query), data...)
			reply[2] |= 0x80
			if len(data) > 2 {
				reply[7], reply[9], reply[11] = data[0]%8, data[1]%8, data[2]%4
				reply = append(reply[:len(query)], data[3:]...)
			}
		}
		for _, udp := range []bool{true, false} {
			m := unpack(t, query, s.respond(t.Context(), query, udp, new(atomic.Int32)))
			if m.Questions[0] != question(name, "A") {
				t.Errorf("question %v", m.Questions)
			}
			checkAnswer(t, s.table, w.corp.Port, m)
		}

		// Ask with the ID that Lookup picked, because names in the reply may
		// refer to any part of it, even to the ID.
		from, addrs, err := s.table.Lookup(t.Context(), name)
		q := bytes.Clone(query)
		copy(q, id[:])
		m := unpack(t, q, s.respond(t.Context(), q, false, new(atomic.Int32)))
		compareLookup(t, s.table, name, m, from, addrs, err)
	})
}

// FuzzAddresses has two networks with any subnets, and lets both resolvers
// reply with any addresses. It works on addresses rather than on messages,
// so it tries far more of them than FuzzReply.
func FuzzAddresses(f *testing.F) {
	// Each network has 2 ranges of 6 bytes: address, length, how to map it.
	ranges := []byte{
		10, 0, 5, 0, 24, 0, 100, 64, 0, 1, 32, 0,
		10, 0, 0, 0, 16, 0, 100, 64, 0, 1, 32, 1,
	}
	f.Add(append(bytes.Clone(ranges), 100, 64, 0, 1, 10, 0, 5, 9, 10, 0, 4, 9, 198, 19, 0, 1, 198, 19, 16, 0, 198, 19, 40, 1, 8, 8, 8, 8))
	f.Add(append(bytes.Clone(ranges), 100, 64, 0, 8, 100, 64, 0, 9))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < len(ranges) {
			return
		}
		w := newWorld()
		w.homeRanges, w.corpRanges = nil, nil

		// Snapshots give every address of a network one address here, and
		// no two the same one. So corp's ranges that are also in home, or
		// parts of them, are somewhere else or cannot be reached.
		blocks := 0
		add := func(out *[]router.Range, remote netip.Prefix, how byte) {
			for _, r := range *out {
				if r.Remote == remote {
					return
				}
			}
			r := router.Range{Remote: remote}
			switch {
			case how%3 == 0:
				r.Local = remote
			case how%3 == 1 && remote.Bits() >= 21:
				blocks++
				r.Local = netip.PrefixFrom(netip.AddrFrom4([4]byte{198, 19, byte(8 * blocks), 0}), remote.Bits())
			}
			*out = append(*out, r)
		}
		for i := range 4 {
			d := data[6*i : 6*i+6]
			remote := netip.PrefixFrom(netip.AddrFrom4([4]byte(d)), 8+int(d[4])%25).Masked()
			how := d[5]
			if remote.Overlaps(testFakeips) {
				continue
			}
			if i < 2 {
				add(&w.homeRanges, remote, how)
				continue
			}
			for _, h := range w.homeRanges {
				if h.Local != h.Remote || !h.Remote.Overlaps(remote) {
					continue
				}
				if h.Remote.Bits() > remote.Bits() {
					add(&w.corpRanges, h.Remote, 1+how%2)
				} else {
					how = 1 + how%2
				}
			}
			add(&w.corpRanges, remote, how)
		}

		var as []dnsmessage.Resource
		owner := "x.home.example.com 60 A "
		for b := data[len(ranges):]; len(b) >= 4; b = b[4:] {
			as = append(as, record(owner+netip.AddrFrom4([4]byte(b)).String()))
		}
		// Addresses that only mean something on this device, too.
		for _, r := range append(w.homeRanges, w.corpRanges...) {
			if r.Local.IsValid() {
				as = append(as, record(owner+r.Local.Addr().String()))
			}
		}
		reply := func(m *dnsmessage.Message) {
			for _, a := range as {
				a.Header.Name = m.Questions[0].Name
				m.Answers = append(m.Answers, a)
			}
		}
		w.home.Resolver, w.corp.Resolver = respondWith(reply), respondWith(reply)
		s := w.server()
		for name, port := range map[string]*router.Port{
			"x.home.example.com": w.home.Port, "x.corp.example.com": w.corp.Port,
			"db.home": w.home.Port, "db.corp": w.corp.Port, "odd.corp": w.corp.Port,
		} {
			m := exchange(t, s, name, "A")
			checkAnswer(t, s.table, port, m)
			checkLookup(t, s.table, name, m)
		}
	})
}

// FuzzLookup looks up any text that a user may type, and compares the result
// with the answer to a query for the same name, if there can be one.
func FuzzLookup(f *testing.F) {
	for _, name := range []string{
		"", ".", "..", "db.home", "DB.Home.", "db.home..", ".home", "a..home", "db..home", "two.corp", "full.corp", "home",
		"x.corp.example.com", "lb._dns-sd._udp.home", "example.org", "100.64.0.1", "db home.home", "\x00.home", "\xff\xfe.home",
		"\u212aas.home", "数据库.home", strings.Repeat("a", 64) + ".home", strings.Repeat("a.", 124) + "home", strings.Repeat("a.", 200) + "home",
	} {
		f.Add(name)
	}
	w := newWorld()
	reply := func(m *dnsmessage.Message) {
		m.Answers = records("x 60 A 100.64.0.1", "x 60 A 100.64.0.2", "x 60 A 203.0.113.5")
		for i := range m.Answers {
			m.Answers[i].Header.Name = m.Questions[0].Name
		}
	}
	w.home.Resolver, w.corp.Resolver = respondWith(reply), respondWith(reply)
	s := w.server()
	f.Fuzz(func(t *testing.T, name string) {
		q := dnsmessage.Message{Questions: []dnsmessage.Question{{Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}}}
		var raw []byte
		var err error
		if q.Questions[0].Name, err = dnsmessage.NewName(strings.TrimSuffix(name, ".") + "."); err == nil {
			raw, err = q.Pack()
		}
		if err != nil {
			if from, addrs, err := s.table.Lookup(t.Context(), name); from != nil || addrs != nil || err != nil {
				t.Errorf("Lookup(%q) = %v, %v, %v; want nothing", name, from, addrs, err)
			}
			return
		}
		checkLookup(t, s.table, name, unpack(t, raw, s.respond(t.Context(), raw, false, new(atomic.Int32))))
	})
}

// FuzzDisconnect has up to four networks with any domains and servers, and
// takes one of them from connected to not connected, or away from the
// snapshot. No name may go from one network to another because of that.
func FuzzDisconnect(f *testing.F) {
	// The domains are made of the names of the networks, too, so that all
	// kinds of conflicts are likely. There are 84 of them.
	labels := []string{"a", "b", "c", "d"}
	domain := func(b byte) string {
		d := labels[b&3]
		for range b >> 6 & 3 % 3 {
			b >>= 2
			d = labels[b&3] + "." + d
		}
		return d
	}
	var names []string
	for b := range 256 {
		d := domain(byte(b))
		names = append(names, d, "x."+d)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	// check checks who has which domains in table.
	check := func(t *testing.T, table *Table, nets []Net) {
		t.Helper()
		for d, z := range table.zones {
			if z.alias {
				continue
			}
			for _, n := range nets {
				if n.Name == z.Name && !z.held && !slices.ContainsFunc(n.Status.Self.Addrs, netip.Addr.Is4) {
					t.Errorf("the system gets %s of %s, which cannot answer", d, n.Name)
				}
				for _, h := range n.Hosts {
					if n.Name != z.Name && (h == d || strings.HasSuffix(h, "."+d)) {
						t.Errorf("%s has %s, but %s needs %s", z.Name, d, n.Name, h)
					}
				}
			}
		}
	}

	// The first byte says which network changes. Each network has a byte with
	// its state, one with the numbers of its domains and servers, and those.
	f.Add([]byte{0, 0, 0x03, 0x00, 0x44, 0x89, 0, 0x03, 0x00, 0x44, 0x89})
	f.Add([]byte{0, 0, 0x02, 0x49, 0x8e, 0, 0x13, 0x02, 0x49, 0x02, 0x8e})
	f.Add([]byte{1, 1, 0x02, 0x03, 0x42, 0, 0x12, 0x42, 0x81, 0x07, 0, 0x01, 0x42, 4, 0x01, 0x03})
	f.Add([]byte{0, 8, 0x04, 0x46, 0x47, 0x4b, 0x4f, 0, 0x04, 0x46, 0x47, 0x4b, 0x4f})
	f.Add([]byte{0, 16, 0x04, 0x46, 0x47, 0x4b, 0x4f, 0, 0x04, 0x46, 0x47, 0x4b, 0x4f})
	f.Add([]byte{0, 3, 0x03, 0x00, 0x44, 0x89, 5, 0x02, 0x46, 0x47, 0, 0x04, 0x44, 0x89, 0x46, 0x4b})
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 {
			return
		}
		which := int(data[0])
		data = data[1:]
		take := func(n int) []byte {
			n = min(n, len(data))
			b := data[:n]
			data = data[n:]
			return b
		}
		tables := router.Tables{Local: testLocal, Fakeips: testFakeips}
		var nets []Net
		for len(nets) < len(labels) && len(data) >= 2 {
			head := take(2)
			n := Net{Name: labels[len(nets)], Port: &router.Port{Name: labels[len(nets)]}, Resolver: failing()}
			n.Status.State = network.Connected
			n.Status.Self.Addrs = addrs("100.64.0.9", "fd7a::9")
			// Some have nearly as many domains as there can be.
			for i := range []int{0, maxDomains - 2, maxNamed - 2, 0}[head[0]>>3&3] {
				n.Status.DNSDomains = append(n.Status.DNSDomains, fmt.Sprintf("f%d.f", i))
			}
			for _, b := range take(int(head[1] & 15)) {
				n.Status.DNSDomains = append(n.Status.DNSDomains, domain(b))
			}
			for _, b := range take(int(head[1] >> 4)) {
				n.Hosts = append(n.Hosts, domain(b))
			}
			if kind := head[0] & 7; kind != 3 && kind != 5 {
				tables.Members = append(tables.Members, router.Member{Port: n.Port, Self: testLocal})
			}
			switch head[0] & 7 {
			case 1:
				disconnect(&n, network.Connecting)
			case 2:
				n.Resolver = nil
			case 3:
				n.Status.Self.Addrs = addrs("fd7a::9")
			case 4:
				disconnect(&n, network.Failed)
				n.Port = nil
			case 5:
				disconnect(&n, network.Connected)
			}
			nets = append(nets, n)
		}
		if len(nets) == 0 {
			return
		}
		which %= len(nets)
		name := nets[which].Name
		before := NewTable(router.NewSnapshot(tables), nets)
		check(t, before, nets)
		if len(nets[which].Status.Self.Addrs) == 0 {
			return // it does not know its domains
		}

		// A network may lose its connection, have it back but not know
		// anything yet, or have no IPv4 address any more.
		down, unknown, six := slices.Clone(nets), slices.Clone(nets), slices.Clone(nets)
		disconnect(&down[which], network.NeedsLogin)
		disconnect(&unknown[which], network.Connected)
		six[which].Status.Self.Addrs = addrs("fd7a::9")
		tables.Members = slices.DeleteFunc(slices.Clone(tables.Members), func(m router.Member) bool { return m.Port == nets[which].Port })
		for _, changed := range [][]Net{down, unknown, six} {
			status := changed[which].Status
			after := NewTable(router.NewSnapshot(tables), changed)
			check(t, after, changed)
			for _, n := range names {
				was, is := before.Owner(n), after.Owner(n)
				if is != was {
					t.Errorf("%s went from %q to %q when %s was %v with %v", n, was, is, name, status.State, status.Self.Addrs)
				}
				if is != name || n == name {
					continue
				}
				if a, ask := after.answer(question(n, "A"), reply{}); a.rcode != dnsmessage.RCodeServerFailure || ask != nil {
					t.Errorf("%s in %s: %v, asks %v", n, name, a.rcode, ask)
				}
			}
			isTooMany := func(p problem.Problem) bool { return p.Code == problem.DNSTooManyDomains }
			was, is := slices.DeleteFunc(slices.Clone(before.Problems()), isTooMany), slices.DeleteFunc(slices.Clone(after.Problems()), isTooMany)
			if fmt.Sprint(was) != fmt.Sprint(is) {
				t.Errorf("the problems went from %v to %v when %s was %v with %v", was, is, name, status.State, status.Self.Addrs)
			}
		}
	})
}
