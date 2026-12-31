package easytier_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
)

// udpPacket returns an IPv4 packet with a UDP datagram, without checksums:
// EasyTier does not look at them.
func udpPacket(src, dst string, payload []byte) []byte {
	s, d := netip.MustParseAddrPort(src), netip.MustParseAddrPort(dst)
	b := make([]byte, 28, 28+len(payload))
	b[0], b[8], b[9] = 4<<4|5, 64, 17
	binary.BigEndian.PutUint16(b[2:], uint16(28+len(payload)))
	sa, da := s.Addr().As4(), d.Addr().As4()
	copy(b[12:], sa[:])
	copy(b[16:], da[:])
	binary.BigEndian.PutUint16(b[20:], s.Port())
	binary.BigEndian.PutUint16(b[22:], d.Port())
	binary.BigEndian.PutUint16(b[24:], uint16(8+len(payload)))
	return append(b, payload...)
}

// receiver returns a network.Receiver that copies packets to the channel.
func receiver() (network.Receiver, <-chan []byte) {
	ch := make(chan []byte, 1<<16)
	return func(bufs [][]byte, offset int) {
		for i, b := range bufs {
			ch <- slices.Clone(b[offset:])
			clear(b[offset-network.ReceiveHeadroom:])
			bufs[i] = nil
		}
	}, ch
}

// newReceiving is like newNetwork, but has a receiver.
func newReceiving(t testing.TB, cfg easytier.Config, receive network.Receiver) *easytier.Network {
	t.Helper()
	n, err := easytier.New(cfg, easytier.Options{Host: host, Logger: logger(t.Name()), NoSTUN: true, Receive: receive})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	return n
}

// await returns the next packet from ch.
func await(t testing.TB, ch <-chan []byte, what string) []byte {
	t.Helper()
	select {
	case pkt := <-ch:
		return pkt
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not arrive", what)
		return nil
	}
}

func isConnected(peers int) func(network.Status) bool {
	return func(s network.Status) bool { return s.State == network.Connected && len(s.Peers) == peers }
}

