package state

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

// SettingsEditor changes the settings of a network
// (PolynetModel/SettingsEditor.swift).
type SettingsEditor struct {
	// Form is empty until Loaded.
	Form            *ui.Store[model.Form]
	Loaded          *ui.Signal[bool]
	DefaultHostName *ui.Signal[string]
	// Failure is why the settings could not be read.
	Failure *ui.Signal[*model.DaemonError]
	Saving  *ui.Signal[bool]

	app      *App
	sheet    Sheet
	original model.Settings
}

// EditSettings asks the daemon for the settings of the network.
func (a *App) EditSettings(network string) *SettingsEditor {
	empty := model.Settings{Tailscale: &model.TailscaleSettings{}}
	if n, _ := a.Shown.Peek().Status.Network(network); n.Kind == model.EasyTier {
		empty = model.Settings{EasyTier: &model.EasyTierSettings{}}
	}
	e := &SettingsEditor{
		Form: ui.NewStore(model.SettingsForm(network, empty)), Loaded: ui.NewSignal(false), DefaultHostName: ui.NewSignal(""),
		Failure: ui.NewSignal[*model.DaemonError](nil), Saving: ui.NewSignal(false),
		app: a, sheet: Sheet{Kind: SettingsSheet, Network: network},
	}
	e.Load()
	return e
}

func (e *SettingsEditor) Load() {
	var settings model.Settings
	var host string
	e.app.Do(func(ctx context.Context) (err error) {
		settings, host, err = e.app.Daemon.Settings(ctx, e.sheet.Network)
		return err
	}, func(err error) {
		if err != nil {
			e.Failure.Set(model.AsDaemonError(err))
			return
		}
		e.original = settings
		e.DefaultHostName.Set(host)
		e.Form.Set(model.SettingsForm(e.sheet.Network, settings))
		e.Failure.Set(nil)
		e.Loaded.Set(true)
	})
}

// CanSave says whether there is something to save, and nothing that has to change
// first.
func (e *SettingsEditor) CanSave() bool {
	f := e.Form.Get()
	_, mistaken := f.FirstMistake()
	return e.Loaded.Get() && !e.Saving.Get() && !mistaken && f.Changes(e.original)
}

// Save saves the settings and closes the sheet. If something has to change first,
// the form says what.
func (e *SettingsEditor) Save() {
	if !e.CanSave() {
		return
	}
	a := e.app
	networks := a.NetworkNames()
	mistaken := false
	e.Form.Update(func(f *model.Form) {
		f.Check(networks)
		_, mistaken = f.FirstMistake()
	})
	if mistaken {
		return
	}
	f := e.Form.Peek()
	settings, otherTailnet := f.Settings(), f.ChangesTailnet(e.original)
	e.Saving.Set(true)
	a.Do(func(ctx context.Context) error { return a.Daemon.Update(ctx, e.sheet.Network, settings) }, func(err error) {
		defer e.Saving.Set(false) // when the form says what is wrong
		open := a.Sheet.Peek() == e.sheet
		switch {
		case err == nil:
			e.Forget()
			if !open {
				return
			}
			if otherTailnet { // where the user has to log in again
				a.Page.Set(Page{Kind: NetworkPage, Network: e.sheet.Network})
			}
			a.Sheet.Set(Sheet{})
		case open:
			e.Form.Update(func(f *model.Form) { f.Refuse(model.AsDaemonError(err), networks) })
		default: // the panel has opened another one
			a.Failure.Set(model.AsDaemonError(err))
		}
	})
}

// Forget: nobody needs the password any more.
func (e *SettingsEditor) Forget() { e.Form.Update((*model.Form).Forget) }
