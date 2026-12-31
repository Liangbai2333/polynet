package nat

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/netip"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/nat/nattest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

type sender func([]byte) bool

func (s sender) Send(b []byte) bool { return s(b) }

func openPort(name string, s router.Sender) *router.Port {
	p := &router.Port{Name: name, Sender: s, Filter: NewFilter()}
	p.SetInbound(true)
	return p
}

func tables(a, b *router.Port) *router.Snapshot {
	return countingTables(a, b, newTraffic(), newTraffic())
}

// countingTables is tables with where to count the bytes of a and b.
func countingTables(a, b *router.Port, ta, tb router.Traffic) *router.Snapshot {
	owners := router.Owners([]network.Peer{{Addrs: []netip.Addr{netip.AddrFrom4(peer)}}, {Addrs: []netip.Addr{netip.AddrFrom4(other)}}})
	return router.NewSnapshot(router.Tables{Local: netip.AddrFrom4(local), Members: []router.Member{
		{Port: a, Self: netip.AddrFrom4(selfA), Ranges: []router.Range{host(peer, peer)}, Traffic: ta, Owners: owners},
		{Port: b, Self: netip.AddrFrom4(selfB), Ranges: []router.Range{host(peer, fake), host(other, other)}, Traffic: tb, Owners: owners},
	}})
}

// newTraffic counts the bytes of a network in all, of peer and of other.
func newTraffic() router.Traffic {
	return router.Traffic{Total: new(router.Bytes), Peers: []*router.Bytes{new(router.Bytes), new(router.Bytes)}}
}

func host(remote, local [4]byte) router.Range {
	return router.Range{
		Remote: netip.PrefixFrom(netip.AddrFrom4(remote), 32),
		Local:  netip.PrefixFrom(netip.AddrFrom4(local), 32),
	}
}

func outbound(e *Engine, pkt []byte) {
	e.outbound([][]byte{append(make([]byte, 4), pkt...)}, 4)
}

func inbound(r network.Receiver, pkts ...[]byte) {
	for i, pkt := range pkts {
		pkts[i] = append(make([]byte, network.ReceiveHeadroom), pkt...)
	}
	r(pkts, network.ReceiveHeadroom)
}

func receive(t *testing.T, d *nattest.Device) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	p, err := d.Receive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func counters(t *testing.T, c *router.Counters, sent, received uint64, drops map[string]uint64) {
	t.Helper()
	if got := c.Sent.Load(); got != sent {
		t.Errorf("sent %d, want %d", got, sent)
	}
	if got := c.Received.Load(); got != received {
		t.Errorf("received %d, want %d", got, received)
	}
	if got := c.Dropped(); !maps.Equal(got, drops) {
		t.Errorf("drops %v, want %v", got, drops)
	}
}

func TestNetworks(t *testing.T) {
	d := nattest.New()
	defer d.Close()
	e := New(d, nil)
	port := func(self [4]byte) *router.Port {
		want := datagram(self, peer, tcp, 4, []byte("out"))
		return openPort("", sender(func(got []byte) bool {
			checkPacket(t, got, want)
			return true
		}))
	}
	a, b := port(selfA), port(selfB)
	e.SetSnapshot(tables(a, b))
	for _, tc := range []struct {
		port      *router.Port
		self, dst [4]byte
	}{
		{a, selfA, peer}, {b, selfB, fake},
	} {
		outbound(e, datagram(local, tc.dst, tcp, 4, []byte("out")))
		inbound(e.Receiver(tc.port), datagram(peer, tc.self, udp, 8, []byte("in")))
		checkPacket(t, receive(t, d), datagram(tc.dst, local, udp, 8, []byte("in")))
		counters(t, &tc.port.Counters, 1, 1, nil)
	}
	counters(t, e.Counters(), 0, 0, nil)
}

func TestLoopback(t *testing.T) {
	d := nattest.New()
	defer d.Close()
	e := New(d, nil)
	e.SetSnapshot(tables(openPort("", nil), openPort("", nil)))
	done := make(chan error, 1)
	go func() { done <- e.Run() }()
	pkt := datagram(local, local, udp, 0, []byte("loop"))
	if err := d.Inject(t.Context(), pkt); err != nil {
		t.Fatal(err)
	}
	checkPacket(t, receive(t, d), pkt)
	d.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	counters(t, e.Counters(), 0, 0, nil)
	outbound(e, pkt)
	counters(t, e.Counters(), 0, 0, map[string]uint64{"write_failed": 1})
}

