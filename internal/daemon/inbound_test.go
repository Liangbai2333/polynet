package daemon

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun/netstack"
	"tailscale.com/net/packet"
	"tailscale.com/tailcfg"
	"tailscale.com/types/ipproto"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// The tests in this file run the whole daemon with real networks and a local
// TUN in memory, and let the networks' devices connect to this one. This
// device and the ones in EasyTier networks have a network stack in the test,
// on which their programs run; the ones in tailnets have tsnet's.

const (
	servicePort = 22 // of this device's programs, over TCP and UDP
	guestPort   = 80 // of the devices' programs, over TCP and UDP
)

// host is this device: the programs behind the TUN.
type host struct {
	*output
	stack *netstack.Net
}

// newHost starts to run this device's programs. A service answers on
// servicePort, over TCP and UDP.
func newHost(t *testing.T, dev *fakeTUN) *host {
	t.Helper()
	stack, deliver := easytiertest.NewStack(t, localIP, func(pkt []byte) { dev.Inject(context.Background(), pkt) })
	h := &host{deliverOutput(t, dev, deliver), stack}
	at := netip.AddrPortFrom(localIP, servicePort)
	l, err := stack.ListenTCPAddrPort(at)
	if err != nil {
		t.Fatal(err)
	}
	u, err := stack.ListenUDPAddrPort(at)
	if err != nil {
		t.Fatal(err)
	}
	serve(t, l, u)
	return h
}

// serve answers every message on l and u with the message and where it came
// from.
func serve(t *testing.T, l net.Listener, u net.PacketConn) {
	t.Cleanup(func() { l.Close(); u.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				buf := make([]byte, 1000)
				for {
					n, err := conn.Read(buf)
					if err != nil {
						return
					}
					fmt.Fprintf(conn, "%s from %v", buf[:n], conn.RemoteAddr())
				}
			}()
		}
	}()
	go func() {
		buf := make([]byte, 1000)
		for {
			n, from, err := u.ReadFrom(buf)
			if err != nil {
				return
			}
			u.WriteTo(fmt.Appendf(nil, "%s from %v", buf[:n], from), from)
		}
	}()
}

// line is a connection between this device and another one, to a service like
// serve's.
type line struct {
	what string
	conn net.Conn
	from netip.AddrPort // who the service sees at the other end
}

var messages atomic.Uint64

// talk sends a message and checks the answer. Over UDP it tries again, since
// messages can get lost.
func (l *line) talk() error {
	msg := fmt.Sprintf("message %d", messages.Add(1))
	tries, wait := 1, 20*time.Second
	if strings.HasPrefix(l.what, "UDP") {
		tries, wait = 20, time.Second
	}
	buf := make([]byte, 1000)
	for range tries {
		if _, err := l.conn.Write([]byte(msg)); err != nil {
			return fmt.Errorf("%s: %w", l.what, err)
		}
		l.conn.SetReadDeadline(time.Now().Add(wait))
		for {
			n, err := l.conn.Read(buf)
			if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
				break
			}
			if err != nil {
				return fmt.Errorf("%s: %w", l.what, err)
			}
			got, from, _ := strings.Cut(string(buf[:n]), " from ")
			if got != msg {
				continue // the second answer to an earlier message
			}
			if from != l.from.String() {
				return fmt.Errorf("%s comes from %s, want %v", l.what, from, l.from)
			}
			return nil
		}
	}
	return fmt.Errorf("%s: no answer", l.what)
}

// together calls do for all items at the same time and reports the errors.
func together[T any](t *testing.T, when string, items []T, do func(T) error) {
	t.Helper()
	errs := make([]error, len(items))
	var wg sync.WaitGroup
	for i, item := range items {
		wg.Go(func() { errs[i] = do(item) })
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Errorf("%s: %v", when, err)
		}
	}
}

// guest is a device in a network that wants to connect to this one.
type guest struct {
	network, name string
	addr          netip.Addr // in the network
	self          netip.Addr // this device in the network
	local         netip.Addr // the guest on this device

	dial      func(ctx context.Context, network, address string) (net.Conn, error)
	listenTCP func(port uint16) (net.Listener, error)
	listenUDP func(port uint16) (net.PacketConn, error)
	ping      func(ctx context.Context, to netip.Addr) error
	send      func(pkt []byte) error // as it is
}

