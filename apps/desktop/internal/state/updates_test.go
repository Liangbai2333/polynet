package state

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/release"
)

var (
	v1, v2, v3 = release.Version{0, 1, 0}, release.Version{0, 2, 0}, release.Version{0, 3, 0}
	noVersion  release.Version
)

// office is a computer on which the app is opened again and again.
type office struct {
	t      *testing.T
	file   string
	app    release.Version // what is installed
	newest release.Version // on GitHub
	broken error           // why it cannot be reached
	asked  int
	held   chan struct{}
	// clock is how much later it is than in the bubble, which begins at the same time
	// whenever the app is opened.
	clock time.Duration
	// networks is whether there are any.
	networks bool
}

func newOffice(t *testing.T) *office {
	return &office{t: t, file: filepath.Join(t.TempDir(), "Polynet", "preferences.json"), app: v1, newest: v2, networks: true}
}

// open opens the app, does the test, and closes it.
func (o *office) open(test func(a *opened, u *Updates)) {
	o.t.Helper()
	pc := &computer{runs: true, status: model.Status{StartedAt: time.Unix(1000, 0)}}
	if o.networks {
		pc.status.Networks = []model.Network{fixtures.Home()}
	}
	openApp(o.t, pc, func(a *opened) {
		a.UsesTraffic = false
		u := a.Updates
		u.Current, u.File = o.app, o.file
		start := time.Now()
		u.Now = func() time.Time { return time.Now().Add(o.clock) }
		u.Latest = func(_ context.Context, this release.Version) (release.Version, error) {
			if this != o.app {
				o.t.Errorf("it says that it is %v", this)
			}
			o.asked++
			if o.held != nil {
				<-o.held
			}
			if o.broken != nil {
				return noVersion, o.broken
			}
			return o.newest, nil
		}
		u.Follow()
		a.advance(0)
		test(a, u)
		a.advance(0)
		o.clock += time.Since(start)
	})
}

func (o *office) wantAsked(n int, when string) {
	o.t.Helper()
	if o.asked != n {
		o.t.Errorf("%s: GitHub was asked %d times, want %d", when, o.asked, n)
	}
}

func (o *office) want(u *Updates, asks bool, newer release.Version, when string) {
	o.t.Helper()
	if u.Asks() != asks || u.Newer() != newer {
		o.t.Errorf("%s: asks %v, newer %v; want %v, %v", when, u.Asks(), u.Newer(), asks, newer)
	}
}

// check is a check that the user asks for.
func (o *office) check(a *opened, u *Updates) (answer UpdateAnswer) {
	o.t.Helper()
	told := 0
	u.Check(func() { told++; answer = u.Answer.Peek() })
	a.advance(0)
	if told != 1 {
		o.t.Errorf("told %d times", told)
	}
	return answer
}

// Who builds Polynet themselves gets none of this.
func TestOnlyReleasesHaveUpdates(t *testing.T) {
	o := newOffice(t)
	quiet := func(asked int) {
		t.Helper()
		o.app = noVersion
		o.open(func(a *opened, u *Updates) {
			a.advance(72 * time.Hour)
			o.want(u, false, noVersion, "without a version")
			if u.Available() {
				t.Error("the menu has something about updates")
			}
		})
		o.wantAsked(asked, "without a version")
	}
	quiet(0)
	if _, err := os.Stat(filepath.Dir(o.file)); !os.IsNotExist(err) {
		t.Errorf("a folder is there: %v", err)
	}
	// Also if they had a release before, and agreed.
	o.app = v1
	o.open(func(a *opened, u *Updates) { u.SetDaily(true) })
	quiet(1)
}

func TestNothingIsSentBeforeTheUserAgrees(t *testing.T) {
	o := newOffice(t)
	for range 3 {
		o.open(func(a *opened, u *Updates) {
			o.want(u, true, noVersion, "at first")
			a.advance(72 * time.Hour)
			o.want(u, true, noVersion, "after three days")
		})
	}
	o.wantAsked(0, "without an answer")
}

