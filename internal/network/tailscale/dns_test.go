package tailscale

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/client/local"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/packet"
	"tailscale.com/tailcfg"
	"tailscale.com/types/dnstype"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// dnsQuery returns a query for name, which ends with a dot. Like most
// programs, it says that it takes long answers over UDP: longer ones than
// tsnet does, which makes tsnet change the query.
func dnsQuery(t testing.TB, id uint16, name string, typ dnsmessage.Type) []byte {
	t.Helper()
	msg := dnsmessage.Message{
		Header: dnsmessage.Header{ID: id, RecursionDesired: true},
		Questions: []dnsmessage.Question{{
			Name: dnsmessage.MustNewName(name), Type: typ, Class: dnsmessage.ClassINET,
		}},
	}
	var opt dnsmessage.ResourceHeader
	if err := opt.SetEDNS0(65000, dnsmessage.RCodeSuccess, false); err != nil {
		t.Fatal(err)
	}
	msg.Additionals = []dnsmessage.Resource{{Header: opt, Body: &dnsmessage.OPTResource{}}}
	b, err := msg.Pack()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lookup asks n for name until it gets an answer that is not SERVFAIL, for
// up to 30 seconds: the first queries over a new tunnel can get lost.
func (n *testNetwork) lookup(t testing.TB, name string, typ dnsmessage.Type) dnsmessage.Message {
	t.Helper()
	id := uint16(exchanges.Add(1))
	query := dnsQuery(t, id, name, typ)
	before := slices.Clone(query)
	defer func() {
		if !bytes.Equal(query, before) {
			t.Errorf("QueryDNS changed the query for %s", name)
		}
	}()
	var last string
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		b, err := n.QueryDNS(ctx, query)
		cancel()
		if err != nil {
			last = err.Error()
			continue
		}
		var answer dnsmessage.Message
		if err := answer.Unpack(b); err != nil {
			t.Fatalf("the answer for %s is malformed: %v", name, err)
		}
		if answer.ID != id || !answer.Response || answer.Truncated {
			t.Fatalf("the answer for %s has the wrong header: %+v", name, answer.Header)
		}
		if answer.RCode != dnsmessage.RCodeServerFailure {
			return answer
		}
		last = "SERVFAIL"
	}
	t.Fatalf("no answer for %s: %s", name, last)
	panic("not reached")
}

// serveDNS runs a DNS server at addr, an address of p or of a subnet that it
// advertises. As a real one, it answers over UDP with nothing but the TC bit
// if the answer is longer than 512 bytes. respond returns the answers for a
// question; none mean that the name does not exist.
func serveDNS(t testing.TB, p *tailscaletest.Peer, addr netip.Addr, respond func(dnsmessage.Question) []dnsmessage.Resource) {
	t.Helper()
	answer := func(query []byte, limit int) []byte {
		var msg dnsmessage.Message
		if err := msg.Unpack(query); err != nil || len(msg.Questions) != 1 {
			t.Errorf("the DNS server got a bad query: %v", err)
			return nil
		}
		msg.Response, msg.Authoritative = true, true
		msg.Additionals = nil
		msg.Answers = respond(msg.Questions[0])
		if msg.Answers == nil {
			msg.RCode = dnsmessage.RCodeNameError
		}
		b, err := msg.Pack()
		if err != nil {
			t.Errorf("the DNS server's answer: %v", err)
			return nil
		}
		if len(b) > limit {
			msg.Truncated, msg.Answers = true, nil
			b, _ = msg.Pack()
		}
		return b
	}
	at := netip.AddrPortFrom(addr, 53)
	serveUDP(t, p, at, func(query []byte) []byte { return answer(query, 512) })
	l, err := p.Server.Listen("tcp", at.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				var size uint16
				if binary.Read(conn, binary.BigEndian, &size) != nil {
					return
				}
				query := make([]byte, size)
				if _, err := io.ReadFull(conn, query); err != nil {
					return
				}
				b := answer(query, 1<<16-1)
				conn.Write(append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...))
			}()
		}
	}()
}

// silentDNS runs a DNS server that never answers, and returns what counts
// the queries that arrive: one over UDP and one over TCP for each query, as
// tsnet asks both ways at once.
func silentDNS(t testing.TB, p *tailscaletest.Peer, addr netip.Addr) *atomic.Int64 {
	t.Helper()
	got := new(atomic.Int64)
	at := netip.AddrPortFrom(addr, 53)
	serveUDP(t, p, at, func([]byte) []byte { got.Add(1); return nil })
	l, err := p.Server.Listen("tcp", at.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			got.Add(1)
			t.Cleanup(func() { conn.Close() })
		}
	}()
	return got
}

func resource(q dnsmessage.Question, body dnsmessage.ResourceBody) dnsmessage.Resource {
	return dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class, TTL: 60}, Body: body}
}

func addrBody(addr netip.Addr) dnsmessage.ResourceBody {
	return &dnsmessage.AResource{A: addr.As4()}
}

