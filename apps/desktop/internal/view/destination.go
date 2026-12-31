package view

import (
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// destination is where an address leads that is no device's own, with all that
// the page says about it.
type destination struct {
	model.Destination
	network model.Network
	// device has the address, or is the one whose LAN it is in.
	device model.Device
	known  bool // whether there is such a device
	own    bool // it is this computer's
	// domain is the name that was looked up. Empty if it was the address itself.
	domain string
	// others are where the same address leads in other networks.
	others []otherDestination
}

type otherDestination struct{ title, local string }

func (d destination) deviceName() string { return d.device.Name + "." + d.network.Name }

// address is usually about something in the LAN behind a device
// (Pages/Devices/DestinationDetails.swift).
func (p *devicesPage) address(item state.DeviceItem) {
	at := deepMemo(func() destination { return p.describe(item) })
	known := func() bool { return at.Get().known }
	reachable := func() bool { return at.Get().LocalAddress != "" }
	local := func() string { return at.Get().LocalAddress }
	page(func() {
		backButton(text.SidebarDevices, p.back).Style(s.MarginBottom(12), s.NoShrink(true))
		ui.Box().Style(s.MarginBottom(16), s.NoShrink(true)).Children(func() {
			pageHeader(nil, func() string { return item.Address }, func() string {
				d := at.Get()
				place := d.network.Name + " · " + d.network.Kind.Name()
				switch {
				case d.known && d.device.Online:
					return place + " · " + text.DestinationThrough(d.deviceName())
				case d.known:
					return place + " · " + text.DestinationDeviceOffline(d.deviceName())
				case d.own:
					return place + " · " + text.ThisMac()
				}
				return place
			}, func() { ui.Show(reachable, func() { copyTextButton(local, text.CopyAddress) }) })
		})
		ui.Show(known, func() {
			pathDiagram(func() string { return at.Get().deviceName() }, item.Address, func() bool { return at.Get().device.Online && reachable() })
			ui.Box().Style(s.Height(10), s.NoShrink(true))
		})
		sectionHeader(text.DestinationPath, 0, nil)
		cardOf(func() {
			value := func(title, value func() string) {
				ui.Show(func() bool { return value() != "" }, func() {
					infoRow(title, nil, func() { ui.Text(value).Style(body, muted, s.MaxWidth(s.Percent(75))).TruncateMiddle() })
				})
			}
			value(text.DestinationDomain, func() string { return at.Get().domain })
			value(text.DestinationNetwork, func() string { return item.Device.Network })
			value(text.DestinationDevice, func() string {
				if !known() {
					return ""
				}
				return at.Get().deviceName()
			})
			value(text.DestinationRange, func() string { return at.Get().device.Route(item.Address) })
			ui.DynamicOn(func() string { return local() }, func(address string) {
				line := copyLine{title: text.AddressOnThisMac, value: func() string { return address }, copy: text.CopyAddress}
				if address != item.Address {
					line.detail = func() string { return text.DestinationMapped(item.Address) }
				}
				copyRowOrNot(line)
			})
			ui.Show(func() bool { return !known() && !at.Get().own }, func() {
				noteRow(func() string { return text.DestinationOutside(item.Device.Network) }, text.DestinationOutsideNote)
			})
		})
		ui.Show(func() bool { return len(at.Get().others) > 0 }, func() {
			sectionHeader(text.DestinationOthers, 10, nil)
			cardOf(func() {
				ui.For(func() []otherDestination { return at.Get().others }, func(o otherDestination) otherDestination { return o }, func(o otherDestination) {
					copyRowOrNot(copyLine{title: func() string { return o.title }, value: func() string { return o.local }, copy: text.CopyAddress})
				})
			})
		})
	})
}

func (p *devicesPage) describe(item state.DeviceItem) destination {
	to, _ := p.destination(item)
	search, answer := p.search()
	status := p.Listed()
	d := destination{Destination: to}
	d.network, _ = status.Network(item.Device.Network)
	d.own = slices.Contains(d.network.Addresses, item.Address)
	if i := slices.IndexFunc(d.network.Devices, func(d model.Device) bool { return d.Name == to.Device }); i >= 0 {
		d.device, d.known = d.network.Devices[i], true
	}
	if !search.IsAddress() {
		d.domain = search.Text
	}
	for _, o := range answer.destinations {
		if o.Network == item.Device.Network || o.Address != item.Address {
			continue
		}
		n, _ := status.Network(o.Network)
		name := o.Device + "." + o.Network
		title := text.DestinationOther{Network: o.Network, Device: name}.String()
		switch {
		case o.Device == "":
			title = o.Network
		case slices.ContainsFunc(n.Devices, func(d model.Device) bool { return d.Name == o.Device && slices.Contains(d.Addresses, o.Address) }):
			title = name
		}
		d.others = append(d.others, otherDestination{title, o.LocalAddress})
	}
	return d
}

// copyRowOrNot is a row with an address on this computer, if there is one.
func copyRowOrNot(l copyLine) {
	if l.value() == "" {
		infoRow(l.title, nil, func() { ui.Text(text.UnreachableFromThisMac).Style(body, muted) })
		return
	}
	copyRow(l)
}

// noteRow is a row in a card that explains something in a few lines.
func noteRow(title, note func() string) {
	ui.Column().Style(s.PaddingY(8)).Children(func() {
		ui.Text(title).Style(body)
		ui.Text(note).Style(caption, muted, paragraph)
	})
}

// pathDiagram is the way from this computer through a device to an address, as
// dots on a line (Pages/Devices/PathDiagram.swift). Open says whether packets can
// go this way now.
func pathDiagram(device func() string, end string, open func() bool) {
	closed := func() bool { return !open() }
	ui.Column().Style(card, s.Gap(6), s.Height(68), s.Padding(14, 14, 0, 14), s.NoShrink(true)).Role(ui.RoleImage).
		Label(func() string { return text.DestinationPathDescription{Device: device(), Address: end}.String() }).Children(func() {
		ui.Row().Style(row, s.Height(20)).Children(func() {
			dot := func() ui.Element {
				return ui.Box().Style(s.Size(10), s.Radius(5), s.NoShrink(true), s.Background(textColor))
			}
			line := func() {
				el := ui.Box().Style(s.Grow(1), s.Height(2), s.When(closed, s.Opacity(.3)))
				ui.Effect(func() { open(); el.Repaint() })
				el.Draw(func(p *ui.Painter, r ui.Rect) {
					path := (&ui.Path{}).MoveTo(r.X, r.Y+r.H/2).LineTo(r.X+r.W, r.Y+r.H/2).Cap(ui.ButtCap)
					if ui.Untrack(closed) {
						path.Dash(0, 4, 4)
					}
					p.StrokePath(path, 2, textColor)
				})
			}
			dot()
			line()
			dot()
			line()
			dot().Style(s.When(closed, s.Opacity(.3)))
		})
		// The name in the middle is cut off first.
		ui.Row().Style(row, s.Gap(8)).Children(func() {
			ui.Text(text.ThisMac).Style(caption, muted, s.Grow(1), s.Basis(0))
			ui.Text(device).Style(caption, s.Shrink(1), s.MaxWidth(s.Percent(62))).TruncateMiddle()
			ui.Text(end).Style(caption, muted, s.Grow(1), s.Basis(0), s.TextAlign(s.End)).TruncateMiddle()
		})
	})
}