func TestChecksOnceADay(t *testing.T) {
	o := newOffice(t)
	o.newest = v1
	o.open(func(a *opened, u *Updates) {
		u.SetDaily(true)
		a.advance(0)
		o.wantAsked(1, "at once")
		o.want(u, false, noVersion, "with the newest version")
		a.advance(checkPause - time.Minute)
		o.wantAsked(1, "before a day is over")
		a.advance(checkTick + time.Minute)
		o.wantAsked(2, "after a day")
		o.newest = v2
		a.advance(checkPause + checkTick)
		o.wantAsked(3, "after two days")
		o.want(u, false, v2, "with a new version")
		if u.Answer.Peek() != NoAnswer {
			t.Error("a dialog says something that nobody asked for")
		}
	})
	// Another day begins when the last check was, not when the app opens.
	for range 5 {
		o.open(func(a *opened, u *Updates) { a.advance(time.Hour) })
	}
	o.wantAsked(3, "after opening it five times")
	o.clock += 20 * time.Hour
	o.open(func(a *opened, u *Updates) { a.advance(time.Hour) })
	o.wantAsked(4, "the next day")
}

// A computer that sleeps at night checks once in the morning, when the network has
// come back.
func TestChecksAfterSleep(t *testing.T) {
	o := newOffice(t)
	o.open(func(a *opened, u *Updates) {
		u.SetDaily(true)
		a.advance(12 * time.Hour)
		o.clock += 3 * 24 * time.Hour
		a.advance(checkTick)
		o.wantAsked(1, "just after it wakes up")
		a.advance(checkTick)
		o.wantAsked(2, "a moment later")
		for range 6 {
			o.clock += 2 * time.Hour
			a.advance(time.Hour)
		}
		o.wantAsked(2, "after short breaks")
	})
}

// A clock that was years ahead does not keep it from checking for years.
func TestChecksAfterTheClockWasWrong(t *testing.T) {
	o := newOffice(t)
	o.clock = 5 * 365 * 24 * time.Hour
	o.open(func(a *opened, u *Updates) { u.SetDaily(true) })
	o.wantAsked(1, "with the wrong time")
	o.clock = 0
	o.open(func(a *opened, u *Updates) { a.advance(12 * time.Hour) })
	o.wantAsked(2, "with the right time")
}

func TestUserDoesNotWantChecks(t *testing.T) {
	o := newOffice(t)
	o.open(func(a *opened, u *Updates) { u.SetDaily(false) })
	for range 3 {
		o.open(func(a *opened, u *Updates) {
			o.want(u, false, noVersion, "after a no")
			if !u.Available() || u.Daily() {
				t.Error("the menu cannot turn it on")
			}
			a.advance(72 * time.Hour)
		})
	}
	o.wantAsked(0, "after a no")
	o.open(func(a *opened, u *Updates) {
		u.SetDaily(true)
		a.advance(0)
		o.wantAsked(1, "after a yes in the menu")
		u.SetDaily(false)
		a.advance(72 * time.Hour)
		o.wantAsked(1, "after a no in the menu")
	})
}

// If a check does not work, nobody hears of it, and the next one is a day later.
func TestCheckThatFails(t *testing.T) {
	o := newOffice(t)
	o.open(func(a *opened, u *Updates) {
		u.SetDaily(true)
		a.advance(0)
		o.broken = errors.New("no network")
		a.advance(checkPause + checkTick)
		o.wantAsked(2, "the next day")
		if u.Answer.Peek() != NoAnswer || a.Failure.Peek() != nil {
			t.Error("it says that it did not work")
		}
		o.want(u, false, v2, "with what it knew before")
		a.advance(checkPause - 3*checkTick)
		o.wantAsked(2, "less than a day later")
		a.advance(3 * checkTick)
		o.wantAsked(3, "a day later")
	})
}

func TestLater(t *testing.T) {
	o := newOffice(t)
	o.open(func(a *opened, u *Updates) {
		u.SetDaily(true)
		a.advance(0)
		o.want(u, false, v2, "at first")
		u.Later()
		o.want(u, false, noVersion, "after later")
		a.advance(checkPause + checkTick)
		o.want(u, false, noVersion, "the next day")
		if o.check(a, u) != NoAnswer {
			t.Error("a dialog says what is in the sidebar")
		}
		o.want(u, false, v2, "when the user asks")
		u.Later()
		o.newest = v3
		a.advance(checkPause + checkTick)
		o.want(u, false, v3, "with one that is newer still")
		u.Later()
	})
	asked := o.asked
	o.open(func(a *opened, u *Updates) { o.want(u, false, v3, "when it is opened again") })
	o.app = v3
	o.open(func(a *opened, u *Updates) { o.want(u, false, noVersion, "with the new version") })
	o.wantAsked(asked, "on the same day")
}

