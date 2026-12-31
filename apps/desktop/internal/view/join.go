package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// joinSheet joins a network (Pages/JoinSheet.swift). It goes on with the one that
// is being joined, if there is one.
func (v *View) joinSheet(panel ui.Element, kind model.Kind) {
	j := v.Joining.Peek()
	if j == nil {
		j = v.NewJoining(model.NewForm(kind))
	}
	ui.OnCleanup(j.Leave)
	cancel := func() {
		if j.Step.Peek() == state.FillIn {
			v.closeSheet()
		} else {
			j.Cancel()
		}
	}
	v.sheetWithCancel(panel, cancel)
	cancelling := func() bool { return j.Step.Get() == state.Cancelling }
	ui.DynamicOn(func() bool { j.Step.Get(); return j.Login != nil }, func(loggingIn bool) {
		if loggingIn {
			panel.Label(text.LoginTitle)
			ui.Column().Style(comesFrom(40, 0)).Children(func() { v.login(j.Login, cancelling, cancel) })
			return
		}
		panel.Label(text.JoinTitle)
		ui.Column().Style(comesFrom(-40, 0), s.MinHeight(0)).Children(func() { v.joinForm(j, cancelling, cancel) })
	})
}

// sheetWithCancel is a sheet that only its buttons close. Esc is the one to
// cancel.
func (v *View) sheetWithCancel(panel ui.Element, cancel func()) {
	// It grows and shrinks around what is in it, but never beyond the window.
	panel.Style(s.Overflow(s.Clip)).OverlayShortcut(0, ui.KeyEscape, cancel)
}

func (v *View) joinForm(j *state.Joining, cancelling func() bool, cancel func()) {
	f := &form{Store: j.Form, networks: v.NetworkNames, focus: ui.NewSignal(one(model.NameField))}
	editing := func() bool { return j.Step.Get() == state.FillIn }
	submit := func() {
		if j.Submit(); j.Step.Peek() == state.FillIn {
			f.focusMistake()
		}
	}
	ui.Watch(editing, func(now, before bool) {
		if now && !before { // it is there again: the daemon has refused it, for example
			f.focusMistake()
		}
	})
	ui.Shortcut(0, ui.KeyEnter, submit)
	isTailnet := f.Select(func(v *model.Form) bool { return v.Kind() == model.Tailscale })

	ui.Text(text.JoinTitle).Style(sheetTitle, s.NoShrink(true)).Role(ui.RoleHeading)
	ui.Column().Style(s.MinHeight(0)).Disabled(cancelling).Children(func() {
		f.kindPicker()
		ui.DynamicOn(isTailnet.Get, func(is bool) {
			about := text.JoinEasyTier
			if is {
				about = text.JoinTailscale
			}
			ui.Text(about).Style(body, muted, swaps, s.MarginBottom(14), s.NoShrink(true))
		})
		f.fields()
	})
	f.failure(28)
	ui.Row().Style(row, s.Gap(8), s.Justify(s.End), s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return !editing() }, func() { ui.Spinner() })
		button(text.Cancel).OnClick(cancel).Disabled(cancelling)
		mainButton(func() string {
			if isTailnet.Get() {
				return text.JoinAndLogIn()
			}
			return text.Join()
		}).OnClick(submit).Disabled(func() bool { return !editing() || f.mistaken() })
	})
}

// kindPicker says which kind of network to join.
func (f *form) kindPicker() {
	kinds := []model.Kind{model.Tailscale, model.EasyTier}
	chosen := ui.NewSignal(0)
	ui.Watch(f.Select(func(v *model.Form) model.Kind { return v.Kind() }).Get, func(k, _ model.Kind) {
		if k == model.EasyTier {
			chosen.Set(1)
		} else {
			chosen.Set(0)
		}
	})
	choose := func(k model.Kind) { f.Update(func(v *model.Form) { v.SetKind(k) }) }
	picker := ui.Segmented(chosen, kinds[0].Name(), kinds[1].Name()).FillEqually()
	picker.OnChange(func() { choose(kinds[chosen.Peek()]) }).Label(text.JoinKind).
		Style(s.Height(28), s.Margin(11, 0, 9, 0), s.Padding(2), s.Gap(0), s.Radius(7), s.BorderWidth(0), s.Background(selectedColor))
	for i, k := range kinds {
		picker.Choice(i).Style(s.Padding(0), s.Radius(5), s.FontSize(13), s.TextColor(textColor), s.Hover(s.Background(s.Transparent)),
			s.Checked(s.Background(chosenColor))).OnClick(func() {
			choose(k)
			f.focus.Set(one(model.NameField)) // unlike the arrow keys, which go on here
		})
	}
}

// chosenColor is behind the kind that is chosen.
var chosenColor = s.LightDark(s.Hex("#ffffff"), s.RGBA(255, 255, 255, .16))