// The answers come from tsnet itself, or from the DNS server for a split DNS
// domain, which is in a subnet that a peer advertises.
func TestQueryDNS(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, MagicDNSSuffix: "magic.test"})
	router := startRouter(t, c, "router")
	const caa = dnsmessage.Type(257) // one that dnsmessage does not know
	long := &dnsmessage.TXTResource{TXT: slices.Repeat([]string{strings.Repeat("x", 250)}, 40)}
	split := map[string]map[dnsmessage.Type]dnsmessage.ResourceBody{
		"db.corp.example.": {
			dnsmessage.TypeA:   addrBody(netip.MustParseAddr("192.0.2.80")),
			dnsmessage.TypeTXT: &dnsmessage.TXTResource{TXT: []string{"hello"}},
			caa:                &dnsmessage.UnknownResource{Type: caa, Data: []byte("\x00\x05issueca.example")},
		},
		"_ldap._tcp.corp.example.": {
			dnsmessage.TypeSRV: &dnsmessage.SRVResource{Priority: 1, Weight: 2, Port: 389, Target: dnsmessage.MustNewName("db.corp.example.")},
		},
		"long.corp.example.": {dnsmessage.TypeTXT: long},
	}
	serveDNS(t, router, inSubnet, func(q dnsmessage.Question) []dnsmessage.Resource {
		if body := split[q.Name.String()][q.Type]; body != nil {
			return []dnsmessage.Resource{resource(q, body)}
		}
		return nil
	})
	record := netip.MustParseAddr("192.0.2.99")
	c.SetDNS(tailscaletest.DNS{
		MagicDNS: true,
		Split:    map[string][]string{"corp.example": {inSubnet.String()}},
		Records:  map[string]netip.Addr{"wiki.magic.test": record, "wiki.other.example": record},
	})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.wait(t, "the router", func(st network.Status) bool {
		return st.State == network.Connected && len(st.Peers) == 1
	}, nil)

	if got, want := n.Status().DNSDomains, []string{"magic.test", "corp.example", "wiki.other.example"}; !slices.Equal(got, want) {
		t.Errorf("DNSDomains = %q, want %q", got, want)
	}

	device := addrBody(sorted(router.Addrs)[0])
	for _, tt := range []struct {
		name string
		typ  dnsmessage.Type
		want dnsmessage.ResourceBody // nil if there is none
		code dnsmessage.RCode
	}{
		{"router.magic.test.", dnsmessage.TypeA, device, dnsmessage.RCodeSuccess},
		// tsnet gives out only the IPv4 address of a device that has one.
		{"router.magic.test.", dnsmessage.TypeAAAA, nil, dnsmessage.RCodeSuccess},
		{"Router.Magic.Test.", dnsmessage.TypeA, device, dnsmessage.RCodeSuccess},
		{"router.magic.test.", dnsmessage.TypeTXT, nil, dnsmessage.RCodeSuccess},
		{"wiki.magic.test.", dnsmessage.TypeA, addrBody(record), dnsmessage.RCodeSuccess},
		{"nobody.magic.test.", dnsmessage.TypeA, nil, dnsmessage.RCodeNameError},
		{"wiki.other.example.", dnsmessage.TypeA, addrBody(record), dnsmessage.RCodeSuccess},
		{"under.wiki.other.example.", dnsmessage.TypeA, nil, dnsmessage.RCodeNameError},
		{"db.corp.example.", dnsmessage.TypeA, split["db.corp.example."][dnsmessage.TypeA], dnsmessage.RCodeSuccess},
		{"db.corp.example.", dnsmessage.TypeTXT, split["db.corp.example."][dnsmessage.TypeTXT], dnsmessage.RCodeSuccess},
		{"db.corp.example.", caa, split["db.corp.example."][caa], dnsmessage.RCodeSuccess},
		{"_ldap._tcp.corp.example.", dnsmessage.TypeSRV, split["_ldap._tcp.corp.example."][dnsmessage.TypeSRV], dnsmessage.RCodeSuccess},
		{"long.corp.example.", dnsmessage.TypeTXT, long, dnsmessage.RCodeSuccess},
		{"nobody.corp.example.", dnsmessage.TypeA, nil, dnsmessage.RCodeNameError},
	} {
		t.Run(fmt.Sprintf("%s %v", tt.name, tt.typ), func(t *testing.T) {
			msg := n.lookup(t, tt.name, tt.typ)
			var got []dnsmessage.ResourceBody
			for _, r := range msg.Answers {
				got = append(got, r.Body)
			}
			var want []dnsmessage.ResourceBody
			if tt.want != nil {
				want = append(want, tt.want)
			}
			if msg.RCode != tt.code || !reflect.DeepEqual(got, want) {
				t.Errorf("answer = %v %v, want %v %v", msg.RCode, got, tt.code, want)
			}
		})
	}
	// The queries and answers were tsnet's own.
	// tsnet asks the server itself. What the server still sends after tsnet
	// has closed a connection does come out, but it can start nothing.
	server := netip.AddrPortFrom(inSubnet, 53)
	n.mustNotReceive(t, "with only DNS queries", func(p *packet.Parsed) bool {
		return p.Src != server || p.IsTCPSyn()
	})
}

// A DNS server that answers only over UDP, or only over TCP.
func TestSplitDNSOneProtocol(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	router := startRouter(t, c, "router")
	c.SetDNS(tailscaletest.DNS{Split: map[string][]string{"corp.example": {inSubnet.String()}}})
	at := netip.AddrPortFrom(inSubnet, 53)
	truncated := new(atomic.Bool)
	serveUDP(t, router, at, func(query []byte) []byte {
		b := slices.Clone(query)
		b[2] |= 0x80 // it is an answer
		if truncated.Load() {
			b[2] |= 0x02
		}
		return b
	})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.waitState(t, network.Connected)
	n.lookup(t, "db.corp.example.", dnsmessage.TypeA)

	// Now the whole answer cannot be had.
	truncated.Store(true)
	b, err := n.QueryDNS(testCtx(t), dnsQuery(t, 1, "db.corp.example.", dnsmessage.TypeA))
	if err == nil || !strings.Contains(err.Error(), "truncated") {
		t.Errorf("QueryDNS = %x, %v; want an error about a truncated answer", b, err)
	}
}

