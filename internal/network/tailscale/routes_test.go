package tailscale

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/ipn"
	"tailscale.com/net/packet"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// routesOf returns the subnets that st shows for its only peer called name.
func routesOf(st network.Status, name string) []netip.Prefix {
	for _, p := range st.Peers {
		if p.Name == name {
			return p.Routes
		}
	}
	return nil
}

// waitBackendRoutes waits until n's backend knows that some peer has a
// subnet, and n has had time to publish that.
func (n *testNetwork) waitBackendRoutes(t *testing.T) {
	t.Helper()
	waitFor(t, "the backend knows of the subnet", func() bool {
		st, err := n.lc.Status(testCtx(t))
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range st.Peer {
			if p.PrimaryRoutes != nil && p.PrimaryRoutes.Len() > 0 {
				return true
			}
		}
		return false
	})
	time.Sleep(3 * n.pollInterval)
}

// Two devices in the same tailnet: one accepts subnets, the other does not.
func TestSubnets(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	router := startRouter(t, c, "router")
	own := echoUDP(t, router, router.Addrs[0])
	var refused atomic.Int64 // packets to the subnet from the device that does not accept it
	subnet := netip.AddrPortFrom(inSubnet, 7)
	serveUDP(t, router, subnet, func(b []byte) []byte {
		if string(b) == "off" {
			refused.Add(1)
		}
		return b
	})

	on := newTestNetwork(t, c, "on", "")
	on.start(t)
	on.wait(t, "the subnet", func(st network.Status) bool {
		return reflect.DeepEqual(routesOf(st, "router"), []netip.Prefix{testSubnet})
	}, nil)
	on.echo(t, subnet)

	off := newTestNetwork(t, c, "off", "")
	off.cfg.AcceptRoutes = false
	off.start(t)
	self := netip.AddrPortFrom(off.addr4(t), 40000)
	off.echo(t, own) // the tunnel to the router works
	for range 20 {
		off.Send(udpPacket(self, subnet, []byte("off")))
	}
	off.echo(t, own) // so by now they would have arrived
	if got := refused.Load(); got != 0 {
		t.Errorf("%d packets reached the subnet with AcceptRoutes off", got)
	}
	off.mustNotReceive(t, "with AcceptRoutes off", func(p *packet.Parsed) bool { return testSubnet.Contains(p.Src.Addr()) })
	off.waitBackendRoutes(t)
	if got := routesOf(off.Status(), "router"); got != nil {
		t.Errorf("the status shows %v with AcceptRoutes off", got)
	}
}

// RouteAll is as configured through everything that resets the backend's
// prefs, and if it changes behind Polynet's back.
func TestRouteAllKept(t *testing.T) {
	for _, want := range []bool{true, false} {
		t.Run(fmt.Sprint(want), func(t *testing.T) {
			c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
			dir := filepath.Join(t.TempDir(), "state")
			var failing *atomic.Bool
			newNetwork := func() *testNetwork {
				n := newTestNetwork(t, c, "mac", dir)
				n.cfg.AcceptRoutes = want
				failing = n.failRouteAll()
				n.start(t)
				return n
			}
			n := newNetwork()
			check := func(when string) {
				t.Helper()
				waitFor(t, "RouteAll is right "+when, func() bool { return n.routeAll(t) == want })
			}
			change := func() {
				t.Helper()
				if _, err := n.lc.EditPrefs(testCtx(t), &ipn.MaskedPrefs{
					Prefs: ipn.Prefs{RouteAll: !want}, RouteAllSet: true,
				}); err != nil {
					t.Fatal(err)
				}
			}

			check("before the first login")
			n.login(t, c)
			check("after the first login")
			change()
			check("after a change")
			if err := n.Logout(testCtx(t)); err != nil {
				t.Fatal(err)
			}
			check("after logging out")
			// Login itself must set RouteAll, even when refresh cannot.
			failing.Store(true)
			change()
			n.login(t, c)
			check("after logging in again")
			failing.Store(false)
			n.Close()

			n = newNetwork()
			n.waitState(t, network.Connected)
			check("after a restart")
		})
	}
}

// If RouteAll cannot be turned on, subnets are absent from the status,
// but the device can still reach the peer itself.
func TestRouteAllFails(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	router := startRouter(t, c, "router")
	n := newTestNetwork(t, c, "mac", "")
	failing := n.failRouteAll()
	failing.Store(true)
	n.start(t)
	n.waitState(t, network.Connected)
	n.ping(t, router.Addrs[0])
	n.waitBackendRoutes(t)
	// On Windows it is on by default.
	if _, err := n.lc.EditPrefs(testCtx(t), &ipn.MaskedPrefs{RouteAllSet: true}); err != nil {
		t.Fatal(err)
	}
	st := n.wait(t, "the router without subnets", func(st network.Status) bool {
		return len(st.Peers) != 0 && routesOf(st, "router") == nil && strings.Contains(n.logs.String(), "subnets on or off")
	}, nil)
	if st.Problems != nil {
		t.Errorf("the status shows problems %v", st.Problems)
	}
	const msg = "cannot turn the peers' subnets on or off"
	if got := strings.Count(n.logs.String(), msg); got != 1 {
		t.Errorf("the error is in the log %d times, want 1", got)
	}

	failing.Store(false)
	n.wait(t, "the subnet", func(st network.Status) bool { return routesOf(st, "router") != nil }, nil)
	if !n.routeAll(t) {
		t.Error("the status shows the subnet, but RouteAll is off")
	}
}

func TestPrefs(t *testing.T) {
	for _, accept := range []bool{true, false} {
		n, _ := newUnstartedNetwork(t)
		n.cfg.AcceptRoutes = accept
		if p := n.prefs(); p.RouteAll != accept || p.ShieldsUp {
			t.Errorf("AcceptRoutes %v: RouteAll = %v, ShieldsUp = %v", accept, p.RouteAll, p.ShieldsUp)
		}
	}
}

// failRouteAll makes attempts to change RouteAll fail while the flag is set.
func (n *testNetwork) failRouteAll() *atomic.Bool {
	fail := new(atomic.Bool)
	n.editPrefs = func(ctx context.Context, mp *ipn.MaskedPrefs) (*ipn.Prefs, error) {
		if mp.RouteAllSet && fail.Load() {
			return nil, errors.New("the test says no")
		}
		return n.lc.EditPrefs(ctx, mp)
	}
	return fail
}

func (n *testNetwork) routeAll(t testing.TB) bool {
	t.Helper()
	prefs, err := n.lc.GetPrefs(testCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	return prefs.RouteAll
}