func (p *echoPeer) guest(t *testing.T) *guest {
	t.Helper()
	lc, err := p.Server.LocalClient()
	if err != nil {
		t.Fatal(err)
	}
	return &guest{
		network: p.network, name: p.network + "-peer", addr: p.addr,
		dial: p.Server.Dial,
		listenTCP: func(port uint16) (net.Listener, error) {
			return p.Server.Listen("tcp", netip.AddrPortFrom(p.addr, port).String())
		},
		listenUDP: func(port uint16) (net.PacketConn, error) {
			return p.Server.ListenPacket("udp", netip.AddrPortFrom(p.addr, port).String())
		},
		ping: func(ctx context.Context, to netip.Addr) error {
			r, err := lc.Ping(ctx, to, tailcfg.PingICMP)
			if err == nil && r.Err != "" {
				err = errors.New(r.Err)
			}
			return err
		},
		send: p.Send,
	}
}

// guest makes d a device with a network stack. It keeps answering pings and
// port 7 itself. addr is its address.
func (d *etDevice) guest(t *testing.T, name string, addr netip.Addr) *guest {
	t.Helper()
	stack := d.Stack(t)
	return &guest{
		network: d.network, name: name, addr: addr,
		dial: stack.DialContext,
		listenTCP: func(port uint16) (net.Listener, error) {
			return stack.ListenTCPAddrPort(netip.AddrPortFrom(addr, port))
		},
		listenUDP: func(port uint16) (net.PacketConn, error) {
			return stack.ListenUDPAddrPort(netip.AddrPortFrom(addr, port))
		},
		ping: d.Ping,
		send: func(pkt []byte) error { return d.Send(context.Background(), pkt) },
	}
}

// nextID returns a new source port or sequence number, by which a test finds
// a packet again. It is below the ports that network stacks choose.
func nextID() uint16 { return uint16(3000 + lastID.Add(1)%7000) }

var lastID atomic.Uint32

// kinds are the ways to start talking to a device.
var kinds = []string{"SYN", "UDP", "ping"}

// knock returns a packet of the kind to the service at to, with the ID id.
func (g *guest) knock(kind string, to netip.AddrPort, id uint16) []byte {
	from := netip.AddrPortFrom(g.addr, id)
	switch kind {
	case "SYN":
		return tcpSegment(from, to, 100, 0, packet.TCPSyn, "")
	case "UDP":
		return udpPacket(from, to, "let me in")
	default:
		return echoRequest(g.addr, to.Addr(), id)
	}
}

// find returns the packet with the ID that came out of the TUN, or nil.
func (o *output) find(id uint16) *packet.Parsed {
	ps := o.packets()
	i := slices.IndexFunc(ps, func(p *packet.Parsed) bool {
		if p.IPProto == ipproto.ICMPv4 {
			// tsnet's own pings have any sequence number, but not the
			// identifier from echoRequest.
			b := p.Buffer()
			return p.IsEchoRequest() && string(b[24:26]) == "id" && binary.BigEndian.Uint16(b[26:]) == id
		}
		return p.Src.Port() == id
	})
	if i < 0 {
		return nil
	}
	return ps[i]
}

func (o *output) arrived(id uint16) bool { return o.find(id) != nil }

// service is where the guest finds the service on this device.
func (g *guest) service() netip.AddrPort { return netip.AddrPortFrom(g.self, servicePort) }

// checkRefused checks that packets of every kind from g to this device are
// dropped because inbound connections are off. It returns their IDs.
func checkRefused(t *testing.T, c rpc.PolynetServiceClient, h *host, g *guest, when string) (ids []uint16) {
	t.Helper()
	dropped := func() uint64 { return find(status(t, c), g.network).Packets.Dropped["inbound"] }
	for _, kind := range kinds {
		before := dropped()
		for deadline := time.Now().Add(20 * time.Second); dropped() == before; {
			if time.Now().After(deadline) {
				t.Fatalf("%s: a %s from %s was not dropped", when, kind, g.network)
			}
			id := nextID()
			ids = append(ids, id)
			if err := g.send(g.knock(kind, g.service(), id)); err != nil {
				t.Fatal(err)
			}
			for end := time.Now().Add(500 * time.Millisecond); dropped() == before && time.Now().Before(end); {
				time.Sleep(time.Millisecond)
			}
		}
	}
	h.checkAbsent(t, ids, when+": from "+g.network)
	return ids
}