func TestPackets(t *testing.T) {
	t.Parallel()
	hub := node(t, "hub", "10.144.20.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	receive, received := receiver()
	n := newReceiving(t, config(t, "10.144.20.2/24", "me", hub.URL()), receive)
	there := udpPacket("10.144.20.2:40000", "10.144.20.1:9", nil)
	if n.Send(there) {
		t.Error("Send before Start = true")
	}
	start(t, n)
	waitFor(t, n, "the hub", isConnected(1))

	random := rand.NewChaCha8([32]byte{1})
	packet := func(src, dst string, size int) []byte {
		payload := make([]byte, size-28)
		random.Read(payload)
		return udpPacket(src, dst, payload)
	}
	// The longest that EasyTier always takes over TCP. It closes the connection
	// after some or all of the longer ones.
	const longest = 1952
	for size := 28; size <= longest; size++ {
		if size <= 1280 {
			pkt := packet("10.144.20.2:40000", "10.144.20.1:9", size)
			if !n.Send(pkt) {
				t.Fatalf("Send of %d bytes = false", size)
			}
			if got := await(t, hub.Packets(), fmt.Sprintf("a packet of %d bytes to the hub", size)); !bytes.Equal(got, pkt) {
				t.Fatalf("the hub got % x, want % x", got, pkt)
			}
		}
		pkt := packet("10.144.20.1:9", "10.144.20.2:40000", size)
		if err := hub.Send(t.Context(), pkt); err != nil {
			t.Fatal(err)
		}
		if got := await(t, received, fmt.Sprintf("a packet of %d bytes from the hub", size)); !bytes.Equal(got, pkt) {
			t.Fatalf("got % x, want % x", got, pkt)
		}
	}
	if n.Send(packet("10.144.20.2:40000", "10.144.20.1:9", 1281)) {
		t.Error("Send of 1281 bytes = true")
	}

	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	if n.Send(there) {
		t.Error("Send after Close = true")
	}
}

// TestOrder sends packets of several connections at once in both directions,
// as fast as they go.
func TestOrder(t *testing.T) {
	t.Parallel()
	const (
		conns = 8
		each  = 3000
	)
	hub := node(t, "hub", "10.144.21.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	receive, received := receiver()
	n := newReceiving(t, config(t, "10.144.21.2/24", "me", hub.URL()), receive)
	start(t, n)
	waitFor(t, n, "the hub", isConnected(1))

	me := func(conn int) string { return fmt.Sprintf("10.144.21.2:%d", 40000+conn) }
	peer := func(conn int) string { return fmt.Sprintf("10.144.21.1:%d", 9000+conn) }
	numbered := func(src, dst string, i int) []byte {
		return udpPacket(src, dst, binary.BigEndian.AppendUint32(make([]byte, 0, 1000), uint32(i))[:100+i%900])
	}
	var senders, checkers sync.WaitGroup
	for conn := range conns {
		senders.Go(func() {
			for i := range each {
				for !n.Send(numbered(me(conn), peer(conn), i)) {
					time.Sleep(50 * time.Microsecond)
				}
			}
		})
		senders.Go(func() {
			for i := range each {
				if err := hub.Send(t.Context(), numbered(peer(conn), me(conn), i)); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	sent := make(chan struct{})
	check := func(what string, ch <-chan []byte, port int) {
		next := make(map[uint16]int) // the least number that may come, by port
		got := make(map[uint16]int)
		for idle := false; !idle; {
			var pkt []byte
			select {
			case pkt = <-ch:
			case <-time.After(500 * time.Millisecond):
				select {
				case <-sent:
					idle = true
				default:
				}
				continue
			}
			conn, i := binary.BigEndian.Uint16(pkt[port:]), int(binary.BigEndian.Uint32(pkt[28:]))
			if i < next[conn] {
				t.Errorf("%s: packet %d of the connection with port %d came after %d", what, i, conn, next[conn]-1)
				return
			}
			next[conn] = i + 1
			got[conn]++
		}
		// EasyTier drops packets when they come too fast. The rest must be
		// enough to show their order.
		for _, c := range got {
			if c < each/20 {
				t.Errorf("%s: not enough packets arrived: %v by port, of %d", what, got, each)
				break
			}
		}
		if len(got) != conns {
			t.Errorf("%s: packets of %d connections arrived, want %d", what, len(got), conns)
		}
	}
	checkers.Go(func() { check("to the hub", hub.Packets(), 20) })
	checkers.Go(func() { check("from the hub", received, 22) })
	senders.Wait()
	close(sent)
	checkers.Wait()
}

// TestNodeGone takes the only configured node away and brings it back. A
// member that is connected directly stays reachable meanwhile.
func TestNodeGone(t *testing.T) {
	t.Parallel()
	url := easytiertest.FreeURL(t)
	hubConfig := easytiertest.Config{Listen: url, ProxyCIDRs: []netip.Prefix{netip.MustParsePrefix("10.200.22.0/24")}}
	hub := node(t, "hub", "10.144.22.1/24", hubConfig)
	receive, received := receiver()
	n := newReceiving(t, config(t, "10.144.22.2/24", "me", url), receive)
	start(t, n)
	waitFor(t, n, "the hub", isConnected(1))
	// It connects to n inside of the Host. n has no such node in its
	// configuration, as with a member found through the hub.
	core, err := easytier.Get(t.Context(), host)
	if err != nil {
		t.Fatal(err)
	}
	listeners, err := easytier.Listeners(t.Context(), n)
	if err != nil {
		t.Fatal(err)
	}
	direct := node(t, "direct", "10.144.22.3/24", easytiertest.Config{Host: core, Peers: listeners})
	relayed := node(t, "relayed", "10.144.22.4/24", easytiertest.Config{Peers: []string{url}})

	want := []network.Peer{
		{ID: direct.PeerID(), Name: "direct", Addrs: addrs("10.144.22.3"), Online: true, Path: network.PathDirect},
		{ID: hub.PeerID(), Name: "hub", Addrs: addrs("10.144.22.1"), Routes: hubConfig.ProxyCIDRs, Online: true, Path: network.PathDirect},
		{ID: relayed.PeerID(), Name: "relayed", Addrs: addrs("10.144.22.4"), Online: true, Path: network.PathRelayed},
	}
	wait := func(what string, state network.State) {
		t.Helper()
		waitFor(t, n, what, func(s network.Status) bool { return s.State == state && samePeers(s.Peers, want) })
	}
	// exchange sends packets both ways until one has arrived on each side.
	exchange := func(peer *easytiertest.Node, addr, payload string) {
		t.Helper()
		there := udpPacket("10.144.22.2:40000", addr+":9", []byte(payload))
		back := udpPacket(addr+":9", "10.144.22.2:40000", []byte(payload))
		arrived := func(ch <-chan []byte, pkt []byte) bool {
			for {
				select {
				case got := <-ch:
					if bytes.Equal(got, pkt) {
						return true
					}
				default:
					return false
				}
			}
		}
		gotThere, gotBack := false, false
		for deadline := time.Now().Add(10 * time.Second); !gotThere || !gotBack; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: arrived there: %v, back: %v", payload, gotThere, gotBack)
			}
			if !n.Send(there) {
				t.Fatalf("%s: Send = false", payload)
			}
			if err := peer.Send(t.Context(), back); err != nil {
				t.Fatal(err)
			}
			gotThere = gotThere || arrived(peer.Packets(), there)
			gotBack = gotBack || arrived(received, back)
		}
	}
	wait("all peers", network.Connected)
	exchange(direct, "10.144.22.3", "direct")
	exchange(relayed, "10.144.22.4", "relayed")

	hub.Close()
	for i := range want[1:] {
		want[1+i].Online, want[1+i].Path = false, network.PathUnknown
	}
	wait("the peers behind the hub to be offline", network.Connecting)
	exchange(direct, "10.144.22.3", "direct without the hub")
	wait("no change", network.Connecting)

	hub = node(t, "hub", "10.144.22.1/24", hubConfig)
	want[1].ID, want[1].Online, want[1].Path = hub.PeerID(), true, network.PathDirect
	want[2].Online, want[2].Path = true, network.PathRelayed
	began := time.Now()
	wait("all peers again", network.Connected)
	t.Logf("all peers are back %v after the hub", time.Since(began).Round(time.Millisecond))
	exchange(hub, "10.144.22.1", "hub again")
	exchange(relayed, "10.144.22.4", "relayed again")
}

// TestNodeRestarts restarts the only configured node quickly. If this device
// is connected again before the next poll, the network stays Connected, while
// the members behind the node can need another second. Their subnets must not
// go meanwhile. TestRoster has the same without the luck this needs.
func TestNodeRestarts(t *testing.T) {
	t.Parallel()
	url := easytiertest.FreeURL(t)
	hub := node(t, "hub", "10.144.28.1/24", easytiertest.Config{Listen: url})
	n := newNetwork(t, config(t, "10.144.28.2/24", "me", url))
	start(t, n)
	// EasyTier tries to connect once per second. This way the member does it
	// at another time than n.
	time.Sleep(500 * time.Millisecond)
	subnet := []netip.Prefix{netip.MustParsePrefix("10.200.28.0/24")}
	member := node(t, "member", "10.144.28.3/24", easytiertest.Config{Peers: []string{url}, ProxyCIDRs: subnet})
	allOnline := func(s network.Status) bool {
		return samePeers(s.Peers, []network.Peer{
			{ID: hub.PeerID(), Name: "hub", Addrs: addrs("10.144.28.1"), Online: true, Path: network.PathDirect},
			{ID: member.PeerID(), Name: "member", Addrs: addrs("10.144.28.3"), Routes: subnet, Online: true, Path: network.PathRelayed},
		})
	}
	waitFor(t, n, "both peers", allOnline)
	for i := range 8 {
		time.Sleep(time.Duration(i%3) * 45 * time.Millisecond)
		hub.Close()
		hub = node(t, "hub", "10.144.28.1/24", easytiertest.Config{Listen: url})
		connected, offline := true, false
		waitFor(t, n, "both peers again", func(s network.Status) bool {
			i := slices.IndexFunc(s.Peers, func(p network.Peer) bool { return slices.Equal(p.Routes, subnet) })
			if i < 0 {
				t.Fatalf("the member is not in the list: %+v", s)
			}
			connected = connected && s.State == network.Connected
			offline = offline || !s.Peers[i].Online
			return allOnline(s)
		})
		if connected && offline {
			t.Logf("restart %d: always Connected, and the member was offline", i+1)
			return
		}
	}
	t.Log("never stayed Connected with the member offline")
}

// easytier-go cannot take the TCP connections that other members make through
// KCP or QUIC, so the network must not offer it.
func TestOffersNoProxying(t *testing.T) {
	t.Parallel()
	hub := node(t, "hub", "10.144.23.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	n := newNetwork(t, config(t, "10.144.23.2/24", "me", hub.URL()))
	start(t, n)
	node(t, "other", "10.144.23.3/24", easytiertest.Config{Peers: []string{hub.URL()}})
	waitFor(t, n, "both peers", isConnected(2))
	want := map[string]bool{"me": false, "other": true} // "other" has easytier-go's defaults
	for deadline := time.Now().Add(10 * time.Second); len(want) > 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the hub does not list %v", want)
		}
		routes, err := hub.Routes(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range routes {
			offers, ok := want[r.GetHostname()]
			f := r.GetFeatureFlag()
			if !ok || f == nil {
				continue
			}
			if f.GetKcpInput() != offers || f.GetQuicInput() != offers {
				t.Errorf("%s offers KCP: %v, QUIC: %v, want %v", r.GetHostname(), f.GetKcpInput(), f.GetQuicInput(), offers)
			}
			delete(want, r.GetHostname())
		}
	}
}

// The core logs every packet that it cannot send as a warning.
func TestUnsentPacketsInLogs(t *testing.T) {
	t.Parallel()
	core, err := easytier.Get(t.Context(), host)
	if err != nil {
		t.Fatal(err)
	}
	n := node(t, "alone", "10.144.24.1/24", easytiertest.Config{Host: core})
	for range 200 {
		if err := n.Send(t.Context(), []byte("not an IP packet")); err != nil {
			t.Fatal(err)
		}
		if err := n.Send(t.Context(), udpPacket("10.144.24.1:1", "10.144.24.99:1", nil)); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"host packet ingress failed", "no peer id for ip"} {
		lines := 0
		for line := range strings.Lines(logs.String()) {
			if strings.Contains(line, text) {
				lines++
				if !strings.Contains(line, "level=DEBUG") || strings.Contains(line, "10.144.24.99") {
					t.Errorf("logged %s", line)
				}
			}
		}
		// Unless a minute passes, there are at most 20.
		if lines == 0 || lines > 40 {
			t.Errorf("%d lines with %q", lines, text)
		}
	}
}

// networkGoroutines returns the stacks of goroutines that belong to a network,
// ours or easytier-go's.
func networkGoroutines() []string {
	buf := make([]byte, 1<<20)
	var out []string
	for _, g := range strings.Split(string(buf[:runtime.Stack(buf, true)]), "\n\n") {
		for _, f := range []string{"easytier.(*Network).", "easytier.(*outbound).", "easytier.receivePackets", "engine.(*Instance)."} {
			if strings.Contains(g, f) {
				out = append(out, g)
				break
			}
		}
	}
	return out
}

// TestCloseUnderTraffic does not run in parallel with other tests, because it
// looks for goroutines that are left.
func TestCloseUnderTraffic(t *testing.T) {
	hub := node(t, "hub", "10.144.25.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	others := len(networkGoroutines()) // the hub's
	var received atomic.Int64
	n := newReceiving(t, config(t, "10.144.25.2/24", "me", hub.URL()), func([][]byte, int) { received.Add(1) })
	start(t, n)
	waitFor(t, n, "the hub", isConnected(1))

	stop := make(chan struct{})
	var senders sync.WaitGroup
	var full atomic.Int64
	for i := range 4 {
		senders.Go(func() {
			there := udpPacket(fmt.Sprintf("10.144.25.2:%d", 40000+i), "10.144.25.1:9", make([]byte, 1000))
			for {
				select {
				case <-stop:
					return
				default:
				}
				if !n.Send(there) {
					full.Add(1)
				}
			}
		})
	}
	senders.Go(func() {
		back := udpPacket("10.144.25.1:9", "10.144.25.2:40000", make([]byte, 1000))
		for hub.Send(context.Background(), back) == nil {
			select {
			case <-stop:
				return
			default:
			}
		}
	})
	defer senders.Wait()
	defer close(stop)
	for deadline := time.Now().Add(10 * time.Second); received.Load() < 1000 || full.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("received %d packets, %d did not fit into the queue", received.Load(), full.Load())
		}
	}

	if running := len(networkGoroutines()) - others; running < 6 {
		t.Fatalf("only %d goroutines of the network found", running)
	}
	began := time.Now()
	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("Close took %v", time.Since(began).Round(time.Millisecond))
	after := received.Load()
	// The ones that send call Send all the time.
	var left []string
	for _, g := range networkGoroutines() {
		if !strings.Contains(g, "TestCloseUnderTraffic") {
			left = append(left, g)
		}
	}
	if len(left) != others {
		t.Errorf("%d goroutines are left, want the hub's %d:\n%s", len(left), others, strings.Join(left, "\n\n"))
	}
	if n.Send(udpPacket("10.144.25.2:1", "10.144.25.1:9", nil)) {
		t.Error("Send after Close = true")
	}
	time.Sleep(100 * time.Millisecond)
	if got := received.Load(); got != after {
		t.Errorf("%d packets received after Close", got-after)
	}
}

// Close waits for the Receiver, and so does another Close meanwhile.
func TestCloseWaitsForReceiver(t *testing.T) {
	t.Parallel()
	hub := node(t, "hub", "10.144.26.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	inside, proceed := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	var done atomic.Bool
	n := newReceiving(t, config(t, "10.144.26.2/24", "me", hub.URL()), func([][]byte, int) {
		close(inside) // panics if there is another call
		<-proceed
		done.Store(true)
	})
	t.Cleanup(release) // before the network's own Close
	start(t, n)
	waitFor(t, n, "the hub", isConnected(1))
	for range 2 {
		if err := hub.Send(t.Context(), udpPacket("10.144.26.1:9", "10.144.26.2:40000", nil)); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-inside:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing arrived")
	}

	returned := make(chan string, 2)
	closeIt := func(which string) {
		n.Close()
		if !done.Load() {
			t.Errorf("the %s Close returned while the receiver was running", which)
		}
		returned <- which
	}
	go closeIt("first")
	waitState(t, n, network.Stopped)
	go closeIt("second")
	select {
	case which := <-returned:
		t.Fatalf("the %s Close did not wait", which)
	case <-time.After(300 * time.Millisecond):
	}
	release()
	for range 2 {
		select {
		case <-returned:
		case <-time.After(10 * time.Second):
			t.Fatal("Close did not return")
		}
	}
}

// In Stopped, Send takes nothing, even while Close has yet to end the
// goroutine that watches the instance.
func TestCloseStopsSend(t *testing.T) {
	t.Parallel()
	hub := node(t, "hub", "10.144.29.1/24", easytiertest.Config{Listen: easytiertest.AnyPort})
	var hold atomic.Bool
	held, proceed := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	log := slog.New(&onLog{Handler: slog.DiscardHandler, f: func(msg string) {
		if msg == "EasyTier event" && hold.CompareAndSwap(true, false) {
			close(held)
			<-proceed
		}
	}})
	n, err := easytier.New(config(t, "10.144.29.2/24", "me", hub.URL()), easytier.Options{Host: host, Logger: log, NoSTUN: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { n.Close() })
	t.Cleanup(release)
	start(t, n)
	waitFor(t, n, "the hub", isConnected(1))
	pkt := udpPacket("10.144.29.2:1", "10.144.29.1:9", nil)
	if !n.Send(pkt) {
		t.Fatal("Send = false")
	}

	hold.Store(true)
	hub.Close() // which is an event
	select {
	case <-held:
	case <-time.After(10 * time.Second):
		t.Fatal("no event")
	}
	closed := make(chan struct{})
	go func() {
		n.Close()
		close(closed)
	}()
	waitState(t, n, network.Stopped)
	if n.Send(pkt) {
		t.Error("Send = true in Stopped")
	}
	select {
	case <-closed:
		t.Error("Close did not wait")
	default:
	}
	release()
	<-closed
}

// BenchmarkThroughput sends 1280-byte packets from a network to a node over
// the loopback interface, as fast as Send takes them, for one connection and
// for four that go through different goroutines. Both ends encrypt and decrypt
// in this process, each in an easytier-go Host of its own.
func BenchmarkThroughput(b *testing.B) {
	for _, conns := range []int{1, 4} {
		b.Run(fmt.Sprintf("%dconn", conns), func(b *testing.B) {
			cfg := easytier.Config{Name: "net", NetworkName: "polynet-bench", NetworkSecret: secret, Hostname: "me"}
			hub := easytiertest.Start(b, easytiertest.Config{
				NetworkName: cfg.NetworkName, NetworkSecret: secret, Hostname: "hub",
				IPv4: netip.MustParsePrefix("10.144.27.1/24"), Listen: easytiertest.AnyPort,
			})
			cfg.IPv4, cfg.Peers = netip.MustParsePrefix("10.144.27.2/24"), []string{hub.URL()}
			n := newReceiving(b, cfg, nil)
			if err := n.Start(b.Context()); err != nil {
				b.Fatal(err)
			}
			for !isConnected(1)(n.Status()) {
				time.Sleep(10 * time.Millisecond)
			}
			var pkts [][]byte
			lanes := make(map[int]bool)
			for port := 40000; len(pkts) < conns; port++ {
				pkt := udpPacket(fmt.Sprintf("10.144.27.2:%d", port), "10.144.27.1:9", make([]byte, 1252))
				if lane := easytier.LaneOf(pkt); !lanes[lane] {
					lanes[lane] = true
					pkts = append(pkts, pkt)
				}
			}
			var got, last atomic.Int64 // packets, and when the last one came
			go func() {
				for range hub.Packets() {
					got.Add(1)
					last.Store(time.Now().UnixNano())
				}
			}()

			b.SetBytes(1280)
			b.ReportAllocs()
			began := time.Now()
			i := 0
			for b.Loop() {
				for !n.Send(pkts[i%conns]) {
					time.Sleep(20 * time.Microsecond)
				}
				i++
			}
			for before := int64(-1); before != got.Load(); { // let the queues drain
				before = got.Load()
				time.Sleep(100 * time.Millisecond)
			}
			took := time.Duration(last.Load() - began.UnixNano())
			b.ReportMetric(float64(got.Load())*1280*8/took.Seconds()/1e6, "Mbit/s")
			b.ReportMetric(100*(1-float64(got.Load())/float64(i)), "%lost")
		})
	}
}
