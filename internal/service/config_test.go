//go:build unix

package service

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
)

const (
	secret    = "hunter2"
	oldConfig = `{"setting1": "` + secret + `"}` // see programText
	newConfig = `{"setting2": "` + secret + `"}`
)

// configFiles returns the names in the directory of the configuration file.
func (c *computer) configFiles() []string {
	entries, _ := os.ReadDir(c.path(configDir))
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// checkConfig checks the configuration file, "" being none, and that nothing
// else is next to it.
func (c *computer) checkConfig(want string) {
	c.t.Helper()
	if got := c.config(); got != want {
		c.t.Errorf("the configuration file has\n%s\nwant\n%s", got, want)
	}
	names := []string{}
	if want != "" {
		names = append(names, "config.json")
	}
	if got := c.configFiles(); !slices.Equal(got, names) {
		c.t.Errorf("next to the configuration file are %q, want %q", got, names)
	}
}

// checkQuiet checks that nothing that people or logs get to see has the secret.
func (c *computer) checkQuiet(err error) {
	c.t.Helper()
	text := strings.Join(slices.Concat(c.progress, c.steps), "\n")
	if err != nil {
		text += err.Error()
	}
	if strings.Contains(text, secret) {
		c.t.Errorf("the secret is in\n%s", text)
	}
}

// writes has each daemon of version change the configuration file when it
// starts, as it does when the user changes a setting.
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
				if _, err := c.install("good-1"); err != nil {
					t.Fatal(err)
				}
				c.writes("silent-2", newConfig)
				_, err := c.install("silent-2")
				if err == nil || !strings.HasSuffix(err.Error(), "anything that was changed in it since then is undone. The version before, good-1, is running again") {
					t.Errorf("error %v", err)
				}
				// The old version does not run with the new setting.
				c.checkRuns("good-1")
				c.checkConfig(before)
				c.checkQuiet(err)
				if info, err := os.Stat(c.path(configName)); err == nil && info.Mode() != 0o600 {
					t.Errorf("the configuration file has mode %v", info.Mode())
				}

				// If it works, what it wrote stays.
				c.writes("good-3", newConfig)
				if _, err := c.install("good-3"); err != nil {
					t.Error(err)
				}
				c.checkConfig(newConfig)
			})
		})
	}
}

// TestConfigUntouched checks that a file with nothing to restore is not
// replaced, whether installing works or not.
func TestConfigUntouched(t *testing.T) {
	for _, version := range []string{"good-2", "silent-2"} {
		synctest.Test(t, func(t *testing.T) {
			c := newComputer(t)
			c.mkdir(configDir, 0o755)
			path := c.writeFile(configName, oldConfig, 0o644)
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, v := range []string{"good-1", version} {
				_, err = c.install(v) // step checks the mode of the copy
			}
			if err != nil && strings.Contains(err.Error(), "configuration") {
				t.Errorf("error %v", err)
			}
			c.checkConfig(oldConfig)
			after, err := os.Stat(path)
			if err != nil || !os.SameFile(before, after) || after.Mode() != 0o644 {
				t.Errorf("%s: the file was replaced, or has another mode: %v, %v", version, after, err)
			}
		})
	}
}

// TestConfigSteps checks when the file is copied and put back.
func TestConfigSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.setConfig(oldConfig)
		if _, err := c.install("good-1"); err != nil {
			t.Fatal(err)
		}
		if i := slices.IndexFunc(c.steps, func(s string) bool { return strings.Contains(s, configDir) }); i >= 0 {
			t.Errorf("a first installation has nothing to go back to, but there is step %q", c.steps[i])
		}
		c.writes("silent-2", newConfig)
		if _, err := c.install("silent-2"); err == nil {
			t.Fatal("no error")
		}
		want := []string{
			"write Library/PrivilegedHelperTools/.polynet.new",
			"copy Library/Application Support/config.json",
			"launchctl bootout system/io.github.liangbai2333.polynet",
			"copy Library/Application Support/config.json",
			"link Library/PrivilegedHelperTools/polynet Library/PrivilegedHelperTools/.polynet.old",
			"rename Library/PrivilegedHelperTools/.polynet.new Library/PrivilegedHelperTools/polynet",
			"launchctl enable system/io.github.liangbai2333.polynet",
			"launchctl bootstrap system Library/LaunchDaemons/io.github.liangbai2333.polynet.plist",
			"launchctl bootout system/io.github.liangbai2333.polynet",
			"restore Library/Application Support/config.json",
			"rename Library/PrivilegedHelperTools/.polynet.old Library/PrivilegedHelperTools/polynet",
			"launchctl enable system/io.github.liangbai2333.polynet",
			"launchctl bootstrap system Library/LaunchDaemons/io.github.liangbai2333.polynet.plist",
			"remove Library/Application Support/.config.json.old",
			"remove Library/PrivilegedHelperTools/.polynet.lock",
		}
		if !slices.Equal(c.steps, want) {
			t.Errorf("steps:\n%s\nwant:\n%s", strings.Join(c.steps, "\n"), strings.Join(want, "\n"))
		}
	})
}

