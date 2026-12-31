package easytier

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"

	"github.com/liangbai2333/polynet/internal/network"
)

// maxLabel is the longest a DNS label can be.
const maxLabel = 63

// named returns peers with the names that Polynet gives them (ADR-030),
// sorted by name, then ID. In peers, Name is the hostname, for which EasyTier
// has no rules: it can be any text, and several devices can have the same.
// self is this device's name, which no peer with an address gets, in either
// case of letters. prefix is the network's range.
//
// A name that ends with an address from prefix, like "ubuntu-10-144-144-7",
// always belongs to the device with that address, whichever others there are.
//
// Peers with the same address count as one device and share a name. After a
// device has restarted, it is listed twice for a while. Peers without an
// address keep their hostname, which is only there to be shown.
//
// The names depend on which devices there are, not on their order.
func named(peers []network.Peer, self string, prefix netip.Prefix) []network.Peer {
	labels := make(map[netip.Addr]string)
	for _, p := range peers {
		if len(p.Addrs) == 0 {
			continue
		}
		// Should the hostnames for one address differ, the first in the
		// alphabet counts.
		l := label(p.Name)
		if old := labels[p.Addrs[0]]; old == "" || l != "" && l < old {
			labels[p.Addrs[0]] = l
		}
	}
	devices := make(map[string]int) // by label
	for _, l := range labels {
		devices[l]++
	}

	// A device is called by its label if that ends with its own address, or
	// if no other device has the label and it ends with no address of another.
	// All others get their address behind it. So all names differ: some end
	// with the address of the device that has them, and the rest end with no
	// device's address and are each the label of one device only.
	self = strings.ToLower(self)
	names := make(map[netip.Addr]string, len(labels))
	for a, l := range labels {
		end := addrAtEnd(l)
		_, listed := labels[end]
		others := end != a && (listed || prefix.Contains(end))
		if l == "" || l == self || others || end != a && devices[l] > 1 {
			l = labelWithAddr(l, a, self)
		}
		names[a] = l
	}

	peers = slices.Clone(peers)
	for i, p := range peers {
		if len(p.Addrs) > 0 {
			peers[i].Name = names[p.Addrs[0]]
		}
	}
	slices.SortFunc(peers, func(a, b network.Peer) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	return peers
}

// label turns a hostname into a DNS label in lower case. It uses the part
// before the first dot. Letters, digits and '-' stay, and every run of other
// characters becomes one '-'; then those at both ends go. If nothing is left,
// it returns "".
func label(hostname string) string {
	hostname, _, _ = strings.Cut(hostname, ".")
	b := make([]byte, 0, maxLabel)
	other := false
	for _, r := range hostname {
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		ok := 'a' <= r && r <= 'z' || '0' <= r && r <= '9' || r == '-'
		if !ok {
			if other {
				continue
			}
			r = '-'
		}
		other = !ok
		if r == '-' && len(b) == 0 {
			continue
		}
		if len(b) == maxLabel {
			break
		}
		b = append(b, byte(r))
	}
	return strings.TrimRight(string(b), "-")
}

// addrAtEnd returns the address that the label l is or ends with, written like
// "10-144-144-7", or the zero Addr if there is none.
func addrAtEnd(l string) netip.Addr {
	parts := strings.Split(l, "-")
	if len(parts) < 4 {
		return netip.Addr{}
	}
	a, _ := netip.ParseAddr(strings.Join(parts[len(parts)-4:], "."))
	return a
}

// labelWithAddr returns l with the address a behind it, or only the address
// if l is empty. If the name would be too long, l is cut. Names made for
// different addresses always differ, because the last four numbers are the
// address.
//
// The name is never self. If this device is called "ubuntu-10-144-144-7",
// the "ubuntu" at 10.144.144.7 becomes "10-144-144-7".
func labelWithAddr(l string, a netip.Addr, self string) string {
	addr := strings.ReplaceAll(a.String(), ".", "-")
	if l != "" {
		l = strings.TrimRight(l[:min(len(l), maxLabel-1-len(addr))], "-")
		if name := l + "-" + addr; name != self {
			return name
		}
	}
	if addr != self {
		return addr
	}
	return addr + "-" + addr
}