// Who asks once has not agreed to a check every day.
func TestUserChecks(t *testing.T) {
	o := newOffice(t)
	o.open(func(a *opened, u *Updates) {
		if o.check(a, u) != NoAnswer {
			t.Error("a dialog says what is in the sidebar")
		}
		o.want(u, true, v2, "a new version")
		o.newest = v1
		if got := o.check(a, u); got != IsNewest {
			t.Errorf("answer %v without a new version", got)
		}
		o.want(u, true, noVersion, "without a new version") // it was taken back
		o.broken = errors.New("no network")
		if got := o.check(a, u); got != CheckFailed {
			t.Errorf("answer %v without a network", got)
		}
		o.wantAsked(3, "for the user")
		a.advance(72 * time.Hour)
		o.wantAsked(3, "for nobody")
	})
	// The next check is one that nobody waits for.
	o.broken = nil
	o.open(func(a *opened, u *Updates) {
		u.SetDaily(true)
		o.check(a, u)
		u.Answer.Set(NoAnswer)
		a.advance(checkPause + checkTick)
		o.wantAsked(5, "the next day")
		if u.Answer.Peek() != NoAnswer {
			t.Error("a dialog says something that nobody asked for")
		}
	})
	o.newest, o.networks = v2, false
	o.open(func(a *opened, u *Updates) {
		if got := o.check(a, u); got != NewerExists {
			t.Errorf("answer %v without a sidebar", got)
		}
	})
}

// The user asks while it is checking anyway.
func TestUserChecksAtTheSameTime(t *testing.T) {
	o := newOffice(t)
	o.newest = v1
	o.open(func(a *opened, u *Updates) {
		o.held = make(chan struct{})
		u.SetDaily(true)
		a.advance(time.Second)
		told := false
		u.Check(func() { told = true })
		a.advance(time.Second)
		if told {
			t.Error("it says something too early")
		}
		close(o.held)
		a.advance(0)
		if !told || u.Answer.Peek() != IsNewest {
			t.Errorf("told %v, answer %v", told, u.Answer.Peek())
		}
	})
	o.wantAsked(1, "by both")
}

func TestDownload(t *testing.T) {
	o := newOffice(t)
	o.open(func(a *opened, u *Updates) {
		var pages []string
		var fails error
		a.OpenPage = func(url string) error { pages = append(pages, url); return fails }
		u.SetDaily(true)
		a.advance(0)
		u.Download()
		a.advance(0)
		if len(pages) != 1 || pages[0] != "https://github.com/Liangbai2333/polynet/releases/tag/v0.2.0" || a.Failure.Peek() != nil {
			t.Errorf("pages %q, failure %v", pages, a.Failure.Peek())
		}
		fails = errors.New("no browser")
		u.Download()
		a.advance(0)
		if err := a.Failure.Peek(); err == nil || err.Text != "no browser" {
			t.Errorf("failure %v", err)
		}
	})
}

func TestPreferencesThatCannotBeRead(t *testing.T) {
	for name, text := range map[string]string{
		"nothing": "", "half of them": `{"updateChecks": "daily", "lastUp`, "another version": `{"updateChecks": "daily", "newestVersion": "latest"}`,
		"another answer": `{"updateChecks": "hourly"}`, "no answer": `{}`,
	} {
		o := newOffice(t)
		if err := os.Mkdir(filepath.Dir(o.file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(o.file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		o.open(func(a *opened, u *Updates) {
			a.advance(72 * time.Hour)
			o.want(u, true, noVersion, name)
			o.wantAsked(0, name)
			u.SetDaily(true) // which writes them anew
		})
		o.open(func(a *opened, u *Updates) { o.want(u, false, v2, name+", later") })
	}
}

// Nobody can write the preferences while others do, and the last answer stays.
func TestPreferencesChangeQuickly(t *testing.T) {
	o := newOffice(t)
	o.open(func(a *opened, u *Updates) {
		for range 10 {
			u.SetDaily(true)
			u.SetDaily(false)
		}
		a.advance(0)
		synctest.Wait()
		if p := readPreferences(o.file); p.UpdateChecks != ChecksNever || p.LastUpdateCheck.IsZero() || p.NewestVersion != v2 {
			t.Errorf("preferences %+v", p)
		}
	})
	o.wantAsked(1, "for all of them")
	files, err := os.ReadDir(filepath.Dir(o.file))
	if err != nil || len(files) != 1 {
		t.Errorf("files %v, %v", files, err)
	}
}
