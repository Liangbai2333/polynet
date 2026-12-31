package easytier_test

import (
	"net"
	"runtime"
	"testing"
	"time"

	"tailscale.com/net/netmon"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
)

func TestSocketInstances(t *testing.T) {
	for _, tc := range []struct{ name, listen string }{
		{"tcp", "tcp://127.0.0.1:0"},
		{"udp", "udp://127.0.0.1:0"},
		{"tcp6", "tcp://[::1]:0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "tcp6" {
				l, err := net.Listen("tcp6", "[::1]:0")
				if err != nil {
					t.Skipf("no IPv6 loopback: %v", err)
				}
				l.Close()
			}
			if tc.name == "udp" && easytier.RaceDetector() {
				// StartUDPReceive reads waiter.ready after unlocking. That is
				// harmless: at worst it signals once more than it has to.
				t.Skip("easytier-go has a data race with UDP (internal/reactor/udp.go)")
			}
			if tc.name == "udp" && runtime.GOOS == "darwin" {
				if _, err := netmon.DefaultRoute(); err != nil {
					t.Skip("UDP requires an initial binding to the default interface")
				}
			}
			hub := node(t, "hub", "10.144.42.1/24", easytiertest.Config{Listen: tc.listen})
			n := newNetwork(t, config(t, "10.144.42.2/24", "client", hub.URL()))
			start(t, n)
			deadline := time.Now().Add(15 * time.Second)
			for time.Now().Before(deadline) {
				s := n.Status()
				if s.State == network.Connected && len(s.Peers) == 1 && s.Peers[0].ID == hub.PeerID() {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatal("no connection to loopback node")
		})
	}
}
