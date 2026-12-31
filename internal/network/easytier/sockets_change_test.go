package easytier

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/easytier/easytier/easytier-go/platform"
)

func physical(index int, ss ...string) physicalNetwork {
	var addrs []net.Addr
	for _, s := range ss {
		p := netip.MustParsePrefix(s)
		addrs = append(addrs, &net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen())})
	}
	return physicalNetwork{index, physicalPrefixes(addrs)}
}

func loopback(t testing.TB) physicalNetwork {
	t.Helper()
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagLoopback != 0 {
			return physical(iface.Index, "192.0.2.254/24")
		}
	}
	t.Fatal("missing loopback")
	return physicalNetwork{}
}

func TestSocketPhysicalNetwork(t *testing.T) {
	const (
		v4    = "192.0.2.1/24"
		alias = "192.0.2.2/24"
		v6    = "2001:db8::1/64"
		temp  = "2001:db8::2/64"
		other = "2001:db8:1::1/64"
	)
	if p := physical(1, "fe80::1/64", "169.254.1.2/16", "::/128", "127.0.0.1/8"); len(p.prefixes) != 0 {
		t.Errorf("counted unusable addresses: %v", p)
	}
	for _, tc := range []struct {
		old, now physicalNetwork
		close    bool
	}{
		{physical(1, v4), physical(2, v4), true},
		{physical(1, v4), physical(1, alias), true},
		{physical(1, v4), physical(1, v4, alias), true},
		{physical(1, v4, alias, v6), physical(1, other, alias, v4), false},
		{physical(1, v6, temp), physical(1, temp), false},
		{physical(1, temp), physical(1, v6), false},
		{physical(1, temp), physical(1, other), true},
		{physical(1, v6), physical(1, v4, v6), true},
	} {
		c := &udpSocket{physical: tc.old}
		if got := c.stale(tc.now, nil); got != tc.close {
			t.Errorf("UDP %v -> %v: stale = %v", tc.old, tc.now, got)
		}
	}
}