// TestConfigOfFirstVersion: there is no version to go back to, so the settings
// stay, but no copy does.
func TestConfigOfFirstVersion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.setConfig(oldConfig)
		c.writeFile(copyName, "from an installation before", 0o600)
		c.writes("silent-2", newConfig)
		_, err := c.install("silent-2")
		if err == nil || !strings.HasSuffix(err.Error(), "Nothing is installed now") {
			t.Errorf("error %v", err)
		}
		c.checkConfig(newConfig)
	})
}

// TestConfigSameVersion: a version that does not run any more is installed
// again. It keeps its own settings.
func TestConfigSameVersion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.setConfig(oldConfig)
		if _, err := c.install("good-1"); err != nil {
			t.Fatal(err)
		}
		c.writeFile(programName, programText("silent-1"), 0o755)
		if _, err := c.install("silent-1"); err == nil {
			t.Error("no error")
		}
		c.checkConfig(oldConfig)
	})
}

// TestConfigChangedAtTheLastMoment has the old version change the file while it
// is being stopped, after the first copy.
func TestConfigChangedAtTheLastMoment(t *testing.T) {
	const last = `{"setting1": "last"}`
	for _, tt := range []struct {
		name   string
		change func(c *computer)
		want   string // the file afterwards
	}{
		{"changed", func(c *computer) { c.setConfig(last) }, last},
		{"removed", func(c *computer) { os.Remove(c.path(configName)) }, ""},
		// Then there is still the first copy, and the update goes on.
		{"not copied", func(c *computer) {
			c.setConfig(last)
			c.broken = func(step int) bool { return strings.HasPrefix(c.steps[step-1], "copy") }
		}, oldConfig},
		{"not readable", func(c *computer) {
			if os.Geteuid() == 0 {
				c.t.Skip("root can read every file")
			}
			os.Chmod(c.path(configName), 0)
		}, oldConfig},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.setConfig(oldConfig)
				if _, err := c.install("good-1"); err != nil {
					t.Fatal(err)
				}
				c.writes("silent-2", newConfig)
				c.steps = nil
				m := c.manager()
				stopped := false
				m.launchctl = func(ctx context.Context, args ...string) (int, string, error) {
					if args[0] == "bootout" && !stopped {
						stopped = true
						tt.change(c)
					}
					return c.launchctl(ctx, args...)
				}
				if _, err := m.install(t.Context(), c.download("silent-2"), "silent-2"); err == nil || !stopped {
					t.Errorf("error %v, stopped %t", err, stopped)
				}
				c.checkRuns("good-1")
				c.checkConfig(tt.want)
			})
		})
	}
}

// TestConfigNotCopied: without a copy, nothing happens to the old version.
func TestConfigNotCopied(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.setConfig(oldConfig)
		if _, err := c.install("good-1"); err != nil {
			t.Fatal(err)
		}
		pid := c.daemon.pid
		c.broken = func(step int) bool { return strings.HasPrefix(c.steps[step-1], "copy") }
		_, err := c.install("good-2")
		if want := "nothing was changed, because the configuration file could not be copied: broken by the test"; err == nil || err.Error() != want {
			t.Errorf("error %v, want %s", err, want)
		}
		c.checkRuns("good-1")
		c.checkConfig(oldConfig)
		if c.daemon.pid != pid {
			t.Error("the daemon was restarted")
		}
	})
}

// TestConfigNotRestored: the old program comes back all the same, and people
// learn where the old file is.
func TestConfigNotRestored(t *testing.T) {
	const start = "version silent-2 did not start: it did not answer within 30s ('sudo polynet logs' may show why). " +
		"The configuration file could not be put back as it was: broken by the test. The version before may not know every setting in it"
	for _, tt := range []struct {
		name, before, after string // the file, before and after the new version wrote it
		copied              bool   // whether the copy is left
		runs                string
		want                string // the end of the error
	}{
		{"works", `{}`, `{"setting1": "` + secret + `"}`, true, "good-1", "The version before, good-1, is running again"},
		{"does not", oldConfig, newConfig, true, "", "The version before is installed again, but does not run either: its configuration file is not valid. It starts by itself once the file is valid"},
		{"there was none", "", oldConfig, false, "good-1", "The version before, good-1, is running again"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				if tt.before != "" {
					c.setConfig(tt.before)
				}
				if _, err := c.install("good-1"); err != nil {
					t.Fatal(err)
				}
				c.writes("silent-2", tt.after)
				c.broken = func(step int) bool { return strings.HasPrefix(c.steps[step-1], "restore") }
				_, err := c.install("silent-2")
				want := start
				if tt.copied {
					want += "; a copy from then is " + c.path(copyName)
				}
				if want += ". " + tt.want; err == nil || err.Error() != want {
					t.Errorf("error\n%v\nwant\n%s", err, want)
				}
				c.checkQuiet(err)
				if c.runs() != tt.runs || c.installed() != "good-1" {
					t.Errorf("version %q runs, and %q is installed", c.runs(), c.installed())
				}
				if c.config() != tt.after {
					t.Errorf("the configuration file has %s", c.config())
				}
				copied, err := os.ReadFile(c.path(copyName))
				if (err == nil) != tt.copied || string(copied) != tt.before {
					t.Errorf("the copy has %s, %v", copied, err)
				}
				c.checkSecret()

				// The next version cleans up.
				c.broken, c.started = nil, nil
				if _, err := c.install("good-3"); err != nil {
					t.Error(err)
				}
				c.checkConfig(tt.after)
			})
		})
	}
}