func (o *output) checkAbsent(t *testing.T, ids []uint16, what string) {
	t.Helper()
	for _, id := range ids {
		if p := o.find(id); p != nil {
			t.Errorf("%s: packet %d reached this device: %v % x", what, id, p, p.Buffer())
		}
	}
}

// connect opens a TCP connection from g to the service on this device, and
// one over UDP from port, and uses them. The service sees g at its address on
// this device. g also pings this device.
func (g *guest) connect(t *testing.T, port uint16) ([]*line, error) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	conn, err := g.dial(ctx, "tcp", g.service().String())
	if err != nil {
		return nil, fmt.Errorf("%s connecting to this device: %w", g.network, err)
	}
	t.Cleanup(func() { conn.Close() })
	u, err := g.listenUDP(port)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { u.Close() })
	lines := []*line{
		{"TCP from " + g.network, conn, netip.AddrPortFrom(g.local, portOf(conn.LocalAddr()))},
		{"UDP from " + g.network, udpTo{u, net.UDPAddrFromAddrPort(g.service())}, netip.AddrPortFrom(g.local, port)},
	}
	for _, l := range lines {
		if err := l.talk(); err != nil {
			return nil, err
		}
	}
	for range 20 {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		err = g.ping(ctx, g.self)
		cancel()
		if err == nil {
			return lines, nil
		}
	}
	return nil, fmt.Errorf("%s pinging this device: %w", g.network, err)
}

func portOf(a net.Addr) uint16 { return netip.MustParseAddrPort(a.String()).Port() }

// udpTo is a socket as a connection to one address.
type udpTo struct {
	net.PacketConn
	to net.Addr
}

func (u udpTo) Read(b []byte) (int, error) {
	n, _, err := u.ReadFrom(b)
	return n, err
}
func (u udpTo) Write(b []byte) (int, error) { return u.WriteTo(b, u.to) }
func (u udpTo) RemoteAddr() net.Addr        { return u.to }

// waitGuests waits until all guests are there and, when several have the same
// address, all but one have another one on this device. It fills in where they
// are, and checks that a program that asks for their names gets the same.
func waitGuests(t *testing.T, c rpc.PolynetServiceClient, guests ...*guest) {
	t.Helper()
	waitFor(t, c, "all devices", func(s *pb.Status) bool {
		seen := make(map[string]bool)
		for _, g := range guests {
			if !hasPeer(s, g.network, g.name) || state(s, g.network) != pb.NetworkState_NETWORK_STATE_CONNECTED {
				return false
			}
			for _, p := range find(s, g.network).Peers {
				if p.Name == g.name && len(p.LocalAddrs) == 1 && !seen[p.LocalAddrs[0]] {
					seen[p.LocalAddrs[0]] = true
					g.local = netip.MustParseAddr(p.LocalAddrs[0])
				}
			}
			g.self = netip.MustParseAddr(find(s, g.network).Self.Addrs[0])
		}
		return len(seen) == len(guests)
	})
	for _, g := range guests {
		name := g.name + "." + g.network
		var res *pb.ResolveResponse
		var err error
		// The daemon knows the names a moment after the status shows the device.
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if res, err = c.Resolve(t.Context(), &pb.ResolveRequest{Query: name}); err == nil && len(res.Destinations) > 0 {
				break
			}
		}
		if err != nil || len(res.Destinations) == 0 {
			t.Fatalf("resolving %s: %v, %v", name, res, err)
		}
		if d := res.Destinations[0]; d.LocalAddress != g.local.String() || d.Address != g.addr.String() {
			t.Fatalf("%s is %v, want %v on this device and %v in the network", name, d, g.local, g.addr)
		}
	}
}

