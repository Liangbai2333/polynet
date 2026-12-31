package dns

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/network"
)

// TestRewrite has corp's resolver answer a question.
func TestRewrite(t *testing.T) {
	const name = "x.corp.example.com"
	for _, tt := range []struct {
		name        string
		typ         string // of the question; "" means A
		rcode       dnsmessage.RCode
		answers     []string
		authorities []string
		additionals []string
		want        []string
		wantAuth    []string
	}{
		{name: "nothing"},
		{
			name: "addresses",
			answers: []string{
				"x.corp.example.com 2 A 100.64.0.1", // home has it too
				"x.corp.example.com 2 A 10.0.5.20",  // so has home's subnet
				"x.corp.example.com 2 A 10.0.4.20",
				"x.corp.example.com 2 A 100.64.0.8",    // this device
				"x.corp.example.com 2 A 203.0.113.5",   // on the internet
				"x.corp.example.com 2 A 100.64.0.5",    // no room for it
				"x.corp.example.com 2 A 100.64.0.2",    // only home has it
				"x.corp.example.com 2 A 198.19.1.0",    // corp's own db, but only here
				"x.corp.example.com 2 A 198.19.40.1",   // a fake IP that nobody has
				"x.corp.example.com 2 A 198.19.0.1",    // this device's own address
				"x.corp.example.com 2 A 192.168.7.120", // on the LAN
			},
			want: []string{
				"x.corp.example.com 2 A 198.19.1.0",
				"x.corp.example.com 2 A 198.19.63.20",
				"x.corp.example.com 2 A 10.0.4.20",
				"x.corp.example.com 2 A 198.19.0.1",
				"x.corp.example.com 2 A 203.0.113.5",
				"x.corp.example.com 2 A 192.168.7.120",
			},
		},
		{
			name: "TTLs",
			answers: []string{
				"x.corp.example.com 0 A 203.0.113.1", "x.corp.example.com 5 A 203.0.113.2",
				"x.corp.example.com 6 A 203.0.113.3", "x.corp.example.com 4294967295 TXT forever",
			},
			want: []string{
				"x.corp.example.com 0 A 203.0.113.1", "x.corp.example.com 5 A 203.0.113.2",
				"x.corp.example.com 5 A 203.0.113.3", "x.corp.example.com 5 TXT forever",
			},
		},
		{
			name: "types that are left out",
			answers: []string{
				"x.corp.example.com 5 AAAA fd7a::1", "x.corp.example.com 5 HTTPS y.corp.example.com",
				"x.corp.example.com 5 SVCB y.corp.example.com", "x.corp.example.com 5 RRSIG signature",
				"x.corp.example.com 5 NSEC x", "x.corp.example.com 5 NSEC3 x", "x.corp.example.com 5 NSEC3PARAM x",
				"x.corp.example.com 5 DS x", "x.corp.example.com 5 DNSKEY x", "x.corp.example.com 5 CDS x",
				"x.corp.example.com 5 CDNSKEY x", "x.corp.example.com 5 OPT x",
				"x.corp.example.com 5 MD x", "x.corp.example.com 5 MF x", "x.corp.example.com 5 MB x", "x.corp.example.com 5 MG x",
				"x.corp.example.com 5 MR x", "x.corp.example.com 5 MINFO x",
				"x.corp.example.com 5 WKS x", "x.corp.example.com 5 A6 x", "x.corp.example.com 5 DNAME x",
				"x.corp.example.com 5 CH/A 203.0.113.5", "x.corp.example.com 5 A 203.0.113.5",
			},
			want: []string{"x.corp.example.com 5 A 203.0.113.5"},
		},
		{
			name: "types that stay",
			typ:  "TXT",
			answers: []string{
				"x.corp.example.com 5 TXT text", "x.corp.example.com 5 MX mail.corp", "x.corp.example.com 5 SRV db.corp-net.ts.net",
				"x.corp.example.com 5 NS ns.example.org", "x.corp.example.com 5 PTR y.example.com", "x.corp.example.com 5 CAA anything",
			},
			want: []string{
				"x.corp.example.com 5 TXT text", "x.corp.example.com 5 MX mail.corp", "x.corp.example.com 5 SRV db.corp-net.ts.net",
				"x.corp.example.com 5 NS ns.example.org", "x.corp.example.com 5 PTR y.example.com", "x.corp.example.com 5 CAA anything",
			},
		},
		{
			name: "types with names in other networks",
			typ:  "SRV",
			answers: []string{
				"x.corp.example.com 5 SRV a.corp", "x.corp.example.com 5 SRV Db.Home", "x.corp.example.com 5 MX home",
				"x.corp.example.com 5 NS www.home.example.com", "x.corp.example.com 5 PTR db.home-net.ts.net", "x.corp.example.com 5 SRV b.corp",
				"x.corp.example.com 5 SRV db.lab", "x.corp.example.com 5 MX mail.lab.org", // held
			},
			want: []string{"x.corp.example.com 5 SRV a.corp", "x.corp.example.com 5 SRV b.corp"},
		},
		{
			name: "aliases",
			answers: []string{
				"X.corp.example.com 300 CNAME y.Corp.example.com",
				"y.corp.example.com 300 CNAME cdn.example.org",
				"CDN.example.org 300 A 100.64.0.1",
			},
			want: []string{
				"X.corp.example.com 5 CNAME y.Corp.example.com",
				"y.corp.example.com 5 CNAME cdn.example.org",
				"CDN.example.org 5 A 198.19.1.0",
			},
		},
		{
			name: "an alias in the same network",
			answers: []string{
				"x.corp.example.com 5 CNAME db.corp", "db.corp 5 CNAME db.corp-net.ts.net", "db.corp-net.ts.net 5 A 100.64.0.1",
			},
			want: []string{
				"x.corp.example.com 5 CNAME db.corp", "db.corp 5 CNAME db.corp-net.ts.net", "db.corp-net.ts.net 5 A 198.19.1.0",
			},
		},
		{
			name: "an alias in another network",
			answers: []string{
				"x.corp.example.com 5 CNAME y.corp.example.com",
				"y.corp.example.com 5 CNAME Db.Home",
				"db.home 5 A 100.64.0.1",
			},
			want: []string{"x.corp.example.com 5 CNAME y.corp.example.com"},
		},
		{
			name:    "an alias that is a short name",
			answers: []string{"x.corp.example.com 5 CNAME nas.polynet.internal", "nas.polynet.internal 5 A 100.64.0.1"},
		},
		{
			name: "an alias in another network's resolver",
			answers: []string{
				"x.corp.example.com 5 CNAME www.home.example.com", "www.home.example.com 5 A 203.0.113.5", "x.corp.example.com 5 A 203.0.113.6",
			},
		},
		{
			name:    "an alias in a network that is not connected",
			answers: []string{"x.corp.example.com 5 CNAME www.lab.org", "www.lab.org 5 A 203.0.113.5"},
		},
		{
			name: "an alias of another class",
			answers: []string{
				"x.corp.example.com 5 CH/CNAME y.corp.example.com", "y.corp.example.com 5 A 203.0.113.5",
			},
			authorities: []string{"y.corp.example.com 5 SOA 5"},
		},
		{
			name: "aliases of two classes",
			answers: []string{
				"x.corp.example.com 5 CNAME z.corp.example.com", "x.corp.example.com 5 CH/CNAME y.corp.example.com",
				"y.corp.example.com 5 A 203.0.113.5", "z.corp.example.com 5 A 203.0.113.6",
			},
			want: []string{"x.corp.example.com 5 CNAME z.corp.example.com", "z.corp.example.com 5 A 203.0.113.6"},
		},
		{
			name: "aliases out of order",
			answers: []string{
				"z.corp.example.com 5 A 203.0.113.5",
				"y.corp.example.com 5 CNAME z.corp.example.com",
				"x.corp.example.com 5 CNAME y.corp.example.com",
			},
			want: []string{
				"x.corp.example.com 5 CNAME y.corp.example.com",
				"y.corp.example.com 5 CNAME z.corp.example.com",
				"z.corp.example.com 5 A 203.0.113.5",
			},
		},
		{
			name: "aliases in a circle",
			answers: []string{
				"x.corp.example.com 5 CNAME y.corp.example.com", "y.corp.example.com 5 CNAME x.corp.example.com",
			},
			want: []string{
				"x.corp.example.com 5 CNAME y.corp.example.com", "y.corp.example.com 5 CNAME x.corp.example.com",
			},
		},
		{
			name: "names nobody asked about",
			answers: []string{
				"db.home 5 A 100.64.0.1", "www.home.example.com 5 A 203.0.113.5", "www.example.org 5 A 203.0.113.5",
				"x.corp.example.com 5 A 203.0.113.6",
			},
			want: []string{"x.corp.example.com 5 A 203.0.113.6"},
		},
		{
			name:        "no such name",
			rcode:       dnsmessage.RCodeNameError,
			authorities: []string{"corp.example.com 3600 SOA 86400", "corp.example.com 3600 NSEC x", "corp.example.com 3600 RRSIG x"},
			wantAuth:    []string{"corp.example.com 5 SOA 5"},
		},
		{
			name:        "short times stay",
			authorities: []string{"corp.example.com 1 SOA 2"},
			wantAuth:    []string{"corp.example.com 1 SOA 2"},
		},
		{
			name: "other sections",
			authorities: []string{
				"corp.example.com 60 NS ns.example.org", "home 60 NS ns.example.org", "home.example.com 60 SOA 60",
				"corp.example.com 60 A 100.64.0.1", "x.corp.example.com 60 CNAME db.home", "corp.example.com 60 CH/NS ns.example.org",
			},
			additionals: []string{"ns.example.org 60 A 203.0.113.5", "x.corp.example.com 60 A 100.64.0.1"},
			wantAuth:    []string{"corp.example.com 5 NS ns.example.org"},
		},
		{
			name: "authorities for other names",
			authorities: []string{
				"www.bank.test 60 SOA 60", "test 60 NS ns.example.org", "y.corp.example.com 60 SOA 60", "a.x.corp.example.com 60 SOA 60",
				"p.example.com 60 NS ns.example.org", "example.org 60 SOA 60",
			},
		},
		{
			name: "authorities for all zones that the name is in",
			authorities: []string{
				"X.corp.example.com 60 SOA 60", "Corp.example.com 60 NS ns.example.org", "example.com 60 NS ns.example.org",
				"com 60 SOA 60", " 60 SOA 60",
			},
			wantAuth: []string{
				"X.corp.example.com 5 SOA 5", "Corp.example.com 5 NS ns.example.org", "example.com 5 NS ns.example.org",
				"com 5 SOA 5", " 5 SOA 5",
			},
		},
		{
			name: "authorities for aliases",
			answers: []string{
				"x.corp.example.com 5 CNAME a.b.example.org", "a.b.example.org 5 CNAME cdn.example.net", "cdn.example.net 5 CNAME db.home",
			},
			authorities: []string{
				"b.example.org 5 SOA 5", "example.net 5 NS ns.example.org", "cdn.example.net 5 SOA 5", "c.b.example.org 5 SOA 5",
				"home 5 SOA 5", "example.net 5 NS db.home",
			},
			want: []string{"x.corp.example.com 5 CNAME a.b.example.org", "a.b.example.org 5 CNAME cdn.example.net"},
			wantAuth: []string{
				"b.example.org 5 SOA 5", "example.net 5 NS ns.example.org", "cdn.example.net 5 SOA 5",
			},
		},
		{name: "another error", rcode: dnsmessage.RCodeRefused},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld()
			w.others = []Net{{Name: "lab", Remembered: []string{"lab.org"}}}
			corp := respondWith(func(m *dnsmessage.Message) {
				m.RCode = tt.rcode
				// None of these may get through.
				m.Authoritative, m.AuthenticData, m.CheckingDisabled = true, true, true
				m.Answers, m.Authorities, m.Additionals = records(tt.answers...), records(tt.authorities...), records(tt.additionals...)
			})
			w.corp.Resolver = corp
			typ := tt.typ
			if typ == "" {
				typ = "A"
			}
			m := exchange(t, w.server(), name, typ)
			if m.RCode != tt.rcode {
				t.Errorf("%v, want %v", m.RCode, tt.rcode)
			}
			if got := showAll(m.Answers); !slices.Equal(got, tt.want) {
				t.Errorf("answers:\n%q, want\n%q", got, tt.want)
			}
			if got := showAll(m.Authorities); !slices.Equal(got, tt.wantAuth) {
				t.Errorf("authorities: %q, want %q", got, tt.wantAuth)
			}
			if len(m.Additionals) > 0 {
				t.Errorf("additionals: %q", showAll(m.Additionals))
			}
			if n := corp.calls.Load(); n != 1 {
				t.Errorf("asked %d times", n)
			}
			if typ == "A" {
				checkLookup(t, w.table(), name, m)
			}
		})
	}
}