func TestQuestionName(t *testing.T) {
	query := func(names ...string) []byte {
		msg := dnsmessage.Message{}
		for _, name := range names {
			msg.Questions = append(msg.Questions, dnsmessage.Question{
				Name: dnsmessage.MustNewName(name), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET,
			})
		}
		b, err := msg.Pack()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	notUTF8 := strings.Repeat("\xff", 63) + ".corp.example."
	for _, tt := range []struct {
		name  string
		query []byte
		want  string // empty if there is no question
	}{
		{"one question", query("db.corp.example."), "db.corp.example."},
		{"upper case", query("DB.Corp.Example."), "db.corp.example."},
		{"not UTF-8", query(notUTF8), notUTF8},
		{"no question", query(), ""},
		{"two questions", query("a.example.", "b.example."), "a.example."},
		{"cut off after the first", query("a.example.", "b.example.")[:30], "a.example."},
		{"cut off", query("db.corp.example.")[:20], ""},
		{"not DNS", []byte("?"), ""},
	} {
		if got, ok := questionName(tt.query); string(got) != tt.want || ok != (tt.want != "") {
			t.Errorf("%s: questionName = %q, %v; want %q", tt.name, got, ok, tt.want)
		}
	}
}

func TestElsewhere(t *testing.T) {
	is := func(prefixes ...string) func(netip.Addr) bool {
		return func(addr netip.Addr) bool {
			return slices.ContainsFunc(prefixes, func(p string) bool { return netip.MustParsePrefix(p).Contains(addr) })
		}
	}
	tailnet, everywhere := is("100.64.0.0/10", "fd7a:115c:a1e0::/48"), is("0.0.0.0/0", "::/0")
	for _, tt := range []struct {
		name                string
		servers             []string
		inTailnet, inTheTUN func(netip.Addr) bool
		want                string
	}{
		{"in another network", []string{"10.0.0.53"}, tailnet, is("10.0.0.0/8"), "10.0.0.53"},
		{"in this tailnet", []string{"10.0.0.53"}, is("10.0.0.0/24"), is("10.0.0.0/8"), ""},
		{"public", []string{"192.0.2.53"}, tailnet, is("10.0.0.0/8"), ""},
		{"no TUN", []string{"10.0.0.53"}, tailnet, nil, ""},
		{"with a port", []string{"10.0.0.53:5353"}, tailnet, is("10.0.0.0/8"), "10.0.0.53:5353"},
		{"IPv6", []string{"2001:db8::53"}, tailnet, is("2001:db8::/32"), "2001:db8::53"},
		{"IPv4 as IPv6", []string{"::ffff:10.0.0.53"}, tailnet, is("10.0.0.0/8"), "::ffff:10.0.0.53"},
		{"one of several", []string{"192.0.2.53", "100.64.0.9", "10.0.0.53"}, tailnet, is("10.0.0.0/8"), "10.0.0.53"},
		{"none", nil, tailnet, everywhere, ""},
	} {
		var servers []*dnstype.Resolver
		for _, s := range tt.servers {
			servers = append(servers, &dnstype.Resolver{Addr: s})
		}
		err := elsewhere(servers, tt.inTailnet, tt.inTheTUN)
		if (err != nil) != (tt.want != "") || (err != nil && !strings.Contains(err.Error(), strconv.Quote(tt.want))) {
			t.Errorf("%s: elsewhere = %v, want an error about %q", tt.name, err, tt.want)
		}
	}

	// It does not matter for these servers what goes into the TUN.
	for _, tt := range []struct {
		server  string
		refused bool
	}{
		{"http://100.64.0.9/dns-query", false},
		{"http://100.64.0.9:8080/dns-query", false},
		{"http://100.64.0.9", false},
		{"http://100.64.0.9:", false},
		{"http://user@100.64.0.9/", false},
		{"http://[fd7a:115c:a1e0::9]/dns-query", false},
		{"http://[fd7a:115c:a1e0::9]:8080/dns-query", false},

		{"http://127.0.0.1/", true},
		{"http://127.0.0.1:8080/api/reboot?confirm=1", true},
		{"http://[::1]/", true},
		{"http://[::1]:8080/", true},
		{"http://0.0.0.0:8080/", true},
		{"http://[::]:8080/", true},
		{"http://[::ffff:127.0.0.1]:8080/", true},
		{"http://[::ffff:100.64.0.9]/", true}, // tsnet does not reach this over the tailnet
		{"http://192.168.0.1/", true},
		{"http://169.254.0.1/", true},
		{"http://[fe80::1%25en0]/", true},
		{"http://198.51.100.1/", true},
		{"http://[2001:db8::1]:8080/", true},

		{"http://localhost:8080/", true},
		{"http://dns.example/", true},
		{"http://peer.tailnet.test/", true},
		{"http://127.0.0.\uff11/", true}, // a wide 1, which Go's HTTP client turns into 1
		{"http://2130706433/", true},     // 127.0.0.1 as a number
		{"http://127.1/", true},
		{"http://0177.0.0.1/", true},

		{"http://", true},
		{"http:///dns-query", true},
		{"http://:8080/", true},
		{"http://100.64.0.9:port/", true},
		{"http://[fd7a:115c:a1e0::9/", true},
		{"http://fd7a:115c:a1e0::9/", true},
		{"http://100.64.0.9\x00/", true},
		{"http://100.64.0.9@127.0.0.1/", true},
		{"http://100.64.0.9%2f@127.0.0.1/", true},
		{"http://127.0.0.1/@100.64.0.9", true},
		{"http://127.0.0.1?@100.64.0.9", true},
		{"http://127.0.0.1#@100.64.0.9", true},
		{"http://127.0.0.1\\@100.64.0.9/", true},

		{"https://dns.google/dns-query", false},
		{"https://cloudflare-dns.com/dns-query", false},
		{"https://dns.nextdns.io/abc123", false},
		{"https://dns.nextdns.io/abc123/my-device?x=1", false},
		{"https://dns.controld.com/abc123", false},

		{"https://doh.example/dns-query", true},
		{"https://127.0.0.1/", true},
		{"https://[::1]:8443/", true},
		{"https://192.168.0.1/", true},
		{"https://100.64.0.9/dns-query", true}, // even in the tailnet
		{"https://8.8.8.8/dns-query", true},
		{"https://dns.google:8443/dns-query", true},
		{"https://dns.google/other", true},
		{"https://dns.google.example/dns-query", true},
		{"https://dns.google@127.0.0.1/dns-query", true},
		{"https://dns.nextdns.io.example/abc123", true},
		{"https://dns.controld.com@127.0.0.1/", true},
		{"https://", true},

		// For tsnet, these are not servers that it can ask.
		{"HTTP://127.0.0.1/", false},
		{"Http://127.0.0.1/", false},
		{" http://127.0.0.1/", false},
		{"http:127.0.0.1", false},
		{"http:/127.0.0.1/", false},
		{"HTTPS://127.0.0.1/", false},
		{"tls://127.0.0.1", false},
	} {
		for name, inTheTUN := range map[string]func(netip.Addr) bool{"no TUN": nil, "nothing": is(), "everything": everywhere} {
			err := elsewhere([]*dnstype.Resolver{{Addr: "100.64.0.8"}, {Addr: tt.server}}, tailnet, inTheTUN)
			if (err != nil) != tt.refused || (err != nil && !strings.Contains(err.Error(), strconv.Quote(tt.server))) {
				t.Errorf("elsewhere(%q) = %v with %s in the TUN; want an error: %v", tt.server, err, name, tt.refused)
			}
		}
	}
}

// localDNS runs a DNS server on this machine, outside the tailnet, that
// answers every query with addr. It returns its address, and what counts the
// queries and connections that arrive.
func localDNS(t *testing.T, addr netip.Addr) (at string, arrived *atomic.Int64) {
	t.Helper()
	arrived = new(atomic.Int64)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	pc, err := net.ListenPacket("udp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close(); pc.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			arrived.Add(1)
			conn.Close()
		}
	}()
	go func() {
		buf := make([]byte, 2000)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			arrived.Add(1)
			var msg dnsmessage.Message
			if err := msg.Unpack(buf[:n]); err != nil {
				t.Errorf("the DNS server got a bad query: %v", err)
				continue
			}
			msg.Response, msg.Additionals = true, nil
			msg.Answers = []dnsmessage.Resource{resource(msg.Questions[0], addrBody(addr))}
			b, _ := msg.Pack()
			pc.WriteTo(b, from)
		}
	}()
	return l.Addr().String(), arrived
}

