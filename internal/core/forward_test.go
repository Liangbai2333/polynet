package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/nat/nattest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/networktest"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/router"
)

// fakeTUN is a local TUN in memory. Instead of changing the system's routes
// and DNS settings, it records the calls.
type fakeTUN struct {
	*nattest.Device
	events  chan tun.Event // unbuffered, so that a missing reader shows
	signals chan struct{}  // capacity 1; see signal

	mu        sync.Mutex
	syncs     []syncCall
	calls     []call
	onSync    func(want []netip.Prefix) ([]problem.Problem, error)
	onClose   func()
	onReadEnd func() // called before Read returns an error
	readErr   error  // returned by the next Read that returns

	lan       []netip.Prefix
	lanErr    error
	noRoute   bool // no physical interface has a default route
	routeErr  error
	onSyncDNS func(domains []string) (taken []string, err error)
	onFlush   func() error
	listenErr error
	inbound   []bool // the calls of SetInbound
	onInbound func(open bool) error
	dnsAddr   netip.AddrPort // where ListenDNS listens
	sockets   *fakeSockets   // the last that ListenDNS returned
	slept     bool           // until the next Slept
}

type syncCall struct {
	at   time.Time
	want []netip.Prefix // without the fake IP range, which must be there
}

// call is a call of ListenDNS, SyncDNS or FlushDNS: "listen", "flush", or
// "sync" and the domains.
type call struct {
	at   time.Time
	what string
}

func newFakeTUN() *fakeTUN {
	return &fakeTUN{
		Device: nattest.New(), events: make(chan tun.Event), signals: make(chan struct{}, 1),
		dnsAddr: netip.MustParseAddrPort("127.0.0.1:15353"),
	}
}

func (d *fakeTUN) Interface() string        { return "utun-test" }
func (d *fakeTUN) Events() <-chan tun.Event { return d.events }

func (d *fakeTUN) Read(slab []byte, packets []tun.ReadPacket) (int, error) {
	n, err := d.Device.Read(slab, packets)
	d.mu.Lock()
	if d.readErr != nil {
		n, err = 0, d.readErr
	}
	f := d.onReadEnd
	d.mu.Unlock()
	if err != nil && f != nil {
		f()
	}
	return n, err
}

func (d *fakeTUN) Close() error {
	d.mu.Lock()
	f := d.onClose
	d.mu.Unlock()
	if f != nil {
		f()
	}
	close(d.events) // panics if closed twice
	return d.Device.Close()
}

func (d *fakeTUN) Sync(want []netip.Prefix) ([]problem.Problem, error) {
	others := slices.DeleteFunc(slices.Clone(want), func(p netip.Prefix) bool { return p == testFakeips })
	if len(others) != len(want)-1 {
		panic(fmt.Sprintf("routes without the fake IP range: %v", want))
	}
	d.mu.Lock()
	d.syncs = append(d.syncs, syncCall{time.Now(), others})
	f := d.onSync
	d.mu.Unlock()
	if f != nil {
		return f(want)
	}
	return nil, nil
}

func (d *fakeTUN) SetInbound(open bool) error {
	d.mu.Lock()
	d.inbound = append(d.inbound, open)
	f := d.onInbound
	d.mu.Unlock()
	if f != nil {
		return f(open)
	}
	return nil
}

// takeInbound returns the calls of SetInbound since the last takeInbound.
func (d *fakeTUN) takeInbound() []bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	calls := d.inbound
	d.inbound = nil
	return calls
}

// setSync makes Sync return f's results.
func (d *fakeTUN) setSync(f func(want []netip.Prefix) ([]problem.Problem, error)) {
	d.set(func() { d.onSync = f })
}

// takeSyncs returns the calls to Sync since the last takeSyncs.
func (d *fakeTUN) takeSyncs() []syncCall {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.syncs
	d.syncs = nil
	return s
}

// sendNetwork is a fake network that forwards packets. By itself it is an
// EasyTier network, see sendTailnet.
type sendNetwork struct {
	*networktest.Network
	ipv4    netip.Prefix // of an EasyTier network, from its configuration
	receive network.Receiver
	owns    func(netip.Addr) bool
	sent    chan []byte   // the packets given to Send
	busy    chan struct{} // held while receive runs
	closing atomic.Bool   // Close was called

	resolve func(ctx context.Context, query []byte) ([]byte, error) // QueryDNS of a tailnet; nil gives an error

	onStatus atomic.Pointer[func()] // called once, before the next Status returns
}

func newSendNetwork(fake *networktest.Network, n config.Network, e env) *sendNetwork {
	return &sendNetwork{
		Network: fake, ipv4: easyTierIPv4(n), receive: e.receive, owns: e.owns,
		sent: make(chan []byte, 100), busy: make(chan struct{}, 1),
	}
}

// Status adds what a real EasyTier network knows in every state, even when it
// is closed.
func (n *sendNetwork) Status() network.Status {
	if f := n.onStatus.Swap(nil); f != nil {
		(*f)()
	}
	s := n.Network.Status()
	if n.ipv4.IsValid() {
		s.Prefix = n.ipv4.Masked()
		s.Self.Addrs = []netip.Addr{n.ipv4.Addr()}
	}
	return s
}

// sendTailnet is a fake tailnet that forwards packets.
type sendTailnet struct {
	*sendNetwork
	login *networktest.LoginNetwork
}

var (
	_ network.Authenticator = sendTailnet{}
	_ network.Resolver      = sendTailnet{}
)

