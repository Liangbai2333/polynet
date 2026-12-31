package main

import (
	"fmt"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/apps/desktop/internal/view"
)

// addTray puts the icon next to the clock. A click opens the panel over it, a
// right click a menu.
func (a *app) addTray() error {
	icon := a.view.TrayIcon()
	picture, err := icon.PNG()
	if err != nil {
		return err
	}
	// As a template it is white on a dark taskbar, also when that changes.
	a.tray, err = mygo.NewTray(mygo.TrayOptions{Icon: picture, IconIsTemplate: true, ToolTip: icon.Text})
	if err != nil {
		return err
	}
	ui.Watch(a.view.TrayIcon, func(icon, _ view.TrayIcon) {
		a.tray.SetToolTip(icon.Text)
		picture, err := icon.PNG()
		if err == nil {
			err = a.tray.SetIcon(picture, true)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "polynet: the tray icon:", err)
		}
	})
	a.tray.OnClick(a.togglePanel)
	a.tray.OnRightClick(func() {
		a.tray.SetMenu(mygo.NewMenu(a.menu()))
		defer a.tray.SetMenu(nil)
		a.tray.PopUpMenu()
	})
	return nil
}

// menu is what is in the menu of the icon now.
func (a *app) menu() []*mygo.MenuItem {
	item := func(label string, click func()) *mygo.MenuItem {
		return &mygo.MenuItem{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { click() }}
	}
	items := []*mygo.MenuItem{item(text.PanelOpenWindow(), a.open), mygo.Separator()}
	if u := a.state.Updates; u.Available() {
		items = append(items, item(text.MenuCheckForUpdates(), func() { u.Check(a.open) }),
			&mygo.MenuItem{Label: text.MenuCheckAutomatically(), Type: mygo.MenuItemCheckbox, Checked: u.Daily(),
				Click: func(i *mygo.MenuItem, _ *mygo.Window) { u.SetDaily(i.Checked) }})
	}
	return append(items, item(text.AboutApp(), func() { a.state.About.Set(true); a.open() }),
		mygo.Separator(), item(text.Quit(), mygo.App.Quit))
}

func (a *app) togglePanel() {
	if a.panel != nil {
		a.panel.Close()
		return
	}
	a.panel = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray: a.tray, Placement: mygo.PlacementTop, Gap: 12, Width: view.PanelWidth, Height: 240,
		FitContent: true, Focusable: true, Shadow: true, Content: ui.View(a.view.Panel(func() { a.panel.Close() })),
	})
	a.panel.OnClosed(func() { a.panel = nil })
}
