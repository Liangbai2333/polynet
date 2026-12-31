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

const (
	oldConfig = `{"setting1": "hunter2"}` // see programText
	newConfig = `{"setting2": "hunter2"}`
)

// checkConfig checks the configuration file, "" being none, and that nothing else
// is next to it.
func (c *computer) checkConfig(want string) {
	c.t.Helper()
	if got := c.config(); got != want {
		c.t.Errorf("the configuration file has\n%s\nwant\n%s", got, want)
	}
	entries, _ := os.ReadDir(c.at(configDir))
	for _, e := range entries {
		// The lock on the folder stays; see internal/config.
		if e.Name() != "config.json" && e.Name() != ".lock" {
			c.t.Errorf("%s is left", e.Name())
		}
	}
}

// writes has each daemon of version change the configuration file when it starts,
// as it does when the user changes a setting.
func (c *computer) writes(version, content string) {
	c.started = func(v string) {
		if v == version {
			c.setConfig(content)
		}
	}
}

func TestConfigGoesBack(t *testing.T) {
	for name, before := range map[string]string{"changed": oldConfig, "created": ""} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				if before != "" {
					c.setConfig(before)
				}
				c.mustInstall("good-1")
				c.writes("silent-2", newConfig)
				_, err := c.install("silent-2")
				if err == nil || !strings.Contains(err.Error(), "The configuration file is again as it was before") {
					t.Errorf("error %v", err)
				}
				// The old version does not run with the new setting.
				c.checkRuns("good-1")
				c.checkConfig(before)
				if text := strings.Join(slices.Concat(c.progress, c.steps), "\n") + err.Error(); strings.Contains(text, "hunter2") {
					t.Errorf("the secret is in\n%s", text)
				}
				i := slices.Index(c.steps, "copy "+configName)
				if before != "" && (i < 0 || c.steps[i+1] != "stop the service" || c.steps[i+2] != c.steps[i]) {
					t.Errorf("the file has to be copied before and after the daemon stops: %q", c.steps)
				}

				// If it works, what it wrote stays.
				c.writes("good-3", newConfig)
				c.mustInstall("good-3")
				c.checkConfig(newConfig)
			})
		})
	}
}

// TestConfigInterrupted cuts an update off before each of its steps, and installs
// again. If that fails, the configuration file is what it was right before.
func TestConfigInterrupted(t *testing.T) {
	const mine = `{"setting1": "mine"}`
	for _, tt := range []struct {
		name   string
		update string // from good-1, which writes to the file
		edit   string // what the user does to the file then, "" for nothing
	}{
		{"works", "good-2", ""},
		{"fails", "silent-2", ""},
		{"fails, changed", "silent-2", mine},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			done := false
			for step := 1; !done; step++ {
				for _, next := range []string{"good-3", "silent-3"} {
					synctest.Test(t, func(t *testing.T) {
						c := newComputer(t)
						c.setConfig(oldConfig)
						c.mustInstall("good-1")
						c.writes(tt.update, newConfig)
						c.broken = func(n int) bool { return n >= step }
						c.install(tt.update)
						cut := "after the last step"
						if done = len(c.steps) < step; !done {
							cut = "before " + c.steps[step-1]
						}
						c.broken = nil
						c.reboot()
						time.Sleep(time.Second)
						if tt.edit != "" {
							c.setConfig(tt.edit)
						}
						before := c.config()
						c.writes(next, `{"setting3": 1}`)
						_, err := c.install(next)
						if next == "good-3" {
							if err != nil {
								t.Errorf("cut %s: %v", cut, err)
							}
							c.checkConfig(`{"setting3": 1}`)
							return
						}
						if err == nil {
							t.Errorf("cut %s: %s was installed", cut, next)
						}
						c.checkConfig(before)
						// Only a setting that the user could not have with good-1
						// keeps it from running.
						if !strings.Contains(before, "setting2") && c.runs() == "" {
							t.Errorf("cut %s: nothing runs: %v", cut, err)
						}
					})
					if t.Failed() {
						return
					}
				}
			}
		})
	}
}

// TestConfigUninstall checks that the copy goes with the program that needs it.
func TestConfigUninstall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.setConfig(newConfig)
		c.mustInstall("good-2")
		if err := os.Rename(c.at(configName), c.at(copyName)); err != nil {
			t.Fatal(err)
		}
		c.setConfig(newConfig)
		if _, err := c.manager().uninstall(t.Context()); err != nil {
			t.Error(err)
		}
		c.checkConfig(newConfig)
	})
}

// Versions that can be compared; see programText for what they do.
const (
	older = "v0.0.0-20261201000000-abcdefabcdef"
	mid   = "v0.1.0"
	newer = "v0.2.0"
)

