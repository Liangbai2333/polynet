//go:build systest

package osnet

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"runtime"
	"testing"
	"time"

	"github.com/tailscale/wf"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
	"tailscale.com/net/netmon"
	"tailscale.com/net/netns"
	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"
	"tailscale.com/types/logger"
	"tailscale.com/util/eventbus"
)

// These tests are about which of this program's own connections get into the
// TUN; see ownTraffic.

// sender makes connections, as net.Dialer and net.ListenConfig do.
type sender struct {
	dial   func(network, addr string) (net.Conn, error)
	listen func() (net.PacketConn, error)
}

// unbound sends wherever the routes lead.
var unbound = sender{
	dial: func(network, addr string) (net.Conn, error) {
		return net.DialTimeout(network, addr, 300*time.Millisecond)
	},
	listen: func() (net.PacketConn, error) { return net.ListenPacket("udp4", ":0") },
}

// check connects to dst over TCP and sends datagrams to it from a socket of
// either kind, and checks whether this gets into the TUN.
func (s sender) check(t *testing.T, packets *tunPackets, what string, dst netip.AddrPort, tcp, udp bool) {
	t.Helper()
	entered := func(proto ipproto.Proto, want bool) bool {
		limit := 300 * time.Millisecond
		if want {
			limit = 3 * time.Second
		}
		return packets.next(limit, func(q *packet.Parsed) bool { return q.IPProto == proto && q.Dst == dst }) != nil
	}
	c, err := s.dial("tcp4", dst.String())
	if err == nil {
		c.Close()
	}
	if got := entered(ipproto.TCP, tcp); got != tcp {
		t.Errorf("%s: TCP to %v entered the TUN = %t, want %t (%v)", what, dst, got, tcp, err)
	}
	if !tcp && !errors.Is(err, windows.WSAEACCES) && !errors.Is(err, windows.WSAENETUNREACH) {
		t.Errorf("%s: TCP to %v: %v, want an error at once", what, dst, err)
	}
	u, err := s.dial("udp4", dst.String())
	if err == nil {
		_, err = u.Write([]byte("x"))
		u.Close()
	}
	if got := entered(ipproto.UDP, udp); got != udp {
		t.Errorf("%s: UDP to %v from a connected socket entered the TUN = %t, want %t (%v)", what, dst, got, udp, err)
	}
	pc, err := s.listen()
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	_, err = pc.WriteTo([]byte("x"), net.UDPAddrFromAddrPort(dst))
	if got := entered(ipproto.UDP, udp); got != udp {
		t.Errorf("%s: UDP to %v entered the TUN = %t, want %t (%v)", what, dst, got, udp, err)
	}
}

// checkOther checks that another program gets into the TUN.
func checkOther(t *testing.T, packets *tunPackets, dst netip.AddrPort) {
	t.Helper()
	powershell(t, fmt.Sprintf(`$u = New-Object Net.Sockets.UdpClient; $u.Send([byte[]](1), 1, '%[1]v', %[2]d) | Out-Null
$c = New-Object Net.Sockets.TcpClient; $c.BeginConnect('%[1]v', %[2]d, $null, $null) | Out-Null; Start-Sleep -Milliseconds 300`, dst.Addr(), dst.Port()))
	seen := make(map[ipproto.Proto]bool)
	packets.next(3*time.Second, func(q *packet.Parsed) bool {
		if q.Dst == dst {
			seen[q.IPProto] = true
		}
		return seen[ipproto.TCP] && seen[ipproto.UDP]
	})
	if !seen[ipproto.TCP] || !seen[ipproto.UDP] {
		t.Errorf("another program's packets to %v that entered the TUN: %v, want TCP and UDP", dst, seen)
	}
}

