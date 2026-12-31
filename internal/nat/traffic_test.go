package nat

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/netip"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/nat/nattest"
	"github.com/liangbai2333/polynet/internal/router"
	"github.com/liangbai2333/polynet/internal/router/routertest"
)

func TestConcurrentSnapshots(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	d := nattest.New()
	defer d.Close()
	e := New(d, nil)
	port := func(self [4]byte) *router.Port {
		want := datagram(self, peer, tcp, 0, nil)
		return openPort("", sender(func(pkt []byte) bool {
			if !bytes.Equal(pkt, want) {
				t.Errorf("wrong network: %x", pkt)
			}
			return true
		}))
	}
	a, b := port(selfA), port(selfB)
	first := tables(a, b)
	second := router.NewSnapshot(router.Tables{Local: netip.AddrFrom4(local), Members: []router.Member{
		{Port: a, Self: netip.AddrFrom4(selfA), Ranges: []router.Range{host(peer, fake)}},
		{Port: b, Self: netip.AddrFrom4(selfB), Ranges: []router.Range{host(peer, peer)}},
	}})
	e.SetSnapshot(first)
	done := make(chan error, 1)
	go func() { done <- e.Run() }()
	var updates sync.WaitGroup
	stop := make(chan struct{})
	updates.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				e.SetSnapshot(second)
				runtime.Gosched()
				e.SetSnapshot(first)
				runtime.Gosched()
			}
		}
	})
	defer func() { close(stop); updates.Wait() }()

	const count = 500
	var traffic sync.WaitGroup
	r := e.Receiver(a)
	for range 4 {
		traffic.Go(func() {
			in := datagram(peer, selfA, udp, 0, nil)
			real := datagram(peer, local, udp, 0, nil)
			mapped := datagram(fake, local, udp, 0, nil)
			for range count {
				inbound(r, in)
				got, err := d.Receive(ctx)
				if err != nil || !bytes.Equal(got, real) && !bytes.Equal(got, mapped) {
					t.Errorf("receive = %x, %v", got, err)
					return
				}
			}
		})
	}
	out := datagram(local, fake, tcp, 0, nil)
	for range count {
		if err := d.Inject(ctx, out); err != nil {
			t.Fatal(err)
		}
	}
	traffic.Wait()
	// A loopback packet marks the end of the outbound queue.
	end := datagram(local, local, icmp, 0, nil)
	if err := d.Inject(ctx, end); err != nil {
		t.Fatal(err)
	}
	checkPacket(t, receive(t, d), end)
	d.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := a.Counters.Sent.Load() + b.Counters.Sent.Load(); got != count {
		t.Errorf("sent = %d, want %d", got, count)
	}
	if got := a.Counters.Received.Load(); got != 4*count {
		t.Errorf("received = %d, want %d", got, 4*count)
	}
}

// checkBytes checks what t has counted: sent and received in all, by peer and
// by other.
func checkBytes(t *testing.T, name string, got router.Traffic, want [3][2]uint64) {
	t.Helper()
	for i, b := range []*router.Bytes{got.Total, got.Peers[0], got.Peers[1]} {
		if n := [2]uint64{b.Sent.Load(), b.Received.Load()}; n != want[i] {
			t.Errorf("%s: %s sent and received %d, want %d", name, []string{"all", "peer", "other"}[i], n, want[i])
		}
	}
}

