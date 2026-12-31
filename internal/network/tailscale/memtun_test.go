package tailscale

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"tailscale.com/net/tsaddr"
)

var _ tun.Device = (*memTUN)(nil)

func TestMemTUN(t *testing.T) {
	d := newMemTUN(nil)

	if ev := <-d.Events(); ev != tun.EventUp {
		t.Errorf("first event = %v, want EventUp", ev)
	}
	if mtu, _ := d.MTU(); mtu != 1280 {
		t.Errorf("MTU = %d, want 1280", mtu)
	}
	name, _ := d.Name()
	if _, err := net.InterfaceByName(name); err == nil {
		t.Errorf("Name %q is a real interface; tsnet would bind peerapi to it", name)
	}
	if d.File() != nil {
		t.Error("File is not nil")
	}

	pkt := make([]byte, 100)
	if n, err := d.Write([][]byte{pkt, pkt}, 10); n != 2 || err != nil {
		t.Errorf("Write = %d, %v; want 2, nil (dropped: no receiver)", n, err)
	}

	readDone := make(chan error, 1)
	go func() {
		n, _, err := read(d)
		if n != 0 {
			t.Errorf("Read returned %d packets", n)
		}
		readDone <- err
	}()
	select {
	case err := <-readDone:
		t.Fatalf("Read returned before Close: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	select {
	case err := <-readDone:
		if err != io.EOF {
			t.Errorf("Read after Close = %v, want EOF", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Read still blocked after Close")
	}
	if _, ok := <-d.Events(); ok {
		t.Error("Events not closed after Close")
	}
	if _, err := d.Write([][]byte{pkt}, 0); err == nil {
		t.Error("Write after Close succeeded")
	}
	if d.send(pkt) {
		t.Error("send after Close = true")
	}
}

// read calls d.Read as wireguard-go does, and returns the packets.
func read(d *memTUN) (int, [][]byte, error) {
	slab := make([]byte, 1<<16)
	meta := make([]tun.ReadPacket, d.BatchSize())
	n, err := d.Read(slab, meta)
	var pkts [][]byte
	for _, m := range meta[:n] {
		pkts = append(pkts, slab[m.Offset:m.Offset+m.Size])
	}
	return n, pkts, err
}

// numbered returns a packet of size bytes that starts with i.
func numbered(i, size int) []byte {
	pkt := bytes.Repeat([]byte{byte(i)}, size)
	binary.BigEndian.PutUint32(pkt, uint32(i))
	return pkt
}

func TestSendQueue(t *testing.T) {
	d := newMemTUN(nil)
	defer d.Close()
	size := func(i int) int { return 20 + i%(memTUNMTU-19) }

	for round := range 2 { // the second round reuses the buffers
		buf := make([]byte, memTUNMTU)
		for i := range sendQueueLen {
			pkt := buf[:copy(buf, numbered(i, size(i)))]
			if !d.send(pkt) {
				t.Fatalf("round %d: send %d = false; the queue holds %d", round, i, sendQueueLen)
			}
			clear(pkt) // send must have copied it
		}

		full := make(chan bool)
		go func() { full <- d.send(buf) }()
		select {
		case ok := <-full:
			if ok {
				t.Error("send with a full queue = true")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("send blocked on a full queue")
		}

		for i := 0; i < sendQueueLen; {
			_, pkts, err := read(d)
			if err != nil || len(pkts) == 0 {
				t.Fatalf("Read = %d packets, %v", len(pkts), err)
			}
			for _, pkt := range pkts {
				if !bytes.Equal(pkt, numbered(i, size(i))) {
					t.Fatalf("round %d: packet %d is %d bytes % x..., want %d bytes", round, i, len(pkt), pkt[:8], size(i))
				}
				i++
			}
		}
	}

	if d.send(nil) {
		t.Error("send of an empty packet = true")
	}
	if d.send(make([]byte, memTUNMTU+1)) {
		t.Error("send of a packet over the MTU = true")
	}
	if len(d.queue) != 0 || len(d.free) != sendQueueLen {
		t.Errorf("%d packets queued and %d buffers free, want 0 and %d", len(d.queue), len(d.free), sendQueueLen)
	}
}

// Read must leave tun.ReadPacketSpacing free around every packet, and never
// go past the slab.
func TestReadLayout(t *testing.T) {
	d := newMemTUN(nil)
	defer d.Close()
	for _, packetsThatFit := range []int{0, 1, 2, 5, 200} {
		for i := range sendQueueLen {
			d.send(numbered(i, memTUNMTU))
		}
		slab := bytes.Repeat([]byte{0xaa}, packetsThatFit*(memTUNMTU+tun.ReadPacketSpacing)+tun.ReadPacketSpacing)
		meta := make([]tun.ReadPacket, readBatch)
		n, err := d.Read(slab, meta)
		if packetsThatFit == 0 {
			if n != 0 || err != tun.ErrTooManySegments {
				t.Errorf("Read without room for a packet = %d, %v", n, err)
			}
			continue
		}
		if want := min(packetsThatFit, readBatch); n != want || err != nil {
			t.Errorf("Read with room for %d packets = %d, %v; want %d", packetsThatFit, n, err, want)
		}
		spacing := bytes.Repeat([]byte{0xaa}, tun.ReadPacketSpacing)
		end := 0
		for i, m := range meta[:n] {
			if !bytes.Equal(slab[end:m.Offset], spacing) {
				t.Errorf("packet %d of %d: %d bytes before it, want %d untouched", i, n, m.Offset-end, len(spacing))
			}
			end = m.Offset + m.Size
		}
		if !bytes.HasPrefix(slab[end:], spacing) {
			t.Errorf("fewer than %d untouched bytes after the last of %d packets", len(spacing), n)
		}
		for len(d.queue) > 0 {
			read(d)
		}
	}
}

func TestSendDoesNotAllocate(t *testing.T) {
	n, err := New(Config{Name: "home", Hostname: "mac"}, Options{StateDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	d := newMemTUN(nil)
	defer d.Close()
	n.dev.Store(d)
	self := netip.MustParseAddr("100.64.0.1")
	pkt := echoRequest(self, netip.MustParseAddr("100.64.0.2"), 1)
	toTsnet := echoRequest(self, tsaddr.TailscaleServiceIP(), 1)
	toTsnet6 := udp6Packet(netip.MustParseAddrPort("[fd7a:115c:a1e0::1]:5555"), netip.AddrPortFrom(tsaddr.TailscaleServiceIPv6(), 53), nil)
	slab := make([]byte, 1<<16)
	meta := make([]tun.ReadPacket, readBatch)
	if avg := testing.AllocsPerRun(5000, func() { // enough to use every buffer
		if !n.Send(pkt) || n.Send(toTsnet) || n.Send(toTsnet6) {
			t.Error("Send = false, or true for a packet to tsnet itself")
		}
		d.Read(slab, meta)
	}); avg != 0 {
		t.Errorf("%v allocations per packet, want 0", avg)
	}
}

// Packets sent from one goroutine keep their order while others send too.
func TestSendOrder(t *testing.T) {
	d := newMemTUN(nil)
	const senders, each = 4, 5000
	var wg sync.WaitGroup
	for s := range senders {
		wg.Go(func() {
			for i := range each {
				pkt := numbered(i, 100)
				pkt[4] = byte(s)
				for !d.send(pkt) {
					time.Sleep(10 * time.Microsecond)
				}
			}
		})
	}
	var next [senders]uint32
	for got := 0; got < senders*each; {
		_, pkts, err := read(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, pkt := range pkts {
			s := pkt[4]
			if i := binary.BigEndian.Uint32(pkt); i != next[s] {
				t.Fatalf("sender %d: got packet %d, want %d", s, i, next[s])
			}
			next[s]++
			got++
		}
	}
	wg.Wait()
	d.Close()
}

// Close must wait for the receiver, and tsnet's goroutines may be writing
// while it does. The receiver may call send.
func TestCloseWaitsForReceiver(t *testing.T) {
	var (
		d       *memTUN
		done    atomic.Bool // set once Close has returned
		late    atomic.Int64
		inside  = make(chan struct{}, 100)
		proceed = make(chan struct{})
	)
	d = newMemTUN(func(bufs [][]byte, offset int) {
		inside <- struct{}{}
		<-proceed
		d.send(bufs[0][offset:])
		if done.Load() {
			late.Add(1)
		}
	})
	pkt := make([]byte, 40)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				if _, err := d.Write([][]byte{append(make([]byte, 16), pkt...)}, 16); err != nil {
					return
				}
			}
		})
		wg.Go(func() {
			for {
				if _, _, err := read(d); err != nil {
					return
				}
			}
		})
	}
	for range 4 {
		<-inside
	}
	closed := make(chan struct{}, 2)
	for range 2 { // each must wait, whichever comes first
		go func() {
			d.Close()
			done.Store(true)
			closed <- struct{}{}
		}()
	}
	running := 2
	select {
	case <-closed:
		running--
		t.Error("Close returned while the receiver was running")
	case <-time.After(100 * time.Millisecond):
	}
	close(proceed)
	for range running {
		select {
		case <-closed:
		case <-time.After(10 * time.Second):
			t.Fatal("Close did not return")
		}
	}
	wg.Wait()
	if n := late.Load(); n != 0 {
		t.Errorf("the receiver was running %d times after Close returned", n)
	}
}