func (n sendTailnet) Login(ctx context.Context, key string) error { return n.login.Login(ctx, key) }
func (n sendTailnet) Logout(ctx context.Context) error            { return n.login.Logout(ctx) }

func (n sendTailnet) QueryDNS(ctx context.Context, query []byte) ([]byte, error) {
	if n.resolve == nil {
		return nil, errors.New("no resolver")
	}
	return n.resolve(ctx, query)
}

func (n *sendNetwork) Send(pkt []byte) bool {
	if n.Closed() {
		return false
	}
	select {
	case n.sent <- bytes.Clone(pkt):
		return true
	default:
		return false
	}
}

// deliver passes packets from the network to core, all in one call.
func (n *sendNetwork) deliver(pkts ...[]byte) {
	n.busy <- struct{}{}
	defer func() { <-n.busy }()
	var bufs [][]byte
	for _, pkt := range pkts {
		bufs = append(bufs, append(make([]byte, network.ReceiveHeadroom), pkt...))
	}
	n.receive(bufs, network.ReceiveHeadroom)
}

// Close waits for running calls to receive, as the real networks do.
func (n *sendNetwork) Close() error {
	n.closing.Store(true)
	n.busy <- struct{}{}
	defer func() { <-n.busy }()
	return n.Network.Close()
}

var (
	testLocal   = netip.MustParseAddr("198.19.0.1")
	testFakeips = netip.MustParsePrefix("198.19.0.0/18")
)

// forwarding runs f in a synctest bubble with a harness that forwards
// packets.
func forwarding(t *testing.T, f func(t *testing.T, h *harness, dev *fakeTUN)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		dev := newFakeTUN()
		h := newHarnessWith(t, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
		f(t, h, dev)
	})
}

// settle waits until core has dealt with the latest changes.
func settle() {
	time.Sleep(coalesceDelay)
	synctest.Wait()
}

// sender returns the latest network created with name, or nil if it does not
// forward packets.
func (h *harness) sender(name string) *sendNetwork {
	h.t.Helper()
	n := h.net(name)
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.senders[n]
}

func (h *harness) reload(content string) {
	h.t.Helper()
	h.write(content)
	if err := h.c.Reload(context.Background()); err != nil {
		h.t.Fatal(err)
	}
}

// joined is the status of a connected network with peers.
func joined(self string, peers ...string) network.Status {
	s := network.Status{State: network.Connected}
	if self != "" {
		s.Self.Addrs = []netip.Addr{netip.MustParseAddr(self)}
	}
	for _, p := range peers {
		s.Peers = append(s.Peers, network.Peer{ID: p, Addrs: []netip.Addr{netip.MustParseAddr(p)}, Online: true})
	}
	return s
}

func prefixes(ss ...string) []netip.Prefix {
	var ps []netip.Prefix
	for _, s := range ss {
		ps = append(ps, netip.MustParsePrefix(s))
	}
	return ps
}

// udp returns a UDP packet between two addresses. The ports are the same, so
// that it is also an answer to one in the other direction.
func udp(src, dst string) []byte {
	return udpPorts(netip.AddrPortFrom(netip.MustParseAddr(src), 2000), netip.AddrPortFrom(netip.MustParseAddr(dst), 2000))
}

func udpPorts(src, dst netip.AddrPort) []byte {
	return packet.Generate(packet.UDP4Header{
		IP4Header: packet.IP4Header{IPProto: ipproto.UDP, Src: src.Addr(), Dst: dst.Addr()},
		SrcPort:   src.Port(), DstPort: dst.Port(),
	}, []byte("hello"))
}

// checkPacket checks that ch holds one packet, equal to want with the
// addresses src and dst. It returns at once.
func checkPacket(t *testing.T, what string, ch <-chan []byte, src, dst string) {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-ch:
		if want := udp(src, dst); !bytes.Equal(got, want) {
			t.Errorf("%s: got %x, want %x", what, got, want)
		}
	default:
		t.Errorf("%s: no packet", what)
	}
	checkNoPacket(t, what, ch)
}

func checkNoPacket(t *testing.T, what string, ch <-chan []byte) {
	t.Helper()
	synctest.Wait()
	select {
	case got := <-ch:
		t.Errorf("%s: unexpected packet %x", what, got)
	default:
	}
}

// received returns a channel with everything written to the TUN.
func (d *fakeTUN) received(t *testing.T) <-chan []byte {
	ch := make(chan []byte, 100)
	go func() {
		for {
			pkt, err := d.Receive(context.Background())
			if err != nil {
				return
			}
			ch <- pkt
		}
	}()
	return ch
}

func (d *fakeTUN) inject(t *testing.T, pkt []byte) {
	t.Helper()
	if err := d.Inject(t.Context(), pkt); err != nil {
		t.Fatal(err)
	}
}

func (h *harness) checkProblems(want ...problem.Problem) {
	h.t.Helper()
	if got := h.c.Status().Forwarding.Problems; !slices.EqualFunc(got, want, func(a, b problem.Problem) bool { return reflect.DeepEqual(a, b) }) {
		h.t.Errorf("forwarding problems\n%v\nwant\n%v", got, want)
	}
}

func rangeFull(route, network string) problem.Problem {
	return problem.Problem{Code: problem.FakeipRangeFull, Params: map[string]string{"route": route, "network": network, "range": testFakeips.String()}}
}

