package easytier

import (
	"net/netip"
	"slices"

	"github.com/liangbai2333/polynet/internal/network"
)

// accept returns peers with only the addresses and subnets that this device
// uses (ADR-031). Nobody has to approve which address a member of an EasyTier
// network has or which subnets it advertises, and it gets whatever this device
// sends there. So any member could take the traffic for an address on the
// internet, like this device's DNS queries to 1.1.1.1.
//
// What is not used is in RefusedRoutes, sorted and without repeats, except
// that without AcceptRoutes subnets are in neither. A peer whose own address
// is refused stays, as one without an address. accept leaves its argument as
// it is.
func (c Config) accept(peers []network.Peer) []network.Peer {
	peers = slices.Clone(peers)
	for i := range peers {
		p := &peers[i]
		addrs, routes := p.Addrs, p.Routes
		p.Addrs, p.Routes, p.RefusedRoutes = nil, nil, nil
		for _, a := range addrs {
			if own := netip.PrefixFrom(a, a.BitLen()); c.usable(own) {
				p.Addrs = append(p.Addrs, a)
			} else {
				p.RefusedRoutes = append(p.RefusedRoutes, own)
			}
		}
		if c.AcceptRoutes {
			for _, r := range routes {
				// Polynet sends nothing to IPv6 subnets.
				if !r.Addr().Is4() || c.usable(r) {
					p.Routes = append(p.Routes, r)
				} else {
					p.RefusedRoutes = append(p.RefusedRoutes, r)
				}
			}
		}
		slices.SortFunc(p.RefusedRoutes, netip.Prefix.Compare)
		p.RefusedRoutes = slices.Compact(p.RefusedRoutes)
	}
	return peers
}

// claimRanges are the ranges that any member may claim addresses in. That is
// less than privateRanges:
//
//   - Tailnets have their devices in 100.64.0.0/10. A member with the address
//     of one could connect to this device as that one. Some providers have
//     their DNS servers there too.
//   - Proxy tools, on this device or on the router, give websites addresses in
//     198.18.0.0/15, so what is sent there is for the internet.
var claimRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// usable reports whether this device may send to a peer what is for p: if all
// of p is in one of claimRanges, in the network's own range or in one of
// PublicRoutes.
func (c Config) usable(p netip.Prefix) bool {
	inside := func(r netip.Prefix) bool { return r.Bits() <= p.Bits() && r.Contains(p.Addr()) }
	return inside(c.IPv4) || slices.ContainsFunc(claimRanges, inside) || slices.ContainsFunc(c.PublicRoutes, inside)
}

const (
	// maxRefusedLogs is for how many devices a network logs that it refuses
	// addresses. A member can pretend to be any number of devices.
	maxRefusedLogs = 100

	// maxRefusedRanges is how many ranges are in each of these logs. A device
	// can advertise thousands.
	maxRefusedRanges = 10
)

// logRefused logs the addresses in RefusedRoutes the first time that a peer
// has any. Later changes only show in Status.
func (n *Network) logRefused(peers []network.Peer) {
	for _, p := range peers {
		if len(p.RefusedRoutes) == 0 || n.refused[p.ID] {
			continue
		}
		if len(n.refused) == maxRefusedLogs {
			return
		}
		n.refused[p.ID] = true
		// Not the device's name, which can be any text.
		shown := p.RefusedRoutes[:min(len(p.RefusedRoutes), maxRefusedRanges)]
		n.log.Info("not using addresses that an EasyTier device claims", "ranges", shown, "more", len(p.RefusedRoutes)-len(shown))
	}
}
