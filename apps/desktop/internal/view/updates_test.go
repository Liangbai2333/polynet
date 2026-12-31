package view

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/release"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

var current, newer = release.Version{0, 1, 0}, release.Version{0, 2, 0}

// released makes it the app of a release, and GitHub say that this one is the
// newest, or nothing if that is none. It counts how often GitHub is asked.
func (v *testView) released(newest release.Version) (asked *int) {
	asked = new(int)
	v.Version, v.Updates.Current = current.String(), current
	v.Updates.Latest = func(context.Context, release.Version) (release.Version, error) {
		*asked++
		if newest == (release.Version{}) {
			return newest, errors.New("no network")
		}
		return newest, nil
	}
	v.Updates.Read()
	return asked
}

func init() {
	f := fixtures.Status
	asks := func(v *testView) { v.released(newer) }
	knows := func(v *testView) { v.released(newer); v.Updates.SetDaily(true) }
	checked := func(newest release.Version) func(v *testView) {
		return func(v *testView) { v.released(newest); v.Updates.SetDaily(true); v.Updates.Check(func() {}) }
	}
	screens = append(screens,
		window("9.1-update-question", f(), asks),
		window("9.1-update-question-many", f(fixtures.Many()...), asks).moving(),
		window("9.2-update", f(), knows),
		window("9.2-update-many", f(fixtures.Many()...), knows).moving(),
		window("9.3-update-none", f(), checked(current)),
		window("9.4-update-check-failed", f(), checked(release.Version{})),
		window("9.5-update-no-networks", fixtures.NoNetworks(), checked(newer)),
		window("9.6-about", f(), func(v *testView) {
			v.released(current)
			v.Updates.SetDaily(false)
			v.OpenLicenses = func() error { return nil }
			v.About.Set(true)
		}),
		window("9.6-about-build", f(), func(v *testView) {
			v.Version = "0.1.1-0.20261230194220-b645d72349da+dirty"
			v.About.Set(true)
		}),
	)
}

const updateQuestion = "Check for New Versions?"

func TestUpdateQuestion(t *testing.T) {
	v := newView(t, fixtures.Status())
	asked := v.released(newer)
	var pages []string
	v.OpenPage = func(url string) error { pages = append(pages, url); return nil }
	tt := open(t, v)
	if !tt.HasExactText(updateQuestion) || !tt.HasText("Once a day, on GitHub") || *asked != 0 {
		t.Fatalf("texts %q, GitHub was asked %d times", tt.Texts(), *asked)
	}
	click(t, tt, "Check")
	if tt.HasExactText(updateQuestion) || !tt.HasExactText("Version 0.2.0 Available") || *asked != 1 {
		t.Fatalf("texts after a yes %q, GitHub was asked %d times", tt.Texts(), *asked)
	}
	click(t, tt, "Download…")
	if !slices.Equal(pages, []string{newer.Page()}) || !tt.HasExactText("Version 0.2.0 Available") {
		t.Errorf("opened %q, texts %q", pages, tt.Texts())
	}
	click(t, tt, "Later")
	if tt.HasText("0.2.0") || tt.HasExactText(updateQuestion) {
		t.Errorf("texts after later %q", tt.Texts())
	}
}

func TestUpdateQuestionWithANo(t *testing.T) {
	v := newView(t, fixtures.Status())
	asked := v.released(newer)
	tt := open(t, v)
	click(t, tt, "Don't Check")
	if tt.HasExactText(updateQuestion) || tt.HasText("0.2.0") || *asked != 0 || !v.Updates.Available() {
		t.Errorf("texts %q, GitHub was asked %d times", tt.Texts(), *asked)
	}
}