// watchStates follows the status, from when it returns until the test calls the
// function that it returns, which gives every state that a network had, sorted
// by network.
func watchStates(t *testing.T, c rpc.PolynetServiceClient) (stop func() map[string][]pb.NetworkState) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := c.WatchStatus(ctx, &pb.WatchStatusRequest{})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	states := make(map[string][]pb.NetworkState)
	first, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { cancel(); <-done })
	go func() {
		defer close(done)
		defer stream.Close()
		for i := 0; ; i++ {
			res, err := stream.Receive()
			if err != nil {
				if ctx.Err() == nil {
					t.Errorf("the status stream ended: %v", err)
				}
				return
			}
			if i == 0 {
				close(first)
			}
			for _, n := range res.Status.Networks {
				if !slices.Contains(states[n.Name], n.State) {
					states[n.Name] = append(states[n.Name], n.State)
				}
			}
		}
	}()
	select {
	case <-first:
	case <-done:
		t.FailNow()
	case <-time.After(20 * time.Second):
		t.Fatal("no status in the stream")
	}
	return func() map[string][]pb.NetworkState {
		cancel()
		<-done
		return states
	}
}

// inbound adds the setting to a network's part of the configuration file.
func inbound(config string) string { return strings.TrimSuffix(config, "}") + `, "inbound": true}` }

// TestInbound switches the inbound connections of two tailnets and two
// EasyTier networks. The tailnets' peers have the same address, and so do the
// EasyTier networks' devices.
func TestInbound(t *testing.T) {
	t.Parallel()
	homePeer, corpPeer := startEchoPeer(t, "home"), startEchoPeer(t, "corp")
	labNAS := startDevice(t, "lab", "nas", atNAS, easytiertest.AnyPort)
	atticNAS := startDevice(t, "attic", "nas", atNAS, easytiertest.AnyPort)
	home, corp := homePeer.guest(t), corpPeer.guest(t)
	lab, attic := labNAS.guest(t, "nas", nasAddr), atticNAS.guest(t, "nas", nasAddr)
	guests := []*guest{home, corp, lab, attic}
	if home.addr != corp.addr {
		t.Fatalf("the tailnets' peers have different addresses, %v and %v", home.addr, corp.addr)
	}

	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(homePeer.config(), etConfig("lab", labNAS.URL(), atSelf), corpPeer.config(), etConfig("attic", atticNAS.URL(), atSelf)))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	h := newHost(t, dev)
	c := d.client()
	waitGuests(t, c, guests...)
	stopWatching := watchStates(t, c)

	// lines are all connections that stay open. They start with those of this
	// device's own programs.
	var lines []*line
	for i, g := range guests {
		lines = append(lines, h.connect(t, g, uint16(2000+i))...)
	}

	open := make(map[*guest]bool)
	var refused []uint16
	port := uint16(1000)
	// check checks the lines, and what the guests can do now, all at the same
	// time and from the same port. It returns the new connections.
	check := func(when string) (connected []*line) {
		t.Helper()
		together(t, when, lines, (*line).talk)
		var in []*guest
		for _, g := range guests {
			if open[g] {
				in = append(in, g)
			} else {
				refused = append(refused, checkRefused(t, c, h, g, when)...)
			}
		}
		port++
		var mu sync.Mutex
		together(t, when, in, func(g *guest) error {
			ls, err := g.connect(t, port)
			mu.Lock()
			defer mu.Unlock()
			connected = append(connected, ls...)
			return err
		})
		// While they are all open.
		together(t, when, connected, (*line).talk)
		return connected
	}
	set := func(g *guest, on bool) {
		t.Helper()
		before := find(status(t, c), g.network).Packets
		if _, err := c.SetInbound(t.Context(), &pb.SetInboundRequest{Name: g.network, Inbound: on}); err != nil {
			t.Fatal(err)
		}
		open[g] = on
		s := status(t, c)
		if tr := find(s, g.network).Packets; tr.Sent < before.Sent || tr.Received < before.Received || tr.Dropped["inbound"] < before.Dropped["inbound"] || before.Sent == 0 {
			t.Errorf("%s switched to %v: its traffic was %v and is %v", g.network, on, before, tr)
		}
		for _, g := range guests {
			if got := find(s, g.network).Inbound; got != open[g] {
				t.Errorf("the status shows inbound = %v for %s, want %v", got, g.network, open[g])
			}
		}
	}

	check("before any switch")
	for _, g := range []*guest{corp, lab, home, attic} {
		set(g, true)
		ls := check(g.network + " on")
		if len(ls) == 2*len(guests) {
			lines = append(lines, ls...) // they outlive the switches back
		}
	}
	if want := 4 * len(guests); len(lines) != want {
		t.Fatalf("%d connections, want %d", len(lines), want)
	}
	for _, g := range []*guest{lab, home, attic, corp} {
		// New connections keep coming while it is switched off.
		k := startKnocking(t, h, g)
		set(g, false)
		refused = append(refused, k.stop(t, c)...)
		check(g.network + " off")
	}
	set(home, true)
	check("home on again")

	states := stopWatching()
	if len(states) != len(guests) {
		t.Errorf("states of %d networks, want %d: %v", len(states), len(guests), states)
	}
	for _, g := range guests {
		if s := states[g.network]; !slices.Equal(s, []pb.NetworkState{pb.NetworkState_NETWORK_STATE_CONNECTED}) {
			t.Errorf("%s was %v", g.network, s)
		}
	}
	// What was refused did not come late, and what came is from a device's
	// address here to this device's.
	h.checkAbsent(t, refused, "at the end")
	for _, p := range h.packets() {
		if p.Dst.Addr() != localIP || !slices.ContainsFunc(guests, func(g *guest) bool { return g.local == p.Src.Addr() }) {
			t.Errorf("this device got %v", p)
		}
	}
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
}

