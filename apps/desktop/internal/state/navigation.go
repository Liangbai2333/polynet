package state

import "github.com/liangbai2333/polynet/apps/desktop/internal/model"

type PageKind int

const (
	OverviewPage PageKind = iota
	DevicesPage           // all devices, or the details of Item
	NetworkPage           // Network
)

// Page is what the main window can show.
type Page struct {
	Kind    PageKind
	Network string
	Item    DeviceItem
}

// Place is the same for all that is on one page and does not take the place of
// all of it.
func (p Page) Place() Page {
	p.Item = DeviceItem{}
	return p
}

// DeviceItem is what the devices page can show the details of: a device, or, if
// Address is set, an address in Device.Network that is not a device's own, but
// behind one for example.
type DeviceItem struct {
	Device  model.DeviceKey
	Address string
}

type SheetKind int

const (
	NoSheet       SheetKind = iota
	JoinSheet               // Join says which kind of network
	LoginSheet              // logs in to a network that is there already
	SettingsSheet           // of Network
	RemoveSheet             // of Network
	LogoutSheet             // of Network
)

// Sheet is what can be open over the main window.
type Sheet struct {
	Kind    SheetKind
	Network string
	Join    model.Kind
}
