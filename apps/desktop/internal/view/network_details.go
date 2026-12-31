package view

import (
	"context"
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// networkDetails is what the page of a connected network shows
// (Pages/NetworkDetails.swift).
func (v *View) networkDetails(n *ui.Store[model.Network]) {
	name := n.Peek().Name
	cardOf(func() {
		thisComputer(n)
		ui.Show(func() bool { return n.Get().MagicDNS != nil }, func() {
			infoRow(func() string { return "MagicDNS" }, nil, func() {
				ui.Text(func() string {
					if dns := n.Get().MagicDNS; dns != nil && dns.Enabled {
						return dns.Suffix
					}
					return text.NetworkMagicDNSOff()
				}).Style(body, muted)
			})
		})
		v.inboundRow(n)
	})
	v.trafficSection(func() []string { return []string{name} }, 18, 92)
	sectionHeader(text.NetworkDevices, 18, nil)
	v.deviceTable(n)
	lans := deepMemo(func() []model.SharedLAN { return n.Get().SharedLANs() })
	ui.Show(func() bool { return len(lans.Get()) > 0 }, func() {
		sectionHeader(text.NetworkLANs, 18, nil)
		cardOf(func() {
			ui.For(lans, func(lan model.SharedLAN) string { return lan.Range }, func(lan model.SharedLAN) { lanRow(lan, name) })
		})
	})
}

// thisComputer is the name and the address of this computer in the network.
func thisComputer(n *ui.Store[model.Network]) {
	name := func() string { n := n.Get(); return n.HostName + "." + n.Name }
	address := func() string {
		if a := n.Get().Addresses; len(a) > 0 {
			return a[0]
		}
		return ""
	}
	ui.Row().Style(row, s.Gap(16), s.PaddingY(9)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(text.ThisMac).Style(body)
			// The button is a little higher than the line.
			ui.Row().Style(row, s.Gap(4), s.Height(15)).Children(func() {
				ui.Text(name).Style(caption, muted, s.MinWidth(0)).TruncateMiddle()
				copyButton(name, text.CopyName)
			})
		})
		ui.Show(func() bool { return address() != "" }, func() {
			ui.Row().Style(row, s.Gap(4), s.NoShrink(true)).Children(func() {
				copyButton(address, text.CopyAddress)
				ui.Text(address).Style(body, muted, s.NoShrink(true))
			})
		})
	})
}

// inboundRow says whether the network's devices may connect to this computer.
func (v *View) inboundRow(n *ui.Store[model.Network]) {
	name := n.Peek().Name
	// Nothing else keeps anyone out, so this is not only a side note.
	open := n.Select(func(n *model.Network) bool { return n.Kind == model.EasyTier && n.Inbound })
	explanation := func() string {
		switch {
		case n.Get().Kind == model.Tailscale:
			return text.NetworkInboundTailscale()
		case open.Get():
			return text.NetworkInboundEasyTierOn()
		}
		return text.NetworkInboundEasyTierOff()
	}
	infoRow(text.NetworkInbound, explanation, func() {
		v.daemonSwitch(func() bool { return n.Get().Inbound }, func(ctx context.Context, on bool) error {
			return v.Daemon.SetInbound(ctx, name, on)
		}).Label(text.NetworkInbound).Description(explanation)
	}, s.When(open, s.TextColor(textColor)))
}

// deviceTable has the devices as rows of a card, those that are offline only if
// the user wants to see them.
func (v *View) deviceTable(n *ui.Store[model.Network]) {
	devices := func(online bool) func() []model.Device {
		return func() (out []model.Device) {
			for _, d := range n.Get().Devices {
				if d.Online == online {
					out = append(out, d)
				}
			}
			return out
		}
	}
	id := func(d model.Device) string { return d.ID }
	row := func(d *ui.Store[model.Device]) { v.networkDevice(d, n.Peek().Name) }
	open := ui.NewSignal(false)
	cardOf(func() {
		ui.Show(func() bool { return len(n.Get().Devices) == 0 }, func() {
			ui.Text(text.NetworkNoDevices).Style(body, muted, s.PaddingY(9))
		})
		ui.ForStore(devices(true), id, row)
		ui.Show(func() bool { return n.Get().Offline() > 0 }, func() {
			linkRow(func() {
				ui.ButtonBase().Label(text.DeviceOffline).Expanded(open).OnClick(func() { open.Set(!open.Peek()) }).Style(tableRowLook, s.Gap(6), muted).Children(func() {
					ui.Text(text.DeviceOffline).Style(body, muted, s.Grow(1))
					ui.Text(func() string { return strconv.Itoa(n.Get().Offline()) }).Style(body, muted).ContentTransition(rolling)
					disclosure(open.Get)
				})
			})
			ui.Show(open, func() { ui.ForStore(devices(false), id, row) })
		})
	}).Style(s.Overflow(s.Clip), ui.Animate(&ui.Transition{Animation: short, Height: true}))
}