type batchReader struct {
	tun.Device
	reads int
}

func (d *batchReader) BatchSize() int { return 2 }
func (d *batchReader) Read(slab []byte, pkts []tun.ReadPacket) (int, error) {
	d.reads++
	if d.reads > 1 {
		return 0, io.ErrUnexpectedEOF
	}
	for i, dst := range [][4]byte{peer, fake} {
		off := tun.ReadPacketSpacing + i*128
		size := copy(slab[off:], datagram(local, dst, tcp, 0, nil))
		pkts[i] = tun.ReadPacket{Offset: off, Size: size}
	}
	return 2, tun.ErrTooManySegments
}

func TestRunBatch(t *testing.T) {
	e := New(&batchReader{}, nil)
	a := openPort("", sender(func([]byte) bool { return false }))
	b := openPort("", sender(func([]byte) bool { return true }))
	e.SetSnapshot(tables(a, b))
	if err := e.Run(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("Run = %v", err)
	}
	counters(t, e.Counters(), 0, 0, nil)
	counters(t, &a.Counters, 0, 0, map[string]uint64{"queue_full": 1})
	counters(t, &b.Counters, 1, 0, nil)
}

func TestOutboundDrops(t *testing.T) {
	e := New(nil, nil)
	a, b := openPort("", nil), openPort("", nil)
	pkt := datagram(local, peer, tcp, 0, nil)
	outbound(e, pkt)
	e.SetSnapshot(tables(a, b))
	outbound(e, []byte{0x60})
	outbound(e, pkt[:len(pkt)-1])
	outbound(e, datagram(other, peer, udp, 0, nil))
	outbound(e, datagram(peer, local, udp, 0, nil))
	outbound(e, datagram(local, selfA, udp, 0, nil))
	// Even a matching table entry must not enable multicast forwarding.
	group := [4]byte{224, 0, 0, 1}
	m := openPort("", sender(func([]byte) bool { return true }))
	e.SetSnapshot(router.NewSnapshot(router.Tables{Local: netip.AddrFrom4(local), Members: []router.Member{
		{Port: m, Self: netip.AddrFrom4(selfA), Ranges: []router.Range{host(group, group)}},
	}}))
	outbound(e, datagram(local, group, udp, 0, nil))
	counters(t, &m.Counters, 0, 0, nil)
	e.SetSnapshot(nil)
	outbound(e, pkt)
	counters(t, e.Counters(), 0, 0, map[string]uint64{
		"ipv6": 1, "malformed": 1, "not_local": 2, "no_route": 4,
	})
	counters(t, &a.Counters, 0, 0, nil)
	counters(t, &b.Counters, 0, 0, nil)
}

func TestInboundDrops(t *testing.T) {
	d := nattest.New()
	defer d.Close()
	e := New(d, nil)
	a, b := openPort("a", nil), openPort("b", nil)
	r := e.Receiver(a)
	pkt := datagram(peer, selfA, tcp, 0, nil)
	inbound(r, pkt)
	e.SetSnapshot(tables(a, b))
	inbound(r, []byte{0x60}, nil, pkt[:17], append(pkt, 1),
		ipv4(peer, selfA, udp, 0, 0, make([]byte, 7)),
		ipv4(peer, selfA, tcp, 0, 0, make([]byte, 17)),
		ipv4(peer, selfA, icmp, 0, 0, nil))
	r([][]byte{nil}, network.ReceiveHeadroom)
	for _, src := range [][4]byte{other, fake, local, selfA} {
		inbound(r, datagram(src, selfA, udp, 0, nil))
	}
	inbound(r, datagram(peer, selfB, udp, 0, nil))
	e.SetSnapshot(tables(openPort("a", nil), b))
	inbound(r, pkt) // same name, new port
	e.SetSnapshot(nil)
	inbound(r, pkt)
	counters(t, &a.Counters, 0, 0, map[string]uint64{
		"ipv6": 1, "malformed": 7, "bad_source": 7, "bad_destination": 1,
	})
	counters(t, &b.Counters, 0, 0, nil)
	counters(t, e.Counters(), 0, 0, nil)
}