// A DNS server outside the tailnet is asked, unless its address leads into
// Polynet's own TUN: then it is another network's. One in the tailnet is
// asked either way. The server outside is on a loopback address, so that no
// query leaves this machine even if the check is broken.
func TestDNSServerElsewhere(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	router := startRouter(t, c, "router")
	var arrivedInside atomic.Int64
	inside, outside := netip.MustParseAddr("192.0.2.80"), netip.MustParseAddr("192.0.2.81")
	serveDNS(t, router, inSubnet, func(q dnsmessage.Question) []dnsmessage.Resource {
		arrivedInside.Add(1)
		return []dnsmessage.Resource{resource(q, addrBody(inside))}
	})
	server, arrived := localDNS(t, outside)
	c.SetDNS(tailscaletest.DNS{Split: map[string][]string{
		"in.example":    {inSubnet.String()},
		"out.example":   {server},
		"mixed.example": {inSubnet.String(), server},
	}})

	n := newTestNetwork(t, c, "mac", "")
	var toTUN atomic.Bool
	n.opts.RoutedToTUN = func(netip.Addr) bool { return toTUN.Load() }
	n.start(t)
	n.waitState(t, network.Connected)
	check := func(name string, want netip.Addr) {
		t.Helper()
		msg := n.lookup(t, name, dnsmessage.TypeA)
		if len(msg.Answers) != 1 || !reflect.DeepEqual(msg.Answers[0].Body, addrBody(want)) {
			t.Errorf("answer for %s = %v, want %v", name, msg.Answers, want)
		}
	}
	check("db.in.example.", inside)
	check("db.out.example.", outside)

	toTUN.Store(true)
	time.Sleep(100 * time.Millisecond) // for what the answered queries still send
	before, beforeInside := arrived.Load(), arrivedInside.Load()
	if before == 0 {
		t.Error("no query arrived at the server outside; the test proves nothing")
	}
	for _, name := range []string{"db.out.example.", "DB.Out.Example.", "out.example.", "db.mixed.example."} {
		b, err := n.QueryDNS(testCtx(t), dnsQuery(t, 1, name, dnsmessage.TypeA))
		if err == nil || !strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("QueryDNS(%s) = %x, %v; want an error with the server's address", name, b, err)
		}
	}
	time.Sleep(100 * time.Millisecond)
	if got := arrived.Load() - before; got != 0 {
		t.Errorf("the server outside got %d queries or connections", got)
	}
	if got := arrivedInside.Load() - beforeInside; got != 0 {
		t.Errorf("the server in the tailnet got %d queries that have a server outside too", got)
	}
	check("db.in.example.", inside)
}