// connect opens a TCP connection from this device to a new service on g, and
// one over UDP from port.
func (h *host) connect(t *testing.T, g *guest, port uint16) []*line {
	t.Helper()
	l, err := g.listenTCP(guestPort)
	if err != nil {
		t.Fatal(err)
	}
	u, err := g.listenUDP(guestPort)
	if err != nil {
		t.Fatal(err)
	}
	serve(t, l, u)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	to := netip.AddrPortFrom(g.local, guestPort)
	conn, err := h.stack.DialContextTCPAddrPort(ctx, to)
	if err != nil {
		t.Fatalf("connecting to %s: %v", g.network, err)
	}
	uc, err := h.stack.DialUDPAddrPort(netip.AddrPortFrom(localIP, port), to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(); uc.Close() })
	return []*line{
		{"TCP to " + g.network, conn, netip.AddrPortFrom(g.self, portOf(conn.LocalAddr()))},
		{"UDP to " + g.network, uc, netip.AddrPortFrom(g.self, port)},
	}
}

// knocking is a guest that sends a SYN to this device every millisecond.
type knocking struct {
	h      *host
	g      *guest
	cancel context.CancelFunc
	done   chan struct{}

	mu  sync.Mutex
	ids []uint16
}

// startKnocking returns once SYNs arrive.
func startKnocking(t *testing.T, h *host, g *guest) *knocking {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	k := &knocking{h: h, g: g, cancel: cancel, done: make(chan struct{})}
	t.Cleanup(cancel)
	go func() {
		defer close(k.done)
		for ctx.Err() == nil {
			id := nextID()
			k.mu.Lock()
			k.ids = append(k.ids, id)
			k.mu.Unlock()
			g.send(g.knock("SYN", g.service(), id))
			time.Sleep(time.Millisecond)
		}
	}()
	for deadline := time.Now().Add(20 * time.Second); !slices.ContainsFunc(k.sent(), h.arrived); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no SYN from %s arrived", g.network)
		}
	}
	return k
}

func (k *knocking) sent() []uint16 {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.ids)
}

