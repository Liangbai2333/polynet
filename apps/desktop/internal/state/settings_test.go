package state

import (
	"errors"
	"reflect"
	"testing"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

// editSettings opens the sheet with the settings of a network.
func editSettings(t *testing.T, network string, s model.Settings, test func(d *desk, e *SettingsEditor)) {
	t.Helper()
	sitDown(t, []model.Network{fixtures.Home(), fixtures.Workshop()}, func(d *desk) {
		d.daemon.settings[network] = s
		d.Sheet.Set(Sheet{Kind: SettingsSheet, Network: network})
		e := d.EditSettings(network)
		if e.Loaded.Peek() || e.CanSave() {
			t.Error("the settings are there before the daemon has said them")
		}
		// The sheet has about its size from the start.
		if f := e.Form.Peek(); (f.Kind() == model.EasyTier) != (s.EasyTier != nil) {
			t.Errorf("the form is one for %v", f.Kind())
		}
		d.advance(0)
		test(d, e)
	})
}

func (e *SettingsEditor) set(k model.FieldKind, v string) {
	e.Form.Update(func(f *model.Form) { f.Set(model.Field{Kind: k}, v) })
}

func home(controlURL, host string) model.Settings {
	return model.Settings{Tailscale: &model.TailscaleSettings{ControlURL: controlURL, HostName: host, AcceptRoutes: true}}
}

func (d *desk) wantSettings(network string, want model.Settings) {
	d.t.Helper()
	if !reflect.DeepEqual(d.daemon.settings[network], want) {
		d.t.Error("other settings were saved")
	}
}

func TestNothingToSave(t *testing.T) {
	editSettings(t, "home", home("", "my-pc"), func(d *desk, e *SettingsEditor) {
		if e.CanSave() || e.DefaultHostName.Peek() != "my-pc" {
			t.Errorf("can save %v, default name %q", e.CanSave(), e.DefaultHostName.Peek())
		}
		e.Save()
		e.set(model.HostNameField, "workshop-pc")
		if !e.CanSave() {
			t.Error("the change cannot be saved")
		}
		e.set(model.HostNameField, "my-pc ")
		if e.CanSave() {
			t.Error("there is nothing to save again")
		}
		d.advance(0)
		d.wantCalls("settings home")
	})
}

func TestSaveSettings(t *testing.T) {
	settings := fixtures.WorkshopSettings()
	settings.EasyTier.PublicRoutes = []string{"203.0.113.0/24"} // which the user does not see
	editSettings(t, "workshop", settings, func(d *desk, e *SettingsEditor) {
		e.set(model.AddressField, "10.200.0.6/24")
		e.Save()
		d.advance(0)
		want := fixtures.WorkshopSettings()
		want.EasyTier.PublicRoutes, want.EasyTier.Address = []string{"203.0.113.0/24"}, "10.200.0.6/24"
		// An empty password means the same one as before.
		d.wantSettings("workshop", want)
		if d.Sheet.Peek() != (Sheet{}) || d.Page.Peek() != (Page{}) {
			t.Errorf("sheet %+v, page %+v", d.Sheet.Peek(), d.Page.Peek())
		}
	})
}

func TestSaveANewPassword(t *testing.T) {
	editSettings(t, "workshop", fixtures.WorkshopSettings(), func(d *desk, e *SettingsEditor) {
		e.set(model.SecretField, "battery-staple")
		e.Save()
		d.advance(0)
		want := fixtures.WorkshopSettings()
		want.EasyTier.Secret = "battery-staple"
		d.wantSettings("workshop", want)
		if f := e.Form.Peek(); f.Value(secretField) != "" {
			t.Error("the password is still there")
		}
	})
}

// The user has to log in to the other tailnet, so the page of the network is
// where to go.
func TestAnotherControlServerIsAnotherTailnet(t *testing.T) {
	editSettings(t, "home", home("", ""), func(d *desk, e *SettingsEditor) {
		e.set(model.ControlURLField, "https://hs.example.com")
		e.Save()
		d.advance(0)
		d.wantSettings("home", home("https://hs.example.com", ""))
		if want := (Page{Kind: NetworkPage, Network: "home"}); d.Page.Peek() != want {
			t.Errorf("page %+v", d.Page.Peek())
		}
	})
}

// Logging out of the old tailnet can take the daemon some seconds.
func TestSavingTakesTime(t *testing.T) {
	editSettings(t, "home", home("", ""), func(d *desk, e *SettingsEditor) {
		e.set(model.HostNameField, "workshop-pc")
		release := d.hold("update")
		e.Save()
		d.advance(0)
		if !e.Saving.Peek() || e.CanSave() || d.Sheet.Peek().Kind != SettingsSheet {
			t.Errorf("saving %v, can save %v, sheet %+v", e.Saving.Peek(), e.CanSave(), d.Sheet.Peek())
		}
		e.Save()
		release()
		if e.Saving.Peek() || d.Sheet.Peek() != (Sheet{}) {
			t.Errorf("saving %v, sheet %+v", e.Saving.Peek(), d.Sheet.Peek())
		}
		d.wantCalls("settings home", "update home")
	})
}

// The panel can open something else meanwhile.
func TestSavingDoesNotCloseAnotherSheet(t *testing.T) {
	editSettings(t, "home", home("", ""), func(d *desk, e *SettingsEditor) {
		e.set(model.ControlURLField, "https://hs.example.com")
		release := d.hold("update")
		e.Save()
		join := Sheet{Kind: JoinSheet, Join: model.Tailscale}
		d.Sheet.Set(join)
		release()
		if d.Sheet.Peek() != join || d.Page.Peek() != (Page{}) {
			t.Errorf("sheet %+v, page %+v", d.Sheet.Peek(), d.Page.Peek())
		}
	})
}

func TestSettingsWithAMistakeAreNotSaved(t *testing.T) {
	editSettings(t, "workshop", fixtures.WorkshopSettings(), func(d *desk, e *SettingsEditor) {
		node := model.Field{Kind: model.NodeField}
		for url, want := range map[string]model.Mistake{
			"node.example.com": {Kind: model.Malformed}, "tcp://node.home:1": {Kind: model.InNetwork, Network: "home"},
		} {
			e.set(model.NodeField, url)
			e.Save()
			if f := e.Form.Peek(); f.Mistake(node) != want || e.CanSave() {
				t.Errorf("%s: mistake %+v, can save %v", url, f.Mistake(node), e.CanSave())
			}
		}
		d.advance(0)
		d.wantCalls("settings workshop")
	})
}

func TestSettingsThatTheDaemonRefuses(t *testing.T) {
	no := refusal(model.Problem{Code: problem.InvalidConfig,
		Params: map[string]string{problem.ParamField: "networks[1].easytier.ipv4", problem.ParamReason: problem.ReasonInvalid}})
	for _, open := range []bool{true, false} {
		editSettings(t, "workshop", fixtures.WorkshopSettings(), func(d *desk, e *SettingsEditor) {
			d.fail("update", no)
			e.set(model.AddressField, "198.19.0.5/24")
			release := d.hold("update")
			e.Save()
			if !open { // the panel can open something else
				d.Sheet.Set(Sheet{Kind: JoinSheet})
			}
			release()
			f := e.Form.Peek()
			mistaken := f.Mistake(model.Field{Kind: model.AddressField}).Kind == model.UsedByPolynet
			if mistaken != open || e.Saving.Peek() || (d.Failure.Peek() == nil) != open || (d.Sheet.Peek().Kind == SettingsSheet) != open {
				t.Errorf("open %v: mistake %v, saving %v, failure %v, sheet %+v", open, mistaken, e.Saving.Peek(), d.Failure.Peek(), d.Sheet.Peek())
			}
		})
	}
}

func TestSettingsThatCannotBeRead(t *testing.T) {
	sitDown(t, []model.Network{fixtures.Home()}, func(d *desk) {
		d.fail("settings", errors.New("no answer"))
		e := d.EditSettings("home")
		d.advance(0)
		if err := e.Failure.Peek(); err == nil || err.Text != "no answer" || e.Loaded.Peek() {
			t.Errorf("failure %v, loaded %v", err, e.Loaded.Peek())
		}
		d.fail("settings", nil)
		d.daemon.settings["home"] = home("", "")
		e.Load()
		d.advance(0)
		if e.Failure.Peek() != nil || !e.Loaded.Peek() {
			t.Errorf("failure %v, loaded %v", e.Failure.Peek(), e.Loaded.Peek())
		}
	})
}