func routeConflict(route string) problem.Problem {
	return problem.Problem{Code: problem.RouteConflict, Params: map[string]string{"route": route, "interface": "utun9"}}
}

func updateFailed(detail string) problem.Problem {
	return problem.Problem{Code: problem.RouteUpdateFailed, Params: map[string]string{"detail": detail}}
}

var restartRequired = problem.Problem{Code: problem.RestartRequired, Params: map[string]string{"field": "fakeipRange"}}

// TestForward sends packets both ways, and checks everything Status says
// about them.
func TestForward(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), et("lab"), ts("work-vpn")))
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2"))
		h.net("work-vpn").SetStatus(joined("100.64.0.8", "100.64.0.2"))
		settle()
		home, lab, work, received := h.sender("home"), h.sender("lab"), h.sender("work-vpn"), dev.received(t)

		dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
		checkPacket(t, "to home", home.sent, "100.64.0.9", "100.64.0.1")
		dev.inject(t, udp("198.19.0.1", "100.64.0.2"))
		checkPacket(t, "to work-vpn", work.sent, "100.64.0.8", "100.64.0.2")
		checkNoPacket(t, "to home", home.sent)

		home.deliver(udp("100.64.0.1", "100.64.0.9"))
		checkPacket(t, "from home", received, "100.64.0.1", "198.19.0.1")
		home.deliver(udp("100.64.0.2", "100.64.0.9")) // work-vpn's peer
		checkNoPacket(t, "forged", received)

		// The same with an EasyTier network. Its whole prefix is routed, even
		// where there is no device.
		dev.inject(t, udp("198.19.0.1", "10.0.0.2"))
		checkPacket(t, "to lab", lab.sent, "10.0.0.1", "10.0.0.2")
		lab.deliver(udp("10.0.0.2", "10.0.0.1"))
		checkPacket(t, "from lab", received, "10.0.0.2", "198.19.0.1")
		lab.deliver(udp("10.0.0.3", "10.0.0.1"))
		checkNoPacket(t, "from nobody", received)
		dev.inject(t, udp("198.19.0.1", "10.0.0.3"))
		checkNoPacket(t, "to nobody", lab.sent)

		s := h.c.Status()
		wantForwarding := ipc.Forwarding{
			Enabled: true, Interface: "utun-test", Address: testLocal, Dropped: map[string]uint64{"no_route": 1},
			DNSDomains: []string{"home", "lab", "work-vpn"}, DNSServer: netip.MustParseAddrPort("127.0.0.1:15353"),
		}
		if !reflect.DeepEqual(s.Forwarding, wantForwarding) {
			t.Errorf("forwarding %+v, want %+v", s.Forwarding, wantForwarding)
		}
		for i, want := range []*ipc.Packets{
			{Sent: 1, Received: 1, Dropped: map[string]uint64{"bad_source": 1}},
			{Sent: 1, Received: 1, Dropped: map[string]uint64{"bad_source": 1}},
			{Sent: 1, Dropped: map[string]uint64{}},
		} {
			if got := s.Networks[i].Packets; !reflect.DeepEqual(got, want) {
				t.Errorf("%s: traffic %+v, want %+v", s.Networks[i].Name, got, want)
			}
		}
		if syncs := dev.takeSyncs(); !slices.Equal(syncs[len(syncs)-1].want, prefixes("10.0.0.0/24", "100.64.0.1/32", "100.64.0.2/32")) {
			t.Errorf("last routes %v", syncs[len(syncs)-1].want)
		}
	})
}

// TestNoTUN checks that nothing is forwarded without a TUN.
func TestNoTUN(t *testing.T) {
	h := newHarness(t)
	h.start(`{"fakeipRange": "198.18.0.0/18", "networks": [` + ts("home") + `,` + et("lab") + `]}`)
	h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
	h.net("lab").SetStatus(joined("10.0.0.1", "10.0.0.2"))
	s := h.c.Status()
	if !reflect.DeepEqual(s.Forwarding, ipc.Forwarding{}) {
		t.Errorf("forwarding %+v, want none", s.Forwarding)
	}
	for _, n := range s.Networks {
		if h.sender(n.Name) != nil {
			t.Errorf("%s got a port", n.Name)
		}
		if n.State != network.Connected || len(n.Peers) != 1 || n.Packets != nil {
			t.Errorf("%s: %+v, want its status without traffic", n.Name, n)
		}
	}
	if e := h.c.env(nil); e.receive != nil || e.routedToTUN != nil || e.owns != nil {
		t.Errorf("the networks would get %+v without a TUN", e)
	}
	if h.c.ForwardingFailed() != nil {
		t.Error("ForwardingFailed has a channel")
	}
}