// tsnet asks a DNS server given as a URL only if that is an http:// one on
// another device in the tailnet, or a public https:// one. Nothing connects to
// any other, whether the admin gave its URL or a server in the tailnet
// redirects there: it could be a service that trusts whatever comes from this
// machine.
//
// The redirects also show that tsnet asks http:// servers with the client that
// keepInTailnet changes. With another one, a query would arrive on loopback, or
// the redirect within the tailnet would not work.
func TestDNSServerURL(t *testing.T) {
	var connected atomic.Int64
	loopback := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the service on loopback got %s %s for %s", r.Method, r.URL, r.Host)
	}))
	loopback.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			connected.Add(1)
		}
	}
	loopback.Config.ErrorLog = log.New(io.Discard, "", 0)
	loopback.Start()
	t.Cleanup(loopback.Close)
	_, port, err := net.SplitHostPort(loopback.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	// These answer DNS queries at /dns-query, and redirect others.
	serve := func(l net.Listener, err error, handler http.Handler) {
		if err != nil {
			t.Fatal(err)
		}
		server := &http.Server{Handler: handler}
		go server.Serve(l)
		t.Cleanup(func() { server.Close() })
	}
	want := netip.MustParseAddr("192.0.2.80")
	answer := func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)
		var msg dnsmessage.Message
		if err == nil {
			err = msg.Unpack(b)
		}
		if err != nil {
			t.Errorf("the DNS server got a bad query: %v", err)
			return
		}
		msg.Response, msg.Additionals = true, nil
		msg.Answers = []dnsmessage.Resource{resource(msg.Questions[0], addrBody(want))}
		b, _ = msg.Pack()
		w.Header().Set("Content-Type", "application/dns-message")
		w.Write(b)
	}

	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	peer := c.StartPeer(t, "peer")
	n := newTestNetwork(t, c, "mac", "") // without RoutedToTUN, which must not matter
	var public atomic.Int64
	toLoopback := n.boundDial
	n.boundDial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == "8.8.8.8:443" || addr == "8.8.4.4:443" || strings.HasPrefix(addr, "[2001:4860:4860::") {
			public.Add(1)
			return nil, errors.New("the test does not connect to public servers")
		}
		return toLoopback(ctx, network, addr)
	}
	n.start(t)
	n.waitState(t, network.Connected)
	n.ping(t, peer.Addrs[0])

	v4, v6 := peer.Addrs[0].String(), "["+peer.Addrs[1].String()+"]"
	own := n.Status().Self.Addrs
	l, err := n.srv.Listen("tcp", ":8080")
	serve(l, err, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("this device got %s %s for %s", r.Method, r.URL, r.Host)
		answer(w, r)
	}))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /dns-query", answer)
	var redirected atomic.Int64
	for path, to := range map[string]string{
		"/in":  "http://" + v4 + ":8080/dns-query",
		"/out": "http://127.0.0.1:" + port + "/api/reboot?confirm=1",
		"/own": "http://" + own[0].String() + ":8080/dns-query",
	} {
		for _, code := range []int{http.StatusFound, http.StatusTemporaryRedirect} { // makes it a GET; keeps the POST
			mux.HandleFunc(fmt.Sprintf("%s/%d", path, code), func(w http.ResponseWriter, r *http.Request) {
				redirected.Add(1)
				http.Redirect(w, r, to, code)
			})
		}
	}
	for _, at := range []string{v4 + ":80", v4 + ":8080", v6 + ":8080"} {
		l, err := peer.Server.Listen("tcp", at)
		serve(l, err, mux)
	}

	const (
		answered = "answered"
		refused  = "refused" // by QueryDNS
		failed   = "failed"  // by tsnet, which answers SERVFAIL
	)
	type servers = []*dnstype.Resolver
	loopbackIP := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	tests := []struct {
		servers servers
		want    string
	}{
		{servers{{Addr: "http://" + v4 + "/dns-query"}}, answered},
		{servers{{Addr: "http://" + v4 + ":8080/dns-query"}}, answered},
		{servers{{Addr: "http://" + v6 + ":8080/dns-query"}}, answered},
		{servers{{Addr: "http://" + v4 + "/in/307"}}, answered},
		{servers{{Addr: "http://" + v4 + "/out/307"}}, failed},
		{servers{{Addr: "http://" + v4 + "/out/302"}}, failed},
		{servers{{Addr: "http://" + v4 + "/own/307"}}, failed},

		{servers{{Addr: "http://127.0.0.1:" + port + "/api/reboot?confirm=1"}}, refused},
		{servers{{Addr: "http://" + v4 + "/dns-query"}, {Addr: "http://127.0.0.1:" + port + "/second"}}, refused},
		{servers{{Addr: "http://[::ffff:127.0.0.1]:" + port + "/mapped"}}, refused},
		{servers{{Addr: "http://0.0.0.0:" + port + "/unspecified"}}, refused},
		{servers{{Addr: "http://127.0.0.\uff11:" + port + "/wide"}}, refused},
		{servers{{Addr: "http://" + v4 + "@127.0.0.1:" + port + "/user"}}, refused},
		{servers{{Addr: "http://localhost:" + port + "/name"}}, refused},
		{servers{{Addr: "http://" + netip.AddrPortFrom(own[0], 8080).String() + "/dns-query"}}, refused},
		{servers{{Addr: "http://" + netip.AddrPortFrom(own[1], 8080).String() + "/dns-query"}}, refused},

		{servers{{Addr: "https://127.0.0.1:" + port + "/address"}}, refused},
		{servers{{Addr: "https://doh.example:" + port + "/name", BootstrapResolution: loopbackIP}}, refused},
		{servers{{Addr: "http://" + v4 + "/dns-query"}, {Addr: "https://127.0.0.1:" + port + "/second"}}, refused},
		{servers{{Addr: "https://" + v4 + "/dns-query"}}, refused},

		// tsnet tries this one, at the addresses it knows itself.
		{servers{{Addr: "https://dns.google/dns-query", BootstrapResolution: loopbackIP}}, failed},

		// tsnet does not know these forms.
		{servers{{Addr: "HTTP://127.0.0.1:" + port + "/upper"}}, failed},
		{servers{{Addr: "HTTPS://127.0.0.1:" + port + "/upper"}}, failed},
		{servers{{Addr: "tls://127.0.0.1:" + port}}, failed},
	}
	domain := func(i int) string { return fmt.Sprintf("s%d.example", i) }
	config := &tailcfg.DNSConfig{Routes: map[string][]*dnstype.Resolver{
		"google.example": {{Addr: "8.8.8.8"}},
	}}
	for i, tt := range tests {
		config.Routes[domain(i)] = tt.servers
	}
	c.Server.SetDNSConfig(config)
	n.wait(t, "the DNS domains", func(st network.Status) bool { return len(st.DNSDomains) == len(config.Routes) }, nil)

	ask := func(query []byte) string {
		b, err := n.QueryDNS(testCtx(t), query)
		if err != nil {
			if strings.Contains(err.Error(), "the DNS server ") {
				return refused
			}
			return err.Error()
		}
		var msg dnsmessage.Message
		if err := msg.Unpack(b); err != nil {
			return err.Error()
		}
		if len(msg.Answers) == 1 && reflect.DeepEqual(msg.Answers[0].Body, addrBody(want)) {
			return answered
		}
		if msg.RCode == dnsmessage.RCodeServerFailure {
			return failed
		}
		return msg.GoString()
	}
	for i, tt := range tests {
		name := "db." + domain(i) + "."
		if got := ask(dnsQuery(t, 1, name, dnsmessage.TypeA)); got != tt.want {
			t.Errorf("servers %v: %s, want %s", addrsOfServers(tt.servers), got, tt.want)
		}
		if tt.want != refused {
			continue
		}
		// tsnet goes by the first of two questions.
		msg := dnsmessage.Message{Questions: []dnsmessage.Question{
			{Name: dnsmessage.MustNewName(name), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
			{Name: dnsmessage.MustNewName("db." + domain(0) + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
		}}
		b, err := msg.Pack()
		if err != nil {
			t.Fatal(err)
		}
		if got := ask(b); got != refused {
			t.Errorf("servers %v, two questions: %s, want %s", addrsOfServers(tt.servers), got, refused)
		}
	}
	if got := redirected.Load(); got != 4 {
		t.Errorf("the server in the tailnet redirected %d queries, want 4", got)
	}
	if public.Load() == 0 {
		t.Error("tsnet did not try the public server")
	}
	time.Sleep(100 * time.Millisecond)
	if got := connected.Load(); got != 0 {
		t.Errorf("the service on loopback got %d connections", got)
	}

	// For the address of a public server, tsnet itself adds the server's URL.
	// This does not ask it, because that would send packets.
	upstream := n.srv.Sys().DNSManager.Get().Resolver().GetUpstreamResolvers("db.google.example.")
	if got := addrsOfServers(upstream); !slices.Equal(got, []string{"https://dns.google/dns-query", "8.8.8.8"}) {
		t.Errorf("servers for 8.8.8.8 = %q", got)
	}
	if err := elsewhere(upstream, n.inTailnet(n.srv.Sys().Dialer.Get()), nil); err != nil {
		t.Errorf("8.8.8.8 is refused: %v", err)
	}
}

func addrsOfServers(servers []*dnstype.Resolver) (addrs []string) {
	for _, s := range servers {
		addrs = append(addrs, s.Addr)
	}
	return addrs
}

func TestQueryDNSErrors(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	router := startRouter(t, c, "router")
	arrived := silentDNS(t, router, inSubnet)
	c.SetDNS(tailscaletest.DNS{MagicDNS: true, Split: map[string][]string{"corp.example": {inSubnet.String()}}})
	n := newTestNetwork(t, c, "mac", "")
	device := dnsQuery(t, 1, "router."+tailscaletest.MagicDNSSuffix+".", dnsmessage.TypeA)
	silent := dnsQuery(t, 2, "db.corp.example.", dnsmessage.TypeA)
	mustFail := func(when string, ctx context.Context, query []byte) error {
		t.Helper()
		began := time.Now()
		b, err := n.QueryDNS(ctx, query)
		if err == nil || b != nil {
			t.Errorf("%s: QueryDNS = %x, %v; want only an error", when, b, err)
		}
		if took := time.Since(began); took > 5*time.Second {
			t.Errorf("%s: QueryDNS took %v", when, took)
		}
		return err
	}

	mustFail("before Start", testCtx(t), device)
	n.start(t)
	n.waitState(t, network.NeedsLogin)
	mustFail("before the login", testCtx(t), device)
	n.login(t, c)
	n.lookup(t, "router."+tailscaletest.MagicDNSSuffix+".", dnsmessage.TypeA)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := mustFail("with ctx canceled", ctx, device); !errors.Is(err, context.Canceled) {
		t.Errorf("with ctx canceled: %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := mustFail("with a silent server", ctx, silent); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("with a silent server: %v", err)
	}

	// Start holds the lock until tsnet is up.
	starting, _ := newUnstartedNetwork(t)
	starting.mu.Lock()
	failed := make(chan error, 1)
	go func() {
		_, err := starting.QueryDNS(context.Background(), device)
		failed <- err
	}()
	select {
	case err := <-failed:
		if err == nil {
			t.Error("QueryDNS succeeded during Start")
		}
	case <-time.After(5 * time.Second):
		t.Error("QueryDNS blocked during Start")
	}
	// As when Close comes right after QueryDNS has looked at the status.
	starting.publishLocked(network.Status{State: network.Connected})
	starting.mu.Unlock()
	if _, err := starting.QueryDNS(testCtx(t), device); err == nil {
		t.Error("QueryDNS succeeded without tsnet")
	}

	// Queries that wait for an answer when the network goes away.
	wait := func(timeout time.Duration) (result chan error) {
		result = make(chan error, 1)
		// Over a working tunnel both arrive; the first ones could get lost.
		waitFor(t, "a query arrives over UDP and TCP", func() bool {
			before := arrived.Load()
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			n.QueryDNS(ctx, silent)
			return arrived.Load() >= before+2
		})
		before := arrived.Load()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()
			_, err := n.QueryDNS(ctx, silent)
			result <- err
		}()
		waitFor(t, "the query has arrived", func() bool { return arrived.Load() >= before+2 })
		return result
	}
	finish := func(when string, result chan error) {
		t.Helper()
		select {
		case err := <-result:
			if err == nil {
				t.Errorf("%s: a query without an answer succeeded", when)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("%s: QueryDNS did not return", when)
		}
	}

	result := wait(2 * time.Second)
	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	n.waitState(t, network.NeedsLogin)
	mustFail("after logging out", testCtx(t), device)
	finish("Logout", result)

	n.login(t, c)
	result = wait(time.Minute)
	began := time.Now()
	n.Close() // ends the query
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("Close took %v", took)
	}
	finish("Close", result)
	mustFail("after Close", testCtx(t), device)
}

// Queries keep coming while the network logs out, logs in and closes. They
// may fail, but not hang, crash or race.
func TestQueryDNSConcurrent(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)

	var answers atomic.Int64
	var wg sync.WaitGroup
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop); wg.Wait() })
	// Only for a name that tsnet knows: without a tailnet, it would look for
	// another name's DNS server outside the test.
	query := dnsQuery(t, 1, "mac."+tailscaletest.MagicDNSSuffix+".", dnsmessage.TypeA)
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				b, err := n.QueryDNS(ctx, query)
				if ctx.Err() != nil {
					t.Error("QueryDNS hung")
				}
				cancel()
				if err == nil && len(b) > 0 {
					answers.Add(1)
				} else {
					time.Sleep(100 * time.Microsecond)
				}
			}
		})
	}
	moreAnswers := func() {
		t.Helper()
		before := answers.Load()
		waitFor(t, "queries are answered", func() bool { return answers.Load() >= before+100 })
	}

	n.login(t, c)
	moreAnswers()
	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	n.waitState(t, network.NeedsLogin)
	n.login(t, c)
	moreAnswers()
	closed := make(chan struct{})
	go func() { n.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return")
	}
	after := answers.Load()
	time.Sleep(50 * time.Millisecond)
	if got := answers.Load(); got > after+8 { // the 8 may not have been counted yet
		t.Errorf("%d queries were answered after Close", got-after)
	}
}

