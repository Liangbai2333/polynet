package dns

import (
	"bytes"
	"context"
	"encoding/binary"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"golang.org/x/net/dns/dnsmessage"
)

func TestMalformedQueries(t *testing.T) {
	good := newQuery("db.home", "A")
	set := func(off int, v uint16) []byte {
		b := bytes.Clone(good)
		binary.BigEndian.PutUint16(b[off:], v)
		return b
	}
	two := newQuery("db.home", "A", func(m *dnsmessage.Message) { m.Questions = append(m.Questions, m.Questions[0]) })
	for _, tt := range []struct {
		name      string
		raw       []byte
		rcode     int // -1 if there must be no response
		questions int // in the response
	}{
		{"good", good, 0, 1},
		{"nothing", nil, -1, 0},
		{"no whole header", good[:11], -1, 0},
		{"a response", newQuery("db.home", "A", func(m *dnsmessage.Message) { m.Response = true }), -1, 0},
		{"only a header", set(4, 0)[:12], 1, 0},
		{"a header that promises a question", good[:12], 1, 0},
		{"cut off in the name", good[:15], 1, 0},
		{"cut off in the class", good[:len(good)-1], 1, 0},
		{"two questions", two, 1, 0},
		{"a second question is missing", set(4, 2), 1, 0},
		{"an answer is missing", set(6, 1), 1, 1},
		{"an authority is missing", set(8, 1), 1, 1},
		{"an additional record is missing", set(10, 1), 1, 1},
		{"a name that points to itself", append(bytes.Clone(good[:12]), 0xc0, 12, 0, 1, 0, 1), 1, 0},
		{"a dot in a label", append(bytes.Clone(good[:12]), 3, 'a', '.', 'b', 0, 0, 1, 0, 1), 1, 0},
		{"two OPT records", newQuery("db.home", "A", edns(1232, false), edns(1232, false)), 1, 1},
		{"a notification", newQuery("db.home", "SOA", func(m *dnsmessage.Message) { m.OpCode = 4 }), 4, 1},
		{"an update", newQuery("home", "SOA", func(m *dnsmessage.Message) { m.OpCode = 5; m.Authorities = records("db.home 5 A 1.2.3.4") }), 4, 1},
		{"bytes at the end", append(bytes.Clone(good), "more"...), 0, 1},
	} {
		s := newWorld().server()
		for _, udp := range []bool{true, false} {
			resp := s.respond(t.Context(), tt.raw, udp, new(atomic.Int32))
			if tt.rcode < 0 {
				if resp != nil {
					t.Errorf("%s: response %x", tt.name, resp)
				}
				continue
			}
			if resp == nil {
				t.Errorf("%s: no response", tt.name)
				continue
			}
			m := unpack(t, tt.raw, resp)
			if m.RCode != dnsmessage.RCode(tt.rcode) || len(m.Questions) != tt.questions || (len(m.Answers) > 0) != (tt.rcode == 0) {
				t.Errorf("%s: %s", tt.name, m.GoString())
			}
		}
	}
}

func TestEDNS(t *testing.T) {
	s := newWorld().server()
	for _, tt := range []struct {
		name   string
		change func(*dnsmessage.Message)
		rcode  dnsmessage.RCode // with the part in the OPT record
		opt    bool
		do     bool
	}{
		{name: "none", change: func(*dnsmessage.Message) {}},
		{name: "plain", change: edns(4096, false), opt: true},
		{name: "DNSSEC", change: edns(4096, true), opt: true, do: true},
		{name: "after another record", change: func(m *dnsmessage.Message) {
			m.Additionals = records("db.home 5 TXT hello")
			edns(4096, false)(m)
		}, opt: true},
		{name: "version 1", change: func(m *dnsmessage.Message) {
			edns(4096, false)(m)
			m.Additionals[0].Header.TTL |= 1 << 16
		}, rcode: 16, opt: true},
	} {
		q := newQuery("db.home", "A", tt.change)
		m := unpack(t, q, s.respond(t.Context(), q, true, new(atomic.Int32)))
		if !tt.opt {
			if len(m.Additionals) > 0 {
				t.Errorf("%s: %s", tt.name, m.GoString())
			}
			continue
		}
		if len(m.Additionals) != 1 {
			t.Errorf("%s: %s", tt.name, m.GoString())
			continue
		}
		h := m.Additionals[0].Header
		opt, ok := m.Additionals[0].Body.(*dnsmessage.OPTResource)
		if !ok || len(opt.Options) > 0 || h.Name.String() != "." || h.Class != 1232 || h.DNSSECAllowed() != tt.do ||
			h.ExtendedRCode(m.RCode) != tt.rcode || (len(m.Answers) > 0) != (tt.rcode == 0) {
			t.Errorf("%s: %s", tt.name, m.GoString())
		}
	}
}

