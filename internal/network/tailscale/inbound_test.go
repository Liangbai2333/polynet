package tailscale

import (
	"bytes"
	"context"
	"net/http"
	"net/netip"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	"github.com/liangbai2333/polynet/internal/nat"
	"github.com/liangbai2333/polynet/internal/nat/nattest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
	"github.com/liangbai2333/polynet/internal/router"
)

// inSubnet is an address in testSubnet, which a peer from startRouter
// advertises. The range is reserved for documentation, so nothing outside
// the test has it.
var (
	testSubnet = netip.MustParsePrefix("192.0.2.0/24")
	inSubnet   = netip.MustParseAddr("192.0.2.53")
)

// startRouter starts a peer that advertises testSubnet.
func startRouter(t testing.TB, c *tailscaletest.Control, hostname string) *tailscaletest.Peer {
	t.Helper()
	p := c.StartPeer(t, hostname)
	p.AdvertiseRoutes(t, testSubnet)
	return p
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// login logs n in interactively and waits until it is connected.
func (n *testNetwork) login(t *testing.T, c *tailscaletest.Control) network.Status {
	t.Helper()
	if err := n.Login(testCtx(t), ""); err != nil {
		t.Fatal(err)
	}
	st := n.wait(t, "a login URL", func(st network.Status) bool { return st.LoginURL != "" }, nil)
	c.CompleteLogin(t, st.LoginURL)
	return n.waitState(t, network.Connected)
}

// Count attempts at both ends of the engine: after tsnet's ACL, and on
// the local TUN. Replies to our own UDP and pings are counted separately.
type knocks struct {
	syn, udp [2]atomic.Uint64 // peer, subnet
}

func (k *knocks) note(p *packet.Parsed) bool {
	i := 0
	if p.Src.Addr() == inSubnet {
		i = 1
	}
	switch {
	case p.IPProto == ipproto.TCP && p.IsTCPSyn():
		k.syn[i].Add(1)
	case p.IPProto == ipproto.UDP && string(p.Payload()) == "knock":
		k.udp[i].Add(1)
	default:
		return false
	}
	return true
}

func (k *knocks) counts() [4]uint64 {
	return [4]uint64{k.syn[0].Load(), k.syn[1].Load(), k.udp[0].Load(), k.udp[1].Load()}
}

type inboundTUN struct {
	*nattest.Device
	delivered knocks
	replies   recorder
}

func (d *inboundTUN) Write(bufs [][]byte, offset int) (int, error) {
	for _, buf := range bufs {
		var p packet.Parsed
		p.Decode(buf[offset:])
		if !d.delivered.note(&p) {
			d.replies.receive([][]byte{buf}, offset)
		}
	}
	return len(bufs), nil
}

// Keep sending across the first login, logout, another login,
// netmap changes and restart. Use the last address even during logout.
func TestInboundThroughTSNet(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginInteractive})
	peer := startRouter(t, c, "peer")
	remote := peer.Addrs[0]
	echo := echoUDP(t, peer, remote)
	local := netip.MustParseAddr("198.19.0.1")
	d := &inboundTUN{Device: nattest.New()}
	e := nat.New(d, nil)
	done := make(chan error, 1)
	go func() { done <- e.Run() }()
	t.Cleanup(func() {
		d.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})

	// Install a route as soon as control knows the address, even before
	// Status catches up. Keep the subnet mapped throughout the test.
	var current atomic.Pointer[router.Port]
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	t.Cleanup(func() { cancel(); <-stopped })
	go func() {
		defer close(stopped)
		var self netip.Addr
		var prev *router.Port
		for port := uint16(1000); ctx.Err() == nil; port++ {
			p := current.Load()
			if node := c.Node("mac"); p != nil && node != nil {
				if addr := addrsOf(node)[0]; addr != self || p != prev {
					self, prev = addr, p
					host := netip.PrefixFrom(remote, 32)
					e.SetSnapshot(router.NewSnapshot(router.Tables{Local: local, Members: []router.Member{
						{Port: p, Self: self, Ranges: []router.Range{
							{Remote: host, Local: host}, {Remote: testSubnet, Local: testSubnet},
						}},
					}}))
				}
			}
			if self.IsValid() {
				for _, src := range []netip.Addr{remote, inSubnet} {
					from, to := netip.AddrPortFrom(src, 41000), netip.AddrPortFrom(self, port)
					peer.Send(tcpPacket(from, to, packet.TCPSyn))
					peer.Send(udpPacket(from, to, []byte("knock")))
				}
			}
			sleep(ctx, 2*time.Millisecond)
		}
	}()

	var arrived knocks
	dir := filepath.Join(t.TempDir(), "state")
	start := func() (*testNetwork, *router.Port) {
		n := newTestNetwork(t, c, "mac", dir)
		p := &router.Port{Name: n.Name(), Sender: n, Filter: nat.NewFilter()}
		receive := e.Receiver(p)
		n.opts.Receive = func(bufs [][]byte, offset int) {
			for _, buf := range bufs {
				var pkt packet.Parsed
				pkt.Decode(buf[offset:])
				arrived.note(&pkt)
			}
			receive(bufs, offset)
		}
		current.Store(p)
		n.start(t)
		return n, p
	}
	var allowed [4]uint64
	checkClosed := func(when string) {
		t.Helper()
		before := arrived.counts()
		port := current.Load()
		dropped := port.Counters.Dropped()["inbound"]
		seq := uint16(exchanges.Add(1))
		ping := echoRequest(local, remote, seq)
		from := netip.AddrPortFrom(local, 40000)
		msg := udpPacket(from, echo, echoPayload(seq))
		waitFor(t, "knocks and replies "+when, func() bool {
			// Also establishes a fresh WireGuard session after a restart.
			for _, b := range [][]byte{ping, msg} {
				if err := d.Inject(ctx, b); err != nil {
					t.Fatal(err)
				}
			}
			for i, count := range arrived.counts() {
				if count-before[i] < 20 {
					return false
				}
			}
			var pong, udp bool
			for _, p := range d.replies.packets() {
				if bytes.Equal(p.Payload(), echoPayload(seq)) {
					pong = pong || isEchoReply(p) && p.Src.Addr() == remote && p.Dst.Addr() == local
					udp = udp || p.IPProto == ipproto.UDP && p.Src == echo && p.Dst == from
				}
			}
			return pong && udp
		})
		if got := d.delivered.counts(); got != allowed {
			t.Fatalf("%s: attempts reached the TUN while closed: %v, want %v", when, got, allowed)
		}
		if port.Counters.Dropped()["inbound"] == dropped {
			t.Fatalf("%s: no attempts reached the inbound filter", when)
		}
	}
	n, _ := start()
	n.login(t, c)
	checkClosed("after first login")
	if err := n.Logout(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	n.login(t, c)
	checkClosed("after logging in again")
	extra := netip.MustParsePrefix("203.0.113.0/24")
	peer.AdvertiseRoutes(t, testSubnet, extra)
	n.wait(t, "updated peer", func(st network.Status) bool {
		return slices.Contains(routesOf(st, "peer"), extra)
	}, nil)
	checkClosed("after netmap update")
	n.Close()
	n, p := start()
	n.waitState(t, network.Connected)
	checkClosed("after restart")
	p.SetInbound(true)
	waitFor(t, "SYN and UDP from peer and subnet on local TUN", func() bool {
		counts := d.delivered.counts()
		return !slices.Contains(counts[:], 0)
	})
	p.SetInbound(false)
	allowed = d.delivered.counts()
	checkClosed("after closing inbound")
}

// TCP port 1 is handled inside tsnet, before the memory TUN.
func TestInboundPorts(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	peer := c.StartPeer(t, "peer")
	addrs := n.waitState(t, network.Connected).Self.Addrs
	if len(addrs) != 2 {
		t.Fatalf("addresses %v, want IPv4 and IPv6", addrs)
	}
	n.ping(t, peer.Addrs[0])
	client := http.Client{Transport: &http.Transport{DialContext: peer.Server.Dial}, Timeout: 30 * time.Second}
	defer client.CloseIdleConnections()
	for _, addr := range addrs {
		resp, err := client.Get("http://" + netip.AddrPortFrom(addr, 1).String())
		if err != nil {
			t.Fatalf("tsnet's peer API: %v", err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("tsnet's peer API: %s", resp.Status)
		}
	}
	n.mustNotReceive(t, "peer API", func(p *packet.Parsed) bool {
		return p.IPProto == ipproto.TCP && p.Dst.Port() == 1
	})
}