func TestSystemOwnTraffic(t *testing.T) {
	dev := openGuardedTUN(t)
	packets := readPackets(dev)
	syncRoutes(t, dev, []netip.Prefix{prefix("198.51.100.0/24")})
	permit := func(tcp, udp []netip.AddrPort) {
		t.Helper()
		if err := dev.PermitOwn(tcp, udp); err != nil {
			t.Fatal(err)
		}
	}
	at := netip.MustParseAddrPort
	a, b := at("198.51.100.2:80"), at("198.51.100.3:80")
	unbound.check(t, packets, "at first", a, false, false)
	checkOther(t, packets, a)
	// Pings are neither.
	if c, err := net.Dial("ip4:icmp", a.Addr().String()); err != nil {
		t.Error(err)
	} else {
		c.Write([]byte{8, 0, 0xf7, 0xfd, 0, 1, 0, 1})
		c.Close()
		if packets.next(300*time.Millisecond, func(q *packet.Parsed) bool { return q.IPProto == ipproto.ICMPv4 && q.Dst.Addr() == a.Addr() }) != nil {
			t.Error("a ping entered the TUN")
		}
	}
	permit([]netip.AddrPort{a}, []netip.AddrPort{b})
	unbound.check(t, packets, "with TCP allowed", a, true, false)
	unbound.check(t, packets, "with UDP allowed", b, false, true)
	unbound.check(t, packets, "another port", at("198.51.100.2:81"), false, false)
	unbound.check(t, packets, "another address", at("198.51.100.4:80"), false, false)
	permit([]netip.AddrPort{b, at("[2001:db8::1]:80")}, []netip.AddrPort{b})
	unbound.check(t, packets, "no longer allowed", a, false, false)
	unbound.check(t, packets, "with both allowed", b, true, true)
	if rules := filterRules(t); len(rules) != 3 {
		t.Errorf("rules %q, want 3", rules)
	}
	permit(nil, nil)
	unbound.check(t, packets, "nothing allowed", b, false, false)
	if err := dev.Close(); err != nil {
		t.Error(err)
	}
	permit([]netip.AddrPort{a}, nil) // does nothing
}

