package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
)

// How large the main window is at first, and at least. On the Mac it is 520
// high; here the buttons of the window have a line of their own.
const (
	WindowWidth  = 780
	WindowHeight = 540
)

// Window is what the main window shows (Pages/MainWindow.swift).
func (v *View) Window() {
	c := ui.Current()
	theme(c)
	c.Root().Style(s.Background(windowColor))
	ui.DynamicOn(func() model.ShownKind { return v.Shown.Get().Kind }, func(k model.ShownKind) {
		// Everything in it fills the window.
		ui.Box().Style(swaps, s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
			switch k {
			case model.ShowNetworks:
				v.UseTraffic()
				ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					v.sidebar()
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill)).Children(func() {
						titleBar()
						v.page()
					})
				})
			case model.ShowWelcome:
				alone(v.welcome)
			case model.ShowService:
				alone(v.serviceState)
			}
		})
	})
	v.sheets()
}

// titleBar is the line of the window's own buttons, which moves the window.
func titleBar() {
	bar := ui.Current().TitleBar()
	ui.Box().DragWindow().Style(s.Height(func() float32 { return max(bar.Get().Bottom, 14) }), s.NoShrink(true))
}

// alone is for a page without the sidebar.
func alone(content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		titleBar()
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(0, 20, 40, 20)).Children(content)
	})
}

// page is the one that the user has chosen.
func (v *View) page() {
	ui.DynamicOn(func() state.Page { return v.Page.Get().Place() }, func(p state.Page) {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinHeight(0), swaps, s.Enter(s.Y(8))).Children(func() {
			switch p.Kind {
			case state.OverviewPage:
				v.overview()
			case state.DevicesPage:
				v.devices()
			case state.NetworkPage:
				v.network(p.Network)
			}
		})
	})
	// The network of the page may be removed, perhaps by the command line.
	ui.Watch(func() bool {
		p := v.Page.Get()
		_, there := v.Status().Network(p.Network)
		return p.Kind == state.NetworkPage && !there
	}, func(gone, _ bool) {
		if gone {
			v.Page.Set(state.Page{})
		}
	})
}

// join opens the sheet to join a network, but not over one for it that is open
// already and may be half filled in.
func (v *View) join() {
	if v.Sheet.Peek().Kind != state.JoinSheet {
		v.Sheet.Set(state.Sheet{Kind: state.JoinSheet, Join: model.Tailscale})
	}
}
