// Package nat translates IPv4 packets between the local TUN and joined
// networks using the immutable routing tables published by core.
package nat

import (
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"sync/atomic"

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// Engine has one local reader (Run) and any number of concurrent Receivers.
type Engine struct {
	dev      tun.Device
	log      *slog.Logger
	snapshot atomic.Pointer[router.Snapshot]
	counters router.Counters
}

// New returns an engine for the local TUN dev. It drops everything until SetSnapshot.
func New(dev tun.Device, logger *slog.Logger) *Engine {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Engine{dev: dev, log: logger}
}

// SetSnapshot replaces the tables, at any time. Nil drops everything.
func (e *Engine) SetSnapshot(s *router.Snapshot) { e.snapshot.Store(s) }

// Counters counts packets from this device that belong to no network.
func (e *Engine) Counters() *router.Counters { return &e.counters }

// Run reads the local TUN until it is closed, then returns nil.
func (e *Engine) Run() error {
	packets := make([]tun.ReadPacket, e.dev.BatchSize())
	slab := make([]byte, 65535+(len(packets)+1)*tun.ReadPacketSpacing)
	one := make([][]byte, 1)
	for {
		n, err := e.dev.Read(slab, packets)
		// Read can return packets together with an error.
		for _, pkt := range packets[:n] {
			one[0] = slab[:pkt.Offset+pkt.Size]
			e.outbound(one, pkt.Offset)
		}
		switch {
		case err == nil:
		case errors.Is(err, io.EOF), errors.Is(err, os.ErrClosed), errors.Is(err, net.ErrClosed):
			return nil
		case errors.Is(err, tun.ErrTooManySegments):
			e.log.Debug("local TUN read exceeded buffer capacity")
		default:
			return err
		}
	}
}

func (e *Engine) outbound(one [][]byte, offset int) {
	ip := parse(one[0][offset:], &e.counters)
	if ip == nil {
		return
	}
	s := e.snapshot.Load()
	if s == nil {
		e.counters.Drop(router.DropNoRoute)
		return
	}
	if ip.src() != s.Local() {
		e.counters.Drop(router.DropNotLocal)
		return
	}
	dst := ip.dst()
	if dst == s.Local() {
		// macOS sends traffic to the TUN's own address through the TUN.
		if !e.write(one, offset) {
			e.counters.Drop(router.DropWriteFailed)
		}
		return
	}
	target, ok := s.Target(dst)
	if !ok || netip.AddrFrom4(dst).IsMulticast() {
		e.counters.Drop(router.DropNoRoute)
		return
	}
	if ip.isError() {
		q := ip.quote()
		if q == nil || q.dst() != s.Local() {
			e.counters.Drop(router.DropNotLocal)
			return
		}
		peer, ok := s.Target(q.src())
		if !ok || peer.Port != target.Port {
			e.counters.Drop(router.DropNotLocal)
			return
		}
		ip.rewriteQuote(q, peer.Remote, target.Self)
	}

	ip.rewrite(target.Self, target.Remote)
	if f := target.Port.Filter; f != nil {
		f.Sent(ip)
	}
	if target.Port.Sender.Send(ip) {
		target.Port.Counters.Sent.Add(1)
		target.Meter.Sent(len(ip))
	} else {
		target.Port.Counters.Drop(router.DropQueueFull)
	}
}

// Receiver returns what the network of p calls with packets it delivers.
func (e *Engine) Receiver(p *router.Port) network.Receiver {
	return func(bufs [][]byte, offset int) {
		p.WithInbound(func(open bool) {
			// The bytes of consecutive packets from one peer count together:
			// several goroutines deliver at once, and would wait for each other
			// at the network's counter.
			var meter router.Meter
			size := 0
			for i, buf := range bufs {
				if offset < network.ReceiveHeadroom || offset > len(buf) {
					p.Counters.Drop(router.DropMalformed)
					continue
				}
				ip := parse(buf[offset:], &p.Counters)
				if ip == nil {
					continue
				}
				m, ok := e.inbound(ip, p, open)
				if !ok {
					continue
				}
				// A failed write must not discard the rest of the batch.
				if e.write(bufs[i:i+1], offset) {
					p.Counters.Received.Add(1)
					if m != meter {
						meter.Received(size)
						meter, size = m, 0
					}
					size += len(ip)
				} else {
					p.Counters.Drop(router.DropWriteFailed)
				}
			}
			meter.Received(size)
		})
	}
}

// inbound checks a packet from p's network and changes its addresses to those
// on this device. It reports false if the packet must not come in. The Meter
// is for the packet's sender.
func (e *Engine) inbound(ip packet, p *router.Port, open bool) (router.Meter, bool) {
	s := e.snapshot.Load()
	var n *router.Net
	if s != nil {
		n = s.Net(p)
	}
	if n == nil {
		p.Counters.Drop(router.DropBadSource)
		return router.Meter{}, false
	}
	// Check the source in this port's own table, never in the global
	// table of local addresses: those can belong to other networks.
	src, meter, ok := n.Source(ip.src())
	if !ok || ip.icmpType() == redirect {
		p.Counters.Drop(router.DropBadSource)
		return router.Meter{}, false
	}
	if ip.dst() != n.Self() {
		p.Counters.Drop(router.DropBadDestination)
		return router.Meter{}, false
	}
	if p.Filter == nil || !p.Filter.Admit(ip, open) {
		p.Counters.Drop(router.DropInbound)
		return router.Meter{}, false
	}
	if ip.isError() {
		q := ip.quote()
		if q == nil || q.src() != n.Self() {
			p.Counters.Drop(router.DropBadSource)
			return router.Meter{}, false
		}
		dst, ok := n.Local(q.dst())
		if !ok {
			p.Counters.Drop(router.DropBadSource)
			return router.Meter{}, false
		}
		ip.rewriteQuote(q, s.Local(), dst)
	}

	ip.rewrite(src, s.Local())
	return meter, true
}

func (e *Engine) write(one [][]byte, offset int) bool {
	n, err := e.dev.Write(one, offset)
	return n == 1 && err == nil
}