// TestSizes asks for a TXT record that makes the response as long as wanted.
func TestSizes(t *testing.T) {
	const plain = 0 // a query without an OPT record
	length := 0     // of the response over TCP
	w := newWorld()
	w.home.Resolver = respondWith(func(m *dnsmessage.Message) {
		txt := &dnsmessage.TXTResource{}
		m.Answers = []dnsmessage.Resource{{Header: record("big.home.example.com 5 TXT x").Header, Body: txt}}
		m.Authorities = records("home.example.com 5 SOA 5")
		empty := pack(*m)
		for n := length - len(empty); n > 0; {
			l := min(n-1, 255)
			if n-1-l == 1 {
				l-- // one byte is not enough for another string
			}
			txt.TXT = append(txt.TXT, strings.Repeat("x", l))
			n -= l + 1
		}
	})
	s := w.server()
	for _, tt := range []struct {
		size  int // that the client says it takes
		limit int
	}{
		{plain, 512}, {1, 512}, {512, 512}, {800, 800}, {1232, 1232}, {1233, 1232}, {65535, 1232},
	} {
		q := newQuery("big.home.example.com", "TXT")
		opt := 0
		if tt.size != plain {
			q = newQuery("big.home.example.com", "TXT", edns(tt.size, false))
			opt = 11
		}
		for _, over := range []int{0, 1} {
			length = tt.limit - opt + over
			full := unpack(t, q, s.respond(t.Context(), q, false, new(atomic.Int32)))
			if full.Truncated || len(full.Answers) != 1 || len(full.Authorities) != 1 || len(pack(full)) != tt.limit+over {
				t.Fatalf("over TCP: %d bytes, want %d", len(pack(full)), tt.limit+over)
			}
			resp := s.respond(t.Context(), q, true, new(atomic.Int32))
			m := unpack(t, q, resp)
			if len(resp) > tt.limit || m.Truncated != (over > 0) || (len(m.Answers) > 0) != (over == 0) || len(m.Additionals) != len(full.Additionals) {
				t.Errorf("client takes %d, response of %d: got %d bytes, truncated %v", tt.size, tt.limit+over, len(resp), m.Truncated)
			}
		}
	}

	// The whole reply fits into a message only with compression that
	// Polynet does not do, so it has no way to pass it on.
	w.home.Resolver = &resolver{f: func(_ context.Context, query []byte) ([]byte, error) { return hugeReply(query), nil }}
	s.SetTable(w.table())
	q := newQuery("big.home.example.com", "SRV")
	for _, udp := range []bool{true, false} {
		m := unpack(t, q, s.respond(t.Context(), q, udp, new(atomic.Int32)))
		if len(m.Answers) > 0 || udp != m.Truncated || udp == (m.RCode == dnsmessage.RCodeServerFailure) {
			t.Errorf("huge reply: %v, truncated %v, %d answers", m.RCode, m.Truncated, len(m.Answers))
		}
	}
}

// hugeReply returns a reply to query whose SRV records have targets that are
// long but compressed.
func hugeReply(query []byte) []byte {
	b := bytes.Clone(query)
	b[2] |= 0x80
	target := uint16(len(b)) + 12 + 6
	n := 0
	add := func(data []byte) {
		b = append(b, 0xc0, 12, 0, 33, 0, 1, 0, 0, 0, 5)
		b = binary.BigEndian.AppendUint16(b, uint16(len(data)))
		b = append(b, data...)
		n++
	}
	long := slices.Concat([]byte{0, 0, 0, 0, 0, 22}, bytes.Repeat(append([]byte{49}, bytes.Repeat([]byte("x"), 49)...), 4), []byte{0})
	add(long)
	for len(b) < 60000 {
		add([]byte{0, 0, 0, 0, 0, 22, byte(target>>8) | 0xc0, byte(target)})
	}
	binary.BigEndian.PutUint16(b[6:], uint16(n))
	return b
}

// TestTruncatedReply passes on that a network's resolver did not get
// everything.
func TestTruncatedReply(t *testing.T) {
	w := newWorld()
	w.home.Resolver = respondWith(func(m *dnsmessage.Message) {
		m.Truncated = true
		m.Answers = records("www.home.example.com 5 A 203.0.113.5")
	})
	if m := exchange(t, w.server(), "www.home.example.com", "A"); !m.Truncated || len(m.Answers) != 1 {
		t.Errorf("%s", m.GoString())
	}
}
