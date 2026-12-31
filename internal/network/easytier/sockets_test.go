package easytier

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/easytier/easytier/easytier-go/platform"
	"tailscale.com/net/netmon"
)

func socketConfig(t *testing.T, peers ...string) underlay {
	t.Helper()
	u := underlay{owns: func(netip.Addr) bool { return false }}
	for _, peer := range peers {
		node, ok := parseNodeURL(peer)
		if !ok {
			t.Fatalf("invalid test peer %q", peer)
		}
		u.nodes = append(u.nodes, node)
	}
	return u
}

func TestSocketMarks(t *testing.T) {
	s := newSockets(nil)
	s.lookupTXT = func(_ context.Context, q platform.DNSQuery) (string, error) { return "record of " + q.Host, nil }
	mark := s.add(socketConfig(t))
	ctx := t.Context()
	q := platform.DNSQuery{SocketMark: &mark, Host: "127.0.0.1"}
	if txt, err := s.LookupTXT(ctx, q); err != nil || txt != "record of 127.0.0.1" {
		t.Errorf("LookupTXT = %q, %v", txt, err)
	}
	if _, err := s.LookupSRV(ctx, q); err == nil {
		t.Error("allowed SRV")
	}
	s.remove(mark)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	dst := netip.MustParseAddrPort("192.0.2.10:11010")
	for _, m := range []*uint32{nil, new(uint32), &mark, new(mark + 1)} {
		c := platform.SocketContext{SocketMark: m}
		b := platform.TCPBindOptions{Context: c, LocalAddr: &net.TCPAddr{IP: net.IPv4zero}}
		o := platform.TCPConnectOptions{Bind: b, RemoteAddr: net.TCPAddrFromAddrPort(dst)}
		if _, err := s.ConnectTCP(canceled, o); !errors.Is(err, errSocketDenied) {
			t.Error("accepted invalid mark on ConnectTCP")
		}
		if _, err := s.ListenTCP(ctx, platform.TCPListenOptions{Bind: b, Purpose: platform.TCPListenHolePunch}); !errors.Is(err, errSocketDenied) {
			t.Error("accepted invalid mark on ListenTCP")
		}
		if _, err := s.BindUDP(ctx, platform.UDPBindOptions{Context: c}); !errors.Is(err, errSocketDenied) {
			t.Error("accepted invalid mark on BindUDP")
		}
		if _, err := s.LocalAddrForRemote(canceled, net.UDPAddrFromAddrPort(dst), c); !errors.Is(err, errSocketDenied) {
			t.Error("accepted invalid mark on LocalAddrForRemote")
		}
		q.SocketMark = m
		if _, err := s.LookupIP(ctx, q); !errors.Is(err, errSocketDenied) {
			t.Error("accepted invalid mark on LookupIP")
		}
		if _, err := s.LookupTXT(ctx, q); !errors.Is(err, errSocketDenied) {
			t.Error("accepted invalid mark on LookupTXT")
		}
	}
}