// stop is called right after the switch. It checks that nothing arrives that
// was sent since, and returns that.
func (k *knocking) stop(t *testing.T, c rpc.PolynetServiceClient) (late []uint16) {
	t.Helper()
	before := len(k.sent())
	dropped := find(status(t, c), k.g.network).Packets.Dropped["inbound"]
	waitFor(t, c, "SYNs from "+k.g.network+" dropped", func(s *pb.Status) bool {
		return find(s, k.g.network).Packets.Dropped["inbound"] >= dropped+20
	})
	k.cancel()
	<-k.done
	late = k.sent()[before:]
	k.h.checkAbsent(t, late, "after switching "+k.g.network+" off")
	return late
}

// TestInboundAccessRules checks that the tailnet's access rules still hold
// when inbound connections are on.
func TestInboundAccessRules(t *testing.T) {
	t.Parallel()
	peer := startEchoPeer(t, "home")
	g := peer.guest(t)
	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(inbound(peer.config())))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	h := newHost(t, dev)
	c := d.client()
	waitGuests(t, c, g)
	if _, err := g.connect(t, 1000); err != nil {
		t.Fatalf("without rules: %v", err)
	}

	const other = servicePort + 1
	at := func(port uint16) netip.AddrPort { return netip.AddrPortFrom(g.self, port) }
	// arrive sends a ping, and TCP and UDP to every port, and returns those that
	// arrive. The SYN to last must be allowed. It is the last packet, and they
	// stay in order.
	arrive := func(last uint16) (got []string) {
		t.Helper()
		ids := make(map[string]uint16)
		var sent []string
		send := func(kind string, port uint16) uint16 {
			what := kind
			if kind != "ping" {
				what = fmt.Sprintf("%s to %d", kind, port)
			}
			ids[what] = nextID()
			sent = append(sent, what)
			if err := g.send(g.knock(kind, at(port), ids[what])); err != nil {
				t.Fatal(err)
			}
			return ids[what]
		}
		send("ping", 0)
		send("UDP", servicePort)
		send("UDP", other)
		send("SYN", servicePort+other-last)
		id := send("SYN", last)
		for deadline := time.Now().Add(time.Second); !h.arrived(id) && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		for _, what := range sent {
			if h.arrived(ids[what]) {
				got = append(got, what)
			}
		}
		return got
	}
	// Tailscale lets a device ping another one if it may reach any port there.
	allowed := func(port uint16) []string { return []string{"ping", fmt.Sprintf("SYN to %d", port)} }
	for _, port := range []uint16{servicePort, other, servicePort} {
		peer.control.SetAccess(t, "polynet", tailscaletest.AllowTCP(port))
		want := allowed(port)
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			got := arrive(port)
			if slices.Equal(got, want) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("the tailnet's rules do not take effect: %q arrive, want %q", got, want)
			}
		}
		for range 5 {
			if got := arrive(port); !slices.Equal(got, want) {
				t.Errorf("with TCP port %d allowed, %q arrive", port, got)
			}
		}
	}
	dial := func(when string) *line {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		conn, err := g.dial(ctx, "tcp", g.service().String())
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		t.Cleanup(func() { conn.Close() })
		return &line{"TCP from " + g.network, conn, netip.AddrPortFrom(g.local, portOf(conn.LocalAddr()))}
	}
	lines := append(h.connect(t, g, 2000), dial("with the port allowed"))
	together(t, "with rules", lines, (*line).talk)

	// The switch comes on top of the rules.
	for _, on := range []bool{false, true} {
		if _, err := c.SetInbound(t.Context(), &pb.SetInboundRequest{Name: "home", Inbound: on}); err != nil {
			t.Fatal(err)
		}
		if on {
			if got, want := arrive(servicePort), allowed(servicePort); !slices.Equal(got, want) {
				t.Errorf("on again, %q arrive, want %q", got, want)
			}
			lines = append(lines, dial("on again"))
		} else {
			dropped := find(status(t, c), "home").Packets.Dropped["inbound"]
			if got := arrive(servicePort); len(got) != 0 {
				t.Errorf("switched off, %q arrive", got)
			}
			waitFor(t, c, "what the rules allow dropped", func(s *pb.Status) bool {
				return find(s, "home").Packets.Dropped["inbound"] == dropped+2
			})
		}
		together(t, fmt.Sprintf("with rules, switched to %v", on), lines, (*line).talk)
	}
}

