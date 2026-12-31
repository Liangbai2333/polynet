package view

import (
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// devicePage is everything about one device
// (Pages/Devices/DeviceDetails.swift).
type devicePage struct {
	*devicesPage
	key     model.DeviceKey
	kind    model.Kind
	at      *ui.Memo[model.Device]
	network *ui.Memo[model.Network]
	follow  s.Attr
	shared  shared
}

func (p *devicesPage) device(key model.DeviceKey, flies bool) {
	n, _, _ := ui.Untrack(p.Listed).Device(key)
	d := &devicePage{
		devicesPage: p, key: key, kind: n.Kind, follow: follows(flies, 0), shared: p.opened,
		at:      deepMemo(func() model.Device { _, d, _ := p.Listed().Device(key); return d }),
		network: deepMemo(func() model.Network { n, _, _ := p.Listed().Device(key); return n }),
	}
	// The panel or the overview may have opened it.
	if d.shared.item.Device != key {
		d.shared = shared{item: state.DeviceItem{Device: key}}
	}
	name := func() string { return d.at.Get().Name }
	online := func() bool { return d.at.Get().Online }
	page(func() {
		backButton(text.SidebarDevices, p.back).Style(s.MarginBottom(12), s.NoShrink(true), d.follow)
		ui.Row().Style(row, s.Gap(12), s.MarginBottom(16), s.NoShrink(true)).Children(func() {
			iconPlate(func() string { return d.at.Get().System }, 46).Style(d.shared.as(iconPart), s.When(func() bool { return !online() }, s.Opacity(.5)))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				deviceName(name, func() string { return key.Network }, .4, pageTitle, s.Of(muted, follows(flies, besideShared)), d.shared).
					Role(ui.RoleHeading).Label(func() string { return name() + "." + key.Network })
				ui.Text(func() string {
					parts := []string{d.kind.Name()}
					if system := systemName(d.at.Get().System); system != "" {
						parts = append(parts, system)
					}
					if !online() {
						parts = append(parts, text.DeviceOffline())
					}
					return strings.Join(parts, " · ")
				}).Style(body, muted, d.follow)
			})
		})
		ui.Show(online, func() {
			ui.Column().Style(appears, s.NoShrink(true), s.PaddingBottom(14)).Children(func() {
				d.latencyCard()
				ui.Show(func() bool { return d.at.Get().Path == model.Relayed }, func() {
					ui.Text(func() string { return relayNote(d.at.Get(), d.kind) }).Style(caption, muted, paragraph, s.Padding(8, 14, 0, 14), appears, d.follow)
				})
			})
		})
		ui.Column().Style(s.NoShrink(true), glides, d.follow).Children(d.access)
	})
}

var (
	latencyNumber = line(34, 40, s.Semibold)
	latencyUnit   = line(15, 20, s.Medium)
	figureText    = line(15, 19, s.Semibold)
)

// latencyCard is how far away the device is, how it is reached and what it is
// used for.
func (d *devicePage) latencyCard() {
	latencies := d.latencies(d.key)
	known := func() bool { _, ok := latencies.Get().Now(); return ok }
	ui.Column().Style(s.Radius(10), s.Overflow(s.Clip)).Children(func() {
		ui.Box().Style(tileBack, d.shared.as(cardPart))
		ui.Column().Style(d.follow).Children(func() {
			ui.Row().Style(s.Align(s.Start), s.Gap(12), s.Padding(12, 14, 6, 14)).Children(func() {
				ui.Column().Style(s.NoShrink(true)).Children(func() {
					ui.Row().Style(s.Align(s.Baseline), s.Gap(4), s.Height(40)).Children(func() {
						ui.Text(func() string {
							if latency, ok := latencies.Get().Now(); ok {
								return model.FormatMilliseconds(latency)
							}
							return "–"
						}).Style(latencyNumber).ContentTransition(rolling)
						ui.Text("ms").Style(latencyUnit, muted, s.Invisible(func() bool { return !known() }))
					})
					ui.Text(func() string {
						l := latencies.Get()
						if len(l) == 0 {
							return text.DeviceLatencyMeasuring()
						}
						switch l[len(l)-1].Result {
						case model.NoAnswer:
							return text.DeviceLatencyNoAnswer()
						case model.NotMeasured:
							return text.DeviceLatencyFailed()
						}
						return text.DeviceLatencyLastMinute()
					}).Style(caption, muted)
				})
				ui.Box().Style(s.Grow(1))
				d.way()
			})
			latencyChart(latencies)
			d.traffic()
		})
	})
}

// way is how the device is reached.
func (d *devicePage) way() {
	path := func() model.Path { return d.at.Get().Path }
	ui.Row().Style(row, s.Gap(5), s.Height(24), s.PaddingX(10), s.Radius(12), s.MinWidth(0), s.Shrink(1), s.Background(selectedColor),
		s.When(func() bool { return path() == model.Relayed }, s.Background(honey.Alpha(.45)))).
		Role(ui.RoleImage).Label(func() string { return pathDescription(d.at.Get()) }).Children(func() {
		ui.Show(func() bool { return path() != model.UnknownPath }, func() {
			ui.Icon(func() *ui.SVG {
				if path() == model.Relayed {
					return relayedIcon
				}
				return directIcon
			}).Style(s.Size(10), s.NoShrink(true), s.TextColor(textColor))
		})
		ui.Text(func() string { return pathText(d.at.Get()) }).Style(emphasized, s.Shrink(1)).TruncateMiddle()
	})
}

