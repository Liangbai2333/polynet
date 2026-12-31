package tailscaletest

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStartPeer(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts Options
	}{
		{"auto", Options{Login: LoginAuto}},
		{"interactive", Options{Login: LoginInteractive}},
		{"auth key", Options{Login: LoginAuthKey}},
		{"approval", Options{Login: LoginAuto, RequireApproval: true}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := Start(t, tt.opts)
			if (tt.opts.Login == LoginAuthKey) != strings.HasPrefix(c.AuthKey, "tskey-auth-") {
				t.Errorf("AuthKey = %q in mode %v", c.AuthKey, tt.opts.Login)
			}
			a := c.StartPeer(t, "a")
			b := c.StartPeer(t, "b")
			if len(a.Addrs) == 0 || a.ID == "" || a.NodeKey.IsZero() {
				t.Errorf("peer a = %+v", a)
			}
			if n := c.Node("b"); n == nil || n.Key != b.NodeKey {
				t.Errorf("Node(b) = %v, want the node with key %v", n, b.NodeKey)
			}

			// a sees b.
			lc, err := a.Server.LocalClient()
			if err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(30 * time.Second)
			for {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				st, err := lc.Status(ctx)
				cancel()
				if err != nil {
					t.Fatal(err)
				}
				if ps := st.Peer[b.NodeKey]; ps != nil && ps.ID == b.ID && ps.Online {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("peer a never saw b online")
				}
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
}

// TestSetAccess checks that a node can be reached at the ports that the rules
// allow, and only there, also when they change.
func TestSetAccess(t *testing.T) {
	c := Start(t, Options{})
	server, client := c.StartPeer(t, "server"), c.StartPeer(t, "client")
	const first, second = 80, 81
	for _, port := range []int{first, second} {
		l, err := server.Server.Listen("tcp", ":"+strconv.Itoa(port))
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
	}
	connects := func(port int, timeout time.Duration) bool {
		ctx, cancel := context.WithTimeout(t.Context(), timeout)
		defer cancel()
		conn, err := client.Server.Dial(ctx, "tcp", net.JoinHostPort(server.Addrs[0].String(), strconv.Itoa(port)))
		if err != nil {
			return false
		}
		conn.Close()
		return true
	}
	wait := func(port int, want bool) {
		t.Helper()
		timeout := 10 * time.Second
		if !want {
			timeout = 300 * time.Millisecond
		}
		for deadline := time.Now().Add(20 * time.Second); connects(port, timeout) != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("connecting to port %d does not become %v", port, want)
			}
		}
	}
	wait(first, true)
	wait(second, true)
	for _, ports := range [][2]uint16{{first, second}, {second, first}} {
		c.SetAccess(t, "server", AllowTCP(ports[0]))
		wait(int(ports[1]), false)
		wait(int(ports[0]), true)
	}
}

// TestSendTo checks that a node gets packets for an address that it does not
// have, and that another node has.
func TestSendTo(t *testing.T) {
	c := Start(t, Options{})
	from, to := c.StartPeer(t, "from"), c.StartPeer(t, "to")
	at := netip.MustParseAddr("10.20.30.5")
	to.AdvertiseRoutes(t, netip.PrefixFrom(at, 32)) // or it drops them
	l, err := to.Server.Listen("tcp", netip.AddrPortFrom(at, 80).String())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	from.SendTo(t, "to", netip.PrefixFrom(at, 32))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	conn, err := from.Server.Dial(ctx, "tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}