// TestCoalesce checks that changes within 100 ms are handled together, and
// that the tables are in place before the routes.
func TestCoalesce(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("home"), ts("work-vpn")))
		settle()
		dev.takeSyncs()
		home := h.sender("home")
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
			// A program that uses a route the moment it exists.
			dev.inject(t, udp("198.19.0.1", "100.64.0.3"))
			select {
			case <-home.sent:
			case <-time.After(time.Second):
				t.Error("the routes were updated before the tables")
			}
			return nil, nil
		})

		began := time.Now()
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		time.Sleep(60 * time.Millisecond)
		h.net("work-vpn").SetStatus(joined("100.64.0.9", "100.64.0.5"))
		time.Sleep(39 * time.Millisecond)
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1", "100.64.0.3"))
		synctest.Wait()
		if s := dev.takeSyncs(); len(s) != 0 {
			t.Errorf("synced after %v", s[0].at.Sub(began))
		}
		time.Sleep(10 * time.Second)
		syncs := dev.takeSyncs()
		if len(syncs) != 1 || syncs[0].at.Sub(began) != 100*time.Millisecond || !slices.Equal(syncs[0].want, prefixes("100.64.0.1/32", "100.64.0.3/32", "100.64.0.5/32")) {
			t.Errorf("syncs %v, want one, 100ms after %v", syncs, began)
		}

		// A network that disconnects keeps its routes; one that logs out
		// does not.
		s := joined("100.64.0.9", "100.64.0.3")
		s.State = network.Connecting
		h.net("home").SetStatus(s)
		h.net("work-vpn").SetStatus(network.Status{State: network.NeedsLogin})
		settle()
		if syncs := dev.takeSyncs(); len(syncs) != 1 || !slices.Equal(syncs[0].want, prefixes("100.64.0.3/32")) {
			t.Errorf("syncs %v", syncs)
		}
	})
}

// TestReorder checks that a reload which only changes the order of the
// networks moves a disputed address, without restarting anything.
func TestReorder(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), ts("b")))
		h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		h.net("b").SetStatus(joined("100.64.0.8", "100.64.0.1"))
		settle()
		a, b := h.sender("a"), h.sender("b")
		h.takeEvents()

		dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
		checkPacket(t, "to a", a.sent, "100.64.0.9", "100.64.0.1")
		checkNoPacket(t, "to b", b.sent)
		dev.inject(t, udp("198.19.0.1", "198.19.1.0"))
		checkPacket(t, "to b's fake IP", b.sent, "100.64.0.8", "100.64.0.1")
		h.checkProblems()

		h.reload(file(ts("b"), ts("a")))
		settle()
		dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
		checkPacket(t, "to b", b.sent, "100.64.0.8", "100.64.0.1")
		checkNoPacket(t, "to a", a.sent)
		dev.inject(t, udp("198.19.0.1", "198.19.1.1"))
		checkPacket(t, "to a's fake IP", a.sent, "100.64.0.9", "100.64.0.1")
		h.checkProblems()
		if e := h.takeEvents(); len(e) != 0 {
			t.Errorf("reordering caused %q", e)
		}
	})
}

// TestCheckInterval checks that everything is checked every 30 seconds,
// however often something changes in between.
func TestCheckInterval(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		began := time.Now() // when the harness was made
		h.start(file(ts("home")))
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		time.Sleep(70 * time.Second)
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.1", "100.64.0.7")) // at 70s
		time.Sleep(19950 * time.Millisecond)
		// Right before the next check, which then does for both.
		h.net("home").SetStatus(joined("100.64.0.9", "100.64.0.7")) // at 89.95s
		time.Sleep(35 * time.Second)
		var got []string
		for _, s := range dev.takeSyncs() {
			got = append(got, fmt.Sprintf("%v %v", s.at.Sub(began), s.want))
		}
		want := []string{
			"100ms [100.64.0.1/32]",
			"30s [100.64.0.1/32]",
			"1m0s [100.64.0.1/32]",
			"1m10.1s [100.64.0.1/32 100.64.0.7/32]",
			"1m30.05s [100.64.0.7/32]",
			"2m0s [100.64.0.7/32]",
		}
		if !slices.Equal(got, want) {
			t.Errorf("syncs\n%q\nwant\n%q", got, want)
		}
		// The check was not lost in the change.
		got = nil
		for _, c := range dev.takeCalls() {
			if c.what != "listen" {
				got = append(got, fmt.Sprintf("%v %s", c.at.Sub(began), c.what))
			}
		}
		want = []string{"100ms sync home", "30s sync home", "1m0s sync home", "1m30.05s sync home", "2m0s sync home"}
		if !slices.Equal(got, want) {
			t.Errorf("DNS calls\n%q\nwant\n%q", got, want)
		}
	})
}

// TestSyncProblems checks the problems from Sync: conflicts, and errors,
// which are logged once and go away after a success.
func TestSyncProblems(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		logged := func() int { return h.logged("cannot update the routes") }
		h.start(file(ts("a"), ts("b")))
		// The overlapping subnet is too large for the fake IP range.
		for _, name := range []string{"a", "b"} {
			s := joined("100.64.0.9", "100.64.0.1")
			s.Peers[0].Routes = prefixes("10.0.0.0/16")
			h.net(name).SetStatus(s)
		}
		inTheWay := []problem.Problem{routeConflict("100.64.0.1/32")}
		full := errors.Join(errors.New("add route 100.64.0.1/32: no buffer space"), errors.New("delete route 100.64.0.2/32: busy"))
		const detail = "add route 100.64.0.1/32: no buffer space; delete route 100.64.0.2/32: busy"
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) { return inTheWay, full })
		settle()

		disputed := rangeFull("10.0.0.0/16", "b")
		h.checkProblems(disputed, routeConflict("100.64.0.1/32"), updateFailed(detail))
		time.Sleep(5 * checkInterval)
		synctest.Wait()
		h.checkProblems(disputed, routeConflict("100.64.0.1/32"), updateFailed(detail))
		if n := logged(); n != 1 {
			t.Errorf("the same error was logged %d times", n)
		}

		// Another error is logged.
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) { return nil, errors.New("other") })
		time.Sleep(checkInterval)
		synctest.Wait()
		h.checkProblems(disputed, updateFailed("other"))
		if n := logged(); n != 2 {
			t.Errorf("%d errors logged, want 2", n)
		}

		dev.setSync(nil)
		time.Sleep(checkInterval)
		synctest.Wait()
		h.checkProblems(disputed)

		// The same error after a success is news again.
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) { return nil, errors.New("other") })
		time.Sleep(checkInterval)
		synctest.Wait()
		h.checkProblems(disputed, updateFailed("other"))
		if n := logged(); n != 3 {
			t.Errorf("%d errors logged, want 3", n)
		}

		// All four kinds, in order.
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) { return inTheWay, full })
		h.reload(`{"fakeipRange": "198.18.0.0/18", "networks": [` + ts("a") + "," + ts("b") + `]}`)
		settle()
		h.checkProblems(disputed, routeConflict("100.64.0.1/32"), updateFailed(detail), restartRequired)
	})
}

