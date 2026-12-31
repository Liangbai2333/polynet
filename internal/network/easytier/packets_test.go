package easytier

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

const (
	protoICMP = 1
	protoTCP  = 6
	protoUDP  = 17
)

// ipv4 returns an IPv4 packet with this payload. frag is the header's field
// for fragments.
func ipv4(proto byte, src, dst string, frag uint16, payload []byte) []byte {
	b := make([]byte, 20, 20+len(payload))
	b[0], b[8], b[9] = 4<<4|5, 64, proto
	binary.BigEndian.PutUint16(b[2:], uint16(20+len(payload)))
	binary.BigEndian.PutUint16(b[6:], frag)
	s, d := netip.MustParseAddr(src).As4(), netip.MustParseAddr(dst).As4()
	copy(b[12:], s[:])
	copy(b[16:], d[:])
	return append(b, payload...)
}

// ports returns the start of a TCP or UDP header.
func ports(src, dst uint16) []byte {
	return binary.BigEndian.AppendUint16(binary.BigEndian.AppendUint16(nil, src), dst)
}

func withOptions(pkt []byte) []byte {
	b := slices.Concat(pkt[:20], make([]byte, 8), pkt[20:])
	b[0] = 4<<4 | 7
	return b
}

func TestLaneOf(t *testing.T) {
	const (
		self, peer   = "10.144.144.5", "10.144.144.7"
		more         = 0x2000 // more fragments follow
		dontFragment = 0x4000
	)
	// Each set has packets that must share a lane, for 200 pairs of ports.
	for _, tt := range []struct {
		name string
		set  func(src, dst uint16) [][]byte
	}{
		{"one TCP connection", func(src, dst uint16) [][]byte {
			return [][]byte{
				ipv4(protoTCP, self, peer, 0, ports(src, dst)),
				ipv4(protoTCP, self, peer, dontFragment, append(ports(src, dst), make([]byte, 1000)...)),
				withOptions(ipv4(protoTCP, self, peer, 0, append(ports(src, dst), make([]byte, 16)...))),
			}
		}},
		{"the fragments of a packet", func(src, dst uint16) [][]byte {
			return [][]byte{
				ipv4(protoUDP, self, peer, more, append(ports(src, dst), make([]byte, 1252)...)),
				ipv4(protoUDP, self, peer, more|157, append(ports(dst, src), make([]byte, 1252)...)),
				ipv4(protoUDP, self, peer, 314, ports(src^dst, 7)),
			}
		}},
		{"ICMP", func(src, dst uint16) [][]byte {
			return [][]byte{
				ipv4(protoICMP, self, peer, 0, ports(src, dst)),
				ipv4(protoICMP, self, peer, 0, ports(dst, src)),
			}
		}},
		{"cut off in the ports", func(src, dst uint16) [][]byte {
			return [][]byte{
				ipv4(protoTCP, self, peer, 0, ports(src, dst)[:3]),
				ipv4(protoTCP, self, peer, 0, nil),
			}
		}},
	} {
		for i := range uint16(200) {
			set := tt.set(40000+i, 7+i*3)
			for _, pkt := range set[1:] {
				if a, b := laneOf(set[0]), laneOf(pkt); a != b {
					t.Fatalf("%s: % x and % x go to lanes %d and %d", tt.name, set[0][:min(28, len(set[0]))], pkt[:min(28, len(pkt))], a, b)
				}
			}
		}
	}

	// Many connections use all lanes about equally, whatever differs.
	for name, pkt := range map[string]func(i int) []byte{
		"the TCP source port": func(i int) []byte { return ipv4(protoTCP, self, peer, 0, ports(uint16(40000+i), 443)) },
		"the UDP destination port": func(i int) []byte {
			return ipv4(protoUDP, self, peer, dontFragment, ports(40000, uint16(i)))
		},
		"the port behind options": func(i int) []byte {
			return withOptions(ipv4(protoTCP, self, peer, 0, ports(uint16(40000+i), 443)))
		},
		"the peer": func(i int) []byte {
			return ipv4(protoICMP, self, fmt.Sprintf("10.144.%d.%d", i/200, i%200+1), 0, ports(0, 0))
		},
		"the source": func(i int) []byte {
			return ipv4(protoICMP, fmt.Sprintf("10.144.%d.%d", i/200, i%200+1), peer, 0, ports(0, 0))
		},
		"the protocol": func(i int) []byte { return ipv4(byte(i), self, peer, 0, ports(1, 2)) },
	} {
		n := 4000
		if name == "the protocol" {
			n = 256
		}
		var count [sendLanes]int
		for i := range n {
			count[laneOf(pkt(i))]++
		}
		for lane, c := range count {
			if c < n/sendLanes/2 {
				t.Errorf("%s differs in %d packets, and lane %d gets only %d of them: %v", name, n, lane, c, count)
			}
		}
	}
}

