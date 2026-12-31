//go:build systest

package easytier

import (
	"context"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/easytier/easytier/easytier-go/platform"
	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/windows"
	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	"github.com/liangbai2333/polynet/internal/osnet"
)

// TestSystemSocketBinding checks that bound sockets stay out of the TUN, and
// that those to configured nodes, which are not bound, get in, though this
// process's other unbound ones do not. What is bound leaves over the real network,
// to addresses for benchmarks, which nobody has. Run it only in a disposable Windows VM, with wintun.dll next to
// the test program. Closing the TUN removes its routes.
func TestSystemSocketBinding(t *testing.T) {
	if os.Getenv("POLYNET_SYSTEST") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires POLYNET_SYSTEST=1 and an administrator in a disposable VM")
	}
	prefix := netip.MustParsePrefix("198.18.9.0/24")
	if err := osnet.CheckRange(prefix, nil); err != nil {
		t.Fatal(err)
	}
	dev, err := osnet.Open(netip.MustParseAddr("198.18.9.1"), 1280, prefix, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	})
	if conflicts, err := dev.Sync([]netip.Prefix{prefix}); err != nil || len(conflicts) != 0 {
		t.Fatalf("sync routes: %v, %v", conflicts, err)
	}
	index := dev.PhysicalInterface()
	if index == 0 {
		t.Fatal("no physical interface")
	}
	entered := make(chan packet.Parsed, 1000)
	go func() {
		slab := make([]byte, 65536+2*tun.ReadPacketSpacing)
		packets := make([]tun.ReadPacket, dev.BatchSize())
		for {
			n, err := dev.Read(slab, packets)
			if err != nil {
				return
			}
			for _, x := range packets[:n] {
				var p packet.Parsed
				p.Decode(append([]byte(nil), slab[x.Offset:x.Offset+x.Size]...))
				entered <- p
			}
		}
	}()
	checkPacket := func(t *testing.T, dst netip.AddrPort, proto ipproto.Proto, want bool) {
		t.Helper()
		timeout := time.After(400 * time.Millisecond)
		for {
			select {
			case p := <-entered:
				if p.IPProto == proto && p.Dst == dst {
					if !want {
						t.Fatalf("bound %v packet to %v entered the TUN", proto, dst)
					}
					return
				}
			case <-timeout:
				if want {
					t.Fatalf("missing %v packet to %v in the TUN", proto, dst)
				}
				return
			}
		}
	}

	t.Run("tcp4", func(t *testing.T) {
		const node = "198.18.9.12:11010"
		s := newSockets(dev)
		mark := s.add(socketConfig(t, "tcp://"+node))
		defer s.remove(mark)
		connect := func(purpose platform.TCPConnectPurpose) func(context.Context, netip.AddrPort) (net.Conn, error) {
			return func(ctx context.Context, dst netip.AddrPort) (net.Conn, error) {
				return s.ConnectTCP(ctx, platform.TCPConnectOptions{
					RemoteAddr: net.TCPAddrFromAddrPort(dst),
					Bind:       platform.TCPBindOptions{Context: platform.SocketContext{SocketMark: &mark}},
					Purpose:    purpose,
				})
			}
		}
		for _, tc := range []struct {
			name    string
			dst     string
			connect func(context.Context, netip.AddrPort) (net.Conn, error)
			enters  bool
		}{
			{"a socket that is not EasyTier's", "198.18.9.10:11010", func(ctx context.Context, dst netip.AddrPort) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp4", dst.String())
			}, false},
			{"a peer", "198.18.9.11:11010", connect(platform.TCPConnectDirect), false},
			{"the node", node, connect(platform.TCPConnectManual), true},
		} {
			ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
			dst := netip.MustParseAddrPort(tc.dst)
			conn, err := tc.connect(ctx, dst)
			cancel()
			if conn != nil {
				conn.Close()
			}
			t.Logf("%s: %v", tc.name, err)
			checkPacket(t, dst, ipproto.TCP, tc.enters)
		}
	})

	for _, tc := range []struct {
		name    string
		version platform.IPVersion
		addr    string
	}{
		{"udp4", platform.IPVersionV4, "198.18.9.20:11010"},
		{"dual", platform.IPVersionBoth, "198.18.9.21:11010"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := netip.MustParseAddrPort(tc.addr)
			remote := net.UDPAddrFromAddrPort(dst)
			s := newSockets(dev)
			owned := false
			u := socketConfig(t, "udp://"+tc.addr)
			u.owns = func(ip netip.Addr) bool { return owned && ip == dst.Addr() }
			mark := s.add(u)
			defer s.remove(mark)
			open := func() *udpSocket {
				t.Helper()
				pc, err := s.BindUDP(t.Context(), platform.UDPBindOptions{
					Context: platform.SocketContext{SocketMark: &mark, IPVersion: tc.version},
					Purpose: platform.UDPBindDirect,
				})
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
				want := 0
				if bound {
					want = index
				}
				checkBound(t, c.PacketConn.(*net.UDPConn), tc.version == platform.IPVersionBoth, want)
				checkPacket(t, dst, ipproto.UDP, !bound)
			}
			c := open()
			probe(c, false)
			owned = true
			probe(c, true)
			owned = false
			probe(c, true)
		})
	}
}
