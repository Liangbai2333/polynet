package view

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// allDevices is every device as a tile, by network, or those that a search
// found. Above them are the devices that are in use
// (Pages/Devices/AllDevices.swift).
type allDevices struct {
	*devicesPage
	searching *ui.Memo[bool]
	groups    *ui.Memo[[]model.DeviceGroup]
	selected  *ui.Selector[state.DeviceItem]
	// follow is for what is not the device that the user comes back from, and
	// beside for the rest of that one.
	follow, beside s.Attr
}

// found is what there is to show.
type found int

const (
	foundDevices found = iota
	noneOffline        // this computer is
	nonePaused
	noneInNetworks
	noneConnected
	waitsForDaemon
	daemonFailed
	foundNothing
)

func (p *devicesPage) all(flies bool) {
	a := &allDevices{devicesPage: p, follow: follows(flies, 0), beside: follows(flies, besideShared)}
	a.searching = ui.NewMemo(func() bool { return model.NewSearch(p.typed.Get()).Text != "" })
	a.groups = deepMemo(func() []model.DeviceGroup {
		if !a.searching.Get() {
			return p.Listed().ListDevices()
		}
		search, answer := p.search()
		return p.Listed().FindDevices(search, answer.destinations)
	})
	// Where the arrow keys went in the results of the search.
	picked := ui.NewSignal(state.DeviceItem{})
	selected := ui.NewMemo(func() state.DeviceItem {
		if !a.searching.Get() {
			return state.DeviceItem{}
		}
		return state.Selected(state.ItemsOf(a.groups.Get()), picked.Get())
	})
	a.selected = ui.NewSelector(selected)
	onChange(p.typed.Get, func(string) {
		picked.Set(state.DeviceItem{})
		p.scroll.ScrollTo(0, 0)
		ui.Current().DisableAnimations() // else what is found flies about
	})

	ui.Box().Style(s.Padding(4, 20, 12, 20), s.NoShrink(true), a.follow).Children(func() {
		pageHeader(nil, text.SidebarDevices, a.subtitle, func() {
			searchField(text.DeviceSearchPrompt, p.typed, func(step int) {
				if a.searching.Peek() {
					picked.Set(state.Next(state.ItemsOf(a.groups.Peek()), selected.Peek(), step))
				}
			}, func() {
				if item := selected.Peek(); item != (state.DeviceItem{}) {
					p.show(shared{item: item})
				}
			}).Style(s.Width(190))
		})
	})
	ui.DynamicOn(ui.NewMemo(a.found).Get, func(f found) {
		if f == foundDevices {
			ui.ScrollView().TrackScroll(p.scroll).Style(s.Grow(1), s.Basis(0), s.Padding(6, 20, 18, 20)).Children(func() {
				a.devicesInUse()
				ui.ForStore(a.groups, func(g model.DeviceGroup) string { return g.Network }, a.group)
			})
			return
		}
		ui.Column().Style(s.Grow(1), a.follow).Children(func() { a.nothing(f) })
	})
}

func (a *allDevices) subtitle() string {
	online, connected := 0, false
	for _, g := range a.Listed().ListDevices() {
		online, connected = online+len(g.Devices), true
	}
	if !connected {
		return ""
	}
	return text.DevicesOnline(online)
}

func (a *allDevices) found() found {
	if len(a.groups.Get()) > 0 {
		return foundDevices
	}
	if a.searching.Get() {
		switch search, answer := a.search(); {
		case answer.err != nil:
			return daemonFailed
		case !answer.known && search.CanBeResolved():
			return waitsForDaemon
		}
		return foundNothing
	}
	status := a.Listed()
	switch {
	case status.Offline:
		return noneOffline
	case !slices.ContainsFunc(status.Networks, func(n model.Network) bool { return !n.Paused }):
		return nonePaused
	case slices.ContainsFunc(status.Networks, func(n model.Network) bool { return n.State == model.Connected }):
		return noneInNetworks
	}
	return noneConnected
}

func (a *allDevices) nothing(f found) {
	switch f {
	case noneOffline:
		emptyState(text.OfflineTitle, text.OfflineMessage, nil)
	case nonePaused:
		emptyState(text.DevicesPausedTitle, text.DevicesPausedMessage, nil)
	case noneInNetworks:
		emptyState(text.DevicesNoneTitle, text.DevicesNoneMessage, nil)
	case noneConnected:
		emptyState(text.DevicesNotConnectedTitle, text.DevicesNotConnectedMessage, nil)
	case daemonFailed:
		emptyState(text.SearchFailedTitle, func() string { _, answer := a.search(); return lookUpText(answer.err) }, nil)
	case foundNothing:
		emptyState(text.SearchNothingTitle, text.SearchNothingMessage, nil)
	case waitsForDaemon:
		// That rarely takes long enough to be seen.
		late := ui.NewSignal(false)
		cancel := ui.Current().After(time.Second, func() { late.Set(true) })
		ui.OnCleanup(cancel)
		ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.PaddingBottom(66)).Children(func() {
			ui.Show(late.Get, func() { ui.Spinner() })
		})
	}
}