// TestConfigInterrupted cuts an update off before each of its steps, as the loss
// of power does or a kill, and installs again. If that fails, the configuration
// file is what it was right before: whatever is different from an old copy is
// what the user changed.
func TestConfigInterrupted(t *testing.T) {
	const mine = `{"setting1": "mine"}`
	for _, tt := range []struct {
		name     string
		update   string // from good-1
		writes   string // what the update does to the file
		boot     bool   // whether the computer starts again
		edit     string // what the user does to the file then, "" for nothing
		original string
	}{
		{"works", "good-2", `{"setting1": 2}`, false, "", oldConfig},
		{"works, boot, changed", "good-2", `{"setting1": 2}`, true, mine, oldConfig},
		{"fails", "silent-2", newConfig, true, "", oldConfig},
		{"fails, changed", "silent-2", newConfig, false, mine, oldConfig},
		{"fails, boot, changed", "silent-2", newConfig, true, mine, oldConfig},
		{"fails, no file", "silent-2", newConfig, false, "", ""},
		{"fails, no file, changed", "silent-2", newConfig, true, mine, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			done := false
			for step := 1; !done; step++ {
				for _, next := range []string{"good-3", "silent-3"} {
					synctest.Test(t, func(t *testing.T) {
						c := newComputer(t)
						if tt.original != "" {
							c.setConfig(tt.original)
						}
						if _, err := c.install("good-1"); err != nil {
							t.Fatal(err)
						}
						c.writes(tt.update, tt.writes)
						c.broken = func(n int) bool { return n >= step }
						c.install(tt.update)
						cut := "after the last step"
						if done = len(c.steps) < step; !done {
							cut = "before " + c.steps[step-1]
						}
						c.broken = nil
						if tt.boot {
							c.reboot()
							time.Sleep(time.Second)
						}
						if tt.edit != "" {
							c.setConfig(tt.edit)
						}
						before := c.config()
						if done && tt.edit == "" && tt.update == "silent-2" && before != tt.original {
							t.Errorf("the update failed, and the file is %s", before)
						}

						c.writes(next, `{"setting3": 1}`)
						_, err := c.install(next)
						c.checkQuiet(err)
						if next == "good-3" {
							if err != nil {
								t.Errorf("cut %s: %v", cut, err)
							}
							c.checkConfig(`{"setting3": 1}`)
						} else {
							if err == nil {
								t.Errorf("cut %s: %s was installed", cut, next)
							}
							c.checkConfig(before)
							// Only a setting that the user could not have with
							// good-1 keeps it from running.
							if known := !strings.Contains(before, "setting2"); known && c.runs() == "" {
								t.Errorf("cut %s: nothing runs: %v", cut, err)
							}
						}
						if t.Failed() {
							t.Logf("cut %s, then %s", cut, next)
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

// TestConfigUninstall checks that the copy goes with the program that needs it,
// wherever uninstalling is interrupted.
func TestConfigUninstall(t *testing.T) {
	done := false
	for step := 1; !done; step++ {
		synctest.Test(t, func(t *testing.T) {
			c := newComputer(t)
			c.setConfig(newConfig)
			if _, err := c.install("good-2"); err != nil {
				t.Fatal(err)
			}
			c.writeFile(copyName, oldConfig, 0o600)
			c.steps = nil
			c.broken = func(n int) bool { return n >= step }
			c.manager().uninstall(t.Context())
			done = len(c.steps) < step
			c.broken = nil
			if _, err := c.manager().uninstall(t.Context()); err != nil {
				t.Errorf("after step %d: %v", step, err)
			}
			c.checkConfig(newConfig)
		})
		if t.Failed() {
			return
		}
	}
}

// TestConfigPath checks that nothing is copied or removed without a path.
func TestConfigPath(t *testing.T) {
	t.Chdir(t.TempDir())
	path := config.BackupPath("")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		manager := func() *manager {
			m := c.manager()
			m.Config = ""
			return m
		}
		for _, version := range []string{"good-1", "good-2", "silent-3"} {
			manager().install(t.Context(), c.download(version), version)
		}
		c.checkRuns("good-2")
		if _, err := manager().uninstall(t.Context()); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}