// fakeInstance is an instance whose SendPacket keeps copies of the packets
// and waits for proceed, if there is one.
type fakeInstance struct {
	proceed chan struct{}
	err     func(pkt []byte) error

	mu    sync.Mutex
	pkts  [][]byte
	early int // packets whose buffer was up for another one already
}

func (f *fakeInstance) SendPacket(ctx context.Context, pkt []byte) error {
	if f.proceed != nil {
		<-f.proceed
	}
	// The pool gives back first what the same goroutine put there last.
	other := buffers.Get().(*[maxSend]byte)
	f.mu.Lock()
	defer f.mu.Unlock()
	if &other[0] == &pkt[0] {
		f.early++
	}
	f.pkts = append(f.pkts, slices.Clone(pkt))
	if f.err != nil {
		return f.err(pkt)
	}
	return nil
}

func (f *fakeInstance) sent() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.pkts)
}

// runOutbound runs o's lanes until the test ends.
func runOutbound(t testing.TB, o *outbound, inst packetSender) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, lane := range o.lanes {
		wg.Go(func() { o.run(ctx, lane, inst) })
	}
	t.Cleanup(func() {
		cancel()
		wg.Wait()
	})
}

func eventually(t testing.TB, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited 10 seconds for %s", what)
		}
	}
}

func discard() *slog.Logger { return slog.New(slog.DiscardHandler) }

