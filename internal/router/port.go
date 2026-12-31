package router

import (
	"sync"
	"sync/atomic"
)

// Port attaches one running network to the data plane. core makes one each
// time it creates a network; its address identifies the network, so a
// restarted network never gets packets meant for the old one.
type Port struct {
	// Name is the network's name.
	Name string

	// Sender is the network itself. Like Filter, it must be set before the
	// port is first used in a Snapshot, and not changed after.
	Sender Sender

	// Filter keeps out what peers may not send to this device. Without one,
	// nothing comes in.
	Filter Filter

	inboundMu sync.RWMutex
	inbound   bool

	Counters Counters
}

// SetInbound allows or refuses new connections from peers (default false).
// When it returns, all batches admitted under the old setting have finished
// writing to the local TUN.
func (p *Port) SetInbound(open bool) {
	p.inboundMu.Lock()
	p.inbound = open
	p.inboundMu.Unlock()
}

// WithInbound holds the setting fixed while receive handles one batch,
// including all its writes. receive must not call SetInbound.
func (p *Port) WithInbound(receive func(open bool)) {
	p.inboundMu.RLock()
	defer p.inboundMu.RUnlock()
	receive(p.inbound)
}

// Sender is the part of network.Network that packets go through.
type Sender interface {
	Send(pkt []byte) bool
}

// Filter decides which of a network's packets may come in (ADR-031).
// It sees packets with the network's own addresses, never the
// local ones. It must not change or keep them. Safe for concurrent use.
type Filter interface {
	// Sent notes a packet that is about to go to the network, because the
	// answer to it may come in.
	Sent(pkt []byte)

	// Admit reports whether a packet from the network may come in. Its
	// source and destination have been checked. open allows new connections.
	Admit(pkt []byte, open bool) bool
}

// Counters counts packets. The zero value is ready to use. Safe for
// concurrent use.
type Counters struct {
	Sent     atomic.Uint64 // from this device, handed to the network
	Received atomic.Uint64 // from the network, written to the local TUN
	dropped  [dropReasons]atomic.Uint64
}

// DropReason is why a packet was dropped.
type DropReason int

const (
	// From this device, before a network is known.
	DropIPv6      DropReason = iota // IPv6 is not forwarded
	DropMalformed                   // not a complete IP packet; from a network too
	DropNotLocal                    // the source is not this device's TUN address (ADR-016)
	DropNoRoute                     // no network has the destination

	// From this device, to a known network.
	DropQueueFull // the network's queue is full, or it is not running

	// From a network.
	DropBadSource      // the source is not a peer of the network (ADR-018)
	DropBadDestination // the destination is not this device
	DropInbound        // the network's Filter refused it
	DropWriteFailed    // the local TUN refused the packet

	dropReasons // how many there are
)

// String returns the reason's name in the local API.
func (r DropReason) String() string {
	switch r {
	case DropIPv6:
		return "ipv6"
	case DropMalformed:
		return "malformed"
	case DropNotLocal:
		return "not_local"
	case DropNoRoute:
		return "no_route"
	case DropQueueFull:
		return "queue_full"
	case DropBadSource:
		return "bad_source"
	case DropBadDestination:
		return "bad_destination"
	case DropInbound:
		return "inbound"
	case DropWriteFailed:
		return "write_failed"
	}
	return "unknown"
}

// Drop counts one dropped packet.
func (c *Counters) Drop(r DropReason) { c.dropped[r].Add(1) }

// Dropped returns how many packets were dropped, by reason. Reasons that
// never happened are left out.
func (c *Counters) Dropped() map[string]uint64 {
	m := make(map[string]uint64)
	for r := range dropReasons {
		if n := c.dropped[r].Load(); n > 0 {
			m[r.String()] = n
		}
	}
	return m
}