// TestAuthorityOfOthers has a reply from home's resolver about a zone that
// the name is in, but that corp has.
func TestAuthorityOfOthers(t *testing.T) {
	w := newWorld()
	w.home.Resolver = respondWith(func(m *dnsmessage.Message) {
		m.Authorities = records("example.com 5 SOA 5", "home.example.com 5 SOA 5", "com 5 NS ns.example.org")
	})
	m := exchange(t, w.server(), "www.home.example.com", "A")
	want := []string{"home.example.com 5 SOA 5", "com 5 NS ns.example.org"}
	if got := showAll(m.Authorities); !slices.Equal(got, want) {
		t.Errorf("authorities: %q, want %q", got, want)
	}
}

// TestManyAddresses has names with more addresses than an answer can have.
func TestManyAddresses(t *testing.T) {
	w := newWorld()
	var given []string
	var as []netip.Addr
	for i := range 70 {
		a := fmt.Sprintf("100.64.1.%d", i)
		w.corpRanges = append(w.corpRanges, same(a+"/32"))
		as = append(as, netip.MustParseAddr(a), netip.MustParseAddr(fmt.Sprintf("fd7a::%d", i)))
		given = append(given, a)
	}
	w.corp.Status.Peers = append(w.corp.Status.Peers, network.Peer{ID: "9", Name: "many", Addrs: as})
	w.corp.Resolver = respondWith(func(m *dnsmessage.Message) {
		m.Answers = records("x.corp.example.com 5 CNAME y.corp.example.com")
		for _, a := range given {
			m.Answers = append(m.Answers, record("y.corp.example.com 5 A "+a))
		}
		m.Answers = append(m.Answers, record("y.corp.example.com 5 TXT last"))
	})
	s := w.server()
	for _, name := range []string{"many.corp", "x.corp.example.com"} {
		m := exchange(t, s, name, "A")
		if got := addresses(m); !slices.Equal(got, given[:64]) {
			t.Errorf("%s: %d addresses: %q", name, len(got), got)
		}
		if last := show(m.Answers[len(m.Answers)-1]); strings.HasPrefix(name, "x") && last != "y.corp.example.com 5 TXT last" {
			t.Errorf("%s: the last record is %s", name, last)
		}
		checkLookup(t, s.table, name, m)
	}
	if n := len(s.said["corp"].said); n != 2*64 {
		t.Errorf("%d addresses remembered", n)
	}
}