// TestBytes checks that the whole length of each IP packet counts, for the
// peer that it was sent to or came from, but not that of dropped ones.
func TestBytes(t *testing.T) {
	d := &failingTUN{Device: nattest.New()}
	defer d.Close()
	d.writes = 3 // the next ones do not fail
	e := New(d, nil)
	busy := false
	take := sender(func([]byte) bool { return !busy })
	a, b := openPort("a", take), openPort("b", take)
	ta, tb := newTraffic(), newTraffic()
	e.SetSnapshot(countingTables(a, b, ta, tb))
	pkt := func(src, dst [4]byte, size int) []byte {
		return datagram(src, dst, udp, 0, make([]byte, size-28))
	}

	outbound(e, pkt(local, peer, 100)) // a's
	outbound(e, pkt(local, fake, 201)) // b's
	outbound(e, pkt(local, fake, 1280))
	outbound(e, pkt(local, other, 28))
	unreached := icmpError(local, fake, unreachable, pkt(fake, local, 28))
	outbound(e, unreached)
	inbound(e.Receiver(a), pkt(peer, selfA, 99))
	inbound(e.Receiver(b), pkt(peer, selfB, 1000), pkt(peer, selfB, 1001), pkt(other, selfB, 50), pkt(peer, selfB, 1002))
	wantA := [3][2]uint64{{100, 99}, {100, 99}, {}}
	wantB := [3][2]uint64{{201 + 1280 + 28, 3053}, {201 + 1280, 3003}, {28, 50}}
	wantB[0][0] += uint64(len(unreached))
	wantB[1][0] += uint64(len(unreached))
	checkBytes(t, "a", ta, wantA)
	checkBytes(t, "b", tb, wantB)

	busy = true
	outbound(e, pkt(local, peer, 100))
	busy = false
	outbound(e, pkt(local, local, 100))
	outbound(e, pkt(local, selfA, 100))
	outbound(e, pkt(other, fake, 100))
	outbound(e, pkt(local, fake, 100)[:99])
	inbound(e.Receiver(a), pkt(other, selfA, 100), pkt(peer, selfB, 100), icmpError(peer, selfA, redirect, pkt(selfA, peer, 28)))
	b.SetInbound(false)
	syn := datagram(peer, selfB, tcp, 0, nil)
	syn[33] = 2
	inbound(e.Receiver(b), syn)
	b.SetInbound(true)
	counters(t, &a.Counters, 1, 1, map[string]uint64{"queue_full": 1, "bad_source": 2, "bad_destination": 1})
	counters(t, &b.Counters, 4, 4, map[string]uint64{"inbound": 1})
	checkBytes(t, "a, after drops", ta, wantA)
	checkBytes(t, "b, after drops", tb, wantB)

	// The first and the third of these cannot be written.
	d.writes = 0
	inbound(e.Receiver(b), pkt(peer, selfB, 100), pkt(other, selfB, 200), pkt(peer, selfB, 400), pkt(peer, selfB, 800))
	wantB[0][1] += 1000
	wantB[1][1] += 800
	wantB[2][1] += 200
	checkBytes(t, "b, after failed writes", tb, wantB)
}

// sinkTUN takes everything that is written to it at once.
type sinkTUN struct{ *nattest.Device }

func (sinkTUN) Write(bufs [][]byte, offset int) (int, error) { return len(bufs), nil }

// TestConcurrentBytes sends to two networks while several goroutines deliver
// packets from each and the tables change. Not one byte may be missing.
func TestConcurrentBytes(t *testing.T) {
	d := sinkTUN{nattest.New()}
	defer d.Close()
	e := New(d, nil)
	ok := sender(func([]byte) bool { return true })
	a, b := openPort("a", ok), openPort("b", ok)
	ta, tb := newTraffic(), newTraffic()
	snapshots := []*router.Snapshot{countingTables(a, b, ta, tb), countingTables(a, b, ta, tb)}
	e.SetSnapshot(snapshots[0])
	run := make(chan error, 1)
	go func() { run <- e.Run() }()
	stop := make(chan struct{})
	var updates, traffic sync.WaitGroup
	updates.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				e.SetSnapshot(snapshots[i%2])
				runtime.Gosched()
			}
		}
	})

	const rounds = 300
	var wantA, wantB [3][2]uint64
	deliver := func(p *router.Port, want *[3][2]uint64, pkts ...[]byte) {
		for _, pkt := range pkts {
			from := 1
			if packet(pkt).src() == other {
				from = 2
			}
			want[0][1] += rounds * uint64(len(pkt))
			want[from][1] += rounds * uint64(len(pkt))
		}
		r := e.Receiver(p)
		traffic.Go(func() {
			for range rounds {
				inbound(r, slices.Clone(pkts)...)
			}
		})
	}
	size := func(n int) []byte { return make([]byte, n) }
	for i := range 3 {
		deliver(a, &wantA, datagram(peer, selfA, udp, 0, size(i)), datagram(peer, selfA, udp, 0, size(1000+i)))
		deliver(b, &wantB, datagram(peer, selfB, udp, 0, size(10+i)), datagram(other, selfB, udp, 0, size(700)), datagram(other, selfB, udp, 0, size(701+i)))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for i := range rounds {
		for _, to := range []struct {
			dst  [4]byte
			want *[3][2]uint64
			peer int
		}{{peer, &wantA, 1}, {fake, &wantB, 1}, {other, &wantB, 2}} {
			pkt := datagram(local, to.dst, udp, 0, size(i+to.peer))
			to.want[0][0] += uint64(len(pkt))
			to.want[to.peer][0] += uint64(len(pkt))
			if err := d.Inject(ctx, pkt); err != nil {
				t.Fatal(err)
			}
		}
	}
	traffic.Wait()
	for a.Counters.Sent.Load()+b.Counters.Sent.Load() < 3*rounds && ctx.Err() == nil {
		time.Sleep(time.Millisecond)
	}
	d.Close()
	if err := <-run; err != nil {
		t.Fatal(err)
	}
	close(stop)
	updates.Wait()
	checkBytes(t, "a", ta, wantA)
	checkBytes(t, "b", tb, wantB)
	counters(t, &a.Counters, rounds, 3*2*rounds, nil)
	counters(t, &b.Counters, 2*rounds, 3*3*rounds, nil)
}

