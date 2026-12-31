package state

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/release"
)

// Updates finds new versions of Polynet and tells the user about them. It installs
// nothing: that is what the installer is for.
//
// It asks GitHub only once a day and if the user has agreed to that, or when they
// want to know.
type Updates struct {
	// Current is the version of this app. If that is none, because the app is not from
	// a release, nothing here does anything.
	Current release.Version
	// Latest asks GitHub for the newest version.
	Latest func(ctx context.Context, this release.Version) (release.Version, error)
	// File is where the preferences are. If it is empty, they are not kept.
	File string
	Now  func() time.Time

	// Answer is what came of a check that the user has asked for, until they have
	// read it.
	Answer *ui.Signal[UpdateAnswer]

	app         *App
	read        *ui.Signal[bool] // the preferences
	preferences *ui.Signal[Preferences]
	putAway     *ui.Signal[release.Version] // the user does not want to hear about it now

	checking bool
	tell     func() // set if the user waits for the check
	ticked   time.Time

	saving, unsaved bool
}

// UpdateAnswer is what a dialog says.
type UpdateAnswer int

const (
	NoAnswer UpdateAnswer = iota
	IsNewest
	CheckFailed
	NewerExists // only if there is no sidebar, which says that otherwise
)

const (
	// checkPause is how long there is between two checks.
	checkPause = 24 * time.Hour
	// checkTick is how often it looks at the clock. A timer for the whole pause
	// could be wrong: some stand still while the computer sleeps.
	checkTick = 10 * time.Minute
)

func newUpdates(a *App) *Updates {
	return &Updates{
		Latest: release.Latest, Now: time.Now, Answer: ui.NewSignal(NoAnswer), app: a,
		read: ui.NewSignal(false), preferences: ui.NewSignal(Preferences{}), putAway: ui.NewSignal(release.Version{}),
	}
}

// Follow reads the preferences, and checks once a day if the user wants that,
// until the app ends.
func (u *Updates) Follow() {
	if u.Current == (release.Version{}) {
		return
	}
	u.Read()
	u.app.Go(func() {
		clock := time.NewTicker(checkTick)
		defer clock.Stop()
		for {
			select {
			case <-clock.C:
				u.app.Post(u.tick)
			case <-u.app.ctx.Done():
				return
			}
		}
	})
}

// Read reads the preferences, and checks if it is time for that.
func (u *Updates) Read() {
	var p Preferences
	u.app.Do(func(context.Context) error {
		if u.File != "" {
			p = readPreferences(u.File)
		}
		return nil
	}, func(error) {
		u.ticked = u.now()
		u.preferences.Set(p)
		u.read.Set(true)
		u.checkDaily()
	})
}

// Available says whether the user can do anything about updates.
func (u *Updates) Available() bool { return u.Current != release.Version{} && u.read.Get() }

// Asks says whether to ask the user if Polynet may look for new versions.
func (u *Updates) Asks() bool {
	p := u.preferences.Get()
	return u.Available() && p.UpdateChecks != ChecksDaily && p.UpdateChecks != ChecksNever
}

// Newer is the version to tell the user about, or none.
func (u *Updates) Newer() release.Version {
	v := u.preferences.Get().NewestVersion
	if !u.Available() || !v.Newer(u.Current) || !v.Newer(u.putAway.Get()) {
		return release.Version{}
	}
	return v
}

// Daily says whether it checks once a day.
func (u *Updates) Daily() bool { return u.preferences.Get().UpdateChecks == ChecksDaily }

// SetDaily is the user's answer to the question, or what they choose later.
func (u *Updates) SetDaily(on bool) {
	u.change(func(p *Preferences) {
		p.UpdateChecks = ChecksNever
		if on {
			p.UpdateChecks = ChecksDaily
		}
	})
	u.checkDaily()
}

// Later puts the notice about a new version away, until the app is opened again or
// there is one that is newer still.
func (u *Updates) Later() { u.putAway.Set(u.Newer()) }

// Download opens the page of the new version in the browser.
func (u *Updates) Download() {
	page := u.Newer().Page()
	u.app.Do(func(context.Context) error { return u.app.OpenPage(page) }, func(err error) {
		if err != nil {
			u.app.Failure.Set(model.AsDaemonError(err))
		}
	})
}

// Check checks now because the user wants to know. It calls tell when the main
// window has something to say about it.
func (u *Updates) Check(tell func()) {
	u.tell = tell
	u.check()
}

func (u *Updates) now() time.Time { return u.Now().Round(0) } // by the clock on the wall

func (u *Updates) tick() {
	now := u.now()
	slept := now.Sub(u.ticked) > 2*checkTick
	u.ticked = now
	if !slept { // or else the network takes a moment to come back, and the check would fail
		u.checkDaily()
	}
}

func (u *Updates) checkDaily() {
	if !u.Daily() {
		return
	}
	// The last time is later than now if the clock was wrong then.
	if since := u.now().Sub(u.preferences.Peek().LastUpdateCheck); since < 0 || since >= checkPause {
		u.check()
	}
}

func (u *Updates) check() {
	if u.checking {
		return
	}
	u.checking = true
	u.change(func(p *Preferences) { p.LastUpdateCheck = u.now() })
	var newest release.Version
	u.app.Do(func(ctx context.Context) (err error) {
		newest, err = u.Latest(ctx, u.Current)
		return err
	}, func(err error) {
		u.checking = false
		if err == nil {
			u.change(func(p *Preferences) { p.NewestVersion = newest })
		}
		if u.tell != nil {
			u.answer(err)
		}
	})
}

func (u *Updates) answer(err error) {
	tell := u.tell
	u.tell = nil
	switch {
	case err != nil:
		u.Answer.Set(CheckFailed)
	case !u.preferences.Peek().NewestVersion.Newer(u.Current):
		u.Answer.Set(IsNewest)
	default:
		u.putAway.Set(release.Version{})
		if u.app.Shown.Peek().Kind != model.ShowNetworks {
			u.Answer.Set(NewerExists)
		}
	}
	tell()
}

func (u *Updates) change(f func(p *Preferences)) {
	p := u.preferences.Peek()
	f(&p)
	u.preferences.Set(p)
	u.save()
}

// save writes the preferences, never twice at the same time, so that the last
// change is what stays.
func (u *Updates) save() {
	if u.File == "" {
		return
	}
	if u.saving {
		u.unsaved = true
		return
	}
	u.saving = true
	p := u.preferences.Peek()
	u.app.Do(func(context.Context) error { return p.write(u.File) }, func(err error) {
		if err != nil {
			fmt.Fprintln(os.Stderr, "polynet: the preferences:", err)
		}
		if u.saving = false; u.unsaved {
			u.unsaved = false
			u.save()
		}
	})
}
