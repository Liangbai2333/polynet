package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// sheets are what can be open over the main window.
func (v *View) sheets() {
	// This is not v.Sheet itself, to know who closes one: the app, or the user with a
	// click next to it or with Esc.
	open := ui.NewSignal(state.Sheet{})
	ui.Watch(v.Sheet.Get, func(sheet, _ state.Sheet) { open.Set(sheet) })
	ui.Watch(open.Get, func(sheet, before state.Sheet) {
		if sheet.Kind != state.NoSheet || v.Sheet.Peek().Kind == state.NoSheet {
			return
		}
		switch before.Kind {
		case state.JoinSheet, state.LoginSheet, state.SettingsSheet:
			// It would lose what they have filled in. So it stays, until its own button
			// closes it, which has Esc as well.
			open.Set(before)
		default:
			v.Sheet.Set(sheet)
		}
	})
	ui.DialogFor(open, func(sheet state.Sheet, panel ui.Element) {
		panel.Style(s.Width(440), s.Padding(24, 24, 20, 24), s.Gap(0), s.Radius(12), s.Background(windowColor), ui.Animate(&ui.Transition{Animation: short, Size: true}))
		switch sheet.Kind {
		case state.JoinSheet:
			v.joinSheet(panel, sheet.Join)
		case state.LoginSheet:
			v.loginSheet(panel, sheet.Network)
		case state.SettingsSheet:
			v.settingsSheet(panel, sheet.Network)
		case state.RemoveSheet:
			v.removeSheet(panel, sheet.Network)
		case state.LogoutSheet:
			v.logoutSheet(panel, sheet.Network)
		}
	})
	v.about()
	v.updateAnswer()
	ui.DialogFor(v.Failure, func(err *model.DaemonError, panel ui.Element) {
		message(panel, text.FailureTitle, func() string { return errorText(err) }, func() { mainButton(text.Ok).OnClick(v.closeFailure).AutoFocus() })
	})
}

func (v *View) closeSheet()   { v.Sheet.Set(state.Sheet{}) }
func (v *View) closeFailure() { v.Failure.Set(nil) }

var messageLook = s.Of(s.Width(360), s.Padding(20), s.Gap(6), s.Radius(12), s.Background(windowColor))

// message is a dialog that only says something. The detail may be nil.
func message(panel ui.Element, title, detail func() string, buttons func()) {
	panel.Style(messageLook).Label(title)
	ui.Text(title).Style(headline)
	if detail != nil {
		ui.Text(detail).Style(body, paragraph)
	}
	sheetButtons(buttons)
}

// sheetButtons are at the end of a sheet, at the right.
func sheetButtons(buttons func()) {
	ui.Row().Style(s.Gap(8), s.Justify(s.End), s.MarginTop(14)).Children(buttons)
}
