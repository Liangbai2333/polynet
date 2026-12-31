package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/problem"
)

// errUnknownSetting is what a daemon answers that waits for a configuration file
// without the setting that it does not know.
var errUnknownSetting = problem.New(problem.InvalidConfig, map[string]string{problem.ParamField: "setting", problem.ParamReason: problem.ReasonUnknownField})

const forVersion2 = `{"setting2": 1}` // see programText

// checkWaits checks that err says that version, or "" for the installed one, waits
// for a valid configuration file, and has the problems of that.
func checkWaits(t *testing.T, err error, version, text string) {
	t.Helper()
	if err == nil || err.Error() != text {
		t.Errorf("error %q, want %q", err, text)
	}
	start, ok := errors.AsType[*StartError](err)
	if !ok || start.Version != version || len(start.Problems) != 1 || start.Problems[0].Params[problem.ParamField] != "setting" {
		t.Errorf("%+v", start)
	}
}

// TestNewVersionWaits installs a version that does not know a setting. The one
// before comes back at once, and the error says which setting it is.
func TestNewVersionWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.setConfig(forVersion2)
		if _, err := c.install("good-2"); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, err := c.install("good-1")
		checkWaits(t, err, "good-1", "version good-1 did not start: its configuration file is not valid. The version before, good-2, is running again")
		// Stopping twice, and 3 seconds to see that it is back.
		if took := time.Since(start); took > 6*time.Second {
			t.Errorf("took %v", took)
		}
		c.checkRuns("good-2")
		if c.config() != forVersion2 {
			t.Errorf("the configuration file has %s", c.config())
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.setConfig(forVersion2)
		_, err := c.install("good-1")
		checkWaits(t, err, "good-1", "version good-1 did not start: its configuration file is not valid. Nothing is installed now")
		if c.installed() != "" || c.alive() {
			t.Error("the first installation left something")
		}
	})
}

// TestOldVersionWaits replaces a version that waits with one that knows the
// setting. The old one says that it waits until its process is gone, and that says
// nothing about the new one.
func TestOldVersionWaits(t *testing.T) {
	for _, old := range []string{"good-1", "stopping-1"} {
		synctest.Test(t, func(t *testing.T) {
			c := newComputer(t)
			c.mustInstall(old)
			c.setConfig(forVersion2)
			c.reboot()
			waited := false
			m := c.manager()
			m.Answering = func(ctx context.Context) (string, error) {
				v, err := c.answering(ctx)
				waited = waited || err == errUnknownSetting
				if err == errUnknownSetting && c.installed() != old {
					t.Errorf("%s still answers when the other one is in place", old)
				}
				return v, err
			}
			if _, err := m.install(t.Context(), c.download("good-2"), "good-2"); err != nil || !waited {
				t.Errorf("%s waited: %t, error %v", old, waited, err)
			}
			c.checkRuns("good-2")
		})
	}
}

// TestBothVersionsWait: then there is no version that can run, and the one from
// before waits.
func TestBothVersionsWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-0")
		c.setConfig(forVersion2)
		c.reboot()
		_, err := c.install("good-1")
		checkWaits(t, err, "good-1", "version good-1 did not start: its configuration file is not valid. "+
			"The version before is installed again, but does not run either: its configuration file is not valid. It starts by itself once the file is valid")
		if c.installed() != "good-0" || !c.alive() {
			t.Errorf("%q is installed, and runs: %t", c.installed(), c.alive())
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.setConfig(forVersion2)
		c.reboot()
		_, err := c.install("good-1")
		checkWaits(t, err, "good-1", "version good-1 did not start: its configuration file is not valid. "+
			"It was installed before, so there is no other version to go back to. It starts by itself once the file is valid")
	})
}

// TestStartWaits: 'polynet start' says so too, and does not take 30 seconds.
func TestStartWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.setConfig(forVersion2)
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		for _, already := range []bool{false, true} {
			start := time.Now()
			got, err := c.manager().start(t.Context())
			if got && !already {
				t.Error("it ran before")
			}
			checkWaits(t, err, "", "the daemon did not start: its configuration file is not valid. It starts by itself once the file is valid")
			if took := time.Since(start); took > time.Second {
				t.Errorf("took %v", took)
			}
		}
	})
}

// TestOtherDaemonWaits has another daemon that waits, which the system did not
// start. The service cannot start next to it. What it says is no reason to think
// that the service's daemon waits.
func TestOtherDaemonWaits(t *testing.T) {
	waits := func(context.Context) (string, error) { return "", errUnknownSetting }
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		m := c.manager()
		m.Answering = waits
		if _, err := m.install(t.Context(), c.download("good-2"), "good-2"); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("install: %v", err)
		}
		if _, err := m.start(t.Context()); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("start: %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		m := c.manager()
		m.Answering = waits
		ctx, cancel := context.WithTimeout(t.Context(), startTimeout)
		defer cancel()
		start := time.Now()
		_, err := m.wait(ctx, "good-2", steadyTime)
		if err == nil || !strings.Contains(err.Error(), "it did not answer within 30s") || time.Since(start) != startTimeout {
			t.Errorf("without a process: %v after %v", err, time.Since(start))
		}
	})
}

// TestWaitingIsNoAnswer: a daemon that waits does not say which version it is, and
// that must not let an earlier one take its place.
func TestWaitingIsNoAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall(newer)
		c.setConfig(forVersion2)
		c.reboot()
		_, err := c.install(older)
		if e, ok := errors.AsType[*OlderError](err); !ok || e.Installed != newer || c.installed() != newer {
			t.Errorf("error %v, and %q is installed", err, c.installed())
		}
	})
}