func TestSocketPurposes(t *testing.T) {
	s := newSockets(nil)
	// Cancel before dialing. An allowed request reaches net.Dialer, but
	// the test never sends a SYN to the documentation address.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	remote := net.TCPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.10:11010"))
	_, routeErr := netmon.DefaultRoute()
	for range 2 {
		var logs bytes.Buffer
		u := socketConfig(t)
		u.log = slog.New(slog.NewTextHandler(&logs, nil))
		mark := s.add(u)
		c := platform.SocketContext{SocketMark: &mark}
		b := platform.TCPBindOptions{Context: c, LocalAddr: &net.TCPAddr{IP: net.IPv4zero}}
		for range 2 {
			for i := range 256 {
				tcp := platform.TCPConnectPurpose(i)
				allowed := slices.Contains([]platform.TCPConnectPurpose{
					platform.TCPConnectManual, platform.TCPConnectDirect, platform.TCPConnectSTUNProbe, platform.TCPConnectHolePunch,
				}, tcp)
				want := errSocketDenied
				if allowed {
					want = context.Canceled
				}
				conn, err := s.ConnectTCP(ctx, platform.TCPConnectOptions{Bind: b, RemoteAddr: remote, Purpose: tcp})
				if conn != nil {
					conn.Close()
				}
				if !errors.Is(err, want) {
					t.Errorf("ConnectTCP(%d) = %v, want %v", i, err, want)
				}

				udp := platform.UDPBindPurpose(i)
				allowed = slices.Contains([]platform.UDPBindPurpose{
					platform.UDPBindDirect, platform.UDPBindSTUNProbe, platform.UDPBindHolePunchCandidate, platform.UDPBindHolePunchControl,
				}, udp)
				pc, err := s.BindUDP(t.Context(), platform.UDPBindOptions{Context: c, Purpose: udp})
				if pc != nil {
					pc.Close()
				}
				checkPurpose(t, "BindUDP", i, allowed, routeErr, err)

				listen := platform.TCPListenPurpose(i)
				l, err := s.ListenTCP(t.Context(), platform.TCPListenOptions{Bind: b, Purpose: listen})
				if l != nil {
					l.Close()
				}
				checkPurpose(t, "ListenTCP", i, listen == platform.TCPListenHolePunch, routeErr, err)
			}
		}
		if got, want := strings.Count(logs.String(), "level=WARN"), 3*256-4-4-1; got != want {
			t.Errorf("warnings = %d, want %d (one per rejected purpose per network)", got, want)
		}
		if strings.Contains(logs.String(), remote.IP.String()) {
			t.Error("warning included peer address")
		}
	}
}

func checkPurpose(t *testing.T, op string, i int, allowed bool, routeErr, err error) {
	t.Helper()
	if !allowed {
		if !errors.Is(err, errSocketDenied) {
			t.Errorf("%s(%d) = %v, want denied", op, i, err)
		}
	} else if runtime.GOOS == "darwin" && routeErr != nil {
		if err == nil || errors.Is(err, errSocketDenied) {
			t.Errorf("%s(%d) = %v, want missing route", op, i, err)
		}
	} else if err != nil {
		t.Errorf("%s(%d) = %v, want success", op, i, err)
	}
}