func TestSocketLinkChanges(t *testing.T) {
	s := newSockets(nil)
	p := physical(1, "192.0.2.1/24")
	s.physical = func() physicalNetwork { return p }
	mark := s.add(socketConfig(t))
	defer s.remove(mark)
	n := s.network(&mark)
	n.previous = p
	check := func(want string) {
		t.Helper()
		n.checkSockets()
		got := "unchanged"
		select {
		case up := <-n.linkChanged:
			got = "down"
			if up {
				got = "renewed"
			}
		default:
		}
		if got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	check("unchanged") // DNS or route only, including the first signal
	p = physical(1)
	check("down")
	n.sleeps.Add(1)
	check("unchanged")
	p = physical(1, "192.0.2.1/24")
	check("renewed")
	check("unchanged")
	p.index++
	check("renewed")
	p = physical(2, "192.0.2.2/24")
	check("renewed")
	n.sleeps.Add(1)
	check("renewed")
	check("unchanged")
	p = physicalNetwork{}
	n.checkSockets()
	p = physical(2, "192.0.2.2/24")
	check("renewed") // return to the same network, down still queued
}

func TestSocketTCPChange(t *testing.T) {
	p := physical(1, "192.0.2.1/24")
	here := netip.MustParseAddr("192.0.2.1")
	other := netip.MustParseAddr("198.51.100.1")
	local := map[netip.Addr]localKind{here: ourAddress, other: ourAddress}
	for _, tc := range []struct {
		index int
		addr  string
		close bool
	}{
		{1, "192.0.2.1", false},
		{2, "192.0.2.1", true},
		{1, "192.0.2.2", true},
		{0, "198.51.100.1", false},
		{0, "198.51.100.2", true},
		{1, "0.0.0.0", false},
		{2, "0.0.0.0", true},
		{1, "::", false},
		{2, "::", true},
		{0, "127.0.0.2", false},
		{2, "::1", false},
	} {
		b := tcpBinding{index: tc.index, local: netip.MustParseAddr(tc.addr)}
		if got := b.stale(p, local); got != tc.close {
			t.Errorf("TCP on %d at %s: stale = %v", tc.index, tc.addr, got)
		}
	}
}

func TestSocketUnboundChange(t *testing.T) {
	s := newSockets(nil)
	mark := s.add(socketConfig(t, "udp://100.64.0.1:11010"))
	defer s.remove(mark)
	n := s.network(&mark)
	dst := netip.MustParseAddrPort("100.64.0.1:11010")
	source := netip.MustParseAddr("100.64.0.2")
	n.source = func(to netip.AddrPort) netip.Addr {
		if to != dst {
			t.Errorf("probed %v, want %v", to, dst)
		}
		return source
	}
	c, r := recordUDP(n, true)
	if _, err := c.WriteTo([]byte("test"), net.UDPAddrFromAddrPort(dst)); err != nil || r.bound || r.writes != 1 {
		t.Fatalf("first send: %v", err)
	}
	if c.stale(physical(2, "192.0.2.1/24"), nil) {
		t.Error("physical change closed system socket")
	}
	source = netip.MustParseAddr("100.64.0.3")
	if !c.stale(physical(2, "192.0.2.1/24"), nil) {
		t.Error("kept old source")
	}
	if got := udpSource(netip.MustParseAddrPort("127.0.0.1:11010")); !got.IsLoopback() {
		t.Error("failed to select loopback source")
	}
}

func checkOpen(t *testing.T, n *socketNetwork, want int) {
	t.Helper()
	n.mu.Lock()
	defer n.mu.Unlock()
	if len(n.open) != want {
		t.Fatalf("registered %d sockets, want %d", len(n.open), want)
	}
}

func TestSocketRegistration(t *testing.T) {
	s := newSockets(nil)
	p := loopback(t)
	s.physical = func() physicalNetwork { return p }
	mark := s.add(socketConfig(t))
	defer s.remove(mark)
	n := s.network(&mark)
	ctx := platform.SocketContext{SocketMark: &mark}
	bind := platform.TCPBindOptions{Context: ctx, LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}}
	for range 10 {
		l, err := s.ListenTCP(t.Context(), platform.TCPListenOptions{Bind: bind, Purpose: platform.TCPListenHolePunch})
		if err != nil {
			t.Fatal(err)
		}
		checkOpen(t, n, 1)
		node := socketConfig(t, "tcp://"+l.Addr().String()).nodes[0]
		n.nodes = []socketNode{newSocketNode(node)}
		o := platform.TCPConnectOptions{Bind: platform.TCPBindOptions{Context: ctx}, RemoteAddr: l.Addr().(*net.TCPAddr), Purpose: platform.TCPConnectDirect}
		if _, err := s.ConnectTCP(t.Context(), o); !errors.Is(err, errSocketDenied) {
			t.Fatalf("direct loopback: %v", err)
		}
		checkOpen(t, n, 1)
		o.Purpose = platform.TCPConnectManual
		c, err := s.ConnectTCP(t.Context(), o)
		if err != nil {
			t.Fatal(err)
		}
		a, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		checkOpen(t, n, 3)
		if a.(*tcpConn).index != p.index || c.(*tcpConn).index != 0 {
			t.Fatal("wrong TCP binding")
		}
		l.Close()
		checkOpen(t, n, 2)
		a.Close()
		c.Close()
		c.Close()
		if conn, err := s.ConnectTCP(t.Context(), o); err == nil {
			conn.Close()
			t.Fatal("dialed closed listener")
		}
		checkOpen(t, n, 0)
		for _, purpose := range []platform.UDPBindPurpose{platform.UDPBindDirect, platform.UDPBindHolePunchCandidate, platform.UDPBindHolePunchControl, platform.UDPBindSTUNProbe} {
			pc, err := s.BindUDP(t.Context(), platform.UDPBindOptions{Context: ctx, Purpose: purpose})
			if err != nil {
				t.Fatal(err)
			}
			checkOpen(t, n, 1)
			pc.Close()
			checkOpen(t, n, 0)
		}
	}
}

