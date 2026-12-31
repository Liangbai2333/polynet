package easytier

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	corehost "github.com/easytier/easytier/easytier-go"
	"github.com/easytier/easytier/easytier-go/proto/common"

	"github.com/liangbai2333/polynet/internal/network"
)

func prefixes(ss ...string) []netip.Prefix {
	var ps []netip.Prefix
	for _, s := range ss {
		ps = append(ps, netip.MustParsePrefix(s))
	}
	return ps
}

func TestUsable(t *testing.T) {
	const lab = "10.144.144.5/24"
	for _, tt := range []struct {
		name   string
		own    string // Config.IPv4
		public []string
		yes    []string
		no     []string
	}{
		// Each with its first and last address, the ones next to it, and the
		// range that is one bit larger.
		{"10/8", lab, nil,
			[]string{"10.0.0.0/8", "10.0.0.0/32", "10.255.255.255/32", "10.1.2.0/24"},
			[]string{"9.255.255.255/32", "11.0.0.0/32", "10.0.0.0/7"}},
		{"172.16/12", lab, nil,
			[]string{"172.16.0.0/12", "172.16.0.0/32", "172.31.255.255/32", "172.20.0.0/16"},
			[]string{"172.15.255.255/32", "172.32.0.0/32", "172.0.0.0/11", "172.0.0.0/8"}},
		{"192.168/16", lab, nil,
			[]string{"192.168.0.0/16", "192.168.0.0/32", "192.168.255.255/32", "192.168.1.0/24"},
			[]string{"192.167.255.255/32", "192.169.0.0/32", "192.168.0.0/15"}},

		{"a tailnet's", lab, nil, nil,
			[]string{"100.64.0.0/10", "100.64.0.1/32", "100.127.255.255/32", "100.100.0.0/16"}},
		{"a proxy tool's", lab, nil, nil,
			[]string{"198.18.0.0/15", "198.18.0.2/32", "198.18.0.0/16", "198.19.255.255/32"}},
		{"a tailnet's and a proxy tool's in public routes", lab, []string{"100.64.7.0/24", "198.18.0.0/16"},
			[]string{"100.64.7.0/24", "100.64.7.1/32", "198.18.0.2/32"},
			[]string{"100.64.8.1/32", "100.64.0.0/10", "198.19.0.1/32"}},
		{"the network's own range is like a tailnet's", "100.64.0.5/24", nil,
			[]string{"100.64.0.0/24", "100.64.0.1/32"},
			[]string{"100.64.1.1/32", "100.64.0.0/10"}},

		{"on the internet", lab, nil, nil,
			[]string{"1.1.1.1/32", "1.1.1.0/24", "203.0.113.0/24", "0.0.0.0/0", "0.0.0.0/1", "128.0.0.0/1"}},
		{"not a device's", lab, nil, nil,
			[]string{"127.0.0.1/32", "127.0.0.0/8", "169.254.1.1/32", "169.254.0.0/16", "0.0.0.0/8", "224.0.0.1/32", "255.255.255.255/32"}},

		{"the network's own range is public", "203.0.113.5/24", nil,
			[]string{"203.0.113.0/24", "203.0.113.0/32", "203.0.113.255/32", "203.0.113.128/25", "10.1.0.0/16"},
			[]string{"203.0.112.255/32", "203.0.114.0/32", "203.0.112.0/23", "1.1.1.1/32"}},

		{"in a public route", lab, []string{"203.0.113.0/24"},
			[]string{"203.0.113.0/24", "203.0.113.0/25", "203.0.113.0/32", "203.0.113.255/32", "192.168.1.0/24"},
			[]string{"203.0.112.0/23", "203.0.112.0/24", "203.0.114.0/24", "1.1.1.1/32", "0.0.0.0/0"}},
		{"half in a public route", lab, []string{"198.51.100.128/25"},
			[]string{"198.51.100.128/25"},
			[]string{"198.51.100.0/24", "198.51.100.0/25"}},
		{"in two public routes, but in neither alone", lab, []string{"198.51.100.0/25", "198.51.100.128/25"},
			[]string{"198.51.100.0/25", "198.51.100.128/25"},
			[]string{"198.51.100.0/24"}},
		{"a public route around a private range", lab, []string{"172.0.0.0/8"},
			[]string{"172.0.0.0/8", "172.0.0.0/11", "172.16.0.0/12", "172.217.0.1/32"},
			[]string{"172.0.0.0/7"}},
		{"a public route that is private", lab, []string{"192.168.1.0/24"},
			[]string{"192.168.1.0/24", "192.168.2.0/24"},
			[]string{"203.0.113.0/24"}},
	} {
		c := Config{IPv4: netip.MustParsePrefix(tt.own), PublicRoutes: prefixes(tt.public...)}
		for want, claims := range map[bool][]string{true: tt.yes, false: tt.no} {
			for _, p := range prefixes(claims...) {
				if got := c.usable(p); got != want {
					t.Errorf("%s: %v usable = %v, want %v", tt.name, p, got, want)
				}
			}
		}
	}
}