// traffic is there as soon as something went to the device or came from it. The
// numbers change every second, so they do not roll.
func (d *devicePage) traffic() {
	total := ui.NewMemo(func() model.Bytes {
		if m := d.Traffic.Get(); m.Latest != nil {
			return m.Latest.Networks[d.key.Network].Devices[d.key.Device]
		}
		return model.Bytes{}
	})
	speed := ui.NewMemo(func() model.Speed { m := d.Traffic.Get(); return m.DeviceSpeed(d.key) })
	ui.Show(func() bool { return total.Get() != model.Bytes{} }, func() {
		ui.Column().Style(appears).Children(func() {
			ui.Box().Style(s.Height(1), s.Background(dividerColor))
			ui.Row().Style(s.Align(s.Stretch)).Children(func() {
				for i, figure := range []struct{ title, amount func() string }{
					{text.DeviceDownload, func() string { return model.FormatSpeed(speed.Get().Received) }},
					{text.DeviceUpload, func() string { return model.FormatSpeed(speed.Get().Sent) }},
					{text.DeviceReceived, func() string { return model.FormatBytes(float64(total.Get().Received)) }},
					{text.DeviceSent, func() string { return model.FormatBytes(float64(total.Get().Sent)) }},
				} {
					if i > 0 {
						ui.Box().Style(s.Width(1), s.NoShrink(true), s.Background(dividerColor))
					}
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2), s.Padding(10, 0, 10, 14)).Children(func() {
						ui.Text(figure.amount).Style(figureText)
						ui.Text(figure.title).Style(caption, muted)
					})
				}
			})
		})
	})
}

// access is what leads to the device, and in detail what is only of use when
// something does not work.
func (d *devicePage) access() {
	device := d.at.Get
	mapped := func() bool { return len(device().UnusableAddresses()) > 0 }
	reachable := func() bool { return len(device().LocalAddresses) > 0 }
	endpoint := func() string {
		if d := device(); d.Online && d.Path == model.Direct {
			return d.Endpoint
		}
		return ""
	}
	same := func(address string) string { return address }
	addressesInNetwork := func() {
		ui.For(func() []string { return device().UnusableAddresses() }, same, func(address string) {
			infoRow(func() string { return text.DeviceAddressInNetwork(d.key.Network) }, func() string {
				if !reachable() {
					return text.UnreachableFromThisMac()
				}
				return text.DeviceAddressLeadsElsewhere()
			}, func() { ui.Text(address).Style(body, muted) })
		})
	}
	cardOf(func() {
		copyRow(copyLine{
			title:  text.DeviceName,
			detail: func() string { return shortNameText(device(), d.Listed().ShortNameOwner(device().Name)) },
			value:  func() string { return device().Name + "." + d.key.Network },
			copy:   text.CopyName,
		})
		ui.For(func() []string { return device().LocalAddresses }, same, func(address string) {
			copyRow(copyLine{title: func() string {
				if mapped() {
					return text.AddressOnThisMac()
				}
				return text.DeviceAddress()
			}, value: func() string { return address }, copy: text.CopyAddress})
		})
		ui.Show(func() bool { return !reachable() }, addressesInNetwork)
	})

	more := func() bool { return endpoint() != "" || mapped() && reachable() || len(device().Routes) > 0 }
	open := ui.NewSignal(false)
	ui.Show(more, func() {
		ui.ButtonBase().Label(text.DeviceDetails).Expanded(open).OnClick(func() { open.Set(!open.Peek()) }).
			Style(s.Gap(5), s.HitSlop(4), s.Radius(4), s.AlignSelf(s.Start), s.Margin(12, 14, 8, 14), s.TextColor(mutedColor)).Children(func() {
			ui.Text(text.DeviceDetails).Style(body, muted)
			disclosure(open.Get)
		})
		ui.Show(open, func() {
			ui.Column().Style(unfolds, s.NoShrink(true)).Children(func() {
				cardOf(func() {
					ui.Show(func() bool { return endpoint() != "" }, func() {
						copyRow(copyLine{title: text.DeviceEndpoint, value: endpoint, copy: text.CopyAddress})
					})
					ui.Show(reachable, addressesInNetwork)
					ui.Show(func() bool { return len(device().Routes) > 0 }, d.routes)
				})
			})
		})
	})
}

var unfolds = s.Of(ui.Animate(&ui.Transition{Animation: short, Opacity: true, Pose: true, ExitDuration: 120 * time.Millisecond}),
	s.Enter(s.Opacity(0), s.Y(-6)), s.Exit(s.Opacity(0), s.Y(-6)))

// routes are the LANs behind the device.
func (d *devicePage) routes() {
	ui.Row().Style(s.Align(s.Start), s.Gap(12), s.PaddingY(8)).Children(func() {
		ui.Text(text.DeviceRoutes).Style(body, s.Grow(1), s.Basis(0))
		ui.Column().Style(s.Gap(2), s.Align(s.End), s.NoShrink(true)).Children(func() {
			ui.For(func() []string { return d.at.Get().Routes }, func(r string) string { return r }, func(r string) {
				mapping := func() (model.Mapping, bool) {
					all := d.network.Get().Mappings
					i := slices.IndexFunc(all, func(m model.Mapping) bool { return m.Remote == r })
					if i < 0 {
						return model.Mapping{}, false
					}
					return all[i], true
				}
				ui.Text(r).Style(body, muted)
				ui.Show(func() bool { _, ok := mapping(); return ok }, func() {
					ui.Text(func() string {
						if m, _ := mapping(); m.Local != "" {
							return text.DeviceRouteMapped(m.Local)
						}
						return text.UnreachableFromThisMac()
					}).Style(caption, muted)
				})
			})
		})
	})
}