func TestSocketCheck(t *testing.T) {
	s := newSockets(nil)
	p := loopback(t)
	now := p
	s.physical = func() physicalNetwork { return now }
	var logs bytes.Buffer
	u := socketConfig(t)
	u.log = slog.New(slog.NewTextHandler(&logs, nil))
	mark := s.add(u)
	defer s.remove(mark)
	n := s.network(&mark)
	bind := func() net.PacketConn {
		t.Helper()
		pc, err := s.BindUDP(t.Context(), platform.UDPBindOptions{Context: platform.SocketContext{SocketMark: &mark}, Purpose: platform.UDPBindDirect})
		if err != nil {
			t.Fatal(err)
		}
		return pc
	}
	first := bind()
	now = physicalNetwork{}
	n.checkSockets()
	now = p
	n.checkSockets()
	checkOpen(t, n, 1)
	if logs.Len() != 0 {
		t.Error("logged without closing")
	}

	now = physical(p.index, "192.0.2.1/24")
	s.local.read = func() ([]net.Addr, error) { return nil, errors.New("interfaces unavailable") }
	n.checkSockets()
	checkOpen(t, n, 1)
	s.local.read = net.InterfaceAddrs
	n.checkSockets()
	if !errors.Is(first.Close(), net.ErrClosed) {
		t.Fatal("kept old UDP socket")
	}
	checkOpen(t, n, 0)
	if !strings.Contains(logs.String(), `level=INFO msg="closed EasyTier sockets" tcp=0 udp=1 reason="network change"`) {
		t.Errorf("network log: %s", logs.String())
	}

	now = p
	bind()
	l, err := s.ListenTCP(t.Context(), platform.TCPListenOptions{
		Bind: platform.TCPBindOptions{Context: platform.SocketContext{SocketMark: &mark}, LocalAddr: &net.TCPAddr{IP: net.IPv4zero}}, Purpose: platform.TCPListenHolePunch})
	if err != nil {
		t.Fatal(err)
	}
	now = physicalNetwork{index: p.index}
	n.sleeps.Add(1)
	n.checkSockets()
	checkOpen(t, n, 2)
	now = p
	fresh := bind()
	n.checkSockets()
	checkOpen(t, n, 1)
	if !errors.Is(l.Close(), net.ErrClosed) {
		t.Error("kept old listener after wake")
	}
	if !strings.Contains(logs.String(), "tcp=1 udp=1 reason=sleep") || strings.Count(logs.String(), "\n") != 2 || strings.Contains(logs.String(), "192.0.2.") {
		t.Errorf("sleep log: %s", logs.String())
	}
	if err := fresh.Close(); err != nil {
		t.Errorf("new socket after wake: %v", err)
	}
}

func TestSocketOpeningDuringCheck(t *testing.T) {
	s := newSockets(nil)
	p := loopback(t)
	began, resume := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s.physical = func() physicalNetwork {
		if calls.Add(1) == 1 {
			close(began)
			<-resume
			return p
		}
		return physical(p.index, "192.0.2.1/24")
	}
	mark := s.add(socketConfig(t))
	defer s.remove(mark)
	n := s.network(&mark)
	result := make(chan error, 1)
	go func() {
		_, err := s.BindUDP(t.Context(), platform.UDPBindOptions{Context: platform.SocketContext{SocketMark: &mark}, Purpose: platform.UDPBindDirect})
		result <- err
	}()
	<-began
	n.checkSockets()
	close(resume)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	select {
	case <-n.changes:
		n.checkSockets()
	default:
		t.Fatal("missed bind in progress")
	}
	checkOpen(t, n, 0)
}

func TestSystemChangedCoalesces(t *testing.T) {
	s := newSockets(nil)
	p := loopback(t)
	checking, resume := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	s.physical = func() physicalNetwork {
		if calls.Add(1) == 1 {
			close(checking)
			<-resume
		}
		return p
	}
	mark := s.add(socketConfig(t))
	n := s.network(&mark)
	netw := &Network{}
	netw.sockets.Store(n)
	var wg sync.WaitGroup
	wg.Go(n.watchChanges)
	defer wg.Wait()
	defer s.remove(mark)
	netw.SystemChanged(false)
	<-checking
	for i := range 1000 {
		netw.SystemChanged(i == 5)
	}
	pending := len(n.changes)
	close(resume)
	if pending != 1 || n.sleeps.Load() != 1 {
		t.Fatalf("pending %d, sleeps %d", pending, n.sleeps.Load())
	}
	for until := time.Now().Add(time.Second); calls.Load() < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("no final check")
		}
	}
}

