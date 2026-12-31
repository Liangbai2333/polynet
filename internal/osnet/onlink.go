package osnet

import (
	"net"
	"net/netip"
	"slices"
)

func onLink(ifaces []net.Interface, own int,
	addrs func(*net.Interface) ([]net.Addr, error),
	readRoutes func() ([]entry, error),
) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	pointToPoint := make(map[entry]bool)
	for _, iface := range ifaces {
		if iface.Index == own || iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		list, err := addrs(&iface)
		if err != nil {
			return nil, err
		}
		for _, a := range list {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			bits, size := n.Mask.Size()
			ip := n.IP.To4()
			if size != 32 || bits == 32 || ip == nil {
				continue
			}
			addr := netip.AddrFrom4([4]byte(ip))
			if addr.IsLoopback() || addr.IsLinkLocalUnicast() {
				continue
			}
			dst := netip.PrefixFrom(addr, bits).Masked()
			// Darwin only installs a host route to a point-to-point peer.
			// On a LAN the address can appear before its route (ADR-028).
			if iface.Flags&net.FlagPointToPoint != 0 {
				pointToPoint[entry{dst: dst, index: iface.Index}] = true
			} else {
				prefixes = append(prefixes, dst)
			}
		}
	}
	if len(pointToPoint) != 0 {
		routes, err := readRoutes()
		if err != nil {
			return nil, err
		}
		for _, r := range routes {
			// Matching the whole entry excludes host and scoped routes.
			if pointToPoint[r] {
				prefixes = append(prefixes, r.dst)
			}
		}
	}
	slices.SortFunc(prefixes, netip.Prefix.Compare)
	return slices.Compact(prefixes), nil
}
