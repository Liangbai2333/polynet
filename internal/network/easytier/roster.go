package easytier

import (
	"net/netip"
	"slices"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

// keepTime is how long a peer stays after EasyTier no longer lists it.
const keepTime = 10 * time.Second

// roster is what is known about the network's peers. EasyTier lists only the
// peers it can reach right now, so they also go when the node between them
// and this device restarts, or when this device loses its connection. With
// them would go the routes to their subnets, and packets for those would
// leave through the default route. So the roster keeps a peer for another
// keepTime. That starts when the peer goes, and again whenever the network is
// back to Connected; until then the peer stays (ADR-030).
type roster struct {
	members []member
	joined  bool // the network has been Connected
}

type member struct {
	network.Peer // Name is the hostname, see named

	// until is when the roster drops the peer. It is zero while the peer is
	// listed, and while the network is not Connected.
	until time.Time
}

// update returns the roster after EasyTier has listed listed in state, at
// now. It leaves r and listed as they are.
func (r roster) update(state network.State, listed []network.Peer, now time.Time) roster {
	connected := state == network.Connected
	next := roster{joined: r.joined || connected}
	// A device that restarts has another ID afterwards, and the ID stays the
	// same if only the address changes.
	addrs := make(map[netip.Addr]bool, len(listed))
	ids := make(map[string]bool, len(listed))
	for _, p := range listed {
		next.members = append(next.members, member{Peer: p})
		ids[p.ID] = true
		for _, a := range p.Addrs {
			addrs[a] = true
		}
	}
	if !r.joined {
		return next
	}
	for _, m := range r.members {
		if ids[m.ID] || slices.ContainsFunc(m.Addrs, func(a netip.Addr) bool { return addrs[a] }) {
			continue
		}
		switch {
		case !connected:
			m.until = time.Time{}
		case m.until.IsZero():
			m.until = now.Add(keepTime)
		case !now.Before(m.until):
			continue
		}
		m.Online, m.Path = false, network.PathUnknown
		next.members = append(next.members, m)
	}
	return next
}

// peers returns the peers with their hostnames as Name.
func (r roster) peers() []network.Peer {
	var peers []network.Peer
	for _, m := range r.members {
		peers = append(peers, m.Peer)
	}
	return peers
}
