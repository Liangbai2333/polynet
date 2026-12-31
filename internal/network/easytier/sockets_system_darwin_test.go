//go:build systest && darwin

package easytier

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/easytier/easytier/easytier-go/platform"
	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/unix"
	"tailscale.com/net/netmon"

	"github.com/liangbai2333/polynet/internal/osnet"
)

// Run only in a disposable macOS VM. Closing the utun removes its routes.
func TestSystemSocketBinding(t *testing.T) {
	if os.Getenv("POLYNET_SYSTEST") != "1" || os.Geteuid() != 0 {
		t.Skip("requires POLYNET_SYSTEST=1 and root in a disposable VM")
	}
	route, err := netmon.DefaultRoute()
	if err != nil {
		t.Fatal(err)
	}
	prefix := netip.MustParsePrefix("192.0.2.0/24")
	if err := osnet.CheckRange(prefix, nil); err != nil {
		t.Fatal(err)
	}
	dev, err := osnet.Open(netip.MustParseAddr("192.0.2.1"), 1280, prefix, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			if _, err := net.InterfaceByName(dev.Interface()); err != nil && osnet.CheckRange(prefix, nil) == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Error("test interface or routes remain after Close")
	})
	if conflicts, err := dev.Sync([]netip.Prefix{prefix}); err != nil || len(conflicts) != 0 {
		t.Fatalf("sync routes: %v, %v", conflicts, err)
	}

	t.Run("tcp4", func(t *testing.T) {
		s := newSockets(nil)
		mark := s.add(socketConfig(t))
		c := platform.SocketContext{SocketMark: &mark}
		for _, bound := range []bool{false, true} {
			dst := netip.MustParseAddrPort("192.0.2.10:11010")
			if bound {
				dst = netip.MustParseAddrPort("192.0.2.11:11010")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
			var conn net.Conn
			var err error
			if bound {
				conn, err = s.ConnectTCP(ctx, platform.TCPConnectOptions{
					RemoteAddr: net.TCPAddrFromAddrPort(dst),
					Bind:       platform.TCPBindOptions{Context: c},
					Purpose:    platform.TCPConnectDirect,
				})
			} else {
				conn, err = (&net.Dialer{}).DialContext(ctx, "tcp4", dst.String())
			}
			cancel()
			if conn != nil {
				conn.Close()
			}
			// Which of the two a timeout is depends on who notices it first.
			timeout := errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded)
			if err != nil && !timeout && !errors.Is(err, unix.ECONNREFUSED) {
				t.Fatal(err)
			}
			checkSocketPacket(t, dev, dst.Addr(), unix.IPPROTO_TCP, !bound)
		}
	})

	for _, tc := range []struct {
		name       string
		version    platform.IPVersion
		addr       string
		level, opt int
	}{
		{"udp4", platform.IPVersionV4, "192.0.2.20:11010", unix.IPPROTO_IP, unix.IP_BOUND_IF},
		{"dual", platform.IPVersionBoth, "192.0.2.21:11010", unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := netip.MustParseAddrPort(tc.addr)
			remote := net.UDPAddrFromAddrPort(dst)
			s := newSockets(nil)
			owned := false
			u := socketConfig(t, "udp://"+tc.addr)
			u.owns = func(ip netip.Addr) bool { return owned && ip == dst.Addr() }
			mark := s.add(u)
			o := platform.UDPBindOptions{
				Context: platform.SocketContext{SocketMark: &mark, IPVersion: tc.version},
				Purpose: platform.UDPBindDirect,
			}
			open := func() *udpSocket {
				t.Helper()
				pc, err := s.BindUDP(t.Context(), o)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { pc.Close() })
				return pc.(*udpSocket)
			}
			probe := func(c *udpSocket, bound bool) {
				t.Helper()
				if n, err := c.WriteTo([]byte{1}, remote); n != 1 || err != nil {
					t.Fatalf("write = %d, %v", n, err)
				}
				index := 0
				if bound {
					index = route.InterfaceIndex
				}
				checkSocketOption(t, c.PacketConn.(*net.UDPConn), tc.level, tc.opt, index)
				checkSocketPacket(t, dev, dst.Addr(), unix.IPPROTO_UDP, !bound)
			}
			probe(open(), true)
			// TEST-NET-1 is public under ADR-030. Give this configured node
			// the local-address exception in our cache only, so we can test
			// real unbinding and rebinding without routing a private subnet.
			s.local.ips = map[netip.Addr]localKind{dst.Addr(): ourAddress}
			s.local.until = time.Now().Add(time.Minute)
			c := open()
			probe(c, false)
			owned = true
			probe(c, true)
			owned = false
			probe(c, true)
		})
	}
}

func checkSocketPacket(t *testing.T, dev *osnet.TUN, dst netip.Addr, proto byte, want bool) {
	t.Helper()
	if err := dev.File().SetReadDeadline(time.Now().Add(400 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	slab := make([]byte, 65536)
	packets := make([]tun.ReadPacket, dev.BatchSize())
	for {
		n, err := dev.Read(slab, packets)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			if want {
				t.Fatalf("missing protocol %d packet to %s in utun", proto, dst)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range packets[:n] {
			b := slab[p.Offset : p.Offset+p.Size]
			if len(b) >= 20 && b[0]>>4 == 4 && b[9] == proto && [4]byte(b[16:20]) == dst.As4() {
				if !want {
					t.Fatalf("bound protocol %d packet to %s entered utun", proto, dst)
				}
				return
			}
		}
	}
}
