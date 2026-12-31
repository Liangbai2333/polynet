package router

import (
	"net/netip"
	"slices"
	"sync/atomic"

	"github.com/gaissmai/bart"

	"github.com/liangbai2333/polynet/internal/network"
)

// Bytes counts the bytes in the IP packets that Counters counts. The zero
// value is ready to use. Safe for concurrent use.
type Bytes struct {
	Sent     atomic.Uint64
	Received atomic.Uint64
}

// Traffic is where to count the bytes that a network carries. The counters
// belong to the caller of Compute, who can use them for one Snapshot after
// another. What passes counts by the Snapshot that it passes through, so the
// counters of a peer stay right when the peers change.
type Traffic struct {
	Total *Bytes
	Peers []*Bytes // one for each of Status.Peers
}

// Meter counts the bytes to and from one address in a network, for the
// network and for the peer that the address belongs to. The zero Meter counts
// nothing.
type Meter struct {
	total, peer *Bytes
}

// Sent counts n bytes that the network took from this device.
func (m Meter) Sent(n int) {
	// The total goes first, so that it is never less than the peers together.
	if m.total != nil {
		m.total.Sent.Add(uint64(n))
	}
	if m.peer != nil {
		m.peer.Sent.Add(uint64(n))
	}
}

// Received counts n bytes from the network that the local TUN took.
func (m Meter) Received(n int) {
	if m.total != nil {
		m.total.Received.Add(uint64(n))
	}
	if m.peer != nil {
		m.peer.Received.Add(uint64(n))
	}
}

// Owners returns which of a network's peers each IPv4 address belongs to, as
// an index: the one that has the address or, if there is none, the one that
// advertises the smallest subnet with it. If there are several, it is the
// first.
func Owners(peers []network.Peer) *bart.Table[int] {
	t := new(bart.Table[int])
	// What is inserted last stays.
	for i, p := range slices.Backward(peers) {
		for _, r := range p.Routes {
			if r.IsValid() && r.Addr().Is4() {
				t.Insert(r, i)
			}
		}
	}
	for i, p := range slices.Backward(peers) {
		for _, a := range p.Addrs {
			if a = a.Unmap(); a.Is4() {
				t.Insert(netip.PrefixFrom(a, 32), i)
			}
		}
	}
	return t
}