// TestAsk checks which network's resolver gets a question, and what.
func TestAsk(t *testing.T) {
	const (
		ok      = dnsmessage.RCodeSuccess
		missing = dnsmessage.RCodeNameError
		refused = dnsmessage.RCodeRefused
	)
	for _, tt := range []struct {
		name, typ string
		class     dnsmessage.Class // 0 means the usual one
		asked     string
		rcode     dnsmessage.RCode
	}{
		{name: "www.home.example.com", typ: "A", asked: "home"},
		{name: "home.example.com", typ: "TXT", asked: "home"},
		{name: "example.com", typ: "TXT", asked: "corp"},
		{name: "Db.Corp-Net.TS.net", typ: "A", asked: "corp"},
		{name: "corp.example.com", typ: "SOA", asked: "corp"},
		{name: "db._tcp.corp.example.com", typ: "SRV", asked: "corp"},
		{name: "b._dns-sd._udp.corp.example.com", typ: "PTR", asked: "corp"},

		{name: "www.home.example.com", typ: "AAAA", rcode: ok},
		{name: "www.home.example.com", typ: "HTTPS", rcode: ok},
		{name: "www.home.example.com", typ: "SVCB", rcode: ok},
		{name: "www.home.example.com", typ: "ANY", rcode: ok},
		{name: "example.com", typ: "AXFR", rcode: ok},
		{name: "example.com", typ: "DNSKEY", rcode: ok},
		{name: "example.com", typ: "DNAME", rcode: ok},
		{name: "example.com", typ: "A6", rcode: ok},
		{name: "example.com", typ: "WKS", rcode: ok},

		// What macOS asks by itself.
		{name: "_dns.resolver.arpa", typ: "SVCB", rcode: missing},
		{name: "lb._dns-sd._udp.home", typ: "PTR", rcode: missing},
		{name: "lb._dns-sd._udp.example.com", typ: "PTR", rcode: missing},
		{name: "LB._dns-sd._udp.corp-net.ts.net", typ: "PTR", rcode: missing},

		// Not ours.
		{name: "example.org", typ: "A", rcode: refused},
		{name: "ts.net", typ: "A", rcode: refused},
		{name: "resolver.arpa", typ: "SVCB", rcode: refused},
		{name: "a._dns.resolver.arpa", typ: "SVCB", rcode: refused},
		{name: "lb._dns-sd._udp.example.org", typ: "PTR", rcode: refused},
		{name: "db.home", typ: "A", class: dnsmessage.ClassCHAOS, rcode: refused},
		{name: "www.home.example.com", typ: "A", class: dnsmessage.ClassANY, rcode: refused},
		{name: "_dns.resolver.arpa", typ: "SVCB", class: dnsmessage.ClassCHAOS, rcode: refused},
	} {
		w := newWorld()
		asked := ""
		for _, n := range []*Net{&w.home, &w.corp} {
			n.Resolver = &resolver{f: func(_ context.Context, query []byte) ([]byte, error) {
				asked += n.Port.Name
				var m dnsmessage.Message
				if err := m.Unpack(query); err != nil {
					t.Errorf("%s: %v", tt.name, err)
					return nil, err
				}
				want := dnsmessage.Header{ID: m.ID, RecursionDesired: true}
				if m.Header != want || len(m.Questions) != 1 || m.Questions[0] != question(tt.name, tt.typ) ||
					len(m.Answers)+len(m.Authorities)+len(m.Additionals) > 0 {
					t.Errorf("%s: asked %s", tt.name, m.GoString())
				}
				m.Response = true
				return m.Pack()
			}}
		}
		q := newQuery(tt.name, tt.typ, edns(4096, true), func(m *dnsmessage.Message) {
			m.CheckingDisabled, m.AuthenticData = true, true
			if tt.class != 0 {
				m.Questions[0].Class = tt.class
			}
		})
		m := unpack(t, q, w.server().respond(t.Context(), q, true, new(atomic.Int32)))
		if m.RCode != tt.rcode || len(m.Answers) > 0 || asked != tt.asked {
			t.Errorf("%s %s: %v %q, asked %q; want %v, asked %q", tt.name, tt.typ, m.RCode, showAll(m.Answers), asked, tt.rcode, tt.asked)
		}
	}
}

