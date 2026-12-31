// Package nattest provides a local TUN for tests that do not change the OS.
package nattest

import (
	"bytes"
	"context"
	"os"
	"sync"

	"github.com/tailscale/wireguard-go/tun"
)

// Device is an in-memory tun.Device. All methods are safe for concurrent use.
type Device struct {
	out, in chan []byte
	events  chan tun.Event
	done    chan struct{}
	once    sync.Once
}

var _ tun.Device = (*Device)(nil)

// New returns an up device with a bounded queue in each direction.
func New() *Device {
	d := &Device{
		out:    make(chan []byte, 64),
		in:     make(chan []byte, 64),
		events: make(chan tun.Event, 1),
		done:   make(chan struct{}),
	}
	d.events <- tun.EventUp
	return d
}

// Inject queues a copy of an outbound IP packet for Read.
func (d *Device) Inject(ctx context.Context, pkt []byte) error {
	return d.put(ctx, d.out, pkt)
}

// Receive waits for a packet written to the local host. The caller owns it.
func (d *Device) Receive(ctx context.Context) ([]byte, error) {
	return d.get(ctx, d.in)
}

func (d *Device) put(ctx context.Context, queue chan<- []byte, pkt []byte) error {
	select {
	case <-d.done:
		return os.ErrClosed
	default:
	}
	select {
	case <-d.done:
		return os.ErrClosed
	case <-ctx.Done():
		return ctx.Err()
	case queue <- bytes.Clone(pkt):
		return nil
	}
}

func (d *Device) get(ctx context.Context, queue <-chan []byte) ([]byte, error) {
	select {
	case <-d.done:
		return nil, os.ErrClosed
	default:
	}
	select {
	case <-d.done:
		return nil, os.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	case pkt := <-queue:
		return pkt, nil
	}
}

func (d *Device) Read(slab []byte, packets []tun.ReadPacket) (int, error) {
	pkt, err := d.get(context.Background(), d.out)
	if err != nil {
		return 0, err
	}
	if len(slab) < len(pkt)+2*tun.ReadPacketSpacing || len(packets) == 0 {
		return 0, tun.ErrTooManySegments
	}
	copy(slab[tun.ReadPacketSpacing:], pkt)
	packets[0] = tun.ReadPacket{Offset: tun.ReadPacketSpacing, Size: len(pkt)}
	return 1, nil
}

func (d *Device) Write(bufs [][]byte, offset int) (int, error) {
	for i, buf := range bufs {
		if err := d.put(context.Background(), d.in, buf[offset:]); err != nil {
			return i, err
		}
	}
	return len(bufs), nil
}

func (d *Device) File() *os.File           { return nil }
func (d *Device) MTU() (int, error)        { return 1280, nil }
func (d *Device) Name() (string, error)    { return "polynet-test0", nil }
func (d *Device) Events() <-chan tun.Event { return d.events }
func (d *Device) BatchSize() int           { return 1 }

// Close unblocks pending operations and closes Events. Safe to call twice.
func (d *Device) Close() error {
	// Leave the data channels open: senders may still be selecting on them.
	d.once.Do(func() {
		close(d.done)
		close(d.events)
	})
	return nil
}
