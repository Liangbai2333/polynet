package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// settingsSheet changes the settings of a network (Pages/SettingsSheet.swift).
func (v *View) settingsSheet(panel ui.Element, network string) {
	e := v.EditSettings(network)
	ui.OnCleanup(e.Forget)
	cancel := func() {
		if !e.Saving.Peek() {
			v.closeSheet()
		}
	}
	v.sheetWithCancel(panel, cancel)
	title := func() string { return text.SettingsTitle(network) }
	panel.Label(title)

	blank := e.Form.Peek()
	f := &form{Store: e.Form, networks: v.NetworkNames, hostName: e.DefaultHostName.Get, focus: ui.NewSignal(blank.Fields()[0])}
	save := func() {
		if e.Save(); !e.Saving.Peek() {
			f.focusMistake()
		}
	}
	ui.Watch(e.Saving.Get, func(now, before bool) {
		if before && !now { // the daemon has refused them
			f.focusMistake()
		}
	})
	ui.Text(title).Style(sheetTitle, s.NoShrink(true)).TruncateMiddle().Role(ui.RoleHeading)
	ui.DynamicOn(func() bool { return e.Failure.Get() != nil }, func(failed bool) {
		if failed {
			ui.Text(func() string {
				if err := e.Failure.Get(); err != nil {
					return errorText(err)
				}
				return ""
			}).Style(body, paragraph, s.Margin(8, 0, 22, 0)).Role(ui.RoleAlert)
			return
		}
		ui.Shortcut(0, ui.KeyEnter, save)
		ui.Text(text.SettingsNote).Style(body, muted, s.MarginBottom(14), s.NoShrink(true))
		// Until the settings are there, empty fields take their place, so that the
		// sheet has its size from the start.
		ui.Column().Style(s.MinHeight(0), s.Invisible(func() bool { return !e.Loaded.Get() })).Disabled(e.Saving).Children(f.fields)
		f.failure(22)
	})
	ui.Row().Style(row, s.Gap(8), s.Justify(s.End), s.NoShrink(true)).Children(func() {
		ui.Show(e.Saving, func() { ui.Spinner() })
		button(text.Cancel).OnClick(cancel).Disabled(e.Saving)
		ui.DynamicOn(func() bool { return e.Failure.Get() != nil }, func(failed bool) {
			if failed {
				mainButton(text.Retry).OnClick(e.Load).AutoFocus()
			} else {
				mainButton(text.Save).OnClick(save).Disabled(func() bool { return !e.CanSave() })
			}
		})
	})
}