// TestBuiltInWhileDown asks what macOS asks by itself, in a network that is
// not connected.
func TestBuiltInWhileDown(t *testing.T) {
	w := newWorld()
	w.home.Status.State = network.Connecting
	s := w.server()
	for _, name := range []string{"_dns.resolver.arpa", "lb._dns-sd._udp.home"} {
		if m := exchange(t, s, name, "PTR"); m.RCode != dnsmessage.RCodeNameError {
			t.Errorf("%s: %v", name, m.RCode)
		}
	}
}

// TestBadReplies has a resolver that fails in different ways.
func TestBadReplies(t *testing.T) {
	reply := func(change func(*dnsmessage.Message)) func([]byte) ([]byte, error) {
		return func(query []byte) ([]byte, error) {
			r := respondWith(func(m *dnsmessage.Message) {
				m.Answers = records("x.corp.example.com 5 A 203.0.113.5")
				change(m)
			})
			return r.f(nil, query)
		}
	}
	raw := func(change func([]byte) []byte) func([]byte) ([]byte, error) {
		return func(query []byte) ([]byte, error) {
			b, err := reply(func(*dnsmessage.Message) {})(query)
			return change(b), err
		}
	}
	for _, tt := range []struct {
		name string
		f    func(query []byte) ([]byte, error)
		ok   bool
	}{
		{"good", reply(func(*dnsmessage.Message) {}), true},
		{"other case", reply(func(m *dnsmessage.Message) { m.Questions[0].Name = fqdn("X.CORP.example.com") }), true},
		{"error", func([]byte) ([]byte, error) { return nil, errors.New("down") }, false},
		{"empty", func([]byte) ([]byte, error) { return nil, nil }, false},
		{"garbage", func([]byte) ([]byte, error) { return []byte("<html>not found</html>"), nil }, false},
		{"the query", func(q []byte) ([]byte, error) { return q, nil }, false},
		{"other ID", reply(func(m *dnsmessage.Message) { m.ID++ }), false},
		{"other operation", reply(func(m *dnsmessage.Message) { m.OpCode = 4 }), false},
		{"no question", reply(func(m *dnsmessage.Message) { m.Questions = nil }), false},
		{"two questions", reply(func(m *dnsmessage.Message) { m.Questions = append(m.Questions, m.Questions[0]) }), false},
		{"other name", reply(func(m *dnsmessage.Message) { m.Questions[0].Name = fqdn("y.corp.example.com") }), false},
		{"other type", reply(func(m *dnsmessage.Message) { m.Questions[0].Type = dnsmessage.TypeTXT }), false},
		{"other class", reply(func(m *dnsmessage.Message) { m.Questions[0].Class = dnsmessage.ClassCHAOS }), false},
		{"cut off", raw(func(b []byte) []byte { return b[:len(b)-1] }), false},
		{"wrong count", raw(func(b []byte) []byte { b[7]++; return b }), false},
		{"wrong length of an address", raw(func(b []byte) []byte {
			// The length is followed by the address, which is last.
			binary.BigEndian.PutUint16(b[len(b)-6:], 3)
			return b
		}), false},
		{"broken additional record", raw(func(b []byte) []byte { b[11]++; return append(b, 0, 0) }), false},
	} {
		w := newWorld()
		w.corp.Resolver = &resolver{f: func(_ context.Context, q []byte) ([]byte, error) { return tt.f(q) }}
		m := exchange(t, w.server(), "x.corp.example.com", "A")
		want := dnsmessage.RCodeServerFailure
		if tt.ok {
			want = dnsmessage.RCodeSuccess
		}
		if m.RCode != want || (len(m.Answers) > 0) != tt.ok {
			t.Errorf("%s: %v %q", tt.name, m.RCode, showAll(m.Answers))
		}
		checkLookup(t, w.table(), "x.corp.example.com", m)
	}
}

func TestSlowResolver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWorld()
		w.corp.Resolver = &resolver{f: func(ctx context.Context, _ []byte) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		start := time.Now()
		m := exchange(t, w.server(), "x.corp.example.com", "A")
		if d := time.Since(start); m.RCode != dnsmessage.RCodeServerFailure || d != 5*time.Second {
			t.Errorf("%v after %v", m.RCode, d)
		}
	})
}
