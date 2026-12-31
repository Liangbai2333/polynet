//go:build darwin || windows

package easytier

import (
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/easytier/easytier/easytier-go/platform"
	"tailscale.com/net/netmon"
)

func TestSocketBinding(t *testing.T) {
	route, err := netmon.DefaultRoute()
	if err != nil || route.InterfaceIndex == 0 {
		t.Skip("no default route")
	}
	receiver, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer receiver.Close()
	s := newSockets(nil)
	mark := s.add(socketConfig(t, "udp://"+receiver.LocalAddr().String()))
	for _, version := range []platform.IPVersion{platform.IPVersionV4, platform.IPVersionBoth} {
		pc, err := s.BindUDP(t.Context(), platform.UDPBindOptions{
			Context: platform.SocketContext{IPVersion: version, SocketMark: &mark},
			Purpose: platform.UDPBindDirect,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		c := pc.(*udpSocket)
		raw := c.PacketConn.(*net.UDPConn)
		dual := version == platform.IPVersionBoth
		checkBound(t, raw, dual, route.InterfaceIndex)
		if dual {
			checkV6Only(t, raw, false)
		}
		if _, err := c.WriteTo([]byte("test"), receiver.LocalAddr()); err != nil {
			t.Fatal(err)
		}
		checkBound(t, raw, dual, 0)
		b, addr := []byte("test"), receiver.LocalAddr()
		if allocs := testing.AllocsPerRun(1000, func() {
			if n, err := pc.WriteTo(b, addr); n != len(b) || err != nil {
				t.Fatal(n, err)
			}
		}); allocs != 0 {
			t.Errorf("loopback WriteTo allocated %v times", allocs)
		}
		if err := c.bind(true); err != nil {
			t.Fatal(err)
		}
		checkBound(t, raw, dual, route.InterfaceIndex)
	}
}

func TestSocketTCPOptions(t *testing.T) {
	route, err := netmon.DefaultRoute()
	if err != nil || route.InterfaceIndex == 0 {
		t.Skip("no default route")
	}
	s := newSockets(nil)
	mark := s.add(socketConfig(t))
	for _, ipv6 := range []bool{false, true} {
		b := platform.TCPBindOptions{
			Context:   platform.SocketContext{SocketMark: &mark},
			LocalAddr: &net.TCPAddr{IP: net.IPv4zero},
			ReusePort: true, OnlyV6: true,
		}
		if ipv6 {
			b.LocalAddr.IP = net.IPv6unspecified
		}
		l, err := s.ListenTCP(t.Context(), platform.TCPListenOptions{Bind: b, Purpose: platform.TCPListenHolePunch})
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		raw := l.(*tcpListener).Listener.(*net.TCPListener)
		checkShared(t, raw)
		if ipv6 {
			checkV6Only(t, raw, true)
		}
		checkBound(t, raw, ipv6, route.InterfaceIndex)
	}
}

// A datagram to a closed port must not make the next read fail, as it does by
// default on Windows. The Go library sees to that for all UDP sockets.
func TestSocketUDPClosedPort(t *testing.T) {
	closed, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	s := newSockets(&fakeSystem{physical: 1}) // the first datagram releases the binding
	mark := s.add(socketConfig(t, "udp://"+closed.LocalAddr().String()))
	c, err := s.BindUDP(t.Context(), platform.UDPBindOptions{
		Context: platform.SocketContext{IPVersion: platform.IPVersionV4, SocketMark: &mark},
		Purpose: platform.UDPBindDirect,
	})
	if err != nil {
		t.Skipf("no default route: %v", err)
	}
	defer c.Close()
	if n, err := c.WriteTo([]byte("test"), closed.LocalAddr()); n != 4 || err != nil {
		t.Fatal(n, err)
	}
	c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if _, _, err := c.ReadFrom(make([]byte, 10)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("read: %v, want no answer", err)
	}
}
