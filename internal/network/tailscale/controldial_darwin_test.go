package tailscale

import (
	"net"
	"net/netip"
	"reflect"
	"slices"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
	"tailscale.com/net/netmon"
	"tailscale.com/net/netns"
	"tailscale.com/net/tsdial"
	"tailscale.com/tsd"
	"tailscale.com/types/logger"
	"tailscale.com/util/eventbus"
)

// dialBound binds to the same interface as tsnet does by itself. No packet is
// sent: connecting a UDP socket only sets its address.
func TestDialBoundInterface(t *testing.T) {
	sys := tsd.NewSystem()
	defer sys.Bus.Get().Close()
	mon, err := netmon.New(sys.Bus.Get(), logger.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer mon.Close()
	dialer := tsdial.NewDialer(mon)
	dialer.Logf = logger.Discard
	dialer.SetBus(sys.Bus.Get())
	defer dialer.Close()
	sys.Set(dialer)

	const addr = "192.0.2.1:9"
	tsnets, err := dialer.SystemDial(t.Context(), "udp4", addr)
	if err != nil {
		t.Skipf("no route to the internet: %v", err)
	}
	defer tsnets.Close()
	want := boundInterface(t, reflect.ValueOf(tsnets).FieldByName("Conn").Interface().(net.Conn))
	if want == 0 {
		t.Skip("tsnet finds no physical interface to bind to")
	}
	ours, err := dialBound(func() *tsd.System { return sys })(t.Context(), "udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer ours.Close()
	if got := boundInterface(t, ours); got != want {
		t.Errorf("bound to interface %d, want %d as tsnet", got, want)
	}

	// Connections to the control server's fake IP are not bound.
	routed, err := dialRouted(t.Context(), "udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer routed.Close()
	if got := boundInterface(t, routed); got != 0 {
		t.Errorf("a connection over the system's routes is bound to interface %d", got)
	}
}

// While netmon finds no default route, tsnet's sockets are bound to the
// physical interface that Polynet finds. Without that they lead nowhere,
// instead of following the system's other routes. TestSystemNoDefaultRoute
// checks it for real.
func TestNoDefaultRoute(t *testing.T) {
	t.Cleanup(func() { netmon.RegisterInterfaceGetter(nil) }) // it is process-wide
	loopback, err := net.InterfaceByName("lo0")
	if err != nil {
		t.Fatal(err)
	}
	all, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	other := all[slices.IndexFunc(all, func(i net.Interface) bool { return i.Index != loopback.Index })].Index
	for _, tt := range []struct{ physical, want int }{
		{0, loopback.Index},
		{other, other},
	} {
		SetTUN(&fakeSystemTUN{name: "polynet-none0", physical: tt.physical})
		bus := eventbus.New()
		defer bus.Close()
		mon, err := netmon.New(bus, logger.Discard)
		if err != nil {
			t.Fatal(err)
		}
		defer mon.Close()
		mon.InterfaceState().DefaultRouteInterface = "" // as if there were none

		for network, addr := range map[string]string{"udp4": "0.0.0.0:0", "udp6": "[::]:0"} {
			pc, err := netns.Listener(logger.Discard, mon).ListenPacket(t.Context(), network, addr)
			if err != nil {
				t.Fatal(err)
			}
			defer pc.Close()
			if got := boundInterface(t, pc); got != tt.want {
				t.Errorf("physical interface %d: %s is bound to %d, want %d", tt.physical, network, got, tt.want)
			}
		}
		if tt.physical != 0 {
			continue
		}
		// This sends nothing, even if it works.
		if c, err := netns.NewDialer(logger.Discard, mon).DialContext(t.Context(), "udp4", "192.0.2.1:9"); err == nil {
			t.Errorf("connected to 192.0.2.1 from %v, on interface %d", c.LocalAddr(), boundInterface(t, c))
			c.Close()
		}
	}
}

// boundInterface returns the index of the interface that c, a net.Conn or
// net.PacketConn, is bound to, or 0.
func boundInterface(t *testing.T, c interface{ LocalAddr() net.Addr }) int {
	t.Helper()
	raw, err := c.(syscall.Conn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	level, opt := unix.IPPROTO_IP, unix.IP_BOUND_IF
	if netip.MustParseAddrPort(c.LocalAddr().String()).Addr().Is6() {
		level, opt = unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF
	}
	index, optErr := 0, error(nil)
	if err := raw.Control(func(fd uintptr) {
		index, optErr = unix.GetsockoptInt(int(fd), level, opt)
	}); err != nil || optErr != nil {
		t.Fatal(err, optErr)
	}
	return index
}
