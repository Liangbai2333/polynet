package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/release"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
)

func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) } // without a real desktop

// The window says why something did not work, also if it was closed or if that
// was asked for in the panel.
func TestFailureOpensTheWindow(t *testing.T) {
	var a *app
	mygo.RunOnMain(func() {
		a = newApp(t.Context(), fixtures.NewDaemon(fixtures.Status()), func() bool { return true })
		a.start()
	})
	// is waits for this, because windows close a moment later.
	is := func(what string, window, panel bool) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
			var hasWindow, hasPanel bool
			mygo.RunOnMain(func() { hasWindow, hasPanel = a.window != nil, a.panel != nil })
			if hasWindow == window && hasPanel == panel {
				return
			}
			if time.Now().After(end) {
				t.Fatalf("%s: window %v, panel %v; want %v, %v", what, hasWindow, hasPanel, window, panel)
			}
		}
	}
	do := func(f func()) { t.Helper(); mygo.RunOnMain(f) }
	fails := func() { a.state.Failure.Set(&model.DaemonError{Kind: model.Unreachable}) }

	is("at first", true, false)
	do(func() { a.window.Close() })
	is("after closing it", false, false)
	do(fails)
	is("after a failure", true, false)
	do(func() { a.window.Close() })
	is("after closing it again", false, false)
	do(func() {
		if a.state.Failure.Peek() != nil {
			t.Error("the next window would say it again")
		}
		a.togglePanel()
	})
	is("with the panel", false, true)
	do(fails)
	is("after a failure in the panel", true, false)

	do(a.togglePanel)
	is("with both", true, true)
	do(fails)
	is("after a failure with both", true, false)
	do(a.togglePanel)
	do(a.togglePanel)
	is("after two clicks", true, false)
}

// What was only filled in goes with the window, and what was sent goes on.
func TestClosingTheWindowClosesTheSheet(t *testing.T) {
	mygo.RunOnMain(func() {
		a := newApp(t.Context(), fixtures.NewDaemon(fixtures.Status()), func() bool { return true })
		join := state.Sheet{Kind: state.JoinSheet, Join: model.EasyTier}
		for _, sent := range []bool{false, true} {
			a.open()
			a.state.Sheet.Set(join)
			want := state.Sheet{}
			if sent {
				a.state.Joining.Set(a.state.NewJoining(fixtures.EasyTierForm()))
				want = join
			}
			a.closed()
			if got := a.state.Sheet.Peek(); got != want {
				t.Errorf("sent %v: sheet %+v, want %+v", sent, got, want)
			}
		}
	})
}

func TestMenu(t *testing.T) {
	mygo.RunOnMain(func() {
		a := newApp(t.Context(), fixtures.NewDaemon(fixtures.Status()), func() bool { return true })
		a.state.Go = func(f func()) { f() }
		labels := func() (all []string) {
			for _, i := range a.menu() {
				all = append(all, i.Label)
			}
			return all
		}
		// choose does what a click on the item does.
		choose := func(label string) *mygo.MenuItem {
			for _, i := range a.menu() {
				if i.Label == label {
					i.Checked = i.Type == mygo.MenuItemCheckbox && !i.Checked
					i.Click(i, nil)
					return i
				}
			}
			t.Fatalf("no %q in %q", label, labels())
			return nil
		}

		if want := []string{"Open Main Window", "", "About Polynet", "", "Quit"}; !slices.Equal(labels(), want) {
			t.Errorf("without a version %q, want %q", labels(), want)
		}
		choose("About Polynet")
		if a.window == nil || !a.state.About.Peek() {
			t.Error("the window does not say what Polynet is")
		}
		a.closed()
		if a.state.About.Peek() {
			t.Error("the next window would say it again")
		}

		asked := 0
		u := a.state.Updates
		u.Current = release.Version{0, 1, 0}
		u.Latest = func(context.Context, release.Version) (release.Version, error) {
			asked++
			return release.Version{0, 1, 0}, nil
		}
		u.Read()
		if want := []string{"Open Main Window", "", "Check for Updates…", "Check for Updates Automatically", "About Polynet", "", "Quit"}; !slices.Equal(labels(), want) {
			t.Errorf("with a version %q, want %q", labels(), want)
		}
		choose("Check for Updates…")
		if asked != 1 || a.window == nil || u.Answer.Peek() != state.IsNewest || u.Daily() {
			t.Errorf("asked %d times, answer %v, daily %v", asked, u.Answer.Peek(), u.Daily())
		}
		a.closed()
		if u.Answer.Peek() != state.NoAnswer {
			t.Error("the next window would say it again")
		}
		for _, on := range []bool{true, false} {
			if choose("Check for Updates Automatically"); u.Daily() != on {
				t.Errorf("daily %v, want %v", u.Daily(), on)
			}
		}
	})
}

func TestOpensOnlyTheLicensesBesideTheApp(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "PolynetApp.exe")
	var opened []string
	open := func(path string) error { opened = append(opened, path); return nil }
	if openLicenses(exe, open) != nil {
		t.Error("offers to open a file that is not there")
	}
	licenses := filepath.Join(dir, "Licenses.txt")
	if err := os.WriteFile(licenses, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := openLicenses(exe, open)(); err != nil || !slices.Equal(opened, []string{licenses}) {
		t.Errorf("opened %q, %v", opened, err)
	}
}