// glides is for a part of the page that makes room for another.
var glides = ui.Animate(&ui.Transition{Animation: long, Position: true})

// group is a network with its devices.
func (a *allDevices) group(g *ui.Store[model.DeviceGroup]) {
	network := g.Peek().Network
	offline := g.Select(func(g *model.DeviceGroup) int { return len(g.Offline) })
	isOpen := func() bool { return a.open.Has(network) }
	ui.Column().Style(s.Gap(8), s.PaddingBottom(18), s.NoShrink(true), glides).Children(func() {
		ui.Row().Style(row, s.Gap(6), a.follow).Children(func() {
			ui.Text(network).Style(headline, s.Shrink(1)).Role(ui.RoleHeading)
			ui.Text(g.Peek().Kind.Name()).Style(body, muted, s.NoShrink(true))
			ui.Box().Style(s.Grow(1), s.MinWidth(6))
			ui.Show(func() bool { return offline.Get() > 0 }, func() {
				title := func() string { return text.DevicesOffline(offline.Get()) }
				ui.ButtonBase().Label(title).Expanded(isOpen).OnClick(func() { a.open.Toggle(network) }).
					Style(s.Gap(5), s.HitSlop(6), s.Radius(4), s.TextColor(mutedColor)).Children(func() {
					ui.Text(title).Style(caption, muted)
					disclosure(isOpen)
				})
			})
		})
		ui.Box().Style(s.Columns(s.RepeatAutoFill(s.Fr(1).Min(170))), s.Gap(8)).Children(func() {
			ui.ForStore(func() []model.Device {
				g := g.Get()
				if !isOpen() {
					return g.Devices
				}
				return slices.Concat(g.Devices, g.Offline)
			}, func(d model.Device) string { return d.ID }, func(d *ui.Store[model.Device]) { a.deviceTile(g, d) })
			ui.ForStore(func() []model.Destination { return g.Get().Addresses }, func(d model.Destination) string { return d.Address },
				func(d *ui.Store[model.Destination]) {
					at := d.Peek()
					a.tile(shared{item: state.AddressItem(network, at.Address)}, tile{
						icon: func() *ui.SVG { return globeIcon }, name: func() string { return at.Address }, network: func() string { return "" },
						detail: func() string {
							if d := d.Get(); d.Device != "" {
								return text.DestinationVia(d.Device)
							}
							return ""
						},
					}, appears)
				})
		})
	})
}

func (a *allDevices) deviceTile(g *ui.Store[model.DeviceGroup], d *ui.Store[model.Device]) {
	network, id := g.Peek().Network, d.Peek().ID
	online := d.Select(func(d *model.Device) bool { return d.Online })
	how := appears
	// Those that are offline come one after the other, but nobody waits for the
	// last of many.
	if i := slices.IndexFunc(g.Peek().Offline, func(d model.Device) bool { return d.ID == id }); i >= 0 {
		in := spring(320*time.Millisecond, 0)
		in.Delay = time.Duration(min(i, 8)) * 30 * time.Millisecond
		how = s.Of(ui.Animate(&ui.Transition{Animation: in, Opacity: true, Pose: true, ExitDuration: 120 * time.Millisecond, ExitDelay: -1}),
			s.Enter(s.Opacity(0), s.Y(12)), s.Exit(s.Opacity(0)))
	}
	a.tile(shared{item: state.DeviceItem{Device: model.DeviceKey{Network: network, Device: id}}}, tile{
		icon: func() *ui.SVG { return deviceIcon(d.Get().System) },
		name: func() string { return d.Get().Name },
		// The shortest name that leads to the device from this computer.
		network: func() string {
			if d.Get().ShortName {
				return ""
			}
			return network
		},
		full:  func() string { return d.Get().Name + "." + network },
		faint: func() bool { return !online.Get() },
	}, how)
}

// tile is what one shows. Detail, full (the whole name) and faint may be nil.
type tile struct {
	icon          func() *ui.SVG
	name, network func() string
	detail, full  func() string
	faint         func() bool
}

func (t tile) title() string {
	if network := t.network(); network != "" {
		return t.name() + "." + network
	}
	return t.name()
}

var (
	tileLook = s.Of(s.Radius(10), s.Hover(s.Background(selectedColor)), s.Pressed(s.Background(pressedColor), s.Scale(.97)),
		ui.Animate(&ui.Transition{Animation: pop, Pose: true}))
	tileRow = s.Of(tileLook, s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(8), s.Height(38), s.PaddingX(10), s.MinWidth(0))
	// tileBack is behind what is in a tile. It becomes the card of the latency.
	tileBack = s.Of(s.Position(s.Absolute), s.Insets(0), s.Radius(10), s.Background(cardColor))
)