func TestOutboundFull(t *testing.T) {
	inst := &fakeInstance{proceed: make(chan struct{})}
	o := newOutbound(discard(), newRedactor())
	release := sync.OnceFunc(func() { close(inst.proceed) })
	runOutbound(t, o, inst)
	t.Cleanup(release) // before the lanes are waited for

	conn := func(src uint16) func(i int) []byte {
		return func(i int) []byte {
			return ipv4(protoTCP, "10.144.144.5", "10.144.144.7", 0, append(ports(src, 443), byte(i), byte(i>>8)))
		}
	}
	a, b := conn(40000), conn(40001)
	for src := uint16(40002); laneOf(a(0)) == laneOf(b(0)); src++ {
		b = conn(src)
	}

	defer time.AfterFunc(20*time.Second, func() { panic("send blocks") }).Stop()
	// The goroutine of the lane takes the first one.
	pkt := a(0)
	if !o.send(pkt) {
		t.Fatal("send = false on an empty lane")
	}
	clear(pkt) // send has copied it
	eventually(t, "the lane to start", func() bool { return len(o.lanes[laneOf(a(0))]) == 0 })
	for i := 1; i <= laneLen; i++ {
		if !o.send(a(i)) {
			t.Fatalf("send = false with %d packets waiting", i-1)
		}
	}
	for range 3 {
		if o.send(a(9999)) {
			t.Error("send = true on a full lane")
		}
	}
	if !o.send(b(0)) {
		t.Error("a full lane keeps packets out of the others")
	}

	release()
	eventually(t, "the packets", func() bool { return len(inst.sent()) >= laneLen+2 })
	i := 0
	for _, pkt := range inst.sent() {
		if bytes.Equal(pkt, b(0)) {
			continue
		}
		if !bytes.Equal(pkt, a(i)) {
			t.Fatalf("packet %d is % x, want % x", i, pkt, a(i))
		}
		i++
	}
	if i != laneLen+1 {
		t.Errorf("%d packets arrived, want %d", i, laneLen+1)
	}
	if !o.send(a(0)) {
		t.Error("send = false after the lane has emptied")
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.early > 0 {
		t.Errorf("the buffers of %d packets were free before SendPacket returned", inst.early)
	}
}

// A sender can wake up with both a queued packet and cancellation ready.
// Neither the retiring instance nor its replacement should see that packet.
func TestOutboundRetired(t *testing.T) {
	o := newOutbound(discard(), newRedactor())
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	sent := make(signal, laneLen)
	pkt := ipv4(protoICMP, "10.144.144.5", "10.144.144.7", 0, nil)
	for range laneLen {
		if !o.send(pkt) {
			t.Fatal("lane unexpectedly full")
		}
	}
	for range 64 {
		o.run(ctx, o.lanes[laneOf(pkt)], sent)
	}
	if len(sent) != 0 {
		t.Fatalf("sent %d packets after cancellation", len(sent))
	}
}

func TestOutboundTakes(t *testing.T) {
	inst := &fakeInstance{}
	o := newOutbound(discard(), newRedactor())
	runOutbound(t, o, inst)
	full := ipv4(protoUDP, "10.144.144.5", "10.144.144.7", 0, make([]byte, maxSend-20))
	var want [][]byte
	for _, tt := range []struct {
		name string
		pkt  []byte
		want bool
	}{
		{"nothing", nil, false},
		{"one byte", full[:1], false},
		{"less than a header", full[:19], false},
		{"a header", full[:20], true},
		{"the longest", full, true},
		{"too long", append(slices.Clone(full), 0), false},
		{"IPv6", append([]byte{6 << 4}, full[1:]...), false},
	} {
		if got := o.send(tt.pkt); got != tt.want {
			t.Errorf("%s: send = %v, want %v", tt.name, got, tt.want)
		}
		if tt.want {
			want = append(want, tt.pkt)
			eventually(t, tt.name, func() bool { return slices.EqualFunc(inst.sent(), want, bytes.Equal) })
		}
	}
}

// A network that is closed while its instance starts does not send.
func TestAttach(t *testing.T) {
	pkt := ipv4(protoICMP, "10.144.144.5", "10.144.144.7", 0, nil)
	for _, closed := range []bool{false, true} {
		n, err := New(validConfig(), Options{Host: NewHost(nil, nil)})
		if err != nil {
			t.Fatal(err)
		}
		if closed {
			n.Close()
		}
		n.attach(nil, newOutbound(discard(), newRedactor()))
		if got := n.Send(pkt); got == closed {
			t.Errorf("closed: %v, Send = %v", closed, got)
		}
		n.Close()
		if n.Send(pkt) {
			t.Error("Send after Close = true")
		}
	}
}

// The errors of SendPacket come with every packet. They must not fill the
// log, and stay below what is logged by default.
func TestSendErrors(t *testing.T) {
	rec := &recorder{level: LevelTrace}
	r := newRedactor()
	defer r.add(testSecret)()
	inst := &fakeInstance{err: func(pkt []byte) error {
		if pkt[1] == 1 {
			return errors.New("another error with " + testSecret)
		}
		return errors.New("some error")
	}}
	o := newOutbound(slog.New(rec), r)
	runOutbound(t, o, inst)
	pkt := ipv4(protoICMP, "10.144.144.5", "10.144.144.7", 0, nil)
	send := func(n int) []slog.Record {
		t.Helper()
		before := len(inst.sent())
		for range n {
			if !o.send(pkt) {
				t.Fatal("send = false")
			}
		}
		// The last error may not be logged yet.
		eventually(t, "the packets", func() bool { return len(inst.sent()) == before+n })
		time.Sleep(20 * time.Millisecond)
		rec.mu.Lock()
		defer rec.mu.Unlock()
		out := rec.records
		rec.records = nil
		return out
	}
	check := func(got []slog.Record, want ...string) {
		t.Helper()
		var texts []string
		for _, g := range got {
			if g.Level != slog.LevelDebug {
				t.Errorf("logged at %v", g.Level)
			}
			g.Attrs(func(a slog.Attr) bool { texts = append(texts, a.String()); return true })
		}
		if !slices.Equal(texts, want) {
			t.Errorf("logged %q, want %q", texts, want)
		}
	}
	check(send(200), "err=some error")
	check(send(200))
	pkt[1] = 1
	check(send(200), "err=another error with <redacted>")
	pkt[1] = 0
	check(send(1), "err=some error")
	o.errors.mu.Lock()
	o.errors.at = o.errors.at.Add(-time.Minute)
	o.errors.mu.Unlock()
	check(send(200), "err=some error")
}

// source gives packets to receivePackets, then io.EOF.
type source struct{ pkts [][]byte }

func (s *source) ReceivePacket(context.Context) ([]byte, error) {
	if len(s.pkts) == 0 {
		return nil, io.EOF
	}
	pkt := s.pkts[0]
	s.pkts = s.pkts[1:]
	return pkt, nil
}

func TestReceivePackets(t *testing.T) {
	var want [][]byte
	for i, n := range []int{20, 1280, 1, 9000, 1956, 65535, 100} {
		want = append(want, bytes.Repeat([]byte{byte(i + 1)}, n))
	}
	in := &source{pkts: slices.Clone(want)}
	var got [][]byte
	receivePackets(context.Background(), in, func(bufs [][]byte, offset int) {
		if len(bufs) != 1 || offset < network.ReceiveHeadroom {
			t.Fatalf("%d packets at offset %d", len(bufs), offset)
		}
		got = append(got, slices.Clone(bufs[0][offset:]))
		// Use every freedom that a Receiver has, or none.
		if len(got)%2 == 0 {
			clear(bufs[0][offset-network.ReceiveHeadroom:])
			bufs[0] = nil
		}
	})
	if !slices.EqualFunc(got, want, bytes.Equal) {
		t.Errorf("got %d packets, want %d with the same contents", len(got), len(want))
	}
}

type endless []byte

func (e endless) ReceivePacket(ctx context.Context) ([]byte, error) { return e, ctx.Err() }

func TestAllocations(t *testing.T) {
	if RaceDetector() {
		t.Skip("with the race detector, sync.Pool drops buffers on purpose")
	}
	pkt := ipv4(protoTCP, "10.144.144.5", "10.144.144.7", 0, make([]byte, 1000))
	t.Run("send", func(t *testing.T) {
		o := newOutbound(discard(), newRedactor())
		sent := make(chan struct{})
		runOutbound(t, o, signal(sent))
		if n := testing.AllocsPerRun(10000, func() {
			if !o.send(pkt) {
				t.Fatal("send = false")
			}
			<-sent
		}); n != 0 {
			t.Errorf("%v allocations for each packet", n)
		}
	})
	t.Run("receive", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		received, next := make(chan struct{}), make(chan struct{})
		go receivePackets(ctx, endless(pkt), func([][]byte, int) {
			received <- struct{}{}
			<-next
		})
		if n := testing.AllocsPerRun(10000, func() { <-received; next <- struct{}{} }); n != 0 {
			t.Errorf("%v allocations for each packet", n)
		}
		<-received
		cancel()
		close(next)
	})
}

// signal is an instance that only says when it got a packet.
type signal chan struct{}

func (s signal) SendPacket(context.Context, []byte) error { s <- struct{}{}; return nil }

// BenchmarkSend is what one packet costs without EasyTier: Send and the
// goroutine that takes it from the lane.
func BenchmarkSend(b *testing.B) {
	o := newOutbound(discard(), newRedactor())
	sent := make(chan struct{}, laneLen)
	runOutbound(b, o, signal(sent))
	pkt := ipv4(protoTCP, "10.144.144.5", "10.144.144.7", 0, make([]byte, maxSend-20))
	b.SetBytes(maxSend)
	b.ReportAllocs()
	waiting := 0
	for b.Loop() {
		for !o.send(pkt) {
			<-sent
			waiting--
		}
		waiting++
		for waiting > laneLen/2 {
			<-sent
			waiting--
		}
	}
	for ; waiting > 0; waiting-- {
		<-sent
	}
}
