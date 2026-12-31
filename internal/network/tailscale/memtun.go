package tailscale

// memTUN is adapted from chanTUN in tailscale.com/tsnet/tsnet_test.go.
// Copyright (c) Tailscale Inc & contributors. BSD-3-Clause.

import (
	"errors"
	"io"
	"os"
	"slices"
	"sync"

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/network"
)

// memTUNName is what memTUN reports as its name. It must not be the name of
// a real interface: tsnet looks the name up to bind peerapi
// (docs/architecture.md, "How packets travel inside each network").
const memTUNName = "polynet-mem0"

// memTUNMTU is Tailscale's MTU, and the longest packet send takes.
const memTUNMTU = 1280

// Both were chosen by measuring, with BenchmarkThroughput and bursts of
// packets 3 µs apart.
const (
	// sendQueueLen is how many outbound packets wait for tsnet before send
	// drops them. It takes a burst of 2048 packets without a drop, because
	// tsnet reads meanwhile. At 1.2 Gbit/s, a full queue delays packets by
	// 8 ms.
	sendQueueLen = 1024

	// readBatch is the most packets one Read returns. Compared to 1, tsnet
	// uses about 14% less CPU time on macOS, and is about four times as fast
	// on Linux, where it can hand a batch to the kernel at once. 128 is no
	// better.
	readBatch = 32
)

var errMemTUNClosed = errors.New("memory TUN closed")

// memTUN is an in-memory tun.Device for tsnet's custom-TUN mode. tsnet reads
// the packets given to send, and what it writes goes to a network.Receiver.
type memTUN struct {
	events  chan tun.Event
	receive network.Receiver // nil: drop inbound packets

	// Each buffer is in free, in queue, or held by a running send or Read.
	// Both channels have room for all of them, so putting one back never
	// blocks.
	free  chan []byte
	queue chan []byte // outbound packets, oldest first

	closeOnce sync.Once
	closed    chan struct{}

	// receiving is held for reading while receive runs, so that Close can
	// wait for it.
	receiving sync.RWMutex
}

func newMemTUN(receive network.Receiver) *memTUN {
	t := &memTUN{
		events:  make(chan tun.Event, 1),
		receive: receive,
		free:    make(chan []byte, sendQueueLen),
		queue:   make(chan []byte, sendQueueLen),
		closed:  make(chan struct{}),
	}
	slab := make([]byte, sendQueueLen*memTUNMTU)
	for b := range slices.Chunk(slab, memTUNMTU) {
		t.free <- b
	}
	t.events <- tun.EventUp
	return t
}

// send queues a copy of pkt for tsnet to read. It never blocks. It reports
// false if it dropped pkt: the queue is full, the device is closed, or pkt
// is empty or longer than the MTU.
func (t *memTUN) send(pkt []byte) bool {
	if len(pkt) == 0 || len(pkt) > memTUNMTU || t.isClosed() {
		return false
	}
	select {
	case b := <-t.free:
		t.queue <- b[:copy(b[:memTUNMTU], pkt)]
		return true
	default:
		return false
	}
}

// File reports that the device has no file descriptor.
func (t *memTUN) File() *os.File { return nil }

// Read waits for a packet, then returns as many as are queued and fit, up
// to readBatch.
func (t *memTUN) Read(slab []byte, packets []tun.ReadPacket) (int, error) {
	if t.isClosed() {
		return 0, io.EOF
	}
	n, off := 0, tun.ReadPacketSpacing
	for n < min(readBatch, len(packets)) && off+memTUNMTU+tun.ReadPacketSpacing <= len(slab) {
		var b []byte
		if n == 0 {
			select {
			case b = <-t.queue:
			case <-t.closed:
				return 0, io.EOF
			}
		} else {
			select {
			case b = <-t.queue:
			default:
				return n, nil
			}
		}
		packets[n] = tun.ReadPacket{Offset: off, Size: copy(slab[off:], b)}
		off += len(b) + tun.ReadPacketSpacing
		n++
		t.free <- b
	}
	if n == 0 {
		return 0, tun.ErrTooManySegments // no room for even one packet
	}
	return n, nil
}

// Write passes the packets that may come in to the receiver, before it
// returns. tsnet calls it from one goroutine per peer.
func (t *memTUN) Write(bufs [][]byte, offset int) (int, error) {
	t.receiving.RLock()
	defer t.receiving.RUnlock()
	if t.isClosed() {
		return 0, errMemTUNClosed
	}
	if t.receive != nil && len(bufs) > 0 {
		t.receive(bufs, offset)
	}
	return len(bufs), nil
}

func (t *memTUN) MTU() (int, error)        { return memTUNMTU, nil }
func (t *memTUN) Name() (string, error)    { return memTUNName, nil }
func (t *memTUN) Events() <-chan tun.Event { return t.events }
func (t *memTUN) BatchSize() int           { return readBatch }

func (t *memTUN) isClosed() bool {
	select {
	case <-t.closed:
		return true
	default:
		return false
	}
}

// Close stops the device and closes the event channel. It waits for running
// calls to the receiver; there are none after it returns. If another Close is
// running, it waits for that one to finish.
func (t *memTUN) Close() error {
	t.closeOnce.Do(func() {
		t.receiving.Lock()
		defer t.receiving.Unlock()
		close(t.closed)
		close(t.events)
	})
	return nil
}
