package view

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// PanelWidth is that of the panel over the tray icon.
const PanelWidth = 340

// Panel is what the tray icon opens (Panel/PanelView.swift).
func (v *View) Panel(close func()) func() {
	return func() {
		c := ui.Current()
		theme(c)
		c.Root().Style(s.Background(windowColor))
		ui.DynamicOn(func() model.ShownKind { return v.Shown.Get().Kind }, func(k model.ShownKind) {
			// It shrinks on a screen that is not high enough.
			content := ui.Column().Style(s.Width(PanelWidth), s.MinHeight(0))
			switch k {
			case model.ShowNothing:
				content.Style(s.Padding(36), s.Align(s.Center)).Children(func() { ui.Spinner() })
			case model.ShowNetworks:
				content.Style(s.Padding(12, 8, 8, 8)).Children(func() { v.panelNetworks(close) })
			case model.ShowWelcome:
				content.Style(s.Padding(36, 50)).Children(func() {
					fullPage(text.WelcomeTitle, text.WelcomeMessage, func() { mainButton(text.JoinNetwork).OnClick(v.joinInWindow) })
				})
			case model.ShowService:
				content.Style(s.Padding(36, 24)).Children(v.serviceState)
			}
		})
	}
}

func (v *View) panelNetworks(close func()) {
	h := v.headline()
	ui.Row().Style(row, s.Gap(12), s.Padding(0, 8, 10, 8), s.NoShrink(true)).Children(func() {
		liveIcon(func() []bool { return h.Get().Dots }, 36)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Text(func() string { return titleText(h.Get()) }).Style(panelTitle).Role(ui.RoleHeading).ContentTransition(rolling)
			detail := ui.NewMemo(func() string { return panelDetail(h.Get()) })
			ui.Show(func() bool { return detail.Get() != "" }, func() {
				ui.Column().Style(s.MinHeight(18), s.Justify(s.Center)).Children(func() {
					// Two lines are enough for a long name and what is wrong with it.
					ui.Text(detail).Style(body, muted, paragraph, s.MaxLines(2), s.MarginY(-1)).ContentTransition(rolling)
				})
			})
		})
	})

	query := ui.NewSignal("")
	chosen := ui.NewSignal(model.DeviceKey{}) // the first one if it is not there
	ui.Watch(query.Get, func(_, _ string) { chosen.Set(model.DeviceKey{}) })
	matches := deepMemo(func() []model.PanelMatch { return model.FindInAll(v.networks(), model.NewSearch(query.Get())) })
	selected := ui.NewMemo(func() int {
		return max(slices.IndexFunc(matches.Get(), func(m model.PanelMatch) bool { return m.Key() == chosen.Get() }), 0)
	})
	open := func(m model.PanelMatch) {
		v.showInWindow(state.Page{Kind: state.DevicesPage, Item: state.DeviceItem{Device: m.Key()}})
	}
	ui.Column().Style(s.Margin(-1, 7, 7, 7), s.NoShrink(true)).Children(func() {
		field := searchField(text.PanelSearch, query, func(step int) {
			if all := matches.Get(); len(all) > 0 {
				chosen.Set(all[min(max(selected.Get()+step, 0), len(all)-1)].Key())
			}
		}, func() {
			if all := matches.Get(); len(all) > 0 {
				open(all[selected.Get()])
			}
		})
		// The caret says enough where the field always has the focus.
		field.Style(s.Focused(s.BorderColor(fieldColor))).FocusRing(false).AutoFocus().OnKey(func(k ui.KeyEvent) bool {
			if k.Key != ui.KeyEscape || k.Mods != 0 {
				return false
			}
			close() // also with something in the field, which would only be cleared
			return true
		})
	})

	type results int
	const (
		allNetworks results = iota
		devices
		nothing
		notConnected
	)
	ui.DynamicOn(func() results {
		switch {
		case strings.TrimSpace(query.Get()) == "":
			return allNetworks
		case len(matches.Get()) > 0:
			return devices
		case slices.ContainsFunc(v.networks(), func(n model.Network) bool { return n.State == model.Connected }):
			return nothing
		}
		return notConnected
	}, func(r results) {
		switch r {
		case allNetworks:
			panelList(networkRowHeight, func() int { return len(v.networks()) }, func() { ui.ForStore(v.networks, networkName, v.panelRow) })
		case devices:
			panelList(deviceRowHeight, func() int { return len(matches.Get()) }, func() {
				key := ui.NewMemo(func() model.DeviceKey {
					if i, all := selected.Get(), matches.Get(); i < len(all) {
						return all[i].Key()
					}
					return model.DeviceKey{}
				})
				ui.For(matches, model.PanelMatch.Key, func(m model.PanelMatch) {
					panelDevice(m, func() bool { return key.Get() == m.Key() }, func() { open(m) })
				})
			})
		case nothing:
			panelEmpty(text.SearchNothingTitle, text.SearchNothingMessage)
		case notConnected:
			panelEmpty(text.DevicesNotConnectedTitle, text.DevicesNotConnectedMessage)
		}
	})

	ui.Box().Style(s.Height(1), s.NoShrink(true), s.Background(dividerColor), s.Margin(6, 8))
	ui.Row().Style(row, s.Height(24), s.NoShrink(true), s.PaddingX(8)).Children(func() {
		textLink(text.JoinNetwork, v.joinInWindow)
		ui.Spacer()
		textLink(text.PanelOpenWindow, v.OpenWindow)
	})
}