func TestAccept(t *testing.T) {
	for _, tt := range []struct {
		name    string
		noRoute bool     // AcceptRoutes is false
		public  []string // PublicRoutes
		addr    string   // the peer's own
		subnets string   // the peer's

		addrs, routes, refused string
	}{
		{name: "nothing public",
			addr: "10.144.144.7", subnets: "192.168.1.0/24 10.1.0.0/16",
			addrs: "10.144.144.7", routes: "192.168.1.0/24 10.1.0.0/16"},
		{name: "public subnets",
			addr: "10.144.144.7", subnets: "203.0.113.0/24 192.168.1.0/24 1.1.1.1/32 172.0.0.0/8",
			addrs: "10.144.144.7", routes: "192.168.1.0/24", refused: "1.1.1.1/32 172.0.0.0/8 203.0.113.0/24"},
		{name: "public subnets that are allowed", public: []string{"203.0.113.0/24"},
			addr: "10.144.144.7", subnets: "203.0.113.0/24 1.1.1.1/32 203.0.113.64/26",
			addrs: "10.144.144.7", routes: "203.0.113.0/24 203.0.113.64/26", refused: "1.1.1.1/32"},
		{name: "a public address",
			addr: "1.1.1.1", subnets: "192.168.1.0/24",
			routes: "192.168.1.0/24", refused: "1.1.1.1/32"},
		{name: "a public address that is allowed", public: []string{"1.1.1.0/24"},
			addr: "1.1.1.1", addrs: "1.1.1.1"},
		{name: "an address in another private range",
			addr: "192.168.7.7", addrs: "192.168.7.7"},
		{name: "a tailnet device's address, also as a subnet",
			addr: "100.64.0.1", subnets: "100.64.0.0/10 100.64.0.1/32",
			refused: "100.64.0.0/10 100.64.0.1/32"},
		{name: "without subnets, an address of a proxy tool", noRoute: true,
			addr: "198.18.0.2", refused: "198.18.0.2/32"},
		{name: "a public address, also as a subnet",
			addr: "1.1.1.1", subnets: "9.9.9.0/24 1.1.1.1/32 0.0.0.0/0 9.9.9.0/24",
			refused: "0.0.0.0/0 1.1.1.1/32 9.9.9.0/24"},
		{name: "no address", subnets: "192.168.1.0/24 1.1.1.0/24",
			routes: "192.168.1.0/24", refused: "1.1.1.0/24"},
		{name: "IPv6 subnets",
			addr: "10.144.144.7", subnets: "2001:db8::/32 fd00::/64",
			addrs: "10.144.144.7", routes: "2001:db8::/32 fd00::/64"},

		{name: "without subnets", noRoute: true, public: []string{"203.0.113.0/24"},
			addr: "10.144.144.7", subnets: "192.168.1.0/24 203.0.113.0/24 1.1.1.0/24 2001:db8::/32",
			addrs: "10.144.144.7"},
		{name: "without subnets, a public address", noRoute: true,
			addr: "1.1.1.1", subnets: "192.168.1.0/24 1.1.1.0/24",
			refused: "1.1.1.1/32"},
		{name: "without subnets, a public address that is allowed", noRoute: true, public: []string{"1.1.1.0/24"},
			addr: "1.1.1.1", addrs: "1.1.1.1"},
		{name: "without subnets, an address in another private range", noRoute: true,
			addr: "192.168.7.7", addrs: "192.168.7.7"},
	} {
		c := Config{IPv4: netip.MustParsePrefix("10.144.144.5/24"), AcceptRoutes: !tt.noRoute, PublicRoutes: prefixes(tt.public...)}
		in := device("1", "My NAS", tt.addr)
		in.Routes = prefixes(strings.Fields(tt.subnets)...)
		want := device("1", "My NAS", tt.addrs)
		want.Routes, want.RefusedRoutes = prefixes(strings.Fields(tt.routes)...), prefixes(strings.Fields(tt.refused)...)
		if got := c.accept([]network.Peer{in}); len(got) != 1 || !peerEqual(got[0], want) {
			t.Errorf("%s:\ngot  %+v\nwant %+v", tt.name, got, want)
		}
	}
}