func TestDNSDomains(t *testing.T) {
	magic := &ipnstate.TailnetStatus{MagicDNSSuffix: "tailnet.test", MagicDNSEnabled: true}
	routes := func(domains ...string) *tailcfg.DNSConfig {
		c := &tailcfg.DNSConfig{Routes: make(map[string][]*dnstype.Resolver)}
		for _, d := range domains {
			c.Routes[d] = nil
		}
		return c
	}
	// Each record is "name", "name type" or "name type value".
	withRecords := func(c *tailcfg.DNSConfig, records ...string) *tailcfg.DNSConfig {
		for _, s := range records {
			f := append(strings.Fields(s), "", "")
			c.ExtraRecords = append(c.ExtraRecords, tailcfg.DNSRecord{Name: f[0], Type: f[1], Value: cmp.Or(f[2], "192.0.2.1")})
		}
		return c
	}
	for _, tt := range []struct {
		name    string
		tailnet *ipnstate.TailnetStatus
		dns     *tailcfg.DNSConfig
		want    []string
	}{
		{"no network map", nil, nil, nil},
		{"MagicDNS", magic, routes(), []string{"tailnet.test"}},
		{"MagicDNS off", &ipnstate.TailnetStatus{MagicDNSSuffix: "tailnet.test"}, routes(), nil},
		{"MagicDNS off, split DNS", &ipnstate.TailnetStatus{MagicDNSSuffix: "tailnet.test"}, routes("corp.example"), []string{"corp.example"}},
		{"the most important first", magic,
			withRecords(routes("y.example", "b.example", "tailnet.test", "z.example", "c.example", "x.example"),
				"wiki.y.other", "wiki.a.other", "wiki.tailnet.test", "wiki.x.other", "wiki.b.other", "wiki.z.example"),
			[]string{
				"tailnet.test",
				"b.example", "c.example", "x.example", "y.example", "z.example",
				"wiki.a.other", "wiki.b.other", "wiki.x.other", "wiki.y.other",
			}},
		{"case, dots and repeats", magic, routes("Corp.Example.", "corp.example", "TAILNET.test."), []string{"tailnet.test", "corp.example"}},
		{"as the admin says", magic, routes("com", "local", "2.0.192.in-addr.arpa"), []string{"tailnet.test", "2.0.192.in-addr.arpa", "com", "local"}},
		{"every name, or none", magic, routes("", "."), []string{"tailnet.test"}},
		{"not a domain name", magic, routes("a..example", strings.Repeat("x", 64)+".example"), []string{"tailnet.test"}},
		{"records", magic, withRecords(routes(), "b.example", "a.example A", "v6.example AAAA 2001:db8::1", "B.example."),
			[]string{"tailnet.test", "a.example", "b.example", "v6.example"}},
		{"records that tsnet does not take", magic, withRecords(routes(), "a.example TXT", "b.example A text", ".", "a..example"), []string{"tailnet.test"}},
		{"records in other domains", magic, withRecords(routes("corp.example"), "wiki.Tailnet.Test", "tailnet.test", "a.b.corp.example", "corp.example", "notcorp.example"),
			[]string{"tailnet.test", "corp.example", "notcorp.example"}},
		{"records under records", magic, withRecords(routes(), "a.b.c.example", "c.example", "b.c.example", "a.example"),
			[]string{"tailnet.test", "a.example", "c.example"}},
		{"a domain under a record", magic, withRecords(routes("corp.example"), "example"), []string{"tailnet.test", "corp.example", "example"}},
		{"records, MagicDNS off", &ipnstate.TailnetStatus{MagicDNSSuffix: "tailnet.test"}, withRecords(routes(), "wiki.tailnet.test"), []string{"wiki.tailnet.test"}},
	} {
		if got := dnsDomains(tt.tailnet, tt.dns); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestDNSVersion(t *testing.T) {
	type (
		records = []tailcfg.DNSRecord
		servers = []*dnstype.Resolver
		routes  = map[string][]*dnstype.Resolver
	)
	wiki, git := tailcfg.DNSRecord{Name: "wiki.example", Value: "192.0.2.10"}, tailcfg.DNSRecord{Name: "git.example", Value: "192.0.2.11"}
	one, two := &dnstype.Resolver{Addr: "192.0.2.53"}, &dnstype.Resolver{Addr: "192.0.2.54"}

	for name, c := range map[string]*tailcfg.DNSConfig{
		"no network map": nil,
		"nothing":        {},
		"only MagicDNS":  {Proxied: true, Domains: []string{"tailnet.test"}},
	} {
		if got := dnsVersion(c); got != "" {
			t.Errorf("%s: %q, want none", name, got)
		}
	}

	seen := make(map[string]string) // version to name
	for _, tt := range []struct {
		name string
		c    tailcfg.DNSConfig
	}{
		{"a record", tailcfg.DNSConfig{ExtraRecords: records{wiki}}},
		{"another", tailcfg.DNSConfig{ExtraRecords: records{git}}},
		{"both", tailcfg.DNSConfig{ExtraRecords: records{wiki, git}}},
		{"values swapped", tailcfg.DNSConfig{ExtraRecords: records{{Name: wiki.Name, Value: git.Value}, {Name: git.Name, Value: wiki.Value}}}},
		{"with a type", tailcfg.DNSConfig{ExtraRecords: records{{Name: wiki.Name, Type: "A", Value: wiki.Value}}}},
		{"a domain without servers", tailcfg.DNSConfig{Routes: routes{"corp.example": nil}}},
		{"a domain", tailcfg.DNSConfig{Routes: routes{"corp.example": servers{one}}}},
		{"another server", tailcfg.DNSConfig{Routes: routes{"corp.example": servers{two}}}},
		{"both servers", tailcfg.DNSConfig{Routes: routes{"corp.example": servers{one, two}}}},
		{"another domain", tailcfg.DNSConfig{Routes: routes{"lab.example": servers{one}}}},
		{"two domains", tailcfg.DNSConfig{Routes: routes{"corp.example": servers{one}, "lab.example": servers{two}}}},
		{"servers swapped", tailcfg.DNSConfig{Routes: routes{"corp.example": servers{two}, "lab.example": servers{one}}}},
		{"over HTTPS", tailcfg.DNSConfig{Routes: routes{"corp.example": servers{{Addr: "https://dns.example/q"}}}}},
		{"over HTTPS, with an address", tailcfg.DNSConfig{Routes: routes{"corp.example": servers{
			{Addr: "https://dns.example/q", BootstrapResolution: []netip.Addr{inSubnet}},
		}}}},
		{"a record and a domain", tailcfg.DNSConfig{ExtraRecords: records{wiki}, Routes: routes{"corp.example": servers{one}}}},
	} {
		got := dnsVersion(&tt.c)
		if got == "" || len(got) > 20 {
			t.Errorf("%s: %q, want something short", tt.name, got)
		}
		if other, ok := seen[got]; ok {
			t.Errorf("%s: the same version as %s", tt.name, other)
		}
		seen[got] = tt.name
	}

	config := func(reverse bool) *tailcfg.DNSConfig {
		c := &tailcfg.DNSConfig{
			ExtraRecords: records{wiki, git, {Name: wiki.Name, Value: "192.0.2.12"}},
			Routes:       routes{"a.example": servers{one, two}, "b.example": servers{one}, "c.example": servers{two}},
		}
		if reverse {
			slices.Reverse(c.ExtraRecords)
			slices.Reverse(c.Routes["a.example"])
		}
		return c
	}
	want := dnsVersion(config(false))
	for i := range 50 { // Routes comes in a different order each time
		if got := dnsVersion(config(i%2 == 0)); got != want {
			t.Fatalf("in another order: %q, want %q", got, want)
		}
	}
}

// The backend can still have a network map when it is not logged in.
func TestBuildStatusDNS(t *testing.T) {
	config := &tailcfg.DNSConfig{ExtraRecords: []tailcfg.DNSRecord{{Name: "wiki.tailnet.test", Value: "192.0.2.10"}}}
	on := &ipnstate.TailnetStatus{MagicDNSSuffix: "tailnet.test", MagicDNSEnabled: true}
	off := &ipnstate.TailnetStatus{MagicDNSSuffix: "tailnet.test"}
	record := []string{"wiki.tailnet.test"}
	for _, tt := range []struct {
		state   string
		tailnet *ipnstate.TailnetStatus
		domains []string
		version string
		magic   *network.MagicDNS
	}{
		{"NeedsLogin", on, nil, "", nil},
		{"Starting", on, []string{"tailnet.test"}, "", &network.MagicDNS{Enabled: true, Suffix: "tailnet.test"}},
		{"Running", on, []string{"tailnet.test"}, dnsVersion(config), &network.MagicDNS{Enabled: true, Suffix: "tailnet.test"}},
		{"Running", off, record, dnsVersion(config), &network.MagicDNS{Suffix: "tailnet.test"}},
		{"Starting", nil, nil, "", nil},
	} {
		got := buildStatus("home", backend{
			st:    &ipnstate.Status{BackendState: tt.state, CurrentTailnet: tt.tailnet},
			prefs: running(),
			dns:   config,
		})
		if !reflect.DeepEqual(got.MagicDNS, tt.magic) {
			t.Errorf("%s: MagicDNS = %+v, want %+v", tt.state, got.MagicDNS, tt.magic)
		}
		if !reflect.DeepEqual(got.DNSDomains, tt.domains) || got.DNSVersion != tt.version {
			t.Errorf("%s: DNSDomains = %q, DNSVersion = %q; want %q, %q", tt.state, got.DNSDomains, got.DNSVersion, tt.domains, tt.version)
		}
	}
}

// The status follows the tailnet's DNS configuration, each time with a
// signal on Changed. It does not poll here, so tsnet's notifications alone
// must do.
func TestDNSDomainsFollowConfig(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive, MagicDNSSuffix: "magic.test"})
	n := newTestNetwork(t, c, "mac", "")
	n.pollInterval = time.Hour
	n.start(t)
	n.waitState(t, network.NeedsLogin)
	if st := n.Status(); st.DNSDomains != nil || st.MagicDNS != nil {
		t.Errorf("DNSDomains = %q and MagicDNS = %+v before the login", st.DNSDomains, st.MagicDNS)
	}
	on := &network.MagicDNS{Enabled: true, Suffix: "magic.test"}
	off := &network.MagicDNS{Suffix: "magic.test"}
	want := func(when string, magic *network.MagicDNS, want ...string) {
		t.Helper()
		timeout := time.After(10 * time.Second)
		for {
			st := n.Status()
			if reflect.DeepEqual(st.DNSDomains, want) && reflect.DeepEqual(st.MagicDNS, magic) {
				return
			}
			select {
			case <-n.Changed():
			case <-timeout:
				t.Fatalf("%s: DNSDomains = %q, MagicDNS = %+v; want %q, %+v", when, st.DNSDomains, st.MagicDNS, want, magic)
			}
		}
	}

	n.login(t, c)
	want("after the login", on, "magic.test")
	split := map[string][]string{"corp.example": {inSubnet.String()}, "Lab.Example": {inSubnet.String()}}
	c.SetDNS(tailscaletest.DNS{MagicDNS: true, Split: split})
	want("with split DNS", on, "magic.test", "corp.example", "lab.example")
	c.SetDNS(tailscaletest.DNS{Split: split})
	want("without MagicDNS", off, "corp.example", "lab.example")
	c.SetDNS(tailscaletest.DNS{})
	want("with no DNS at all", off)
	records := map[string]netip.Addr{"wiki.magic.test": inSubnet, "wiki.other.example": inSubnet}
	c.SetDNS(tailscaletest.DNS{Records: records})
	want("with only records", off, "wiki.magic.test", "wiki.other.example")
	c.SetDNS(tailscaletest.DNS{MagicDNS: true, Records: records})
	want("with MagicDNS and records", on, "magic.test", "wiki.other.example")
	c.SetDNS(tailscaletest.DNS{MagicDNS: true})
	want("with only MagicDNS", on, "magic.test")
	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	want("after logging out", nil)
}