func (v *View) showInWindow(p state.Page) {
	v.Page.Set(p)
	v.OpenWindow()
}

func (v *View) joinInWindow() {
	v.join()
	v.OpenWindow()
}

// panelDetail is shorter than detailText: the panel has less room, and shows no
// devices.
func panelDetail(h model.Headline) string {
	switch {
	case h.Detail == model.DetailDevices:
		return text.OverviewDevices(h.Online)
	case h.Detail == model.DetailOfTitle && (h.Title == model.TitleConnecting || h.Title == model.TitleNoneConnected):
		return ""
	}
	return detailText(h)
}

const (
	networkRowHeight = 46
	deviceRowHeight  = 32
	// panelRows is how many there are room for. Half a row at the end shows that
	// there are more.
	panelRows = 8.5
)

// panelList has rows that scroll if there are many.
func panelList(rowHeight float32, count func() int, rows func()) {
	ui.ScrollView().Style(s.Height(func() float32 { return min(float32(count()), panelRows) * rowHeight }), s.MinHeight(0)).Children(rows)
}

func panelEmpty(title, message func() string) {
	ui.Column().Style(s.Align(s.Center), s.Gap(2), s.PaddingY(24), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(headline)
		ui.Text(message).Style(body, muted, paragraph, s.Pretty(true), s.TextAlign(s.Center), s.MarginY(-1))
	})
}

// panelRowLook is for rows that have no card around them.
var panelRowLook = s.Of(row, s.PaddingX(8), s.Radius(8), s.Hover(s.Background(selectedColor)), s.Pressed(s.Background(pressedColor)))

func (v *View) panelRow(n *ui.Store[model.Network]) {
	name := n.Peek().Name
	condition := n.Select(func(n *model.Network) model.Condition { return n.Condition() })
	needsLogin := func() bool { return condition.Get() == model.NeedsUserLogin }
	detail := func() string { return panelNetworkText(n.Get()) }
	ui.Box().Style(s.Height(networkRowHeight), s.NoShrink(true)).Children(func() {
		ui.ButtonBase().Label(name).Description(detail).OnClick(func() { v.showInWindow(state.Page{Kind: state.NetworkPage, Network: name}) }).
			Style(panelRowLook, s.Width(s.Fill), s.Height(s.Fill), s.Gap(8)).Children(func() {
			statusDot(condition.Get)
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
				ui.Text(name).Style(headline)
				ui.Text(detail).Style(caption, s.TextColor(func() s.Color {
					switch condition.Get() {
					case model.IsConnected, model.IsConnecting, model.IsPaused:
						return mutedColor
					}
					return textColor // something for the user
				})).ContentTransition(rolling)
			})
			ui.Show(func() bool { return condition.Get() == model.IsConnected }, func() {
				ui.Icon(chevronIcon).Style(s.Size(11), s.NoShrink(true), s.TextColor(faintColor))
			})
			// Room for the control, which cannot be inside of another button.
			ui.Show(needsLogin, func() {
				ui.Text(text.PanelLogIn).Style(body, s.PaddingX(12), s.NoShrink(true), s.Opacity(0)).AccessHidden(true)
			}, func() { ui.Box().Style(s.Width(36), s.NoShrink(true)) })
		})
		ui.Row().Style(s.Position(s.Absolute), s.Right(8), s.Top(0), s.Bottom(0), s.Align(s.Center)).Children(func() {
			ui.Show(needsLogin, func() {
				mainButton(text.PanelLogIn).Label(func() string { return text.PanelLogInTo(name) }).OnClick(func() {
					v.Sheet.Set(state.Sheet{Kind: state.LoginSheet, Network: name})
					v.showInWindow(state.Page{Kind: state.NetworkPage, Network: name})
				})
			}, func() { v.pauseSwitch(n) })
		})
	})
}

// panelNetworkText is the line under the name of a network.
func panelNetworkText(n model.Network) string {
	switch {
	case n.Condition() == model.IsConnected:
		return text.PanelNetworkConnected(n.Kind.Name(), n.Online())
	case n.Condition() == model.IsPaused:
		return text.PanelNetworkPaused()
	case n.LoginExpired():
		return text.LoginExpired()
	}
	return conditionText(n.Condition())
}

func panelDevice(m model.PanelMatch, selected func() bool, open func()) {
	name := m.Device.Name + "." + m.Network
	el := ui.ButtonBase().Label(name).Description(m.Address).AccessSelected(selected).OnClick(open).
		Style(panelRowLook, s.Height(deviceRowHeight), s.NoShrink(true), s.Gap(12), s.When(selected, s.Background(selectedColor)))
	el.Children(func() {
		faint := s.When(!m.Device.Online, s.Opacity(.4))
		// The end of a long name is what tells the devices apart.
		ui.RichText(func() {
			ui.Text(m.Device.Name).Style(s.FontWeight(s.Medium))
			ui.Text("." + m.Network).Style(muted)
		}).Style(body, faint, s.Grow(1), s.Basis(0), s.MinWidth(0)).TruncateMiddle()
		ui.Text(m.Address).Style(body, muted, faint, s.NoShrink(true))
	})
	ui.Watch(selected, func(is, _ bool) {
		if is {
			el.ScrollIntoView(ui.ScrollIntoViewOptions{})
		}
	})
}