func TestSocketRoutes(t *testing.T) {
	s := newSockets(nil)
	s.local.until = time.Now().Add(time.Minute)
	s.local.ips = localAddresses([]net.Addr{
		&net.IPNet{IP: net.ParseIP("192.0.2.1"), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("198.51.100.65"), Mask: net.CIDRMask(26, 32)},
		&net.IPNet{IP: net.ParseIP("198.51.100.10"), Mask: net.CIDRMask(31, 32)},
		&net.IPNet{IP: net.ParseIP("198.51.100.13"), Mask: net.CIDRMask(31, 32)},
		// A local address wins over a broadcast regardless of enumeration order.
		&net.IPNet{IP: net.ParseIP("203.0.113.0"), Mask: net.CIDRMask(32, 32)},
		&net.IPNet{IP: net.ParseIP("203.0.113.1"), Mask: net.CIDRMask(24, 32)},
		&net.IPNet{IP: net.ParseIP("203.0.113.255"), Mask: net.CIDRMask(32, 32)},
		&net.IPNet{IP: net.ParseIP("2001:db8::1"), Mask: net.CIDRMask(64, 128)},
	})
	for _, tc := range []struct {
		ip                string
		peer, node, owned socketPath
	}{
		{"127.0.0.1", deny, viaSystem, viaSystem},
		{"::ffff:127.0.0.1", deny, viaSystem, viaSystem},
		{"::1", deny, viaSystem, viaSystem},
		{"192.0.2.1", deny, viaSystem, viaSystem},
		{"2001:db8::1", deny, viaSystem, viaSystem},
		{"0.0.0.0", deny, viaPhysical, viaPhysical},
		{"::", deny, viaPhysical, viaPhysical},
		{"224.0.0.1", deny, viaPhysical, viaPhysical},
		{"ff02::1", deny, viaPhysical, viaPhysical},
		{"255.255.255.255", deny, viaPhysical, viaPhysical},
		{"192.0.2.0", deny, viaPhysical, viaPhysical},
		{"192.0.2.255", deny, viaPhysical, viaPhysical},
		{"198.51.100.64", deny, viaPhysical, viaPhysical},
		{"198.51.100.127", deny, viaPhysical, viaPhysical},
		{"198.51.100.11", viaPhysical, viaPhysical, viaPhysical},
		{"198.51.100.12", viaPhysical, viaPhysical, viaPhysical},
		{"203.0.113.0", deny, viaSystem, viaSystem},
		{"203.0.113.255", deny, viaSystem, viaSystem},
		{"169.254.1.2", deny, viaPhysical, viaPhysical},
		{"fe80::1", deny, viaPhysical, viaPhysical},
		{"10.1.2.3", viaPhysical, viaSystem, viaPhysical},
		{"172.31.0.1", viaPhysical, viaSystem, viaPhysical},
		{"192.168.1.2", viaPhysical, viaSystem, viaPhysical},
		{"100.64.0.1", viaPhysical, viaSystem, viaPhysical},
		{"::ffff:100.127.255.254", viaPhysical, viaSystem, viaPhysical},
		{"fc00::1", viaPhysical, viaSystem, viaPhysical},
		{"fd00::1", viaPhysical, viaSystem, viaPhysical},
		{"198.19.1.3", viaPhysical, viaSystem, viaPhysical},
		{"100.128.0.1", viaPhysical, viaPhysical, viaPhysical},
		{"198.20.0.1", viaPhysical, viaPhysical, viaPhysical},
		{"192.0.2.10", viaPhysical, viaPhysical, viaPhysical},
		{"2001:db8::2", viaPhysical, viaPhysical, viaPhysical},
	} {
		dst := netip.AddrPortFrom(netip.MustParseAddr(tc.ip), 11010)
		for scheme, other := range map[string]string{"tcp": "udp", "udp": "tcp"} {
			u := socketConfig(t, scheme+"://"+dst.String())
			owned := false
			u.owns = func(ip netip.Addr) bool {
				if ip != dst.Addr().Unmap() {
					t.Errorf("owns called with %v for %v", ip, dst)
				}
				return owned
			}
			mark := s.add(u)
			n := s.network(&mark)
			for _, test := range []struct {
				scheme string
				port   uint16
				owned  bool
				want   socketPath
			}{
				{"", 11010, false, tc.peer},
				{other, 11010, false, tc.peer},
				{scheme, 11011, false, tc.peer},
				{scheme, 11010, false, tc.node},
				{scheme, 11010, true, tc.owned},
			} {
				owned = test.owned
				path, _ := n.route(test.scheme, netip.AddrPortFrom(dst.Addr(), test.port))
				if path != test.want {
					t.Errorf("node %s://%s, %+v: got %v", scheme, dst, test, path)
				}
			}
		}
	}
}

func TestSocketLocalAddresses(t *testing.T) {
	s := newSockets(nil)
	mark := s.add(socketConfig(t))
	n := s.network(&mark)
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range addrs {
		prefix, err := netip.ParsePrefix(addr.String())
		if err != nil {
			t.Fatal("invalid interface prefix")
		}
		if path, _ := n.route("udp", netip.AddrPortFrom(prefix.Addr(), 9000)); path != deny {
			t.Error("accepted local interface address")
		}
	}
	// Simulate acquiring an address while a socket is active.
	dst := netip.MustParseAddrPort("192.0.2.12:9000")
	s.local.ips[dst.Addr()] = ourAddress
	if path, _ := n.route("udp", dst); path != deny {
		t.Error("ignored interface cache")
	}
	s.local.until = time.Time{}
	if path, _ := n.route("udp", dst); path != viaPhysical {
		t.Error("kept stale interface cache")
	}
}