// TestOldPort checks that a network that was restarted or removed neither
// gets nor delivers packets any more.
func TestOldPort(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), ts("b")))
		h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		h.net("b").SetStatus(joined("100.64.0.9", "100.64.0.2"))
		settle()
		oldA, b, received := h.sender("a"), h.sender("b"), dev.received(t)

		h.reload(file(tsHost("a", "renamed"), ts("b")))
		h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		settle()
		newA := h.sender("a")
		if newA == oldA {
			t.Fatal("a did not restart")
		}
		dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
		checkPacket(t, "to a after a restart", newA.sent, "100.64.0.9", "100.64.0.1")
		checkNoPacket(t, "to the old a", oldA.sent)
		oldA.deliver(udp("100.64.0.1", "100.64.0.9"))
		checkNoPacket(t, "from the old a", received)
		newA.deliver(udp("100.64.0.1", "100.64.0.9"))
		checkPacket(t, "from a after a restart", received, "100.64.0.1", "198.19.0.1")
		// The counters start again.
		if got, want := h.c.Status().Networks[0].Packets, (&ipc.Packets{Sent: 1, Received: 1, Dropped: map[string]uint64{}}); !reflect.DeepEqual(got, want) {
			t.Errorf("traffic of a %+v, want %+v", got, want)
		}

		if err := h.c.RemoveNetwork(t.Context(), "b"); err != nil {
			t.Fatal(err)
		}
		settle()
		dev.inject(t, udp("198.19.0.1", "100.64.0.2"))
		checkNoPacket(t, "to b after removing it", b.sent)
		b.deliver(udp("100.64.0.2", "100.64.0.9"))
		checkNoPacket(t, "from b after removing it", received)
		if d := h.c.Status().Forwarding.Dropped; d["no_route"] != 1 {
			t.Errorf("dropped %v, want one for no_route", d)
		}
		if syncs := dev.takeSyncs(); !slices.Equal(syncs[len(syncs)-1].want, prefixes("100.64.0.1/32")) {
			t.Errorf("routes after removing b: %v", syncs[len(syncs)-1].want)
		}
	})
}

// TestRestartRequired checks the problem for a changed fakeipRange. What
// counts is the range in use, however it is written.
func TestRestartRequired(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		with := func(rng string) string {
			return `{"fakeipRange": "` + rng + `", "networks": [` + ts("a") + `]}`
		}
		h.start(file(ts("a")))
		h.checkProblems()
		h.reload(with("198.18.0.0/18"))
		h.checkProblems(restartRequired)
		if a := h.c.Status().Forwarding.Address; a != testLocal {
			t.Errorf("address %v, want it unchanged", a)
		}
		h.reload(with("198.19.0.0/17"))
		h.checkProblems(restartRequired)
		h.reload(with("198.19.0.0/18")) // the default, written out
		h.checkProblems()
		h.reload(with("198.18.0.0/18"))
		h.reload(file(ts("a")))
		h.checkProblems()
	})
}

