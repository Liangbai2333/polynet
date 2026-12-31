package model

import (
	"encoding/binary"
	"maps"
	"net/netip"
	"slices"
)

// SharedLAN is a LAN that this computer reaches through devices of a network.
type SharedLAN struct {
	Range string // "10.0.5.0/24"
	// Devices are the names of those that lead there. Only those that are online,
	// if there are any.
	Devices  []string
	Online   bool
	Overlaps []Overlap
}

// Overlap is addresses of a LAN that something else has too.
type Overlap struct {
	// Part is empty if it is the whole LAN.
	Part string
	// Network is the earlier one that has the addresses. Empty if it is the LAN
	// that this computer is in.
	Network string
	// Local is what stands for them on this computer. Empty if they cannot be
	// reached.
	Local string
}

// SharedLANs are the LANs behind the network's devices, sorted by address.
func (n Network) SharedLANs() []SharedLAN {
	devices := map[netip.Prefix][]Device{}
	for _, d := range n.Devices {
		ranges := map[netip.Prefix]bool{} // each counts once, however often it is shared
		for _, route := range d.Routes {
			if r, ok := lanRange(route); ok {
				ranges[r] = true
			}
		}
		for r := range ranges {
			devices[r] = append(devices[r], d)
		}
	}
	var lans []SharedLAN
	for _, r := range slices.SortedFunc(maps.Keys(devices), netip.Prefix.Compare) {
		lan := SharedLAN{Range: r.String(), Online: slices.ContainsFunc(devices[r], func(d Device) bool { return d.Online })}
		for _, d := range devices[r] {
			if d.Online == lan.Online {
				lan.Devices = append(lan.Devices, d.Name)
			}
		}
		for _, m := range n.Mappings {
			if o, ok := m.overlap(r); ok {
				lan.Overlaps = append(lan.Overlaps, o)
			}
		}
		lans = append(lans, lan)
	}
	return lans
}

// overlap is what the mapping means for a LAN. It can be for a part of the LAN,
// if only that is taken, or for more than the LAN, if another device shares a
// larger one.
func (m Mapping) overlap(lan netip.Prefix) (Overlap, bool) {
	remote, ok := lanRange(m.Remote)
	if !ok || !m.TakenByLAN && len(m.TakenBy) == 0 || !remote.Overlaps(lan) {
		return Overlap{}, false
	}
	o := Overlap{Network: m.first(), Local: m.Local}
	if remote.Bits() > lan.Bits() {
		o.Part = remote.String()
	} else if local, ok := lanRange(m.Local); ok {
		o.Local = moved(lan, remote, local).String()
	}
	return o, true
}

// moved is the same place in another range of the same size: p is in from.
func moved(p, from, to netip.Prefix) netip.Prefix {
	number := func(p netip.Prefix) uint32 { a := p.Addr().As4(); return binary.BigEndian.Uint32(a[:]) }
	var a [4]byte
	binary.BigEndian.PutUint32(a[:], number(to)+number(p)-number(from))
	return netip.PrefixFrom(netip.AddrFrom4(a), p.Bits())
}

// lanRange reads a range like 10.0.5.0/24. Polynet does not lead to IPv6 LANs.
func lanRange(text string) (netip.Prefix, bool) {
	p, err := netip.ParsePrefix(text)
	return p.Masked(), err == nil && p.Addr().Is4()
}