func TestSocketDNS(t *testing.T) {
	s := newSockets(nil)
	u := socketConfig(t, "tcp://node.example:11010", "udp://node.example:11011")
	mark, other := s.add(u), s.add(u)
	lookup := func(host string, version uint8, addresses ...string) {
		t.Helper()
		var ips []netip.Addr
		for _, address := range addresses {
			ips = append(ips, netip.MustParseAddr(address))
		}
		s.lookupIP = func(context.Context, platform.DNSQuery) ([]netip.Addr, error) { return ips, nil }
		q := platform.DNSQuery{Host: host, IPVersion: version, SocketMark: &mark}
		if got, err := s.LookupIP(t.Context(), q); err != nil || !slices.Equal(ips, got) {
			t.Errorf("lookup = %v, %v", got, err)
		}
	}
	check := func(m uint32, ip string, want socketPath) {
		t.Helper()
		for _, scheme := range []string{"tcp", "udp"} {
			for _, port := range []uint16{11010, 11011} {
				dst := netip.AddrPortFrom(netip.MustParseAddr(ip), port)
				expected := want
				if (scheme == "tcp") != (port == 11010) {
					expected = deny
				}
				if got, _ := s.network(&m).route(scheme, dst); got != expected {
					t.Errorf("mark %d, %s://%s = %v, want %v", m, scheme, dst, got, expected)
				}
			}
		}
	}
	lookup("NODE.example", 0, "::ffff:127.0.0.1", "::1")
	check(mark, "127.0.0.1", viaSystem)
	check(other, "127.0.0.1", deny)
	lookup("node.example", 4, "127.0.0.2", "127.0.0.3")
	check(mark, "127.0.0.1", deny)
	check(mark, "::1", viaSystem)
	check(mark, "127.0.0.2", viaSystem)
	lookup("other.example", 4, "127.0.0.1")
	check(mark, "127.0.0.1", deny)
	// A mapped IPv4 answer to an IPv6-only query is unusable by the
	// core. It must not add an IPv4 exception or outlive the next query.
	lookup("node.example", 6, "::ffff:127.0.0.1")
	lookup("node.example", 6)
	check(mark, "127.0.0.1", deny)
	check(mark, "::1", deny)
	check(mark, "127.0.0.3", viaSystem)
	lookup("node.example", 0)
	check(mark, "127.0.0.3", deny)
}

func TestSocketUnsupportedOptions(t *testing.T) {
	s := newSockets(nil)
	mark := s.add(socketConfig(t))
	c := platform.SocketContext{SocketMark: &mark}
	ns := c
	ns.NetNS = new("unsupported")
	for _, o := range []platform.UDPBindOptions{
		{Context: ns}, {Context: c, BindDevice: new("unsupported")},
		{Context: c, ReuseAddr: true}, {Context: c, ReusePort: true},
	} {
		if pc, err := s.BindUDP(t.Context(), o); err == nil {
			pc.Close()
			t.Error("accepted unsupported UDP options")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, b := range []platform.TCPBindOptions{{Context: ns}, {Context: c, BindDevice: new("unsupported")}} {
		b.LocalAddr = &net.TCPAddr{IP: net.IPv4zero}
		if l, err := s.ListenTCP(t.Context(), platform.TCPListenOptions{Bind: b, Purpose: platform.TCPListenHolePunch}); err == nil {
			l.Close()
			t.Error("accepted unsupported TCP listener options")
		}
		remote := net.TCPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.10:11010"))
		_, err := s.ConnectTCP(ctx, platform.TCPConnectOptions{Bind: b, RemoteAddr: remote})
		if err == nil || errors.Is(err, context.Canceled) {
			t.Error("unsupported TCP options reached DialContext")
		}
	}
}

func TestSocketLocalAddrForTCPNode(t *testing.T) {
	s := newSockets(nil)
	u := socketConfig(t, "tcp://[::1]:11010", "tcp://[fd00::1]:11010")
	var checked netip.Addr
	owned := false
	u.owns = func(ip netip.Addr) bool {
		checked = ip
		return owned
	}
	mark := s.add(u)
	c := platform.SocketContext{SocketMark: &mark, IPVersion: platform.IPVersionV6}
	n := s.network(&mark)
	private := netip.MustParseAddrPort("[fd00::1]:11010")
	// Check route selection without requiring IPv6 connectivity.
	s.local.ips = make(map[netip.Addr]localKind)
	s.local.until = time.Now().Add(time.Minute)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _ = s.LocalAddrForRemote(ctx, net.UDPAddrFromAddrPort(private), c)
	if checked != private.Addr() {
		t.Error("source address probe did not check ownership of the private TCP node")
	}
	if path, _ := n.route(sourceProbe, private); path != viaSystem {
		t.Error("private TCP node should use the system route for a source address probe")
	}
	owned = true
	if path, _ := n.route(sourceProbe, private); path != viaPhysical {
		t.Error("owned TCP node should use the physical interface")
	}
	owned = false
	s.local.ips[private.Addr()] = ourAddress
	for _, ip := range []netip.Addr{netip.IPv6Loopback(), private.Addr()} {
		remote := net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 11011))
		if _, err := s.LocalAddrForRemote(t.Context(), remote, c); !errors.Is(err, errSocketDenied) {
			t.Errorf("accepted local address %s on a different port", remote)
		}
	}

	t.Run("loopback", func(t *testing.T) {
		remote := &net.UDPAddr{IP: net.IPv6loopback, Port: 11010}
		probe, err := net.DialUDP("udp6", nil, remote)
		if err != nil {
			t.Skipf("no IPv6 loopback: %v", err)
		}
		probe.Close()
		local, err := s.LocalAddrForRemote(t.Context(), remote, c)
		if err != nil || !local.(*net.UDPAddr).IP.IsLoopback() {
			t.Fatalf("source address probe for TCP node: %v", err)
		}
	})
}