// TestForwardingSignals checks that subscribers hear about new forwarding
// problems, addresses and domains, but not about packets or checks.
func TestForwardingSignals(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1"))
		settle()
		ch, cancel := h.c.SubscribeStatus()
		defer cancel()
		a, received := h.sender("a"), dev.received(t)

		for range 3 {
			dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
			dev.inject(t, udp("198.19.0.1", "100.64.0.200"))
			<-a.sent
			a.deliver(udp("100.64.0.1", "100.64.0.9"))
			<-received
		}
		time.Sleep(3 * checkInterval)
		synctest.Wait()
		if pending(ch) {
			t.Error("counting packets or checking the routes signalled")
		}

		for _, step := range []struct {
			what string
			sync func([]netip.Prefix) ([]problem.Problem, error)
		}{
			{"a conflict", func([]netip.Prefix) ([]problem.Problem, error) {
				return []problem.Problem{routeConflict("100.64.0.1/32")}, nil
			}},
			{"another conflict", func([]netip.Prefix) ([]problem.Problem, error) {
				return []problem.Problem{routeConflict("100.64.0.0/24")}, nil
			}},
			{"an error", func([]netip.Prefix) ([]problem.Problem, error) { return nil, errors.New("busy") }},
			{"no problems", nil},
		} {
			dev.setSync(step.sync)
			time.Sleep(checkInterval)
			synctest.Wait()
			if !pending(ch) {
				t.Errorf("no signal for %s", step.what)
			}
			time.Sleep(3 * checkInterval) // the same again
			synctest.Wait()
			if pending(ch) {
				t.Errorf("another signal for the same problems (%s)", step.what)
			}
		}

		// A network signals its own changes. What the forwarder makes of them
		// needs another signal, unless nothing in Status is new.
		setStatus := func(what string, s network.Status, want bool) {
			t.Helper()
			h.net("a").SetStatus(s)
			synctest.Wait()
			if !pending(ch) {
				t.Errorf("%s: no signal from the network", what)
			}
			settle()
			if got := pending(ch); got != want {
				t.Errorf("%s: a signal from the forwarder is %v, want %v", what, got, want)
			}
		}
		s := joined("100.64.0.9", "100.64.0.1")
		setStatus("the same", s, false)
		s.DNSDomains = []string{"a.example.com"}
		setStatus("a domain", s, true)
		h.checkDomains("a", "a.example.com")
		s.Problems = []problem.Problem{{Code: problem.LoginFailed}}
		setStatus("a problem of its own", s, false)
		s = joined("100.64.0.9", "100.64.0.1", "100.64.0.2")
		s.DNSDomains = []string{"a.example.com"}
		setStatus("a peer", s, true)

		// Another LAN changes addresses while the networks do nothing.
		s = joined("100.64.0.9", "100.64.0.1")
		s.Peers[0].Routes = prefixes("10.0.5.0/24")
		setStatus("a subnet", s, true)
		dev.set(func() { dev.lan = prefixes("10.0.5.0/24") })
		time.Sleep(checkInterval)
		synctest.Wait()
		if !pending(ch) {
			t.Error("no signal for another LAN")
		}
		if m := h.c.Status().Networks[0].Mappings; len(m) != 1 {
			t.Errorf("mappings %v, want the subnet", m)
		}
	})
}

// TestLAN checks that a new LAN counts within 30 seconds, although nothing
// signals it, and that the last known one counts while it cannot be read.
func TestLAN(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		began := time.Now()
		h.start(file(ts("a")))
		s := joined("100.64.0.9", "100.64.0.1")
		s.Peers[0].Routes = prefixes("10.0.5.0/24", "10.0.6.0/24")
		h.net("a").SetStatus(s)
		check := func(what, five, six string, routes ...string) {
			t.Helper()
			synctest.Wait()
			for query, want := range map[string]string{"10.0.5.7": five, "10.0.6.7": six} {
				if got, err := h.c.Resolve(t.Context(), query); err != nil || len(got) != 1 || got[0].Local != netip.MustParseAddr(want) {
					t.Errorf("%s: %s is at %v, %v; want %s", what, query, got, err, want)
				}
			}
			syncs := dev.takeSyncs()
			if len(syncs) == 0 {
				t.Errorf("%s: no Sync", what)
			} else if got := syncs[len(syncs)-1].want; !slices.Equal(got, prefixes(routes...)) {
				t.Errorf("%s: routes %v, want %v", what, got, routes)
			}
		}
		settle()
		check("no LAN", "10.0.5.7", "10.0.6.7", "10.0.5.0/24", "10.0.6.0/24", "100.64.0.1/32")

		time.Sleep(checkInterval) // in between two checks
		dev.set(func() { dev.lan = prefixes("10.0.5.0/24") })
		time.Sleep(checkInterval)
		check("a LAN", "198.19.63.7", "10.0.6.7", "10.0.6.0/24", "100.64.0.1/32")
		if d := time.Since(began); d > 61*time.Second {
			t.Errorf("that took until %v", d)
		}

		// Unknown is not the same as none.
		dev.set(func() { dev.lan, dev.lanErr = nil, errors.New("too many open files") })
		time.Sleep(5 * checkInterval)
		check("an error", "198.19.63.7", "10.0.6.7", "10.0.6.0/24", "100.64.0.1/32")
		if n := h.logged("cannot read the local networks"); n != 1 {
			t.Errorf("logged %d times, want once", n)
		}
		h.checkProblems()

		dev.set(func() { dev.lan, dev.lanErr = prefixes("10.0.6.0/24"), nil })
		time.Sleep(checkInterval)
		check("another LAN", "10.0.5.7", "198.19.62.7", "10.0.5.0/24", "100.64.0.1/32")
	})
}

// TestRoutedToTUN checks what tailnets hear about the routes: every address
// that goes into the TUN, whether or not it leads anywhere.
func TestRoutedToTUN(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		dev.lan = prefixes("10.0.5.0/24")
		h.start(file(ts("a")))
		routed := h.c.env(new(router.Port)).routedToTUN
		check := func(what string, want ...string) {
			t.Helper()
			var got []string
			for _, a := range []string{"100.64.0.1", "100.64.0.2", "10.0.5.7", "10.0.6.7", "198.19.0.1", "198.19.1.1", "198.19.63.7", "192.0.2.1", "fd7a::1"} {
				if routed(netip.MustParseAddr(a)) {
					got = append(got, a)
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s: %q are routed, want %q", what, got, want)
			}
		}
		check("before the first tables")
		s := joined("100.64.0.9", "100.64.0.1")
		s.Peers[0].Routes = prefixes("10.0.5.0/24", "10.0.6.0/24")
		h.net("a").SetStatus(s)
		settle()
		check("connected", "100.64.0.1", "10.0.6.7", "198.19.0.1", "198.19.1.1", "198.19.63.7")
		h.net("a").SetStatus(network.Status{State: network.NeedsLogin})
		settle()
		check("logged out", "198.19.0.1", "198.19.1.1", "198.19.63.7")
		h.c.Close(context.Background())
		check("closed")
	})
}