// TestInboundOnlyToThisDevice checks that with inbound connections on, packets
// for any other address than this device's in the network do not arrive.
func TestInboundOnlyToThisDevice(t *testing.T) {
	t.Parallel()
	peer := startEchoPeer(t, "home")
	nas := easytiertest.Start(t, easytiertest.Config{
		NetworkName: "lab", NetworkSecret: etSecret, Hostname: "nas", IPv4: netip.MustParsePrefix(atNAS),
		Listen: easytiertest.AnyPort, ExitNodes: []netip.Addr{etSelf}, // gets what has no other place to go
	})
	home, lab := peer.guest(t), (&etDevice{nas, "lab", "lab/nas"}).guest(t, "nas", nasAddr)

	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(inbound(peer.config()), inbound(etConfig("lab", nas.URL(), atSelf))))
	dev := newFakeTUN()
	dev.lan = []netip.Prefix{netip.MustParsePrefix("10.20.40.0/24")}
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	h := newHost(t, dev)
	c := d.client()
	waitGuests(t, c, home, lab)

	inLAN, fakeIP := netip.MustParseAddr("10.20.40.5"), netip.MustParseAddr("198.19.0.2")
	for _, tt := range []struct {
		g  *guest
		to []netip.Addr
	}{
		{home, []netip.Addr{localIP, fakeIP, inLAN, lab.self, lab.addr}},
		{lab, []netip.Addr{localIP, fakeIP, inLAN, home.self, home.addr, netip.MustParseAddr("10.144.144.255"), netip.MustParseAddr("224.0.0.1")}},
	} {
		if _, err := tt.g.connect(t, 1000); err != nil {
			t.Fatal(err)
		}
		if tt.g == home {
			var routes []netip.Prefix
			for _, to := range tt.to {
				routes = append(routes, netip.PrefixFrom(to, 32))
			}
			peer.SendTo(t, "polynet", routes...)
		}
		dropped := func() uint64 { return find(status(t, c), tt.g.network).Packets.Dropped["bad_destination"] }
		for _, to := range tt.to {
			before := dropped()
			var ids []uint16
			for _, kind := range kinds {
				id := nextID()
				ids = append(ids, id)
				if err := tt.g.send(tt.g.knock(kind, netip.AddrPortFrom(to, servicePort), id)); err != nil {
					t.Fatal(err)
				}
			}
			// This one is after them.
			last := nextID()
			if err := tt.g.send(tt.g.knock("SYN", tt.g.service(), last)); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(10 * time.Second); !h.arrived(last); time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("a SYN from %s to this device did not arrive", tt.g.network)
				}
			}
			h.checkAbsent(t, ids, fmt.Sprintf("from %s to %v", tt.g.network, to))
			// tsnet drops what is not for this device itself.
			if n := dropped() - before; tt.g == lab && n != 3 {
				t.Errorf("%d packets from lab to %v were dropped for their destination, want 3", n, to)
			}
		}
	}
	for _, p := range h.packets() {
		if p.Dst.Addr() != localIP {
			t.Errorf("this device got %v", p)
		}
	}
}