// TestRefusedAddressHasNoName checks what named makes of a peer whose address
// is refused: it is only shown.
func TestRefusedAddressHasNoName(t *testing.T) {
	c := Config{IPv4: netip.MustParsePrefix("10.144.144.5/24"), Hostname: "mac"}
	peers := named(c.accept([]network.Peer{
		device("1", "NAS", "1.1.1.1"), device("2", "nas", "10.144.144.7"), device("3", "NAS-10-144-144-7", "9.9.9.9"),
	}), c.Hostname, c.IPv4)
	var got []string
	for _, p := range peers {
		got = append(got, fmt.Sprint(p.ID, p.Name, p.Addrs, p.RefusedRoutes))
	}
	want := []string{"1NAS[] [1.1.1.1/32]", "3NAS-10-144-144-7[] [9.9.9.9/32]", "2nas[10.144.144.7] []"}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestRefusedRoutesChangeStatus(t *testing.T) {
	n, err := New(validConfig(), Options{Host: NewHost(nil, nil)})
	if err != nil {
		t.Fatal(err)
	}
	for i, refused := range [][]netip.Prefix{prefixes("1.1.1.0/24"), prefixes("1.1.1.0/24"), prefixes("1.1.1.0/24", "9.9.9.9/32"), nil} {
		p := device("1", "nas", "10.144.144.7")
		p.RefusedRoutes = refused
		n.update(func(s *network.Status) { s.Peers = []network.Peer{p} })
		if got, want := len(n.Changed()) == 1, i != 1; got != want {
			t.Errorf("step %d, now %v: signal = %v, want %v", i, refused, got, want)
		}
		if got := n.Status().Peers[0].RefusedRoutes; !slices.Equal(got, refused) {
			t.Errorf("step %d: the status has %v, want %v", i, got, refused)
		}
		select {
		case <-n.Changed():
		default:
		}
	}
}

func TestLogRefused(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
	n, err := New(validConfig(), Options{Host: NewHost(nil, nil), Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	refusing := func(id string, ranges ...netip.Prefix) network.Peer {
		p := device(id, "hostname", "10.144.144.7")
		p.Routes, p.RefusedRoutes = prefixes("192.168.1.0/24"), ranges
		return p
	}
	var many []netip.Prefix
	for i := range 3000 {
		many = append(many, netip.PrefixFrom(netip.AddrFrom4([4]byte{20, byte(i >> 8), byte(i), 0}), 24))
	}
	const line = `level=INFO msg="not using addresses that an EasyTier device claims" ranges=`
	for i, step := range []struct {
		peers []network.Peer
		want  string
	}{
		{[]network.Peer{refusing("1"), refusing("2")}, ""},
		{[]network.Peer{refusing("1", prefixes("1.1.1.0/24", "9.9.9.9/32")...), refusing("2")}, line + "\"[1.1.1.0/24 9.9.9.9/32]\" more=0\n"},
		{[]network.Peer{refusing("1", prefixes("1.1.1.0/24", "9.9.9.9/32")...), refusing("2")}, ""},
		// Other addresses, none and some again: the same device.
		{[]network.Peer{refusing("1", prefixes("8.8.8.0/24")...)}, ""},
		{[]network.Peer{refusing("1")}, ""},
		{nil, ""},
		{[]network.Peer{refusing("1", prefixes("1.1.1.0/24")...)}, ""},
		{[]network.Peer{refusing("2", many...)}, line + `"[20.0.0.0/24 20.0.1.0/24 20.0.2.0/24 20.0.3.0/24 20.0.4.0/24 20.0.5.0/24 20.0.6.0/24 20.0.7.0/24 20.0.8.0/24 20.0.9.0/24]" more=2990` + "\n"},
	} {
		logs.Reset()
		n.logRefused(step.peers)
		if got := logs.String(); got != step.want {
			t.Errorf("step %d logs %q, want %q", i, got, step.want)
		}
	}

	// One member that pretends to be many devices.
	logs.Reset()
	for i := range 1000 {
		n.logRefused([]network.Peer{refusing(strconv.Itoa(100+i), many[0])})
	}
	if got := strings.Count(logs.String(), "\n"); got != maxRefusedLogs-2 {
		t.Errorf("%d more logs, want %d", got, maxRefusedLogs-2)
	}
	if len(n.refused) != maxRefusedLogs {
		t.Errorf("remembers %d devices, want %d", len(n.refused), maxRefusedLogs)
	}
}

// span is a range of IPv4 addresses as numbers. FuzzAccept uses it to check
// accept without netip.Prefix, which accept uses.
type span struct{ first, last uint32 }

func (s span) contains(o span) bool { return s.first <= o.first && o.last <= s.last }

func spanOf(addr uint32, bits int) span {
	size := uint64(1) << (32 - bits)
	first := uint64(addr) / size * size
	return span{uint32(first), uint32(first + size - 1)}
}

func spanOfPrefix(p netip.Prefix) span { return spanOf(number(p.Addr()), p.Bits()) }

func number(a netip.Addr) uint32 {
	b := a.As4()
	return binary.BigEndian.Uint32(b[:])
}

func address(n uint32) netip.Addr {
	return netip.AddrFrom4([4]byte(binary.BigEndian.AppendUint32(nil, n)))
}

var privateSpans = []span{
	{0x0a000000, 0x0affffff}, // 10.0.0.0 to 10.255.255.255
	{0xac100000, 0xac1fffff}, // 172.16.0.0 to 172.31.255.255
	{0xc0a80000, 0xc0a8ffff}, // 192.168.0.0 to 192.168.255.255
}

// FuzzAccept lists a peer whose address and subnets come from script, six
// bytes for each, and so do the PublicRoutes. Most are near the ends of a
// private range, the network's own range or another range that matters.
func FuzzAccept(f *testing.F) {
	const own = 0x0a909005 // 10.144.144.5
	f.Add(uint32(own), byte(24), []byte{}, uint64(1))
	// 1.1.1.1 as the address and as a subnet, and 1.1.1.0/24.
	f.Add(uint32(own), byte(24), []byte{4, 1, 1, 1, 1, 32, 5, 1, 1, 1, 1, 32, 5, 1, 1, 1, 0, 24}, uint64(2))
	// 203.0.113.0/24 is allowed, and 203.0.113.0/25, /23 and 203.0.114.0/24 are advertised.
	f.Add(uint32(own), byte(24), []byte{7, 203, 0, 113, 0, 24, 5, 203, 0, 113, 0, 25, 5, 203, 0, 113, 0, 23, 5, 203, 0, 114, 0, 24}, uint64(3))
	// The network has 203.0.113.0/24, which is advertised, like 172.0.0.0/8.
	f.Add(uint32(0xcb007105), byte(24), []byte{5, 203, 0, 113, 0, 24, 6, 172, 16, 0, 0, 8, 4, 203, 0, 113, 9, 32}, uint64(4))
	// The first and last address of 10.0.0.0/8 and the ones next to them, then
	// 10.0.0.0/8, 10.0.0.0/7, 172.16.0.0/12 and 172.0.0.0/11.
	f.Add(uint32(own), byte(24), []byte{
		1, 0, 0, 0, 0, 32, 1, 1, 0, 0, 0, 32, 1, 0, 255, 0, 0, 32, 1, 1, 1, 0, 0, 32,
		1, 0, 0, 0, 0, 8, 1, 0, 0, 0, 0, 7, 1, 2, 0, 0, 0, 12, 1, 2, 0, 0, 0, 11,
	}, uint64(5))
	f.Fuzz(func(t *testing.T, self uint32, selfBits byte, script []byte, seed uint64) {
		cfg := Config{IPv4: netip.PrefixFrom(address(self), max(8, int(selfBits)%32)), AcceptRoutes: true}
		usable := append(slices.Clone(privateSpans), spanOfPrefix(cfg.IPv4))
		var edges []uint32
		for _, s := range usable {
			edges = append(edges, s.first, s.last)
		}
		edges = append(edges, 0, 0x01010101, 0x64400000, 0x647fffff, 0xc6120000, 0xc613ffff, 0x7f000001, 0xa9fe0000, 0xcb007100, 0xe0000000, 0xffffffff)

		route := &corehost.Route{PeerId: 7, Hostname: "nas", NextHopPeerId: 7}
		var addr []netip.Prefix // at most one
		var subnets []netip.Prefix
		for i := 0; i+5 < len(script) && i < 6*64; i += 6 {
			b := script[i : i+6]
			n := binary.BigEndian.Uint32(b[1:])
			if b[0]&4 == 0 {
				n = edges[int(b[1])%len(edges)] + uint32(int32(int8(b[2]))<<(b[3]%25))
			}
			p := netip.PrefixFrom(address(n), int(b[5])%33)
			switch b[0] & 3 {
			case 0:
				if n != 0 { // this is how EasyTier lists a device without an address
					route.Ipv4Addr = &common.Ipv4Inet{Address: &common.Ipv4Addr{Addr: n}, NetworkLength: 24}
					addr = []netip.Prefix{netip.PrefixFrom(p.Addr(), 32)}
				}
			case 1, 2:
				s := p.String() // can have host bits
				if p.IsSingleIP() && b[0]&8 == 0 {
					s = p.Addr().String()
				}
				route.ProxyCidrs = append(route.ProxyCidrs, s)
				subnets = append(subnets, p.Masked())
			case 3:
				cfg.PublicRoutes = append(cfg.PublicRoutes, p.Masked())
				usable = append(usable, spanOfPrefix(p))
			}
		}

		listed := peersFromRoutes([]*corehost.Route{route})
		before := slices.Clone(listed)
		peers := cfg.accept(listed)
		if !slices.EqualFunc(listed, before, peerEqual) {
			t.Error("accept changed its argument")
		}
		if len(peers) != 1 {
			t.Fatalf("one peer became %d", len(peers))
		}
		got := peers[0]
		own := func(p network.Peer) (out []netip.Prefix) {
			for _, a := range p.Addrs {
				out = append(out, netip.PrefixFrom(a, a.BitLen()))
			}
			return out
		}

		// Every single address that is used is in one of the ranges. If one were
		// not, then so would be the first, the last or one next to an end of a
		// range. Some random ones as well.
		random := rand.New(rand.NewPCG(seed, 0))
		for _, p := range append(own(got), got.Routes...) {
			s := spanOfPrefix(p)
			check := []uint32{s.first, s.last}
			for _, u := range usable {
				check = append(check, u.first-1, u.first, u.last, u.last+1)
			}
			for range 8 {
				check = append(check, s.first+uint32(random.Uint64N(uint64(s.last-s.first)+1)))
			}
			for _, n := range check {
				if s.first <= n && n <= s.last && !slices.ContainsFunc(usable, func(u span) bool { return u.first <= n && n <= u.last }) {
					t.Errorf("uses %v, which has %v", p, address(n))
				}
			}
		}

		// What is all in one of the ranges is used, in the order in which it is
		// listed. Everything else is refused, and nothing gets lost.
		split := func(ps []netip.Prefix) (used, refused []netip.Prefix) {
			for _, p := range ps {
				if slices.ContainsFunc(usable, func(u span) bool { return u.contains(spanOfPrefix(p)) }) {
					used = append(used, p)
				} else {
					refused = append(refused, p)
				}
			}
			return used, refused
		}
		usedAddr, refusedAddr := split(addr)
		usedSubnets, refusedSubnets := split(subnets)
		if !slices.Equal(own(got), usedAddr) || !slices.Equal(got.Routes, usedSubnets) {
			t.Errorf("uses %v and %v, want %v and %v", got.Addrs, got.Routes, usedAddr, usedSubnets)
		}
		refused := make(map[netip.Prefix]bool)
		for _, p := range slices.Concat(refusedAddr, refusedSubnets) {
			refused[p] = true
			if !slices.Contains(got.RefusedRoutes, p) {
				t.Errorf("%v is neither used nor in %v", p, got.RefusedRoutes)
			}
		}
		if len(got.RefusedRoutes) != len(refused) {
			t.Errorf("refuses %v, want the %d in %v", got.RefusedRoutes, len(refused), refused)
		}
		for i, p := range got.RefusedRoutes {
			if i > 0 && got.RefusedRoutes[i-1].Compare(p) >= 0 {
				t.Errorf("%v is not sorted", got.RefusedRoutes)
			}
		}

		slices.Reverse(route.ProxyCidrs)
		if p := cfg.accept(peersFromRoutes([]*corehost.Route{route}))[0]; !slices.Equal(p.RefusedRoutes, got.RefusedRoutes) {
			t.Errorf("another order refuses %v, not %v", p.RefusedRoutes, got.RefusedRoutes)
		}

		cfg.AcceptRoutes = false
		if p := cfg.accept(listed)[0]; !slices.Equal(p.Addrs, got.Addrs) || len(p.Routes) != 0 || !slices.Equal(p.RefusedRoutes, refusedAddr) {
			t.Errorf("without AcceptRoutes: %+v, want the address %v and to refuse %v", p, got.Addrs, refusedAddr)
		}
	})
}