// tile is in a box that comes and goes, because the tile itself moves when it is
// pressed.
func (a *allDevices) tile(sh shared, t tile, how s.Attr) {
	selected := func() bool { return a.selected.Is(sh.item) }
	whole, rest := a.follows(sh)
	box := ui.Box().Style(how, whole)
	onChange(selected, func(is bool) {
		if is {
			box.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
	box.Children(func() {
		b := ui.ButtonBase().Label(t.title).AccessSelected(selected).OnClick(func() { a.show(sh) }).Style(tileRow, s.When(selected, s.Background(selectedColor)))
		if t.full != nil {
			b.Tooltip(t.full)
		}
		if t.faint != nil {
			b.Style(s.When(t.faint, s.Opacity(.5))).Description(func() string {
				if t.faint() {
					return text.DeviceOffline()
				}
				return ""
			})
		}
		b.Children(func() {
			ui.Box().Style(tileBack, sh.as(cardPart))
			ui.Box().Style(s.Size(20, 16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), sh.as(iconPart)).AccessHidden(true).Children(func() {
				ui.Icon(t.icon).Style(s.Size(20, 16), s.TextColor(mutedColor))
			})
			// The title of the group has the network's name.
			deviceName(t.name, t.network, 0, body, rest, sh)
			if t.detail != nil {
				ui.Box().Style(s.Grow(1))
				ui.Text(t.detail).Style(caption, muted, s.Shrink(1), rest).TruncateMiddle()
			}
		})
	})
}

// follows is for a tile and for what in it is not shared.
func (a *allDevices) follows(sh shared) (whole, rest s.Attr) {
	if sh == a.opened {
		return s.Attr{}, a.beside
	}
	return a.follow, s.Attr{}
}

// devicesInUse are those that this computer exchanges something with now. They
// are in their networks too, so that nothing changes its place there.
func (a *allDevices) devicesInUse() {
	keys := deepMemo(func() []model.DeviceKey {
		if a.searching.Get() {
			return nil
		}
		return a.Listed().InUse(a.Traffic.Get())
	})
	ui.Show(func() bool { return len(keys.Get()) > 0 }, func() {
		ui.Column().Style(s.Gap(8), s.PaddingBottom(18), s.NoShrink(true), appears).Children(func() {
			ui.Text(text.DevicesInUse).Style(headline, a.follow).Role(ui.RoleHeading)
			ui.Box().Style(s.Columns(s.RepeatAutoFill(s.Fr(1).Min(260))), s.Gap(8)).Children(func() {
				ui.For(keys, func(k model.DeviceKey) model.DeviceKey { return k }, a.deviceCard)
			})
		})
	})
}

var comesOn = s.Of(ui.Animate(&ui.Transition{Animation: long, Opacity: true, Pose: true, Position: true}),
	s.Enter(s.Opacity(0), s.Scale(.96)), s.Exit(s.Opacity(0), s.Scale(.96)))

func (a *allDevices) deviceCard(key model.DeviceKey) {
	d := deepMemo(func() model.Device { _, d, _ := a.Listed().Device(key); return d })
	latencies := a.latencies(key)
	name := func() string { return d.Get().Name }
	way := func() string {
		if latency, ok := latencies.Get().Now(); ok {
			return pathText(d.Get()) + " · " + model.FormatLatency(latency)
		}
		return pathText(d.Get())
	}
	speed := ui.NewMemo(func() model.Speed { m := a.Traffic.Get(); return m.DeviceSpeed(key) })
	sh := shared{item: state.DeviceItem{Device: key}, inUse: true}
	whole, rest := a.follows(sh)
	ui.Box().Style(comesOn, whole).Children(func() {
		ui.ButtonBase().Label(func() string { return name() + "." + key.Network }).Description(func() string {
			if v := speed.Get(); v != (model.Speed{}) {
				return way() + " · " + speedText(v)
			}
			return way()
		}).OnClick(func() { a.show(sh) }).
			Style(tileLook, s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Start), s.Gap(10), s.Padding(10), s.MinWidth(0)).Children(func() {
			ui.Box().Style(tileBack, sh.as(cardPart))
			iconPlate(func() string { return d.Get().System }, 34).Style(sh.as(iconPart))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Stretch)).Children(func() {
				deviceName(name, func() string { return key.Network }, .4, emphasized, s.Of(muted, rest), sh)
				ui.Row().Style(row, s.Gap(8), rest).Children(func() {
					ui.Text(way).Style(caption, muted, s.Grow(1), s.Basis(0), s.MinWidth(0)).TruncateMiddle()
					// Only of the direction in which there is more.
					ui.Text(func() string {
						switch v := speed.Get(); {
						case v == model.Speed{}:
							return ""
						case v.Received >= v.Sent:
							return "↓ " + model.FormatSpeed(v.Received)
						default:
							return "↑ " + model.FormatSpeed(v.Sent)
						}
					}).Style(caption, muted, s.NoShrink(true))
				})
			})
		})
	})
}
