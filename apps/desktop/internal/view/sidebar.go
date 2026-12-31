package view

import (
	"strconv"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// sidebar has the pages (Pages/Sidebar.swift).
func (v *View) sidebar() {
	ui.Column().DragWindow().Style(s.Width(168), s.NoShrink(true), s.Height(s.Fill), s.Background(sidebarColor), s.Padding(36, 10, 12, 10), s.Gap(2)).Children(func() {
		v.sidebarRow(state.Page{}, text.SidebarOverview, func() { ui.Icon(letterIcon).Style(s.Size(18), s.Margin(-1)) }, nil)
		v.sidebarRow(state.Page{Kind: state.DevicesPage}, text.SidebarDevices, func() { ui.Icon(displayIcon).Style(s.Size(16)) }, func() string {
			online, connected := 0, false
			for _, n := range v.networks() {
				if n.State == model.Connected {
					online, connected = online+n.Online(), true
				}
			}
			if !connected {
				return ""
			}
			return strconv.Itoa(online)
		})
		ui.Text(text.SidebarNetworks).Style(caption, muted, s.Padding(14, 10, 4, 10), s.NoShrink(true)).Role(ui.RoleHeading)
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Gap(2)).Children(func() {
			ui.ForStore(v.networks, networkName, func(n *ui.Store[model.Network]) {
				name := n.Peek().Name
				condition := n.Select(func(n *model.Network) model.Condition { return n.Condition() })
				v.sidebarRow(state.Page{Kind: state.NetworkPage, Network: name}, func() string { return name }, func() { statusDot(condition.Get) }, func() string {
					if n := n.Get(); n.State == model.Connected {
						return strconv.Itoa(n.Online())
					}
					return ""
				})
			})
		})
		v.updateNotice()
		textLink(text.JoinNetwork, v.join).Style(s.Margin(4, 10), s.AlignSelf(s.Start), s.NoShrink(true))
	})
}

func (v *View) sidebarRow(p state.Page, title func() string, icon func(), count func() string) {
	selected := func() bool { return v.Page.Get().Place() == p }
	ui.ButtonBase().Label(title).AccessSelected(selected).OnClick(func() { v.Page.Set(p) }).
		Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Height(32), s.NoShrink(true), s.Padding(0, 10, 0, 8), s.Gap(6), s.Radius(8), s.TextColor(textColor),
			s.When(selected, s.Background(selectedColor)), ui.Animate(&ui.Transition{Animation: short, Colors: true})).
		Children(func() {
			ui.Box().Style(s.Size(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(icon)
			ui.Text(title).Style(emphasized, s.Grow(1), s.Basis(0), s.MinWidth(0))
			if count != nil {
				ui.Text(count).Style(caption, muted, s.NoShrink(true)).ContentTransition(rolling)
			}
		})
}
