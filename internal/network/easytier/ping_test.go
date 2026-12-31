package easytier_test

import (
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/network/networktest"
)

// waitChanged is like waitFor, but looks at the status only after a signal from
// Changed. Nothing else in the test may receive from it.
func waitChanged(t *testing.T, n *easytier.Network, what string, ok func(network.Status) bool) {
	t.Helper()
	timeout := time.After(time.Minute)
	for {
		select {
		case <-n.Changed():
			if ok(n.Status()) {
				return
			}
		case <-timeout:
			t.Fatalf("no signal with %s; status is %+v", what, n.Status())
		}
	}
}

// waitPing waits until n has a latency to the peer, which EasyTier takes a while
// to measure, and checks that it is right: it cannot be less than least, the
// delays on the way, and is somewhat more on a busy machine.
func waitPing(t *testing.T, n *easytier.Network, what, peerID string, least time.Duration) {
	t.Helper()
	most := least + 100*time.Millisecond
	began := time.Now()
	for {
		d, ok := n.Ping(t.Context(), peerID)
		if ok && d >= least && d < most {
			t.Logf("%s: %v after %v; the delays add up to %v", what, d, time.Since(began).Round(time.Millisecond), least)
			return
		}
		if ok && d < least || time.Since(began) > time.Minute {
			t.Fatalf("Ping of %s = %v, %t; want %v to %v", what, d, ok, least, most)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// TestPathAndPing has a hub that is far away, and a member that is even
// farther away from the hub, but near if reached directly. That works only
// some of the time. Both are in the configuration: EasyTier does not look for
// direct paths to loopback addresses.
func TestPathAndPing(t *testing.T) {
	t.Parallel()
	const net24 = "10.144.61."
	noPing := func(n *easytier.Network, when, peerID string) {
		t.Helper()
		began := time.Now()
		if d, ok := n.Ping(t.Context(), peerID); ok || d != 0 {
			t.Errorf("Ping %s = %v, %t", when, d, ok)
		}
		if took := time.Since(began); took > time.Second {
			t.Errorf("Ping %s took %v", when, took)
		}
	}
	port := func(rawURL string) string { return strings.TrimPrefix(rawURL, "tcp://") }

	hub := node(t, "hub", net24+"1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	toHub := networktest.StartProxy(t, port(hub.URL()), 20*time.Millisecond)
	memberToHub := networktest.StartProxy(t, port(hub.URL()), 30*time.Millisecond)
	listen := easytiertest.FreeURL(t)
	toMember := networktest.StartProxy(t, port(listen), 5*time.Millisecond)
	toMember.Cut()

	// The configuration has the hub's host name.
	_, hubPort, err := net.SplitHostPort(toHub.Addr)
	if err != nil {
		t.Fatal(err)
	}
	n := newNetwork(t, config(t, net24+"2/24", "me", "tcp://localhost:"+hubPort, "tcp://"+toMember.Addr))
	noPing(n, "before Start", hub.PeerID())
	start(t, n)
	is := func(id string, want network.Peer) func(network.Status) bool {
		return func(s network.Status) bool {
			for _, p := range s.Peers {
				if p.ID == id {
					return s.State == network.Connected && p.Online && p.Path == want.Path && p.Endpoint == want.Endpoint && p.Relay == want.Relay && p.OS == ""
				}
			}
			return false
		}
	}
	waitChanged(t, n, "the hub", is(hub.PeerID(), network.Peer{Path: network.PathDirect, Endpoint: toHub.Addr}))
	if s := n.Status(); s.MagicDNS != nil {
		t.Errorf("MagicDNS = %+v", s.MagicDNS)
	}

	member := node(t, "member", net24+"3/24", easytiertest.Config{Listen: listen, Peers: []string{"tcp://" + memberToHub.Addr}})
	direct := network.Peer{Path: network.PathDirect, Endpoint: toMember.Addr}
	relayed := network.Peer{Path: network.PathRelayed, Relay: network.Relay{Kind: network.RelayPeer, Name: "hub"}}
	waitChanged(t, n, "the member, relayed", is(member.PeerID(), relayed))

	toMember.Restore()
	waitChanged(t, n, "the member, direct", is(member.PeerID(), direct))
	waitPing(t, n, "the member, direct", member.PeerID(), 10*time.Millisecond)

	toMember.Cut()
	waitChanged(t, n, "the member, relayed again", is(member.PeerID(), relayed))
	waitPing(t, n, "the hub", hub.PeerID(), 40*time.Millisecond)
	waitPing(t, n, "the member, relayed", member.PeerID(), 100*time.Millisecond)

	noPing(n, "of a peer that does not exist", "1")
	done, cancel := context.WithCancel(t.Context())
	cancel()
	if d, ok := n.Ping(done, hub.PeerID()); ok {
		t.Errorf("Ping with a context that is done = %v", d)
	}

	member.Close()
	waitChanged(t, n, "the member, offline", func(s network.Status) bool {
		for _, p := range s.Peers {
			if p.ID == member.PeerID() {
				return !p.Online && p.Endpoint == "" && p.Relay == network.Relay{}
			}
		}
		return false
	})
	noPing(n, "of an offline peer", member.PeerID())

	// Several at once, while the network loses the hub and closes.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					n.Ping(t.Context(), hub.PeerID())
				}
			}
		})
	}
	toHub.Cut()
	waitState(t, n, network.Connecting)
	noPing(n, "while Connecting", hub.PeerID())
	if err := n.Close(); err != nil {
		t.Error(err)
	}
	close(stop)
	wg.Wait()
	noPing(n, "after Close", hub.PeerID())

	// EasyTier's own events and debug logs have addresses in them. The rest of
	// this network's logs do not, nor do any of the core's from info up.
	for line := range strings.Lines(logs.String()) {
		core := strings.Contains(line, "component=host")
		own := strings.Contains(line, "component="+t.Name()+" ")
		if strings.Contains(line, "127.0.0.1") && (own && !strings.Contains(line, `msg="EasyTier event"`) || core && !strings.Contains(line, "level=DEBUG")) {
			t.Errorf("an address in the logs: %s", line)
		}
	}
}
