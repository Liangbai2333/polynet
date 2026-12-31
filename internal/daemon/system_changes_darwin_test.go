//go:build systest

package daemon_test

import (
	"bytes"
	"fmt"
	"net"
	"net/netip"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// reactsWithin is how soon the routes must be right after the system changed.
// The regular check, every 30 seconds, would be too late.
const reactsWithin = 2 * time.Second

// TestSystemChanges changes the system's network settings while the daemon
// runs, as a new LAN and other programs do, and checks that the daemon deals
// with it at once. The LAN is on interfaces of its own; the device's real ones
// stay as they are.
func TestSystemChanges(t *testing.T) {
	requireSystem(t)
	before := interfaces(t)
	lan := findLAN(t) // the real one
	lanRoutes := linkRoutes(t, lan.iface)
	ethernet, destroy := fakeEthernet(t)

	// The peer's subnet is a part of the LAN. So the system would prefer the
	// daemon's route to the LAN's.
	subnet, device := netip.MustParsePrefix("203.0.113.128/25"), netip.MustParseAddr("203.0.113.200")
	const onLAN = "203.0.113.1"
	control := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	peer := control.StartPeer(t, "peer")
	addr := peer.Addrs[0]
	peer.AdvertiseRoutes(t, subnet)
	answerAs(t, peer, addr, "the peer")
	answerAs(t, peer, device, "the peer's subnet")
	files := newHome(t, fmt.Sprintf(`{"networks": [{"name": "home", "tailscale": {"controlUrl": %q, "hostname": "polynet"}}]}`, control.URL))
	d := files.start(t)
	d.waitRouted(t, addr)
	d.waitRoute(t, "at first", time.Now(), device, d.iface)

	answers := func(at netip.Addr, want string) {
		t.Helper()
		if got := whoIs(t, at.String()); got != want {
			t.Errorf("%v is %q, want %q", at, got, want)
		}
	}
	// local returns what stands for device on this device according to the
	// status, once that is a fake IP or not.
	local := func(fake bool) netip.Addr {
		t.Helper()
		began := time.Now()
		for {
			m, mapped := mappings(d.status(t), "home")[subnet.String()]
			if mapped == fake {
				if !fake {
					return device
				}
				a := netip.MustParsePrefix(m).Addr().As4()
				a[3] += device.As4()[3] - subnet.Addr().As4()[3]
				if !fakeipRange.Contains(netip.AddrFrom4(a)) {
					t.Errorf("%v is at %s, want it in %v", subnet, m, fakeipRange)
				}
				return netip.AddrFrom4(a)
			}
			if time.Since(began) > reactsWithin {
				t.Fatalf("%v stands for %v: %v, want %v", m, subnet, mapped, fake)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	answers(addr, "the peer")
	answers(local(false), "the peer's subnet")
	// pause keeps the signals for one step apart from those for the next: the
	// daemon gets at most one per second.
	pause := func() { time.Sleep(1500 * time.Millisecond) }

	pause()
	for range 2 {
		began := time.Now()
		command(t, "/sbin/ifconfig", ethernet, "inet", onLAN+"/24", "alias")
		d.waitRoute(t, "a new LAN", began, device, ethernet)
		answers(local(true), "the peer's subnet")
		checkRoute(t, addr, d.iface)
		pause()

		began = time.Now()
		command(t, "/sbin/ifconfig", ethernet, "inet", onLAN, "-alias")
		d.waitRoute(t, "the LAN is gone", began, device, d.iface)
		answers(local(false), "the peer's subnet")
		pause()
	}

	// Another program can only add its own route next to the daemon's with an
	// explicit mask. The daemon leaves the address to it.
	conflicts := func(what string, want ...string) {
		t.Helper()
		var got []string
		for began := time.Now(); time.Since(began) < reactsWithin; time.Sleep(20 * time.Millisecond) {
			got = nil
			for _, p := range d.status(t).Forwarding.Problems {
				got = append(got, p.Code+" "+p.Params["route"]+" "+p.Params["interface"])
			}
			if slices.Equal(got, want) {
				return
			}
		}
		t.Errorf("%s: problems %q, want %q", what, got, want)
	}
	route := func(op string) {
		t.Helper()
		command(t, "/sbin/route", "-n", op, "-inet", addr.String()+"/32", "-interface", "lo0")
	}
	began := time.Now()
	route("add")
	release := sync.OnceFunc(func() { route("delete") })
	t.Cleanup(release)
	d.waitRoute(t, "another program's route", began, addr, "lo0")
	conflicts("another program's route", "route_conflict "+addr.String()+"/32 lo0")
	pause()
	began = time.Now()
	release()
	d.waitRoute(t, "the other program's route is gone", began, addr, d.iface)
	conflicts("the other program's route is gone")
	answers(addr, "the peer")

	for _, tt := range []struct {
		what   string
		target []string
		addr   netip.Addr
	}{
		{"another program removed the peer's route", []string{"-host", addr.String()}, addr},
		{"another program removed the subnet's route", []string{"-net", subnet.String()}, device},
	} {
		pause()
		began := time.Now()
		out := command(t, "/sbin/route", append([]string{"-n", "delete"}, tt.target...)...)
		if bytes.Contains(out, []byte("not in table")) {
			t.Fatalf("%s: there was none: %s", tt.what, out)
		}
		d.waitRoute(t, tt.what, began, tt.addr, d.iface)
	}
	answers(addr, "the peer")
	answers(device, "the peer's subnet")

	// With a LAN, so that this is not the state that it started in.
	command(t, "/sbin/ifconfig", ethernet, "inet", onLAN+"/24", "alias")
	d.waitRoute(t, "a LAN before the end", time.Now(), device, ethernet)
	if err := d.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := d.wait(t); err != nil {
		t.Errorf("exit: %v", err)
	}
	checkLeft(t, "after terminating", d.iface, lan, lanRoutes)
	checkRoute(t, device, ethernet)
	destroy()
	if after := interfaces(t); !slices.Equal(after, before) {
		t.Errorf("interfaces before %v, after %v", before, after)
	}
	for _, a := range []netip.Addr{addr, device} {
		checkRoute(t, a, lan.iface)
	}
}

// waitRoute waits until addr is routed to the interface want, and checks that
// this was soon enough after began.
func (d *systemDaemon) waitRoute(t *testing.T, what string, began time.Time, addr netip.Addr, want string) {
	t.Helper()
	for {
		got := routeInterface(t, addr)
		took := time.Since(began)
		switch {
		case got == want && took <= reactsWithin:
			t.Logf("%s: %v is routed to %s after %v", what, addr, want, took)
			return
		case got == want:
			t.Errorf("%s: %v is routed to %s only after %v", what, addr, want, took)
			return
		case took > 35*time.Second:
			t.Fatalf("%s: %v is routed to %q after %v, want %s; %v", what, addr, got, took, want, d.status(t))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// command runs a system tool that must succeed, and returns its output.
func command(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", name, args, err, out)
	}
	return out
}

// fakeEthernet makes an interface that is up, connected to another one, until
// destroy is called or the test ends. Neither has an address.
func fakeEthernet(t *testing.T) (name string, destroy func()) {
	t.Helper()
	pair := []string{"feth70", "feth71"}
	for _, n := range pair {
		if _, err := net.InterfaceByName(n); err == nil {
			t.Fatalf("%s exists already", n)
		}
	}
	var made []string
	destroy = sync.OnceFunc(func() {
		t.Helper()
		for _, n := range made {
			if out, err := exec.Command("/sbin/ifconfig", n, "destroy").CombinedOutput(); err != nil {
				t.Errorf("destroying %s: %v\n%s", n, err, out)
			}
		}
		for _, n := range made {
			checkGone(t, n)
		}
	})
	t.Cleanup(destroy)
	for _, n := range pair {
		command(t, "/sbin/ifconfig", n, "create")
		made = append(made, n)
	}
	command(t, "/sbin/ifconfig", pair[0], "peer", pair[1])
	for _, n := range pair {
		command(t, "/sbin/ifconfig", n, "up")
	}
	return pair[0], destroy
}
