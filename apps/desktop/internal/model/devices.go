package model

import (
	"net/netip"
	"slices"
)

// DeviceGroup is a network on the devices page, with what the page has of it.
type DeviceGroup struct {
	Network string
	Kind    Kind
	Devices []Device
	// Offline are those that are offline, if they are apart from the others.
	Offline []Device
	// Addresses are what a search found that is no device's own.
	Addresses []Destination
}

// ListDevices gives all devices. A network that is not connected may still list
// some from before, which are not there now.
func (s Status) ListDevices() (groups []DeviceGroup) {
	for _, n := range s.withDevices() {
		g := DeviceGroup{Network: n.Name, Kind: n.Kind}
		for _, d := range n.Devices {
			if d.Online {
				g.Devices = append(g.Devices, d)
			} else {
				g.Offline = append(g.Offline, d)
			}
		}
		groups = append(groups, g)
	}
	return groups
}

// FindDevices gives the devices that fit a search, and the addresses that the
// daemon found for it. The network with the best match comes first.
func (s Status) FindDevices(search Search, destinations []Destination) []DeviceGroup {
	found := map[Match][]DeviceGroup{}
	for _, n := range s.Networks {
		if n.State != Connected {
			continue
		}
		g := DeviceGroup{Network: n.Name, Kind: n.Kind}
		best := NoMatch
		for _, f := range n.Find(search) {
			if best == NoMatch {
				best = f.Match
			}
			g.Devices = append(g.Devices, f.Device)
		}
		// The daemon also knows devices by names that are not in the status.
		var others []Device
		for _, to := range destinations {
			if to.Network != n.Name {
				continue
			}
			has := func(d Device) bool { return slices.Contains(d.Addresses, to.Address) }
			i := slices.IndexFunc(n.Devices, has)
			switch {
			case i < 0:
				g.Addresses = append(g.Addresses, to)
			case !slices.ContainsFunc(g.Devices, has) && !slices.ContainsFunc(others, has):
				others = append(others, n.Devices[i])
			}
		}
		if len(others) > 0 || len(g.Addresses) > 0 {
			best = ExactMatch
		}
		if best != NoMatch {
			g.Devices = append(others, g.Devices...)
			found[best] = append(found[best], g)
		}
	}
	return slices.Concat(found[ExactMatch], found[StartOfName], found[PartOfName], found[StartOfAddress])
}

func (s Status) withDevices() (networks []Network) {
	for _, n := range s.Networks {
		if n.State == Connected && len(n.Devices) > 0 {
			networks = append(networks, n)
		}
	}
	return networks
}

// Device is a device that is there now, and its network.
func (s Status) Device(key DeviceKey) (n Network, d Device, ok bool) {
	n, ok = s.Network(key.Network)
	if !ok || n.State != Connected {
		return Network{}, Device{}, false
	}
	i := slices.IndexFunc(n.Devices, func(d Device) bool { return d.ID == key.Device })
	if i < 0 {
		return Network{}, Device{}, false
	}
	return n, n.Devices[i], true
}

// ChosenDevice is the one whose details the user wants to see. It may not be
// there at the moment.
type ChosenDevice struct {
	Key  DeviceKey
	Name string // empty if it has not been there yet
}

// Chosen is the same device after the status changed. One that is gone stays
// chosen as long as it may come back, so that the page does not go away whenever
// a network reconnects. Not ok if the network is gone, or if the device never
// was there.
func (s Status) Chosen(c ChosenDevice) (_ ChosenDevice, ok bool) {
	n, ok := s.Network(c.Key.Network)
	if !ok {
		return ChosenDevice{}, false
	}
	if n.State == Connected {
		i := slices.IndexFunc(n.Devices, func(d Device) bool { return d.ID == c.Key.Device })
		if i < 0 {
			// A device has another ID in an EasyTier network whenever it restarts.
			i = slices.IndexFunc(n.Devices, func(d Device) bool { return d.Name == c.Name })
		}
		if i >= 0 {
			return ChosenDevice{DeviceKey{n.Name, n.Devices[i].ID}, n.Devices[i].Name}, true
		}
	}
	return c, c.Name != ""
}

// ShortNameOwner is the full name of the device that a name leads to without its
// network's. Empty if no device that is there now has it.
func (s Status) ShortNameOwner(name string) string {
	for _, n := range s.withDevices() {
		if slices.ContainsFunc(n.Devices, func(d Device) bool { return d.Name == name && d.ShortName }) {
			return name + "." + n.Name
		}
	}
	return ""
}

// mostInUse is how many devices there is room for.
const mostInUse = 4

// InUse are the devices to show that this computer exchanges something with.
func (s Status) InUse(m Meter) (keys []DeviceKey) {
	for _, key := range m.InUse {
		if _, d, ok := s.Device(key); ok && d.Online && len(keys) < mostInUse {
			keys = append(keys, key)
		}
	}
	return keys
}

// Route is the narrowest LAN range behind the device that has the address, which
// is the one that counts. Empty if there is none.
func (d Device) Route(address string) (route string) {
	a, ok := ipv4(address)
	if !ok {
		return ""
	}
	bits := -1
	for _, r := range d.Routes {
		if p, err := netip.ParsePrefix(r); err == nil && p.Contains(a) && p.Bits() > bits {
			route, bits = r, p.Bits()
		}
	}
	return route
}

// UnusableAddresses are those in the network that lead elsewhere from this
// computer, because something else there has the same, or nowhere. Polynet knows
// only IPv4.
func (d Device) UnusableAddresses() (addresses []string) {
	for _, a := range d.Addresses {
		if _, ok := ipv4(a); ok && !slices.Contains(d.LocalAddresses, a) {
			addresses = append(addresses, a)
		}
	}
	return addresses
}