// Who has no networks yet has other things to do, and so has who sees that
// something is wrong. An app that is not from a release never asks.
func TestNoUpdateQuestion(t *testing.T) {
	for name, is := range map[string]func(v *testView){
		"no networks": func(v *testView) { v.released(newer); v.answer(fixtures.NoNetworks()) },
		"no service":  func(v *testView) { v.released(newer); v.lose(model.Unreachable) },
		"no release":  func(v *testView) { v.Updates.Read() },
	} {
		v := newView(t, fixtures.Status())
		is(v)
		if tt := open(t, v); tt.HasText(updateQuestion) {
			t.Errorf("%s: texts %q", name, tt.Texts())
		}
	}
}

func TestUpdateAnswers(t *testing.T) {
	for name, test := range map[string]struct {
		newest release.Version
		status model.Status
		texts  []string
	}{
		"none":      {current, fixtures.Status(), []string{"Polynet Is Up to Date", "Version 0.1.0 is the newest."}},
		"no answer": {release.Version{}, fixtures.Status(), []string{"Could Not Check for Updates", "Check your internet connection and try again."}},
	} {
		v := newView(t, test.status)
		v.released(test.newest)
		tt := open(t, v)
		v.Updates.Check(func() {})
		tt.Advance(time.Second)
		for _, want := range test.texts {
			if !tt.HasExactText(want) {
				t.Errorf("%s: texts %q, want %q", name, tt.Texts(), want)
			}
		}
		tt.Key(0, ui.KeyEnter)
		tt.Advance(time.Second)
		if tt.HasText(test.texts[0]) || v.Updates.Answer.Peek() != state.NoAnswer {
			t.Errorf("%s: texts after OK %q", name, tt.Texts())
		}
	}
}

// Without a sidebar a dialog has the same as the notice.
func TestUpdateWithoutNetworks(t *testing.T) {
	for _, button := range []string{"Download…", "Later"} {
		v := newView(t, fixtures.NoNetworks())
		v.released(newer)
		pages := 0
		v.OpenPage = func(string) error { pages++; return nil }
		tt := open(t, v)
		v.Updates.Check(func() {})
		tt.Advance(time.Second)
		if !tt.HasExactText("Version 0.2.0 Available") {
			t.Fatalf("texts %q", tt.Texts())
		}
		click(t, tt, button)
		if tt.HasText("0.2.0") || (pages == 1) != (button == "Download…") || (v.Updates.Newer() == newer) != (button == "Download…") {
			t.Errorf("%s: texts %q, %d pages, newer %v", button, tt.Texts(), pages, v.Updates.Newer())
		}
	}
}

func TestAbout(t *testing.T) {
	v := newView(t, fixtures.Status())
	v.Version = "0.1.0"
	v.About.Set(true)
	tt := open(t, v)
	for _, want := range []string{"Version 0.1.0", text.AboutNotAffiliated()} {
		if !tt.HasExactText(want) {
			t.Errorf("texts %q, want %q", tt.Texts(), want)
		}
	}
	click(t, tt, "OK")
	if v.About.Peek() || tt.HasText("Version 0.1.0") {
		t.Errorf("texts after OK %q", tt.Texts())
	}
}

func TestAboutLicenses(t *testing.T) {
	v := newView(t, fixtures.Status())
	v.About.Set(true)
	if tt := open(t, v); tt.HasText(text.AboutLicenses()) {
		t.Errorf("a link without the file: texts %q", tt.Texts())
	}

	v = newView(t, fixtures.Status())
	opened, fails := 0, error(nil)
	v.OpenLicenses = func() error { opened++; return fails }
	v.About.Set(true)
	tt := open(t, v)
	click(t, tt, text.AboutLicenses())
	if opened != 1 || v.Failure.Peek() != nil || !v.About.Peek() {
		t.Errorf("opened %d times, failure %v, texts %q", opened, v.Failure.Peek(), tt.Texts())
	}
	fails = errors.New("no program for it")
	click(t, tt, text.AboutLicenses())
	if v.Failure.Peek() == nil {
		t.Errorf("says nothing about a failure: texts %q", tt.Texts())
	}
}