// Nothing of tsnet's own gets into the TUN while there is no default route. Its
// sockets are not bound to anything then.
func TestSystemOwnTrafficWithoutDefaultRoute(t *testing.T) {
	dev := openGuardedTUN(t)
	packets := readPackets(dev)
	syncRoutes(t, dev, []netip.Prefix{prefix("198.51.100.0/24")})
	bus := eventbus.New()
	defer bus.Close()
	mon, err := netmon.New(bus, logger.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer mon.Close()
	tsnet := sender{
		dial: func(network, addr string) (net.Conn, error) {
			return netns.FromDialer(logger.Discard, mon, &net.Dialer{Timeout: 300 * time.Millisecond}).Dial(network, addr)
		},
		listen: func() (net.PacketConn, error) {
			return netns.Listener(logger.Discard, mon).ListenPacket(t.Context(), "udp4", ":0")
		},
	}
	restore := removeDefaultRoutes(t)
	defer restore()
	dst := netip.MustParseAddrPort("198.51.100.2:80")
	tsnet.check(t, packets, "tsnet", dst, false, false)
	unbound.check(t, packets, "unbound", dst, false, false)
	checkOther(t, packets, dst)
	// This is what the rule is for. If this fails, tsnet has changed, and maybe
	// nobody needs it any more.
	if err := dev.own.close(); err != nil {
		t.Fatal(err)
	}
	tsnet.check(t, packets, "tsnet without the rule", dst, true, true)
}

// removeDefaultRoutes takes away the IPv4 default routes until restore is called.
func removeDefaultRoutes(t *testing.T) (restore func()) {
	t.Helper()
	table, err := winipcfg.GetIPForwardTable2(windows.AF_INET)
	if err != nil {
		t.Fatal(err)
	}
	var removed []winipcfg.MibIPforwardRow2
	restore = func() {
		for _, r := range removed {
			if err := r.InterfaceLUID.AddRoute(r.DestinationPrefix.Prefix(), r.NextHop.Addr(), r.Metric); err != nil {
				t.Error(err)
			}
		}
		removed = nil
	}
	for _, r := range table {
		if r.DestinationPrefix.PrefixLength != 0 {
			continue
		}
		if err := r.Delete(); err != nil {
			restore()
			t.Fatal(err)
		}
		removed = append(removed, r)
	}
	if removed == nil {
		t.Skip("this machine has no default route")
	}
	return restore
}

// A connection that is already there does not get into the TUN either, when its
// address becomes one behind the TUN, or is no longer an exception.
func TestSystemOwnTrafficLater(t *testing.T) {
	allowTests(t)
	other := openOther(t, "pnother", 5, "10.77.0.1/24")
	dev := openGuardedTUN(t)
	peer := prefix("198.51.100.9/32")
	entered := func(packets *tunPackets) bool {
		return packets.next(time.Second, func(q *packet.Parsed) bool { return q.Dst.Addr() == peer.Addr() }) != nil
	}
	// connect connects to a listener at the address local through a TUN that
	// reflects packets, and returns what sends something and reports whether it
	// arrives.
	connect := func(local netip.Addr, permit bool) (send func() bool) {
		t.Helper()
		l, err := net.Listen("tcp4", netip.AddrPortFrom(local, 0).String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		dst := netip.AddrPortFrom(peer.Addr(), uint16(l.Addr().(*net.TCPAddr).Port))
		if permit {
			if err := dev.PermitOwn([]netip.AddrPort{dst}, nil); err != nil {
				t.Fatal(err)
			}
		}
		c, err := net.DialTimeout("tcp4", dst.String(), 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		accepted, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { accepted.Close() })
		return func() bool {
			c.Write([]byte("x"))
			accepted.SetReadDeadline(time.Now().Add(time.Second))
			_, err := accepted.Read(make([]byte, 1))
			return err == nil
		}
	}

	reflectPackets(other)
	remove := other.route(t, peer)
	send := connect(netip.MustParseAddr("10.77.0.1"), false)
	if !send() {
		t.Fatal("the connection over the other interface does not work")
	}
	pc, err := unbound.listen()
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	datagram := func() {
		if _, err := pc.WriteTo([]byte("x"), net.UDPAddrFromAddrPort(netip.AddrPortFrom(peer.Addr(), 9))); err != nil {
			t.Logf("UDP: %v", err)
		}
	}
	datagram()
	packets := reflectPackets(dev)
	remove()
	syncRoutes(t, dev, []netip.Prefix{peer})
	send()
	if entered(packets) {
		t.Error("the TCP connection moved into the TUN")
	}
	datagram()
	if entered(packets) {
		t.Error("the UDP socket's datagrams moved into the TUN")
	}

	if err := dev.SetInbound(true); err != nil {
		t.Fatal(err)
	}
	send = connect(localIP, true)
	if !send() || !entered(packets) {
		t.Fatal("the connection to an exception does not work")
	}
	if err := dev.PermitOwn(nil, nil); err != nil {
		t.Fatal(err)
	}
	for q := packets.next(300*time.Millisecond, func(*packet.Parsed) bool { return true }); q != nil; {
		q = packets.next(300*time.Millisecond, func(*packet.Parsed) bool { return true })
	}
	if send() {
		t.Error("the connection goes on after its exception was withdrawn")
	}
	if entered(packets) {
		t.Error("the connection still sends packets into the TUN after its exception was withdrawn")
	}

	// This is what the rule is for: without it, datagrams do move.
	if err := dev.own.close(); err != nil {
		t.Fatal(err)
	}
	datagram()
	if !entered(packets) {
		t.Error("without the rule, no datagram entered the TUN: this test is not about anything")
	}
}

// The library that adds the rules must not crash while Go collects garbage.
// wf did before v0.0.0-20261208041903.
func TestSystemOwnRulesDuringGC(t *testing.T) {
	requireSystem(t)
	o, err := blockOwn(0)
	if err != nil {
		t.Fatal(err)
	}
	defer o.close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			default:
				runtime.GC()
			}
		}
	}()
	n := 0
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); n++ {
		at := netip.AddrPortFrom(netip.AddrFrom4([4]byte{198, 18, byte(n >> 8), byte(n)}), 80)
		if err := o.permit(map[permit]bool{{wf.IPProtoTCP, at}: true}); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d exceptions", n)
}