// discardTUN and sender isolate the cost of the engine from external I/O.
type discardTUN struct{ tun.Device }

func (discardTUN) Write(bufs [][]byte, offset int) (int, error) { return len(bufs), nil }

func testEngine(open bool) (*Engine, *router.Port) {
	e := New(discardTUN{}, nil)
	ok := sender(func([]byte) bool { return true })
	b := &router.Port{Filter: NewFilter(), Sender: ok}
	b.SetInbound(open)
	e.SetSnapshot(tables(openPort("", ok), b))
	return e, b
}

func FuzzPackets(f *testing.F) {
	e, b := testEngine(true)
	r := e.Receiver(b)
	f.Add([]byte{})
	f.Add([]byte{0x60})
	f.Add(datagram(local, fake, tcp, 0, nil))
	f.Add(datagram(local, local, icmp, 0, nil))
	f.Add(datagram(peer, selfB, udp, 4, []byte("test")))
	f.Add(icmpError(peer, selfB, redirect, nil))
	f.Add(icmpError(peer, selfB, timeExceeded, datagram(selfB, peer, tcp, 0, nil)))
	f.Add(icmpError(local, fake, unreachable, datagram(fake, local, udp, 0, nil)[:28]))
	f.Add(ipv4(peer, selfB, icmp, 0, 1, []byte{3}))
	f.Fuzz(func(t *testing.T, data []byte) {
		outbound(e, data)
		inbound(r, data)
	})
}

func BenchmarkOutbound(b *testing.B) {
	e, p := testEngine(true)
	benchmarkOutbound(b, e, p, fake)
}

func benchmarkOutbound(b *testing.B, e *Engine, p *router.Port, dst [4]byte) {
	before := p.Counters.Sent.Load()
	pkt := datagram(local, dst, tcp, 0, make([]byte, 1240))
	bufs := [][]byte{make([]byte, len(pkt)+4)}
	b.ReportAllocs()
	for b.Loop() {
		copy(bufs[0][4:], pkt[:40])
		e.outbound(bufs, 4)
	}
	if p.Counters.Sent.Load()-before != uint64(b.N) {
		b.Fatal("outbound packet lost")
	}
}

func BenchmarkInbound(b *testing.B) {
	e, p := testEngine(true)
	benchmarkInbound(b, e, p, peer, selfB)
}

func BenchmarkNewFilter(b *testing.B) {
	e, p := testEngine(false)
	b.Run("Outbound", func(b *testing.B) { benchmarkOutbound(b, e, p, fake) })
	b.Run("Inbound", func(b *testing.B) { benchmarkInbound(b, e, p, peer, selfB) })
	b.Run("InboundParallel", func(b *testing.B) { benchmarkInboundParallel(b, e, p, 1) })
	b.Run("InboundParallelBatch32", func(b *testing.B) { benchmarkInboundParallel(b, e, p, 32) })
	b.Run("InboundDrop", func(b *testing.B) {
		before := p.Counters.Dropped()["inbound"]
		r := e.Receiver(p)
		pkt := datagram(peer, selfB, tcp, 0, make([]byte, 1240))
		pkt[33] = 2
		bufs := [][]byte{make([]byte, len(pkt)+4)}
		b.ReportAllocs()
		for b.Loop() {
			copy(bufs[0][4:], pkt[:40])
			r(bufs, 4)
		}
		if p.Counters.Dropped()["inbound"]-before != uint64(b.N) {
			b.Fatal("inbound SYN not dropped")
		}
	})
}

