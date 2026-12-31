//go:build unix

package service

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Versions that can be compared; see programText for what they do.
const (
	older = "v0.0.0-20261201000000-abcdefabcdef"
	mid   = "v0.1.0"
	newer = "v0.2.0"
)

// TestOlder installs one version over another. "" is one that is not installed.
func TestOlder(t *testing.T) {
	refused := func(installed, version string) string {
		return "nothing was changed, because version " + installed + " is installed, which is later than this one, " + version +
			". To go back to this one all the same, run 'sudo polynet install --allow-older'"
	}
	for _, tt := range []struct {
		name         string
		old, version string
		stopped      bool   // the daemon of the old version does not run
		answers      string // what the old daemon says, if not old
		allow        bool
		asked        bool   // whether the installed program is
		want         string // the error
	}{
		{"first", "", mid, false, "", false, false, ""},
		{"later", mid, newer, false, "", false, false, ""},
		{"later than a commit", older, mid, false, "", false, false, ""},
		{"earlier", newer, mid, false, "", false, false, refused(newer, mid)},
		{"an earlier commit", mid, older, false, "", false, false, refused(mid, older)},
		{"earlier, allowed", newer, mid, false, "", true, false, ""},
		{"not to compare", newer, "(devel) abc", false, "", false, false, ""},
		{"with one not to compare", "(devel) abc", mid, false, "", false, false, ""},
		{"the same but built twice", "v0.1.0+dirty", mid, false, "", false, false, ""},

		// Without a daemon, the program says what it is.
		{"later, stopped", mid, newer, true, "", false, true, ""},
		{"earlier, stopped", newer, mid, true, "", false, true, refused(newer, mid)},
		{"earlier, stopped, allowed", newer, mid, true, "", true, false, ""},
		{"earlier, stopped, not to compare", "(devel) abc", mid, true, "", false, true, ""},
		{"earlier, does not answer", newer + "+silent", mid, false, "", false, true, refused(newer+"+silent", mid)},
		{"the same, stopped", mid, mid, true, "", false, false, ""},

		// The daemon counts, not the program.
		{"the daemon is later", mid, mid + "+x", false, newer, false, false, refused(newer, mid+"+x")},
		{"the daemon is not", newer, mid, false, older, false, false, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				if tt.old != "" {
					if _, err := c.install("good-0"); err != nil {
						t.Fatal(err)
					}
					// Not by installing it, because it need not work.
					c.writeFile(programName, programText(tt.old), 0o755)
					if _, err := c.manager().stop(t.Context()); err != nil {
						t.Fatal(err)
					}
					if !tt.stopped {
						c.startDaemon()
					}
				}
				before, pids := c.list(), c.pids
				c.steps, c.questions = nil, nil
				m := c.manager()
				m.AllowOlder = tt.allow
				if tt.answers != "" {
					m.Answering = func(ctx context.Context) (string, error) {
						v, err := c.answering(ctx)
						if v == tt.old {
							v = tt.answers
						}
						return v, err
					}
				}
				_, err := m.install(t.Context(), c.download(tt.version), tt.version)
				if asked := slices.Equal(c.questions, []string{programName}); asked != tt.asked || !asked && c.questions != nil {
					t.Errorf("asked %q, want it: %t", c.questions, tt.asked)
				}
				if tt.want == "" {
					if err != nil {
						t.Fatal(err)
					}
					c.checkRuns(tt.version)
					c.checkList(listInstalled)
					return
				}
				if e, ok := errors.AsType[*OlderError](err); !ok || err.Error() != tt.want || tt.want != refused(e.Installed, tt.version) {
					t.Errorf("error %v, want %s", err, tt.want)
				}
				if want := []string{"remove " + programDir + "/" + lockName}; !slices.Equal(c.steps, want) || c.pids != pids {
					t.Errorf("steps %q, want %q; %d daemons were started", c.steps, want, c.pids-pids)
				}
				c.checkList(before)
			})
		})
	}
}

// TestOlderBroken repairs a program that cannot say what it is with an earlier
// version, whatever is wrong with it.
func TestOlderBroken(t *testing.T) {
	for name, content := range map[string]string{
		"not a program": "\x00\x01",
		"fails":         "#!/bin/sh\nexit 1\n",
		"says nothing":  "#!/bin/sh\n",
		"is killed":     "#!/bin/sh\nkill -9 $$\n",
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				if _, err := c.install(newer); err != nil {
					t.Fatal(err)
				}
				if _, err := c.manager().stop(t.Context()); err != nil {
					t.Fatal(err)
				}
				c.writeFile(programName, content, 0o755)
				m := c.manager()
				m.versionOf = versionOf
				if _, err := m.install(t.Context(), c.download(mid), mid); err != nil {
					t.Fatal(err)
				}
				c.checkRuns(mid)
			})
		})
	}
}

