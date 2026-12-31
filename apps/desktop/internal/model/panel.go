package model

import (
	"cmp"
	"slices"
	"strings"
)

// PanelMatch is a device that the search in the panel finds
// (Panel/PanelSearch.swift).
type PanelMatch struct {
	Network string
	Device  Device
	// Address is the one that was searched for, or else the one to use on this
	// computer.
	Address string
}

func (m PanelMatch) Key() DeviceKey { return DeviceKey{m.Network, m.Device.ID} }

// FindInAll finds devices in all networks, the best match first, and among
// those that fit equally well the ones that are online.
func FindInAll(networks []Network, s Search) []PanelMatch {
	type found struct {
		Found
		network string
	}
	var all []found
	for _, n := range networks {
		if n.State != Connected {
			continue // what it lists is from before
		}
		for _, f := range n.Find(s) {
			all = append(all, found{f, n.Name})
		}
	}
	slices.SortStableFunc(all, func(a, b found) int {
		switch {
		case a.Match != b.Match:
			return cmp.Compare(a.Match, b.Match)
		case a.Device.Online == b.Device.Online:
			return 0
		case a.Device.Online:
			return -1
		}
		return 1
	})
	var matches []PanelMatch
	for _, f := range all {
		m := PanelMatch{Network: f.network, Device: f.Device}
		addresses := slices.Concat(f.Device.LocalAddresses, f.Device.Addresses)
		if len(addresses) > 0 {
			i := slices.IndexFunc(addresses, func(a string) bool { return strings.HasPrefix(a, s.Text) })
			m.Address = addresses[max(i, 0)]
		}
		matches = append(matches, m)
	}
	return matches
}