// Each change to the records or the DNS servers changes the version, with a
// signal on Changed, even if the domains stay the same. The answers are the
// new ones by then: whoever drops cached answers because of it must not get
// the old ones again. As above, the status does not poll.
func TestDNSVersionFollowsConfig(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, MagicDNSSuffix: "magic.test"})
	router := startRouter(t, c, "router")
	first, second := inSubnet, inSubnet.Next()
	for _, server := range []netip.Addr{first, second} { // each answers with its own address
		serveDNS(t, router, server, func(q dnsmessage.Question) []dnsmessage.Resource {
			return []dnsmessage.Resource{resource(q, addrBody(server))}
		})
	}
	old, changed := netip.MustParseAddr("192.0.2.10"), netip.MustParseAddr("192.0.2.11")
	config := func(server netip.Addr, records map[string]netip.Addr) tailscaletest.DNS {
		return tailscaletest.DNS{MagicDNS: true, Split: map[string][]string{"corp.example": {server.String()}}, Records: records}
	}
	c.SetDNS(config(first, nil))

	n := newTestNetwork(t, c, "mac", "")
	n.pollInterval = time.Hour
	n.start(t)
	n.wait(t, "the router", func(st network.Status) bool {
		return st.State == network.Connected && routesOf(st, "router") != nil && st.DNSVersion != ""
	}, nil)
	n.lookup(t, "db.corp.example.", dnsmessage.TypeA) // the tunnel works

	for _, tt := range []struct {
		name string
		dns  tailscaletest.DNS
		ask  string
		want netip.Addr // zero if the name does not exist
	}{
		{"a record added", config(first, map[string]netip.Addr{"wiki.magic.test": old}), "wiki.magic.test.", old},
		{"its value changed", config(first, map[string]netip.Addr{"wiki.magic.test": changed}), "wiki.magic.test.", changed},
		{"the record removed", config(first, nil), "wiki.magic.test.", netip.Addr{}},
		{"another DNS server", config(second, nil), "db.corp.example.", second},
	} {
		before := n.Status()
		select {
		case <-n.Changed(): // for an earlier change
		default:
		}
		c.SetDNS(tt.dns)
		timeout := time.After(10 * time.Second)
		for signaled := false; !signaled || n.Status().DNSVersion == before.DNSVersion; signaled = true {
			select {
			case <-n.Changed():
			case <-timeout:
				t.Fatalf("%s: no signal with a new DNSVersion", tt.name)
			}
		}
		if got := n.Status().DNSDomains; !slices.Equal(got, before.DNSDomains) {
			t.Errorf("%s: DNSDomains changed to %q; the test proves less than it should", tt.name, got)
		}
		b, err := n.QueryDNS(testCtx(t), dnsQuery(t, 1, tt.ask, dnsmessage.TypeA))
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		var msg dnsmessage.Message
		if err := msg.Unpack(b); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		var got netip.Addr
		if len(msg.Answers) == 1 {
			got = netip.AddrFrom4(msg.Answers[0].Body.(*dnsmessage.AResource).A)
		}
		if got != tt.want {
			t.Errorf("%s: the first answer is %v, want %v", tt.name, got, tt.want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// hookHandler calls hook with the text of each log record.
type hookHandler struct {
	slog.Handler
	hook func(string)
}

func (h hookHandler) Handle(ctx context.Context, r slog.Record) error {
	h.hook(r.Message)
	return h.Handler.Handle(ctx, r)
}

// The backend hands out a new DNS configuration before its resolver has it.
// This test stops the backend in between, and reads the DNS configuration
// right then. When readBackend returns the new one, the resolver must have it.
func TestReadBackendWaitsForResolver(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, MagicDNSSuffix: "magic.test"})
	n := newTestNetwork(t, c, "mac", "")
	n.pollInterval = time.Hour

	// While holding is set, the backend stops when it is about to configure
	// its resolver, until release is called.
	var holding atomic.Bool
	stopped, goOn := make(chan struct{}, 1), make(chan struct{})
	release := sync.OnceFunc(func() { close(goOn) })
	t.Cleanup(release) // before Close, which waits for the backend
	n.log = slog.New(hookHandler{n.log.Handler(), func(msg string) {
		if strings.Contains(msg, "configuring DNS") && holding.CompareAndSwap(true, false) {
			stopped <- struct{}{}
			<-goOn
		}
	}})
	n.start(t)
	n.wait(t, "connected, with MagicDNS", func(st network.Status) bool {
		return st.State == network.Connected && len(st.DNSDomains) == 1
	}, nil)

	inBetween := false
	transport := &http.Transport{DialContext: n.lc.Dial}
	defer transport.CloseIdleConnections()
	b, err := readBackend(testCtx(t), &local.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/localapi/v0/dns-config":
			holding.Store(true)
			c.SetDNS(tailscaletest.DNS{MagicDNS: true, Records: map[string]netip.Addr{"wiki.magic.test": inSubnet}})
			select {
			case <-stopped:
				inBetween = true
			case <-r.Context().Done():
			}
		case "/localapi/v0/prefs":
			if inBetween {
				time.AfterFunc(100*time.Millisecond, release)
			}
		}
		return transport.RoundTrip(r)
	})})
	if err != nil {
		t.Fatal(err)
	}
	if !inBetween || b.dns == nil || len(b.dns.ExtraRecords) != 1 {
		t.Fatalf("stopped = %t, DNS configuration = %+v; want the new one, read while the backend was stopped", inBetween, b.dns)
	}
	answer, err := n.QueryDNS(testCtx(t), dnsQuery(t, 1, "wiki.magic.test.", dnsmessage.TypeA))
	if err != nil {
		t.Fatal(err)
	}
	var msg dnsmessage.Message
	if err := msg.Unpack(answer); err != nil {
		t.Fatal(err)
	}
	if len(msg.Answers) != 1 {
		t.Errorf("readBackend returned the new record, but the resolver still answers %v", msg.RCode)
	}
}