// TestOlderWhileWaiting has another command install a later version just before
// this one gets the lock. What was true before that does not count.
func TestOlderWhileWaiting(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			c := newComputer(t)
			if _, err := c.install(older); err != nil {
				t.Fatal(err)
			}
			if stopped {
				if _, err := c.manager().stop(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			before := c.list()
			m := c.manager()
			// now returns the version at this moment.
			now := func() string {
				unlock, err := c.manager().lock()
				if err == nil {
					unlock()
					return older
				}
				if !errors.Is(err, ErrBusy) {
					t.Error(err)
				}
				return newer
			}
			m.Answering = func(context.Context) (string, error) {
				if stopped {
					return "", errors.New("nobody answers")
				}
				return now(), nil
			}
			m.versionOf = func(context.Context, string) string { return now() }
			_, err := m.install(t.Context(), c.download(mid), mid)
			if e, ok := errors.AsType[*OlderError](err); !ok || e.Installed != newer {
				t.Errorf("stopped %t: error %v", stopped, err)
			}
			c.checkList(before)
			if c.installed() != older {
				t.Errorf("version %q is installed", c.installed())
			}
		})
	}
}

// TestOlderInterrupted: the user presses Ctrl-C while the installed program
// takes its time.
func TestOlderInterrupted(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		if _, err := c.install(newer); err != nil {
			t.Fatal(err)
		}
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		before := c.list()
		ctx, cancel := context.WithCancel(t.Context())
		m := c.manager()
		m.versionOf = func(context.Context, string) string { cancel(); return "" }
		if _, err := m.install(ctx, c.download(mid), mid); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
		c.checkList(before)
	})
}

// TestVersionOf runs real programs.
func TestVersionOf(t *testing.T) {
	c := newComputer(t)
	for _, tt := range []struct{ program, want string }{
		{"echo Client: v2; echo Daemon: v1", "v2"},
		{"echo Client: v2; echo denied >&2; exit 1", "v2"},
		{"echo v2", "v2"},
		{"echo broken >&2; exit 3", ""},
		{"kill -9 $$", ""},
		{"echo; echo Client: v2", ""},
		{"[ $# = 1 ] && [ $1 = version ] && [ $(pwd) = / ] && [ -z $HOME ] && echo Client: v2", "v2"},
	} {
		if got := versionOf(t.Context(), c.writeFile("polynet-x", "#!/bin/sh\n"+tt.program+"\n", 0o755)); got != tt.want {
			t.Errorf("%s: version %q, want %q", tt.program, got, tt.want)
		}
	}
	if got := versionOf(t.Context(), c.path("polynet-y")); got != "" {
		t.Errorf("no program: version %q", got)
	}

	// One that hangs is stopped with ctx, and so are its children.
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	got := versionOf(ctx, c.writeFile("polynet-x", "#!/bin/sh\nsleep 30\n", 0o755))
	if took := time.Since(start); got != "" || took > 10*time.Second {
		t.Errorf("a program that hangs: version %q after %v", got, took)
	}
}

// TestOlderAfterInterruption: the version before runs again after all, although
// a later one was put in place, if the user says so.
func TestOlderAfterInterruption(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		if _, err := c.install(mid); err != nil {
			t.Fatal(err)
		}
		c.broken = func(step int) bool {
			return slices.ContainsFunc(c.steps[:step], func(s string) bool { return strings.HasPrefix(s, "launchctl enable") })
		}
		if _, err := c.install(newer + "+silent"); err == nil {
			t.Fatal("no error")
		}
		c.broken = nil
		c.reboot()
		if c.installed() != newer+"+silent" {
			t.Fatalf("version %q is installed", c.installed())
		}
		if _, err := c.install(mid); err == nil {
			t.Error("installed an earlier version")
		}
		if _, err := os.Stat(c.path(programDir + "/.polynet.old")); err != nil {
			t.Errorf("the version that works is gone: %v", err)
		}
		m := c.manager()
		m.AllowOlder = true
		if _, err := m.install(t.Context(), c.download(mid), mid); err != nil {
			t.Error(err)
		}
		c.checkRuns(mid)
		c.checkList(listInstalled)
	})
}
