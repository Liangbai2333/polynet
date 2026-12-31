//go:build systest

package daemon_test

import (
	"context"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/unix"
	"tailscale.com/net/netmon"
	"tailscale.com/net/netns"
	"tailscale.com/util/eventbus"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/core"
	"github.com/liangbai2333/polynet/internal/daemon"
)

// openTUN opens the TUN as the daemon does, in this process, until the test
// ends.
func openTUN(t *testing.T) core.TUN {
	t.Helper()
	dev, err := daemon.OpenTUN(&config.Config{}, slog.New(slog.NewTextHandler(t.Output(), nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		dev.Close()
		hideTUNs() // OpenTUN has replaced it
	})
	return dev
}

// TestSystemDefaultRouteStays checks that tsnet's network monitor doesn't lose
// the default route while the routes of a network with many devices are added.
// Every tailnet has a monitor of its own.
func TestSystemDefaultRouteStays(t *testing.T) {
	requireSystem(t)
	dev := openTUN(t)
	var routes []netip.Prefix
	for a := netip.MustParseAddr("203.0.113.1"); len(routes) < 100; a = a.Next() {
		routes = append(routes, netip.PrefixFrom(a, 32))
	}

	// The first new route makes the monitors read the table, and the others
	// can get in the way. Without WaitRoutes, these rounds lost the default
	// route 10 to 12 times.
	var lost atomic.Int32
	const rounds, monitors = 40, 2
	for range rounds {
		bus := eventbus.New()
		var opened []*netmon.Monitor
		for range monitors {
			m, err := netmon.New(bus, t.Logf)
			if err != nil {
				t.Fatal(err)
			}
			if m.InterfaceState().DefaultRouteInterface == "" {
				t.Fatal("this machine has no default route")
			}
			m.RegisterChangeCallback(func(d *netmon.ChangeDelta) {
				if d.CurrentState().DefaultRouteInterface == "" {
					lost.Add(1)
				}
			})
			m.Start()
			opened = append(opened, m)
		}
		time.Sleep(100 * time.Millisecond) // until they listen
		if _, err := dev.Sync(routes); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond) // until they have read
		for _, m := range opened {
			m.Close()
		}
		bus.Close()
		if _, err := dev.Sync(nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := lost.Load(); n != 0 {
		t.Errorf("the monitors lost the default route %d times in %d rounds", n, rounds)
	}
}

// TestSystemNoDefaultRoute checks that tsnet's connections do not get into the
// TUN, and so into another network, while netmon finds no default route: when
// there is none, and when a VPN has it.
func TestSystemNoDefaultRoute(t *testing.T) {
	requireSystem(t)
	dev := openTUN(t)
	lan := findLAN(t)
	physical, err := net.InterfaceByName(lan.iface)
	if err != nil {
		t.Fatal(err)
	}
	// The device is in another network. Nobody has its address on the LAN, so
	// that nothing answers there, and nothing leaves the LAN.
	addr := lan.prefix.Addr().As4()
	addr[3] = 250
	device := netip.AddrFrom4(addr)
	if _, err := dev.Sync([]netip.Prefix{netip.PrefixFrom(device, 32)}); err != nil {
		t.Fatal(err)
	}
	arrived := countPackets(dev, device)

	bus := eventbus.New()
	defer bus.Close()
	mon, err := netmon.New(bus, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer mon.Close()
	mon.Start()
	time.Sleep(100 * time.Millisecond) // until it listens

	// check waits until tsnet binds to the interface want, and lets it and an
	// ordinary program send to the device.
	check := func(what, defaultRoute string, want int) {
		t.Helper()
		listen := func() (pc *net.UDPConn, index int) {
			c, err := netns.Listener(t.Logf, mon).ListenPacket(t.Context(), "udp4", "0.0.0.0:0")
			if err != nil {
				t.Fatal(err)
			}
			pc = c.(*net.UDPConn)
			raw, err := pc.SyscallConn()
			if err != nil {
				t.Fatal(err)
			}
			raw.Control(func(fd uintptr) { index, err = unix.GetsockoptInt(int(fd), unix.IPPROTO_IP, unix.IP_BOUND_IF) })
			if err != nil {
				t.Fatal(err)
			}
			return pc, index
		}
		pc, index := listen()
		for began := time.Now(); index != want || mon.InterfaceState().DefaultRouteInterface != defaultRoute; pc, index = listen() {
			pc.Close()
			if time.Since(began) > 5*time.Second {
				t.Fatalf("%s: tsnet binds to interface %d with default route %q, want %d and %q",
					what, index, mon.InterfaceState().DefaultRouteInterface, want, defaultRoute)
			}
			time.Sleep(10 * time.Millisecond)
		}
		defer pc.Close()
		ordinary, err := net.ListenPacket("udp4", "0.0.0.0:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ordinary.Close()
		for _, s := range []struct {
			who  string
			dial func(ctx context.Context, network, addr string) (net.Conn, error)
			pc   net.PacketConn
			want bool
		}{
			{"an ordinary program", new(net.Dialer).DialContext, ordinary, true},
			{"tsnet", netns.NewDialer(t.Logf, mon).DialContext, pc, false},
		} {
			arrived.Store(0)
			ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
			c, dialErr := s.dial(ctx, "tcp4", netip.AddrPortFrom(device, 443).String())
			cancel()
			if dialErr == nil {
				c.Close()
			}
			_, udpErr := s.pc.WriteTo([]byte("hello"), net.UDPAddrFromAddrPort(netip.AddrPortFrom(device, 3478)))
			time.Sleep(100 * time.Millisecond)
			t.Logf("%s: %s: TCP: %v; UDP: %v", what, s.who, dialErr, udpErr)
			if n := arrived.Load(); s.want && n < 2 || !s.want && n != 0 {
				t.Errorf("%s: %d packets of %s got into the TUN", what, n, s.who)
			}
		}
	}

	check("at first", physical.Name, physical.Index)
	command(t, "/sbin/route", "-n", "delete", "default")
	func() {
		defer command(t, "/sbin/route", "-n", "add", "default", lan.gateway.String())
		check("no default route", "", 1)
	}()
	intoVPN := countPackets(startVPN(t, lan), device)
	check("a VPN has the default route", "", physical.Index)
	if n := intoVPN.Load(); n != 0 {
		t.Errorf("%d packets got into the VPN", n)
	}
}

// startVPN gives the default route to a new TUN, like a VPN for all traffic.
// The LAN's router keeps one for connections that are bound to its interface.
// It lasts until the test ends.
func startVPN(t *testing.T, lan systemLAN) tun.Device {
	t.Helper()
	vpn, err := tun.CreateTUN("utun", 1400)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { vpn.Close() })
	name, err := vpn.Name()
	if err != nil {
		t.Fatal(err)
	}
	command(t, "/sbin/ifconfig", name, "inet", "192.0.2.2", "192.0.2.2", "netmask", "255.255.255.255", "up")
	route := func(args ...string) { t.Helper(); command(t, "/sbin/route", append([]string{"-n"}, args...)...) }
	route("delete", "default")
	t.Cleanup(func() { route("add", "default", lan.gateway.String()) })
	route("add", "default", "-interface", name)
	t.Cleanup(func() { route("delete", "default") })
	route("add", "default", lan.gateway.String(), "-ifscope", lan.iface)
	t.Cleanup(func() { route("delete", "default", "-ifscope", lan.iface) })
	return vpn
}

// countPackets reads dev until it is closed, and counts the packets to dst.
func countPackets(dev tun.Device, dst netip.Addr) *atomic.Int32 {
	var n atomic.Int32
	go func() {
		slab, packets := make([]byte, 1<<17), make([]tun.ReadPacket, dev.BatchSize())
		for {
			read, err := dev.Read(slab, packets)
			if err != nil {
				return
			}
			for _, p := range packets[:read] {
				ip := slab[p.Offset : p.Offset+p.Size]
				if len(ip) >= 20 && ip[0]>>4 == 4 && netip.AddrFrom4([4]byte(ip[16:20])) == dst {
					n.Add(1)
				}
			}
		}
	}()
	return &n
}
