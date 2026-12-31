package view

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/internal/problem"
)

// openSettings opens the settings that the made-up daemon has for a network.
func openSettings(t *testing.T, network string) (*testView, *heardDaemon, *ui.Tester) {
	v := newView(t, fixtures.Status())
	d := &heardDaemon{Daemon: v.daemon, v: v}
	v.Daemon = d
	v.Sheet.Set(state.Sheet{Kind: state.SettingsSheet, Network: network})
	return v, d, open(t, v)
}

func TestChangeSettings(t *testing.T) {
	v, d, tt := openSettings(t, "lab")
	if !tt.HasText("Settings of lab") || !tt.HasExactText("my-lab") || !tt.Focused("Network name") || !disabled(t, tt, "Save") {
		t.Errorf("texts %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter) // there is nothing to save
	fill(t, tt, "This PC’s name", "workshop-pc")
	if box, ok := tt.AccessByRole(ui.RoleCheckBox, "Reach the LANs that devices share"); !ok || !box.Checked {
		t.Errorf("the check box is %+v", box)
	}
	click(t, tt, "Reach the LANs that devices share")
	click(t, tt, "Save")
	e := d.settings.EasyTier
	if d.network != "lab" || e == nil || e.HostName != "workshop-pc" || e.AcceptRoutes || e.NetworkName != "my-lab" {
		t.Errorf("saved %+v of %q", e, d.network)
	}
	v.wantClosed(t)
}

// The daemon takes a moment to say what they are.
func TestSettingsThatComeLater(t *testing.T) {
	v := newView(t, fixtures.Status())
	var load func()
	v.Go = func(f func()) { load = f }
	v.Sheet.Set(state.Sheet{Kind: state.SettingsSheet, Network: "lab"})
	tt := open(t, v)
	if _, ok := tt.AccessNamed("Network name"); ok || !disabled(t, tt, "Save") {
		t.Error("there is something to fill in")
	}
	load()
	tt.Advance(time.Second)
	if !tt.HasExactText("my-lab") || !tt.Focused("Network name") {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestSettingsWithAMistake(t *testing.T) {
	v, d, tt := openSettings(t, "lab")
	fill(t, tt, "Node", "node.example.com")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if !tt.HasText("It has to look like tcp://") || !tt.Focused("Node") || !disabled(t, tt, "Save") || d.network != "" {
		t.Errorf("texts %q, saved %q", tt.Texts(), d.network)
	}
	// And one that only the daemon knows.
	fill(t, tt, "Node", "tcp://node.example.com:11010")
	fill(t, tt, "This PC’s IP", "198.19.0.5/24")
	tt.Key(ui.Shift, ui.KeyTab)
	d.Err = &model.DaemonError{Kind: model.Refused, Problems: []model.Problem{{Code: problem.InvalidConfig,
		Params: map[string]string{problem.ParamField: "networks[2].easytier.ipv4", problem.ParamReason: problem.ReasonInvalid}}}}
	var save func()
	v.Go = func(f func()) { save = f }
	click(t, tt, "Save")
	save()
	tt.Advance(time.Second)
	if !tt.HasText("Polynet uses this range itself.") || !tt.Focused("This PC’s IP") || v.Sheet.Peek().Kind != state.SettingsSheet {
		t.Errorf("texts %q", tt.Texts())
	}
}

func TestSettingsThatCannotBeRead(t *testing.T) {
	v := newView(t, fixtures.Status())
	v.daemon.Err = &model.DaemonError{Kind: model.Unreachable}
	v.Sheet.Set(state.Sheet{Kind: state.SettingsSheet, Network: "home"})
	tt := open(t, v)
	if !tt.HasText("The background service is not running.") || tt.HasText("Control server") {
		t.Errorf("texts %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if want := []string{"Settings", "Settings"}; !slices.Equal(v.daemon.Calls, want) {
		t.Errorf("calls %q", v.daemon.Calls)
	}
	v.daemon.Err = nil
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if !tt.HasText("Control server") || !tt.HasExactText("Save") {
		t.Errorf("texts when it runs again %q", tt.Texts())
	}
}

// Another control server can take the daemon some seconds.
func TestSettingsWhileTheyAreSaved(t *testing.T) {
	v, _, tt := openSettings(t, "home")
	fill(t, tt, "Control server", "https://hs.example.com")
	var save func()
	v.Go = func(f func()) { save = f }
	click(t, tt, "Save")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if v.Sheet.Peek().Kind != state.SettingsSheet || !disabled(t, tt, "Save") || !disabled(t, tt, "Cancel") || !disabled(t, tt, "Control server") {
		t.Errorf("sheet %+v", v.Sheet.Peek())
	}
	save()
	v.wantClosed(t)
	if v.Page.Peek() != (state.Page{Kind: state.NetworkPage, Network: "home"}) { // to log in again
		t.Errorf("page %+v", v.Page.Peek())
	}
}
