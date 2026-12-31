package state

import (
	"slices"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

// ItemsOf are the devices and addresses of a list, in the order in which the
// page shows them.
func ItemsOf(groups []model.DeviceGroup) (items []DeviceItem) {
	for _, g := range groups {
		for _, d := range slices.Concat(g.Devices, g.Offline) {
			items = append(items, DeviceItem{Device: model.DeviceKey{Network: g.Network, Device: d.ID}})
		}
		for _, a := range g.Addresses {
			items = append(items, AddressItem(g.Network, a.Address))
		}
	}
	return items
}

// AddressItem is an address that is no device's own.
func AddressItem(network, address string) DeviceItem {
	return DeviceItem{Device: model.DeviceKey{Network: network}, Address: address}
}

// Next is the item that many further on, or the last one on the way. It is the
// first one if from is not there, and none if nothing is.
func Next(items []DeviceItem, from DeviceItem, step int) DeviceItem {
	if len(items) == 0 {
		return DeviceItem{}
	}
	i := slices.Index(items, from)
	if i < 0 {
		return items[0]
	}
	return items[min(max(i+step, 0), len(items)-1)]
}

// Selected is what the Enter key opens after a search: what the user went to
// with the arrow keys, or else the best.
func Selected(items []DeviceItem, picked DeviceItem) DeviceItem {
	return Next(items, picked, 0)
}