// TestEasyTierSubnets checks which ranges of the devices in an EasyTier
// network are used: without a setting only private ones, with publicRoutes
// also those in it, and with acceptRoutes off none.
func TestEasyTierSubnets(t *testing.T) {
	t.Parallel()
	const private, public, closed = "10.20.30.0/24", "203.0.113.0/24", "10.20.50.0/24"
	labNAS := startDevice(t, "lab", "nas", atNAS, easytiertest.AnyPort, private, public)
	shedNAS := startDevice(t, "shed", "nas", atNAS, easytiertest.AnyPort, closed)
	lab, shed := labNAS.guest(t, "nas", nasAddr), shedNAS.guest(t, "nas", nasAddr)

	paths := testPaths(t)
	setting := func(config, setting string) string {
		return inbound(strings.Replace(config, `"hostname"`, setting+`, "hostname"`, 1))
	}
	shedConfig := setting(etConfig("shed", shedNAS.URL(), atSelf), `"acceptRoutes": false`)
	writeFirstConfig(t, paths, configOf(inbound(etConfig("lab", labNAS.URL(), atSelf)), shedConfig))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	h := newHost(t, dev)
	c := d.client()

	// check checks which subnets are used, in both directions.
	port := uint16(2000)
	check := func(when string, used, refused []string) {
		t.Helper()
		waitGuests(t, c, lab, shed)
		s := waitFor(t, c, when+": the subnets", func(s *pb.Status) bool {
			return slices.Equal(find(s, "lab").Peers[0].Routes, used)
		})
		if got := find(s, "lab").Peers[0].RefusedRoutes; !slices.Equal(got, refused) {
			t.Errorf("%s: %q are refused, want %q", when, got, refused)
		}
		if p := find(s, "shed").Peers[0]; len(p.Routes)+len(p.RefusedRoutes) != 0 {
			t.Errorf("%s: shed's device has the subnets %q and %q", when, p.Routes, p.RefusedRoutes)
		}
		dev.waitRoutes(t, append(slices.Clone(used), etPrefix)...)
		for _, sub := range []struct {
			g     *guest
			d     *etDevice
			cidr  string
			alive bool
		}{
			{lab, labNAS, private, slices.Contains(used, private)},
			{lab, labNAS, public, slices.Contains(used, public)},
			{shed, shedNAS, closed, false},
		} {
			// A device in the subnet, behind g.
			inside := *sub.g
			inside.addr = netip.MustParsePrefix(sub.cidr).Addr().Next()
			traffic := func() *pb.Packets { return find(status(t, c), sub.g.network).Packets }
			before := traffic().Dropped["bad_source"]
			var ids []uint16
			for _, kind := range kinds {
				id := nextID()
				ids = append(ids, id)
				if err := inside.send(inside.knock(kind, inside.service(), id)); err != nil {
					t.Fatal(err)
				}
			}
			last := nextID()
			if err := sub.g.send(sub.g.knock("SYN", sub.g.service(), last)); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(10 * time.Second); !h.arrived(last); time.Sleep(time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatalf("%s: a SYN from %s to this device did not arrive", when, sub.g.network)
				}
			}
			for _, id := range ids {
				if got := h.arrived(id); got != sub.alive {
					t.Errorf("%s: a packet from %s arrived: %v, want %v", when, sub.cidr, got, sub.alive)
				}
			}
			if n := traffic().Dropped["bad_source"] - before; !sub.alive && n != 3 {
				t.Errorf("%s: %d packets from %s were dropped for their source, want 3", when, n, sub.cidr)
			}

			// The other way round.
			port++
			to := netip.AddrPortFrom(inside.addr, easytiertest.EchoPort)
			conn, err := h.stack.DialUDPAddrPort(netip.AddrPortFrom(localIP, port), to)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if !sub.alive {
				noRoute := status(t, c).Forwarding.Dropped["no_route"]
				if _, err := conn.Write([]byte("hello")); err != nil {
					t.Fatal(err)
				}
				waitFor(t, c, when+": no route to "+sub.cidr, func(s *pb.Status) bool {
					return s.Forwarding.Dropped["no_route"] == noRoute+1
				})
				continue
			}
			want := easytiertest.Reply(sub.d.name, to, netip.AddrPortFrom(sub.g.self, port), "hello")
			got := make([]byte, 1000)
			n := 0
			for range 20 {
				if _, err := conn.Write([]byte("hello")); err != nil {
					t.Fatal(err)
				}
				conn.SetReadDeadline(time.Now().Add(time.Second))
				if n, _ = conn.Read(got); n > 0 {
					break
				}
			}
			if string(got[:n]) != want {
				t.Errorf("%s: %s answers %q, want %q", when, sub.cidr, got[:n], want)
			}
		}
	}
	check("without settings", []string{private}, []string{public})
	writeConfig(t, paths.Config, configOf(setting(etConfig("lab", labNAS.URL(), atSelf), `"publicRoutes": ["`+public+`"]`), shedConfig))
	if _, err := c.Reload(t.Context(), &pb.ReloadRequest{}); err != nil {
		t.Fatal(err)
	}
	check("with publicRoutes", []string{private, public}, nil)
}