func TestSTUNProbePrivate(t *testing.T) {
	s := newSockets(nil)
	mark := s.add(socketConfig(t))
	// It never sends a SYN; see TestSocketPurposes.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, dst := range []string{"10.0.0.1:80", "192.168.1.1:80", "100.64.0.1:80", "[::ffff:10.0.0.1]:80", "[fd7a::1]:80", "[fd7a::1%lan]:80", "198.18.0.1:80", "192.0.2.10:80", "[2001:db8::1]:80"} {
		o := platform.TCPConnectOptions{
			Bind:       platform.TCPBindOptions{Context: platform.SocketContext{SocketMark: &mark}},
			RemoteAddr: net.TCPAddrFromAddrPort(netip.MustParseAddrPort(dst)),
		}
		public := strings.HasPrefix(dst, "192.0.2.") || strings.HasPrefix(dst, "[2001:")
		for purpose, denied := range map[platform.TCPConnectPurpose]bool{platform.TCPConnectSTUNProbe: !public, platform.TCPConnectDirect: false} {
			o.Purpose = purpose
			if _, err := s.ConnectTCP(ctx, o); errors.Is(err, errSocketDenied) != denied {
				t.Errorf("purpose %d to %s: %v", purpose, dst, err)
			}
		}
	}
}

func TestSocketLoopback(t *testing.T) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s := newSockets(nil)
	mark := s.add(socketConfig(t, "tcp://"+l.Addr().String(), "udp://127.0.0.1:11011"))
	c := platform.SocketContext{SocketMark: &mark}
	o := platform.TCPConnectOptions{Bind: platform.TCPBindOptions{Context: c}, RemoteAddr: l.Addr().(*net.TCPAddr)}
	for _, purpose := range []platform.TCPConnectPurpose{platform.TCPConnectDirect, platform.TCPConnectHolePunch, platform.TCPConnectSTUNProbe, platform.TCPConnectManual} {
		o.Purpose = purpose
		conn, err := s.ConnectTCP(t.Context(), o)
		if conn != nil {
			conn.Close()
		}
		if (err == nil) != (purpose == platform.TCPConnectManual) {
			t.Errorf("loopback connect purpose %d: %v", purpose, err)
		}
	}
	remote := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 11011}
	local, err := s.LocalAddrForRemote(t.Context(), remote, c)
	if err != nil || !local.(*net.UDPAddr).IP.IsLoopback() {
		t.Fatalf("local address for node: %v", err)
	}
	remote.Port++
	if _, err := s.LocalAddrForRemote(t.Context(), remote, c); !errors.Is(err, errSocketDenied) {
		t.Error("accepted loopback at different port")
	}
}
