package model

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"
)

// Search is what the user typed to find a device: a part of a name or an
// address. Two with the same text are the same search.
type Search struct {
	// Text is in small letters, without spaces around it.
	Text string
}

func NewSearch(typed string) Search {
	// A domain name may end with a dot.
	return Search{strings.TrimSuffix(strings.ToLower(strings.TrimSpace(typed)), ".")}
}

// Match is how well a device fits a search, the best first.
type Match int

const (
	NoMatch Match = iota
	// ExactMatch: this is its name, its full name or one of its addresses.
	ExactMatch
	StartOfName
	PartOfName
	StartOfAddress
)

// Match says how well a device of a network fits. An empty search fits none.
func (s Search) Match(d Device, network string) Match {
	if s.Text == "" {
		return NoMatch
	}
	name := strings.ToLower(d.Name)
	fullName := name + "." + strings.ToLower(network)
	addresses := slices.Concat(d.LocalAddresses, d.Addresses)
	switch {
	case s.Text == name || s.Text == fullName || slices.Contains(addresses, s.Text):
		return ExactMatch
	case strings.HasPrefix(fullName, s.Text):
		return StartOfName
	case strings.Contains(fullName, s.Text):
		return PartOfName
	case slices.ContainsFunc(addresses, func(a string) bool { return strings.HasPrefix(a, s.Text) }):
		return StartOfAddress
	}
	return NoMatch
}

// IsAddress says whether this is a whole IPv4 address.
func (s Search) IsAddress() bool {
	_, ok := ipv4(s.Text)
	return ok
}

// CanBeResolved says whether this is a whole address or looks like a domain
// name. The daemon may know where these lead even if no device is called that:
// into the LAN behind one, for example.
func (s Search) CanBeResolved() bool {
	if s.IsAddress() {
		return true
	}
	labels := strings.Split(s.Text, ".")
	// "10.0.5" is an address that is not finished yet.
	if len(labels) < 2 || strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return false
	}
	return !slices.ContainsFunc(labels, func(label string) bool {
		return label == "" || len(label) > 63 || strings.ContainsFunc(label, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_'
		})
	})
}

// Found is a device that fits a search.
type Found struct {
	Device Device
	Match  Match
}

// Find gives the devices that fit, the best first and otherwise as in
// OrderedDevices.
func (n Network) Find(s Search) []Found {
	var found []Found
	for _, d := range n.OrderedDevices() {
		if m := s.Match(d, n.Name); m != NoMatch {
			found = append(found, Found{d, m})
		}
	}
	slices.SortStableFunc(found, func(a, b Found) int { return cmp.Compare(a.Match, b.Match) })
	return found
}

// ipv4 reads an address like 10.0.5.20. Polynet knows no others.
func ipv4(text string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(text)
	return a, err == nil && a.Is4()
}
