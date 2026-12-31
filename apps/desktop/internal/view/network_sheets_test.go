package view

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
)

func openSheet(t *testing.T, n model.Network, kind state.SheetKind) (*testView, *ui.Tester) {
	v, tt := openNetwork(t, n)
	v.Sheet.Set(state.Sheet{Kind: kind, Network: n.Name})
	tt.Advance(time.Second)
	return v, tt
}

func TestRemoveSheetSaysWhatIsLost(t *testing.T) {
	for _, test := range []struct {
		name    string
		network model.Network
		want    string
	}{
		{"tailnet", fixtures.Home(), "This logs out and deletes the settings of this network."},
		{"paused tailnet", fixtures.Paused(fixtures.Home()), "This deletes the settings and the login of this network."},
		{"EasyTier", fixtures.Lab(), "This deletes the settings of this network. To join again, you need its name and password."},
		{"paused EasyTier", fixtures.Paused(fixtures.Lab()), "This deletes the settings of this network. To join again, you need its name and password."},
	} {
		t.Run(test.name, func(t *testing.T) {
			v, tt := openSheet(t, test.network, state.RemoveSheet)
			if !tt.HasText(test.want) {
				t.Errorf("texts %q, want %q", tt.Texts(), test.want)
			}
			// It is about to close, and does not say something else before.
			v.answer(fixtures.Status(fixtures.Corp()))
			tt.Frame()
			if !tt.HasText(test.want) {
				t.Errorf("texts after it is gone %q", tt.Texts())
			}
		})
	}
}

func TestRemove(t *testing.T) {
	v, tt := openSheet(t, fixtures.Home(), state.RemoveSheet)
	// Enter does not do what cannot be undone.
	tt.Key(0, ui.KeyEnter)
	if len(v.daemon.Calls) > 0 {
		t.Fatalf("Enter calls %q", v.daemon.Calls)
	}
	v.Sheet.Set(state.Sheet{Kind: state.RemoveSheet, Network: "home"})
	tt.Advance(time.Second)
	click(t, tt, "Remove")
	if !slices.Equal(v.daemon.Calls, []string{"Remove"}) || v.Sheet.Peek() != (state.Sheet{}) || v.Page.Peek() != (state.Page{}) {
		t.Errorf("calls %q, sheet %+v, page %+v", v.daemon.Calls, v.Sheet.Peek(), v.Page.Peek())
	}
}

func TestLogOut(t *testing.T) {
	v, tt := openSheet(t, fixtures.Home(), state.LogoutSheet)
	tt.Key(0, ui.KeyEnter)
	if !slices.Equal(v.daemon.Calls, []string{"Logout"}) || v.Sheet.Peek() != (state.Sheet{}) {
		t.Errorf("calls %q, sheet %+v", v.daemon.Calls, v.Sheet.Peek())
	}
	// The page is still that of the network.
	if want := (state.Page{Kind: state.NetworkPage, Network: "home"}); v.Page.Peek() != want {
		t.Errorf("page %+v", v.Page.Peek())
	}
}

// The sheet stays while the daemon works, and says why if it did not work.
func TestSheetWaitsForTheDaemon(t *testing.T) {
	v, tt := openSheet(t, fixtures.Home(), state.RemoveSheet)
	tt.UseScreenReader()
	sheet := v.Sheet.Peek()
	var request func()
	v.Go = func(f func()) { request = f }
	v.daemon.Err = &model.DaemonError{Text: "no"}
	const why = "Something went wrong: no"

	click(t, tt, "Remove")
	dialog, _ := tt.AccessByRole(ui.RoleDialog, "")
	for name, act := range map[string]func(){
		"Esc":             func() { tt.Key(0, ui.KeyEscape) },
		"a click outside": func() { tt.ClickAt(ui.Point{X: 20, Y: 500}) },
	} {
		act()
		tt.Advance(time.Second)
		if now, ok := tt.AccessByRole(ui.RoleDialog, ""); v.Sheet.Peek() != sheet || !ok || now.ID != dialog.ID {
			t.Errorf("%s: sheet %+v, dialog %+v, was %+v", name, v.Sheet.Peek(), now, dialog)
		}
	}
	for _, name := range []string{"Cancel", "Remove"} {
		if !disabled(t, tt, name) {
			t.Errorf("%s can be clicked", name)
		}
	}

	request()
	tt.Advance(time.Second)
	if !tt.HasExactText(why) || disabled(t, tt, "Remove") || v.Sheet.Peek() != sheet || v.Failure.Peek() != nil {
		t.Errorf("texts %q, sheet %+v, failure %v", tt.Texts(), v.Sheet.Peek(), v.Failure.Peek())
	}
	if got := tt.Announcements(); !slices.Equal(got, []string{why}) {
		t.Errorf("announced %q", got)
	}

	// The old reason is gone as soon as the user tries again.
	click(t, tt, "Remove")
	if tt.HasExactText(why) {
		t.Errorf("texts while trying again %q", tt.Texts())
	}
	v.daemon.Err = nil
	request()
	if v.Sheet.Peek() != (state.Sheet{}) {
		t.Errorf("sheet %+v", v.Sheet.Peek())
	}
}

// The panel can open another sheet meanwhile, which is not the one to close.
func TestSheetIsReplacedWhileTheDaemonWorks(t *testing.T) {
	for _, err := range []error{nil, &model.DaemonError{Kind: model.Unreachable}} {
		v, tt := openSheet(t, fixtures.Home(), state.LogoutSheet)
		var request func()
		v.Go = func(f func()) { request = f }
		v.daemon.Err = err
		click(t, tt, "Log Out")
		v.join()
		tt.Advance(time.Second)
		request()
		tt.Advance(time.Second)
		if v.Sheet.Peek().Kind != state.JoinSheet || (v.Failure.Peek() != nil) != (err != nil) {
			t.Errorf("sheet %+v, failure %v, want %v", v.Sheet.Peek(), v.Failure.Peek(), err)
		}
	}
}

func disabled(t *testing.T, tt *ui.Tester, name string) bool {
	t.Helper()
	a, ok := tt.AccessNamed(name)
	if !ok {
		t.Fatalf("there is no %q", name)
	}
	return a.Disabled
}