// TestOlder installs one version over another.
func TestOlder(t *testing.T) {
	for _, tt := range []struct {
		old, version   string
		stopped, allow bool
		refused        bool
	}{
		{older, mid, false, false, false},
		{newer, mid, false, false, true},
		{newer, mid, false, true, false},
		{newer, mid, true, false, true},
		{newer, mid, true, true, false},
		{newer + "+silent", mid, false, false, true},
		{newer, "(devel)", false, false, false},
	} {
		synctest.Test(t, func(t *testing.T) {
			c := newComputer(t)
			c.mustInstall("good-0")
			c.writeFile(programPath, programText(tt.old))
			c.end(c.daemon.pid)
			if tt.stopped {
				if _, err := c.manager().stop(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			c.steps = nil
			m := c.manager()
			m.AllowOlder = tt.allow
			_, err := m.install(t.Context(), c.download(tt.version), tt.version)
			if !tt.refused {
				if err != nil {
					t.Errorf("%+v: %v", tt, err)
				}
				c.checkRuns(tt.version)
				return
			}
			want := "nothing was changed, because version " + tt.old + " is installed, which is later than this one, " + tt.version +
				". To go back to this one all the same, run 'polynet install --allow-older' in a terminal opened as administrator"
			if e, ok := errors.AsType[*OlderError](err); !ok || e.Installed != tt.old || err.Error() != want {
				t.Errorf("%+v: error %v, want %s", tt, err, want)
			}
			checkSteps(t, c.steps)
		})
	}
}

// interrupted returns a computer on which mid runs, although its installation was
// interrupted when it was in place, so that older is still there.
func interrupted(t *testing.T) *computer {
	c := newComputer(t)
	c.mustInstall(older)
	c.broken = func(int) bool { return c.installed() == mid }
	if _, err := c.install(mid); err == nil {
		t.Fatal("the installation was not interrupted")
	}
	c.broken = nil
	c.reboot()
	if got := c.runs(); got != mid || !exists(c.at(programDir+`\.polynet.old.exe`)) {
		t.Fatalf("%q runs, want %s; there is %q", got, mid, c.list())
	}
	return c
}

// TestReceivedKept has clients keep the daemon from answering while a version is
// installed that it received, after an installation that was interrupted. That must
// not bring back the version from before that one.
func TestReceivedKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := interrupted(t)
		m := c.manager()
		m.Received = true
		tried := false
		m.Answering = func(ctx context.Context) (string, error) {
			// Until it has given up on the new version.
			tried = tried || c.installed() == newer
			if !tried || c.installed() == newer {
				return "", errors.New("all pipe instances are busy")
			}
			return c.answering(ctx)
		}
		if _, err := m.install(t.Context(), c.download(newer), newer); err == nil {
			t.Error("the new version answers although nobody can connect")
		}
		c.checkRuns(mid)
		c.checkList(listInstalled...)
	})
}

// TestReceivedOther installs a version that the daemon received when the service
// is not what it was then.
func TestReceivedOther(t *testing.T) {
	for name, tt := range map[string]struct {
		change func(c *computer)
		want   string
	}{
		"uninstalled": {func(c *computer) {
			if _, err := c.manager().uninstall(c.t.Context()); err != nil {
				c.t.Fatal(err)
			}
		}, ErrNotInstalled.Error()},
		"no service": {func(c *computer) { c.service, c.daemon = nil, nil }, ErrNotInstalled.Error()},
		"no version": {func(c *computer) {
			if _, err := c.manager().stop(c.t.Context()); err != nil {
				c.t.Fatal(err)
			}
			c.writeFile(programPath, "nothing")
		}, "does not say which version it is"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall(mid)
				tt.change(c)
				before := c.list()
				m := c.manager()
				m.Received = true
				if _, err := m.install(t.Context(), c.download(newer), newer); err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("error %v, want %s", err, tt.want)
				}
				c.checkList(before...)
			})
		})
	}
}

// TestCleanUp removes the version that an interrupted installation kept, but not
// while another command may need it.
func TestCleanUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := interrupted(t)
		c.writeFile(programDir+`\`+oldPrefix+"1", "")
		unlock, err := c.manager().lock()
		if err != nil {
			t.Fatal(err)
		}
		if err := c.manager().cleanUp(); !errors.Is(err, ErrBusy) {
			t.Errorf("error %v, want %v", err, ErrBusy)
		}
		if !exists(c.at(programDir + `\.polynet.old.exe`)) {
			t.Error("removed the version that the other command may need")
		}
		unlock()
		if err := c.manager().cleanUp(); err != nil {
			t.Error(err)
		}
		c.checkList(listInstalled...)
		if c.runs() != mid {
			t.Errorf("version %q runs", c.runs())
		}
	})
}