func TestSystemChangedLifecycle(t *testing.T) {
	h := NewHost(nil, nil)
	// Hold Start in Host.get until Close cancels it.
	h.attempt = &hostAttempt{done: make(chan struct{})}
	defer close(h.attempt.done)
	cfg := validConfig()
	cfg.Peers = nil
	n, err := New(cfg, Options{Host: h, NoSTUN: true})
	if err != nil {
		t.Fatal(err)
	}
	n.SystemChanged(true)
	p := loopback(t)
	checking, resume := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	h.sockets.physical = func() physicalNetwork {
		if calls.Add(1) == 3 { // initial snapshot, UDP bind, then SystemChanged
			close(checking)
			<-resume
		}
		return p
	}
	if err := n.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer n.Close()
	for until := time.Now().Add(time.Second); n.sockets.Load() == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(until) {
			t.Fatal("did not start serving sockets")
		}
	}
	sn := n.sockets.Load()
	mark := h.sockets.last
	o := platform.UDPBindOptions{Context: platform.SocketContext{SocketMark: &mark}, Purpose: platform.UDPBindDirect}
	pc, err := h.sockets.BindUDP(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	n.SystemChanged(false)
	<-checking
	done := make(chan error, 1)
	go func() { done <- n.Close() }()
	<-sn.stop
	n.SystemChanged(true)
	close(resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	n.SystemChanged(true)
	if n.sockets.Load() != nil || h.sockets.network(&mark) != nil {
		t.Error("network still registered")
	}
	checkOpen(t, sn, 0)
	if !errors.Is(pc.Close(), net.ErrClosed) {
		t.Error("network left UDP socket open")
	}
	if _, err := h.sockets.BindUDP(t.Context(), o); !errors.Is(err, errSocketDenied) {
		t.Error("accepted retired socket mark")
	}
}

func TestSocketOpeningDuringStop(t *testing.T) {
	s := newSockets(nil)
	p := loopback(t)
	began, resume := make(chan struct{}), make(chan struct{})
	s.physical = func() physicalNetwork {
		close(began)
		<-resume
		return p
	}
	mark := s.add(socketConfig(t))
	n := s.network(&mark)
	result := make(chan error, 1)
	go func() {
		c, err := s.BindUDP(t.Context(), platform.UDPBindOptions{Context: platform.SocketContext{SocketMark: &mark}, Purpose: platform.UDPBindDirect})
		if err == nil {
			c.Close()
		}
		result <- err
	}()
	<-began
	s.remove(mark)
	close(resume)
	if err := <-result; !errors.Is(err, net.ErrClosed) {
		t.Errorf("late registration: %v", err)
	}
	checkOpen(t, n, 0)
}

// A new local address must be denied to peers immediately, both on an
// existing UDP socket and when the core tries a new TCP connection.
func TestSocketChangeRoutes(t *testing.T) {
	s := newSockets(nil)
	p := loopback(t)
	s.physical = func() physicalNetwork { return p }
	mark := s.add(socketConfig(t))
	defer s.remove(mark)
	n := s.network(&mark)
	dst := netip.MustParseAddrPort("192.0.2.1:11010")
	var addrs []net.Addr
	s.local.read = func() ([]net.Addr, error) { return addrs, nil }
	c, r := recordUDP(n, false)
	send := func() {
		if _, err := c.WriteTo([]byte("test"), net.UDPAddrFromAddrPort(dst)); err != nil {
			t.Fatal(err)
		}
	}
	send()
	if r.writes != 1 {
		t.Fatal("initial send denied")
	}
	addrs = []net.Addr{&net.IPNet{IP: dst.Addr().AsSlice(), Mask: net.CIDRMask(24, 32)}}
	n.checkSockets()
	if path, _ := n.route("", dst); path != deny {
		t.Error("accepted a new connection to a local address")
	}
	send()
	if r.writes != 1 {
		t.Error("retained a cached UDP route to a local address")
	}
}

// A system route probe can race with the one-way transition back to a
// physical interface. Its result no longer applies after that transition.
func TestSocketRebindDuringCheck(t *testing.T) {
	s := newSockets(nil)
	u := socketConfig(t, "udp://100.64.0.1:11010")
	owned := false
	u.owns = func(netip.Addr) bool { return owned }
	mark := s.add(u)
	defer s.remove(mark)
	n := s.network(&mark)
	c, r := recordUDP(n, true)
	dst := net.UDPAddrFromAddrPort(netip.MustParseAddrPort("100.64.0.1:11010"))
	write := func() {
		if _, err := c.WriteTo([]byte("test"), dst); err != nil {
			t.Fatal(err)
		}
	}
	n.source = func(netip.AddrPort) netip.Addr { return netip.MustParseAddr("100.64.0.2") }
	write()
	checking, resume := make(chan struct{}), make(chan struct{})
	n.source = func(netip.AddrPort) netip.Addr {
		close(checking)
		<-resume
		return netip.MustParseAddr("100.64.0.3")
	}
	result := make(chan bool, 1)
	go func() { result <- c.stale(physical(1, "192.0.2.1/24"), nil) }()
	<-checking
	owned = true
	write()
	close(resume)
	if <-result || !r.bound || c.pinned != dst.AddrPort() {
		t.Fatal("did not keep rebound socket and destination pin")
	}
	other := net.UDPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.1:11010"))
	if _, err := c.WriteTo([]byte("test"), other); err != nil || r.writes != 2 {
		t.Fatal("changed destination after rebind")
	}
}