// TestCloseForwarding checks the order of stopping: no more Sync, the system
// gets the DNS domains back, the DNS server stops, the tables go, the TUN
// closes, its reader ends, and only then the networks and the EasyTier host
// close.
func TestCloseForwarding(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a"), et("b")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1"))
		settle()
		a := h.sender("a")
		h.takeEvents()
		dev.takeSyncs()

		// The tailnet delivers more than anyone reads, so it is stuck
		// writing to the TUN, and its Close waits.
		go func() {
			for range 100 {
				a.deliver(tcp("100.64.0.1", "100.64.0.9", tcpACK))
			}
		}()
		synctest.Wait()
		received := h.c.Status().Networks[0].Packets.Received

		passes := func() bool { // tells whether the tables are there
			dev.inject(t, udp("198.19.0.1", "100.64.0.1"))
			time.Sleep(time.Millisecond)
			select {
			case <-a.sent:
				return true
			default:
				return false
			}
		}
		var withdrawn time.Time
		dev.set(func() {
			dev.onReadEnd = func() {
				time.Sleep(time.Second)
				h.event("reader ended")
			}
			dev.onSyncDNS = func(domains []string) ([]string, error) {
				h.event(fmt.Sprintf("domains %q", domains))
				if !passes() {
					t.Error("no tables while the system still asks for names")
				}
				dev.checkAnswer(t, "db.a", "100.64.0.1")
				withdrawn = time.Now()
				return nil, nil
			}
			closeSockets := dev.sockets.close
			dev.sockets.close = sync.OnceFunc(func() {
				h.event("close DNS")
				if d := time.Since(withdrawn); d < lateQueries {
					t.Errorf("the DNS port is free %v after the system got the domains back", d)
				}
				if !passes() {
					t.Error("no tables while DNS queries are answered")
				}
				closeSockets()
			})
		})
		dev.onClose = func() {
			h.event("close TUN")
			if passes() {
				t.Error("the tables are still there while the TUN closes")
			}
			s := h.c.Status().Forwarding
			if s.Dropped["no_route"] != 1 {
				t.Errorf("dropped %v while the TUN closes, want one for no_route", s.Dropped)
			}
			if s.DNSDomains != nil || s.Problems != nil {
				t.Errorf("status %+v while the TUN closes", s)
			}
		}
		// A change is waiting, and a check is due soon.
		h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1", "100.64.0.2"))
		synctest.Wait()

		if err := h.c.Close(context.Background()); err != nil {
			t.Fatal(err)
		}
		events := h.takeEvents()
		if want := []string{"domains []", "close DNS", "close TUN", "reader ended"}; len(events) != 7 || !slices.Equal(events[:4], want) || events[6] != "close host" {
			t.Errorf("events %q, want %q, then the networks, then the host", events, want)
		}
		if received != 64 {
			t.Errorf("%d packets received before closing, want the 64 that fit", received)
		}
		if err := h.c.Close(context.Background()); err != nil {
			t.Errorf("second Close: %v", err)
		}
		time.Sleep(10 * checkInterval)
		if syncs := dev.takeSyncs(); len(syncs) != 0 {
			t.Errorf("synced while or after closing: %v", syncs)
		}
	})
}

// TestCloseInTime checks that closing takes less than the daemon's 15
// seconds even if the system and a tailnet's resolver do not answer, and that
// the TUN closes although the domains cannot be taken back.
func TestCloseInTime(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		h.start(file(ts("a")))
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.1", "a.example.com"))
		h.sender("a").resolve = func(ctx context.Context, _ []byte) ([]byte, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		settle()
		// As long as osnet's calls take at most.
		slow := func() error { time.Sleep(2 * time.Second); return errors.New("timed out") }
		dev.ask("db.a")
		time.Sleep(flushInterval)
		dev.set(func() {
			dev.onSync = func([]netip.Prefix) ([]problem.Problem, error) { return nil, slow() }
			dev.onSyncDNS = func([]string) ([]string, error) { return nil, slow() }
			dev.onFlush = slow
		})
		h.net("a").SetStatus(named("100.64.0.9", "100.64.0.2", "a.example.com", "b.example.com"))
		settle()
		go dev.ask("x.a.example.com")
		synctest.Wait()

		began := time.Now()
		if err := h.c.Close(context.Background()); err != nil {
			t.Error(err)
		}
		if d := time.Since(began); d > 9*time.Second {
			t.Errorf("closing took %v", d)
		}
		if h.logged("cannot take the domains back") != 1 {
			t.Error("the error was not logged")
		}
		if e := h.takeEvents(); !slices.Contains(e, "Close a") {
			t.Errorf("events %q, want the network closed", e)
		}
	})
}

// TestCloseWaitsForSync checks that the TUN stays open while Sync runs.
func TestCloseWaitsForSync(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		var running atomic.Bool
		dev.setSync(func([]netip.Prefix) ([]problem.Problem, error) {
			running.Store(true)
			time.Sleep(3 * time.Second)
			running.Store(false)
			return nil, nil
		})
		dev.onClose = func() {
			if running.Load() {
				t.Error("the TUN closed during Sync")
			}
		}
		h.start(file(ts("a")))
		settle()
		if !running.Load() {
			t.Fatal("Sync is not running")
		}
		h.c.Close(context.Background())
	})
}