var tableRowLook = s.Of(rowLook, s.Direction(s.Horizontal), s.Align(s.Center), s.Height(32))

func (v *View) networkDevice(d *ui.Store[model.Device], network string) {
	name := func() string { return usableName(d.Get(), network) }
	address := func() string { return usableAddress(d.Get()) }
	online := d.Peek().Online // another list has it as soon as that changes
	strong, weak := textColor, mutedColor
	if !online {
		strong, weak = faintColor, faintColor
	}
	linkRow(func() {
		ui.ButtonBase().Label(name).Description(address).OnClick(func() {
			v.Page.Set(state.Page{Kind: state.DevicesPage, Item: state.DeviceItem{Device: model.DeviceKey{Network: network, Device: d.Peek().ID}}})
		}).Style(tableRowLook, s.Gap(12)).Children(func() {
			ui.Text(name).Style(body, s.TextColor(strong), s.Grow(1), s.Basis(0), s.MinWidth(0)).TruncateMiddle()
			ui.Text(address).Style(body, s.TextColor(weak), s.NoShrink(true))
		})
	}).Style(appears, s.Enter(s.Y(-8)), s.Exit(s.Y(-8)))
}

// usableName is what leads to the device from this computer: its short name, if
// no earlier network has a device with the same.
func usableName(d model.Device, network string) string {
	if d.ShortName {
		return d.Name
	}
	return d.Name + "." + network
}

// usableAddress is the address that leads to the device from this computer, or
// its own in the network if none does.
func usableAddress(d model.Device) string {
	for _, addresses := range [][]string{d.LocalAddresses, d.Addresses} {
		if len(addresses) > 0 {
			return addresses[0]
		}
	}
	return ""
}

func lanRow(lan model.SharedLAN, network string) {
	first := lan.Devices[0] + "." + network
	through := func() string {
		switch others := len(lan.Devices) - 1; {
		case !lan.Online:
			return text.LanDeviceOffline(first)
		case others > 0:
			return text.LanThroughSeveral(first, others)
		}
		return text.LanThrough(first)
	}
	color, padding := textColor, float32(8)
	if !lan.Online {
		color = faintColor
	}
	if len(lan.Overlaps) > 0 {
		padding = 9
	}
	ui.Row().Style(row, s.Gap(12), s.PaddingY(padding)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(lan.Range).Style(body, s.TextColor(color))
			for _, o := range lan.Overlaps {
				ui.Text(func() string { return overlapText(o) }).Style(caption, muted, paragraph)
			}
		})
		ui.Text(through).Style(body, muted, s.TextAlign(s.End), s.NoShrink(true), s.MaxWidth(s.Percent(50))).TruncateMiddle()
	})
}

func overlapText(o model.Overlap) string {
	switch reachable := o.Local != ""; {
	case o.Network != "" && o.Part != "" && reachable:
		return text.LanPartDuplicate{Part: o.Part, Network: o.Network, Range: o.Local}.String()
	case o.Network != "" && o.Part != "":
		return text.LanPartDuplicateUnreachable{Part: o.Part, Network: o.Network}.String()
	case o.Network != "" && reachable:
		return text.LanDuplicate{Network: o.Network, Range: o.Local}.String()
	case o.Network != "":
		return text.LanDuplicateUnreachable(o.Network)
	case o.Part != "" && reachable:
		return text.LanPartOfThisMac{Part: o.Part, Range: o.Local}.String()
	case o.Part != "":
		return text.LanPartOfThisMacUnreachable(o.Part)
	case reachable:
		return text.LanOfThisMac(o.Local)
	}
	return text.LanOfThisMacUnreachable()
}