type failingTUN struct {
	*nattest.Device
	writes int
}

func (d *failingTUN) Write(bufs [][]byte, offset int) (int, error) {
	d.writes++
	switch d.writes {
	case 1:
		return 0, io.ErrClosedPipe
	case 3:
		return 0, nil
	}
	return d.Device.Write(bufs, offset)
}

func TestWriteFailures(t *testing.T) {
	d := &failingTUN{Device: nattest.New()}
	defer d.Close()
	e := New(d, nil)
	a := openPort("", nil)
	e.SetSnapshot(tables(a, openPort("", nil)))
	pkt := func(i byte) []byte { return datagram(peer, selfA, udp, 0, []byte{i}) }
	inbound(e.Receiver(a), pkt(1), pkt(2), nil, pkt(3), pkt(4))
	counters(t, &a.Counters, 0, 2, map[string]uint64{"malformed": 1, "write_failed": 2})
	if d.writes != 4 {
		t.Fatalf("writes = %d", d.writes)
	}
	for _, i := range []byte{2, 4} {
		checkPacket(t, receive(t, d.Device), datagram(peer, local, udp, 0, []byte{i}))
	}
}

func TestSubnetTranslation(t *testing.T) {
	d := nattest.New()
	defer d.Close()
	e := New(d, nil)
	var sent []byte
	a := openPort("a", nil)
	b := openPort("b", sender(func(pkt []byte) bool {
		sent = append(sent[:0], pkt...)
		return true
	}))
	member := func(port *router.Port, self [4]byte, subnet string) router.Input {
		return router.Input{Port: port, Status: network.Status{
			Self:  network.Self{Addrs: []netip.Addr{netip.AddrFrom4(self)}},
			Peers: []network.Peer{{Routes: []netip.Prefix{netip.MustParsePrefix(subnet)}}},
		}}
	}
	res := router.Compute(router.Request{
		Local: netip.AddrFrom4(local), Fakeips: netip.MustParsePrefix("198.19.0.0/18"),
		Nets: []router.Input{member(a, selfA, "10.0.1.0/24"), member(b, selfB, "10.0.0.0/23")},
	})
	e.SetSnapshot(res.Snapshot)
	r := e.Receiver(b)
	for _, tc := range []struct{ real, mapped [4]byte }{
		{[4]byte{10, 0, 0, 19}, [4]byte{10, 0, 0, 19}},
		{[4]byte{10, 0, 1, 77}, [4]byte{198, 19, 63, 77}},
	} {
		outbound(e, datagram(local, tc.mapped, tcp, 0, nil))
		checkPacket(t, sent, datagram(selfB, tc.real, tcp, 0, nil))
		inbound(r, datagram(tc.real, selfB, udp, 0, nil))
		checkPacket(t, receive(t, d), datagram(tc.mapped, local, udp, 0, nil))
	}

	// The reporting router and quoted host have different host bits.
	gateway, host := [4]byte{10, 0, 1, 1}, [4]byte{10, 0, 1, 99}
	gwLocal, hostLocal := [4]byte{198, 19, 63, 1}, [4]byte{198, 19, 63, 99}
	inbound(r, icmpError(gateway, selfB, unreachable, datagram(selfB, host, udp, 0, nil)))
	checkPacket(t, receive(t, d), icmpError(gwLocal, local, unreachable, datagram(local, hostLocal, udp, 0, nil)))
	outbound(e, icmpError(local, gwLocal, unreachable, datagram(hostLocal, local, udp, 0, nil)))
	checkPacket(t, sent, icmpError(selfB, gateway, unreachable, datagram(host, selfB, udp, 0, nil)))

	inbound(e.Receiver(a), datagram([4]byte{10, 0, 0, 19}, selfA, udp, 0, nil))
	inbound(r, datagram([4]byte{10, 0, 2, 0}, selfB, udp, 0, nil), datagram(hostLocal, selfB, udp, 0, nil))
	counters(t, &a.Counters, 0, 0, map[string]uint64{"bad_source": 1})
	counters(t, &b.Counters, 3, 3, map[string]uint64{"bad_source": 2})
}