// TestCloseReleasesOperation checks that Close does not wait for an operation
// that itself waits for the TUN to close: for a tailnet that is stuck writing
// to the TUN, because no program takes the packets.
//
// It runs in real time. In a synctest bubble, a goroutine that waits for a
// mutex stops the clock, so a deadlock would hang the test.
func TestCloseReleasesOperation(t *testing.T) {
	ctx := context.Background()
	for name, tt := range map[string]struct {
		do      func(c *Core) error
		closing bool // whether it gets as far as closing the tailnet
	}{
		"Reload":        {func(c *Core) error { return c.Reload(ctx) }, true},
		"RemoveNetwork": {func(c *Core) error { return c.RemoveNetwork(ctx, "a") }, false},
		"SetInbound":    {func(c *Core) error { return c.SetInbound(ctx, "a", false) }, false},
		"UpdateNetwork": {func(c *Core) error {
			return c.UpdateNetwork(ctx, config.Network{Name: "a", Tailscale: &config.Tailscale{Hostname: "y"}})
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			dev := newFakeTUN()
			h := newHarnessWith(t, Options{TUN: dev, LocalAddr: testLocal, FakeipRange: testFakeips})
			h.start(file(open(ts("a")), ts("b")))
			h.net("a").SetStatus(joined("100.64.0.9", "100.64.0.1"))
			a, b := h.sender("a"), h.net("b")
			waitUntil(t, "the route", func() bool {
				syncs := dev.takeSyncs()
				return len(syncs) > 0 && len(syncs[len(syncs)-1].want) == 1
			})

			pkts := make([][]byte, 65) // one more than fits
			for i := range pkts {
				pkts[i] = tcp("100.64.0.1", "100.64.0.9", tcpSYN)
			}
			go a.deliver(pkts...)
			waitUntil(t, "a full TUN", func() bool { return h.c.Status().Networks[0].Packets.Received == 64 })
			content := file(open(tsHost("a", "x")), ts("b"))
			h.write(content)
			done := make(chan error, 1)
			go func() { done <- tt.do(h.c) }()
			if tt.closing {
				waitUntil(t, "it to close the tailnet", a.closing.Load)
			} else {
				waitUntil(t, "it to change the file", func() bool {
					// While the file is being replaced, Windows does not let
					// anyone read it.
					b, err := os.ReadFile(h.paths.Config)
					return err == nil && string(b) != content
				})
			}
			select {
			case err := <-done:
				t.Fatalf("it did not wait for the tailnet: %v", err)
			case <-time.After(100 * time.Millisecond):
			}
			if a.closing.Load() != tt.closing {
				t.Errorf("the tailnet is closing: %v", !tt.closing)
			}
			// The status does not wait either.
			h.checkInbound("while it waits", "a")

			closed := make(chan error, 1)
			go func() { closed <- h.c.Close(ctx) }()
			limit := time.After(5 * time.Second)
			for range 2 {
				select {
				case err := <-done:
					if err != nil {
						t.Error(err)
					}
				case err := <-closed:
					if err != nil {
						t.Errorf("Close: %v", err)
					}
				case <-limit:
					dev.received(t) // take the packets, so that the cleanup can close
					t.Fatal("it and Close wait for each other")
				}
			}
			if !a.Closed() || !b.Closed() {
				t.Error("a network is still open")
			}
		})
	}
}

// waitUntil waits up to five seconds of real time for ok.
func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for began := time.Now(); !ok(); time.Sleep(time.Millisecond) {
		if time.Since(began) > 5*time.Second {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// TestForwardingFailed checks that core reports a TUN that breaks, but not
// one that it closes itself.
func TestForwardingFailed(t *testing.T) {
	for _, tt := range []struct {
		name string
		fail func(t *testing.T, h *harness, dev *fakeTUN)
		want string // "" if nothing is reported
	}{
		{"read error", func(t *testing.T, _ *harness, dev *fakeTUN) {
			dev.mu.Lock()
			dev.readErr = syscall.ENXIO
			dev.mu.Unlock()
			dev.inject(t, nil) // wakes Read
		}, "reading from utun-test: " + syscall.ENXIO.Error()},
		{"closed by someone else", func(_ *testing.T, _ *harness, dev *fakeTUN) {
			dev.Device.Close()
		}, "reading from utun-test: it was closed"},
		{"closed by core", func(_ *testing.T, h *harness, _ *fakeTUN) {
			h.c.Close(context.Background())
		}, ""},
		{"closed by core, with an error", func(_ *testing.T, h *harness, dev *fakeTUN) {
			dev.onClose = func() {
				dev.mu.Lock()
				dev.readErr = syscall.EBADF
				dev.mu.Unlock()
			}
			h.c.Close(context.Background())
		}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
				h.start(file(ts("a")))
				settle()
				tt.fail(t, h, dev)
				synctest.Wait()
				got := ""
				select {
				case err := <-h.c.ForwardingFailed():
					got = err.Error()
				default:
				}
				if got != tt.want {
					t.Errorf("reported %q, want %q", got, tt.want)
				}
			})
		})
	}
}

// TestTUNEvents checks that someone reads the TUN's events.
func TestTUNEvents(t *testing.T) {
	forwarding(t, func(t *testing.T, h *harness, dev *fakeTUN) {
		for i := range 20 {
			select {
			case dev.events <- tun.EventMTUUpdate:
			case <-time.After(time.Minute):
				t.Fatalf("event %d was not read", i)
			}
		}
	})
}