// Four simultaneous receivers on one port, each with its own buffers.
func benchmarkInboundParallel(b *testing.B, e *Engine, p *router.Port, batch int) {
	before := p.Counters.Received.Load()
	r := e.Receiver(p)
	pkt := datagram(peer, selfB, tcp, 0, make([]byte, 1240))
	var wg sync.WaitGroup
	b.ReportAllocs()
	b.ResetTimer()
	for i := range 4 {
		wg.Go(func() {
			bufs := make([][]byte, batch)
			for j := range bufs {
				bufs[j] = make([]byte, len(pkt)+4)
			}
			for j := i * batch; j < b.N; j += 4 * batch {
				group := bufs[:min(batch, b.N-j)]
				for _, buf := range group {
					copy(buf[4:], pkt[:40])
				}
				r(group, 4)
			}
		})
	}
	wg.Wait()
	if p.Counters.Received.Load()-before != uint64(b.N) {
		b.Fatal("inbound packet lost")
	}
}

func BenchmarkFilterUDP(b *testing.B) {
	out := udpPacket(selfB, peer, 9, 8, 0, 0)
	in := udpPacket(peer, selfB, 8, 9, 0, 0)
	b.Run("ExistingFlow/Sent", func(b *testing.B) {
		f := NewFilter()
		f.Sent(out)
		b.ReportAllocs()
		for b.Loop() {
			f.Sent(out)
		}
	})
	b.Run("ExistingFlow/Admit", func(b *testing.B) {
		f := NewFilter()
		f.Sent(out)
		b.ReportAllocs()
		for b.Loop() {
			if !f.Admit(in, false) {
				b.Fatal("reply refused")
			}
		}
	})
	b.Run("NewFlow/FullCache", func(b *testing.B) {
		f := NewFilter()
		p := udpPacket(selfB, peer, 1, 8, 0, 0)
		clear(p[26:28]) // checksum disabled as ports change
		var port uint16
		send := func() {
			port++
			if port == 0 {
				port++
			}
			binary.BigEndian.PutUint16(p[20:], port)
			f.Sent(p)
		}
		// Cycle through all ports once to warm the LRU and its backing map.
		// Each timed packet then replaces a different entry in a full cache.
		for range 65535 {
			send()
		}
		b.ReportAllocs()
		for b.Loop() {
			send()
		}
	})
}

func benchmarkInbound(b *testing.B, e *Engine, p *router.Port, remote, self [4]byte) {
	before := p.Counters.Received.Load()
	r := e.Receiver(p)
	pkt := datagram(remote, self, tcp, 0, make([]byte, 1240))
	bufs := [][]byte{make([]byte, len(pkt)+4)}
	b.ReportAllocs()
	for b.Loop() {
		copy(bufs[0][4:], pkt[:40])
		r(bufs, 4)
	}
	if p.Counters.Received.Load()-before != uint64(b.N) {
		b.Fatal("inbound packet lost")
	}
}

func BenchmarkLarge(b *testing.B) {
	q := routertest.Large()
	p := q.Nets[1].Port
	p.Sender = sender(func([]byte) bool { return true })
	p.Filter = NewFilter()
	p.SetInbound(true)
	q.Traffic = make(map[*router.Port]router.Traffic)
	for _, n := range q.Nets {
		t := router.Traffic{Total: new(router.Bytes)}
		for range n.Status.Peers {
			t.Peers = append(t.Peers, new(router.Bytes))
		}
		q.Traffic[n.Port] = t
	}
	s := router.Compute(q).Snapshot
	e := New(discardTUN{}, nil)
	e.SetSnapshot(s)
	remote := [4]byte{10, 0, 199, 23}
	mapped, ok := s.Net(p).Local(remote)
	if !ok {
		b.Fatal("no mapping")
	}
	b.Run("Outbound", func(b *testing.B) {
		benchmarkOutbound(b, e, p, mapped)
	})
	b.Run("Inbound", func(b *testing.B) {
		benchmarkInbound(b, e, p, remote, s.Net(p).Self())
	})
}
