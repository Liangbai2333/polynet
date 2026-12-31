package view

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// removeSheet asks before a network is removed (Pages/NetworkSheets.swift).
func (v *View) removeSheet(panel ui.Element, network string) {
	// As it is now. The daemon does not have it any more just before the sheet
	// closes, and the text should not change then.
	n, _ := v.Shown.Peek().Status.Network(network)
	message := text.RemoveTailscaleMessage
	switch {
	case n.Kind == model.EasyTier:
		message = text.RemoveEasyTierMessage
	case n.Condition() == model.IsPaused:
		message = text.RemovePausedMessage // it cannot be logged out of
	}
	v.confirmSheet(panel, state.Sheet{Kind: state.RemoveSheet, Network: network}, question{
		title: func() string { return text.RemoveTitle(network) }, message: message, button: text.Remove, destructive: true,
		action: func(ctx context.Context) error { return v.Daemon.Remove(ctx, network) },
		done:   func() { v.Page.Set(state.Page{}) },
	})
}

// logoutSheet asks before the user is logged out of a tailnet.
func (v *View) logoutSheet(panel ui.Element, network string) {
	v.confirmSheet(panel, state.Sheet{Kind: state.LogoutSheet, Network: network}, question{
		title:   func() string { return text.LogOutTitle(network) },
		message: func() string { return text.LogOutMessage(network) }, button: text.LogOut,
		action: func(ctx context.Context) error { return v.Daemon.Logout(ctx, network) },
	})
}

type question struct {
	title, message, button func() string
	destructive            bool
	action                 func(ctx context.Context) error
	done                   func() // may be nil
}

// destructiveLook is for a button that does what cannot be undone.
var destructiveLook = s.Of(s.TextColor(troubleColor), s.Background(troubleColor.Alpha(.08)), s.BorderColor(s.Transparent),
	s.Hover(s.Background(troubleColor.Alpha(.12))), s.Pressed(s.Background(troubleColor.Alpha(.2))))

// confirmSheet is a question about a network. It stays until the daemon has done
// it, and says why if it did not.
func (v *View) confirmSheet(panel ui.Element, sheet state.Sheet, q question) {
	c := ui.Current()
	running := ui.NewSignal(false)
	failure := ui.NewSignal[*model.DaemonError](nil)
	v.keepSheet(sheet, running)
	confirm := func() {
		running.Set(true)
		failure.Set(nil)
		v.Do(q.action, func(err error) {
			running.Set(false)
			open := v.Sheet.Peek() == sheet
			switch {
			case err == nil:
				if q.done != nil {
					q.done()
				}
				if open {
					v.closeSheet()
				}
			case open:
				failure.Set(model.AsDaemonError(err))
				c.Announce(errorText(failure.Peek()))
			default: // the panel has opened another one
				v.Failure.Set(model.AsDaemonError(err))
			}
		})
	}

	panel.Style(s.PaddingTop(22)).Label(q.title)
	ui.Text(q.title).Style(sheetTitle, paragraph, s.MarginBottom(2)).Role(ui.RoleHeading)
	ui.Text(q.message).Style(body, muted, paragraph)
	ui.Show(func() bool { return failure.Get() != nil }, func() {
		ui.Text(func() string {
			if err := failure.Get(); err != nil {
				return errorText(err)
			}
			return ""
		}).Style(body, paragraph, s.TextColor(mistakeColor), s.MarginTop(10)).Selectable()
	})
	ui.Row().Style(row, s.Gap(8), s.MarginTop(16)).Children(func() {
		ui.Show(running, func() { ui.Spinner() })
		ui.Spacer()
		button(text.Cancel).OnClick(v.closeSheet).Disabled(running)
		if q.destructive {
			// It does not get the focus: Enter does not do what cannot be undone.
			button(q.button).Style(destructiveLook).OnClick(confirm).Disabled(running)
		} else {
			mainButton(q.button).Style(s.AlignSelf(s.Stretch)).OnClick(confirm).Disabled(running).AutoFocus()
		}
	})
}

// keepSheet keeps the user from closing the sheet while it is busy.
func (v *View) keepSheet(sheet state.Sheet, busy *ui.Signal[bool]) {
	ui.Watch(v.Sheet.Get, func(now, _ state.Sheet) {
		if now.Kind == state.NoSheet && busy.Peek() {
			v.Sheet.Set(sheet)
		}
	})
}
