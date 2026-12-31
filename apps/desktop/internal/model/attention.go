package model

import "slices"

type AttentionKind int

const (
	// RelayedDevice is only reached through a relay: Name is "phone.home".
	RelayedDevice AttentionKind = iota + 1
	// SameName: the short name Name of a device in Network leads to the one in
	// First.
	SameName
	// SameAddresses: Count devices of Network have addresses that an earlier
	// network, First, has too. They get others on this computer, except those for
	// which there is no room, Unreachable. Without First, the addresses are in the
	// LAN that this computer is in.
	SameAddresses
	// SameRange: Network's LAN range Range is already used by an earlier network,
	// First. It is reached at Local on this computer, or not at all if that is
	// empty. Without First, it is the LAN that this computer is in.
	SameRange
)

// Attention is something that works, but perhaps not as the user expects.
type Attention struct {
	Kind               AttentionKind
	Network            string
	First              string
	Name               string
	Count, Unreachable int
	Range, Local       string
}

// Attention is everything to point out, the same kinds together.
func (s Status) Attention() []Attention {
	var relayed, names, addresses, ranges []Attention
	owner := map[string]string{}
	for _, n := range s.Networks {
		for _, d := range n.Devices {
			if d.ShortName {
				owner[d.Name] = n.Name
			}
		}
	}
	for _, n := range s.Networks {
		if n.State != Connected {
			continue
		}
		for _, d := range n.Devices {
			if d.Online && d.Path == Relayed {
				relayed = append(relayed, Attention{Kind: RelayedDevice, Network: n.Name, Name: d.Name + "." + n.Name})
			}
			if first := owner[d.Name]; !d.ShortName && first != "" && first != n.Name {
				names = append(names, Attention{Kind: SameName, Network: n.Name, First: first, Name: d.Name})
			}
		}
		addresses = append(addresses, n.sameAddresses()...)
		for _, m := range n.Mappings {
			if first := m.first(); !n.ofDevice(m) && (first != "" || m.TakenByLAN) {
				ranges = append(ranges, Attention{Kind: SameRange, Network: n.Name, First: first, Range: m.Remote, Local: m.Local})
			}
		}
	}
	return slices.Concat(relayed, names, addresses, ranges)
}

func (m Mapping) first() string {
	if len(m.TakenBy) == 0 {
		return ""
	}
	return m.TakenBy[0]
}

// sameAddresses: two networks that number their devices alike can have the same
// addresses for all of them, so there is one entry for each other network and
// not for each device. The LAN comes last.
func (n Network) sameAddresses() (out []Attention) {
	for _, m := range n.Mappings {
		first := m.first()
		if !n.ofDevice(m) || first == "" && !m.TakenByLAN {
			continue
		}
		i := slices.IndexFunc(out, func(a Attention) bool { return a.First == first })
		if i < 0 {
			i = len(out)
			out = append(out, Attention{Kind: SameAddresses, Network: n.Name, First: first})
		}
		out[i].Count++
		if m.Local == "" {
			out[i].Unreachable++
		}
	}
	slices.SortStableFunc(out, func(a, b Attention) int {
		switch {
		case (a.First == "") == (b.First == ""):
			return 0
		case a.First == "":
			return 1
		}
		return -1
	})
	return out
}
