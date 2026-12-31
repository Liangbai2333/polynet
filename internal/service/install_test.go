//go:build unix

package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Time in these tests is synctest's, so that waiting takes no time.

func TestInstall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		want := []string{
			"mkdir Library/PrivilegedHelperTools",
			"write Library/PrivilegedHelperTools/.polynet.new",
			"write Library/PrivilegedHelperTools/.polynet.plist.new",
			"launchctl bootout system/io.github.liangbai2333.polynet",
			"rename Library/PrivilegedHelperTools/.polynet.new Library/PrivilegedHelperTools/polynet",
			"rename Library/PrivilegedHelperTools/.polynet.plist.new Library/LaunchDaemons/io.github.liangbai2333.polynet.plist",
			"launchctl enable system/io.github.liangbai2333.polynet",
			"launchctl bootstrap system Library/LaunchDaemons/io.github.liangbai2333.polynet.plist",
			"mkdir usr/local/bin",
			"symlink usr/local/bin/polynet",
			"remove Library/PrivilegedHelperTools/.polynet.lock",
		}
		if !slices.Equal(c.steps, want) {
			t.Errorf("steps:\n%s\nwant:\n%s", strings.Join(c.steps, "\n"), strings.Join(want, "\n"))
		}
		if c.ignored != 3 {
			t.Errorf("signals ignored after step %d, want 3, before the daemon stops", c.ignored)
		}

		// Again: nothing happens to the daemon. A command that is gone comes
		// back.
		os.Remove(c.path(linkName))
		pid := c.daemon.pid
		res, err := c.install("good-1")
		if err != nil || !res.Unchanged || res.NoCommand != nil {
			t.Errorf("again: %+v, %v", res, err)
		}
		if want := []string{"symlink usr/local/bin/polynet", "remove Library/PrivilegedHelperTools/.polynet.lock"}; !slices.Equal(c.steps, want) {
			t.Errorf("steps when installed again: %q, want %q", c.steps, want)
		}
		c.checkRuns("good-1")
		c.checkList(listInstalled)
		if c.daemon.pid != pid {
			t.Error("installing the same version restarted the daemon")
		}

		// From the installed program, by the command.
		if res, err := c.installFrom(c.path(linkName), "good-1"); err != nil || !res.Unchanged {
			t.Errorf("from the installed program: %+v, %v", res, err)
		}
		// The same after 'polynet stop': the daemon starts, and nothing is
		// copied.
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		if res, err := c.installFrom(c.path(linkName), "good-1"); err != nil || res.Unchanged {
			t.Errorf("from the installed program when stopped: %+v, %v", res, err)
		}
		if want := []string{
			"launchctl bootout system/io.github.liangbai2333.polynet",
			"launchctl enable system/io.github.liangbai2333.polynet",
			"launchctl bootstrap system Library/LaunchDaemons/io.github.liangbai2333.polynet.plist",
			"remove Library/PrivilegedHelperTools/.polynet.lock",
		}; !slices.Equal(c.steps, want) {
			t.Errorf("steps from the installed program: %q, want %q", c.steps, want)
		}
		c.checkRuns("good-1")
		c.checkList(listInstalled)
	})
}

func TestUpgrade(t *testing.T) {
	// The daemon that is replaced takes a while to stop, up to the 20 seconds
	// after which launchd kills it.
	for _, old := range []string{"good-1", "stopping-1", "stuck-1"} {
		t.Run(old, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall(old)
				c.disabled = true // by hand; bootstrap would refuse
				c.mustInstall("good-2")
				want := []string{
					"write Library/PrivilegedHelperTools/.polynet.new",
					"launchctl bootout system/io.github.liangbai2333.polynet",
					"link Library/PrivilegedHelperTools/polynet Library/PrivilegedHelperTools/.polynet.old",
					"rename Library/PrivilegedHelperTools/.polynet.new Library/PrivilegedHelperTools/polynet",
					"launchctl enable system/io.github.liangbai2333.polynet",
					// Not "too early", and not twice.
					"launchctl bootstrap system Library/LaunchDaemons/io.github.liangbai2333.polynet.plist",
					"remove Library/PrivilegedHelperTools/.polynet.old",
					"remove Library/PrivilegedHelperTools/.polynet.lock",
				}
				if !slices.Equal(c.steps, want) {
					t.Errorf("steps:\n%s\nwant:\n%s", strings.Join(c.steps, "\n"), strings.Join(want, "\n"))
				}
			})
		})
	}
}

// TestInstallChanged checks that what is not as it was installed is replaced.
func TestInstallChanged(t *testing.T) {
	for name, change := range map[string]func(c *computer){
		"plist":      func(c *computer) { c.writeFile(plistName, "<plist/>", 0o644) },
		"plist mode": func(c *computer) { os.Chmod(c.path(plistName), 0o600) },
		"mode":       func(c *computer) { os.Chmod(c.path(programName), 0o775) },
		"no plist":   func(c *computer) { os.Remove(c.path(plistName)) },
		"no program": func(c *computer) { os.Remove(c.path(programName)) },
		"link instead of the program": func(c *computer) {
			os.Rename(c.path(programName), c.path("polynet-moved"))
			os.Symlink(c.path("polynet-moved"), c.path(programName))
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				change(c)
				c.mustInstall("good-1")
			})
		})
	}
}

func TestNewVersionFails(t *testing.T) {
	for version, reason := range map[string]string{
		"silent-2":   "it did not answer within 30s",
		"brief-2":    "it answered, but not for long",
		"gone-2":     "it answered, but not for long",
		"flapping-2": "it answered, but not for long",
		"wrong-2":    "version another answered instead",
	} {
		t.Run(version, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				start := time.Now()
				_, err := c.install(version)
				want := "version " + version + " did not start: " + reason +
					" ('sudo polynet logs' may show why). The version before, good-1, is running again"
				if err == nil || err.Error() != want {
					t.Errorf("error %q, want %q", err, want)
				}
				// 30 seconds, stopping twice, and 3 to see that it is back.
				if took := time.Since(start); took < 33*time.Second || took > 35*time.Second {
					t.Errorf("took %v", took)
				}
				c.checkRuns("good-1")
				c.checkList(listInstalled)

				// The next version can be installed.
				c.mustInstall("good-3")
			})
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				_, err := c.install(version)
				want := "version " + version + " did not start: " + reason +
					" ('sudo polynet logs' may show why). Nothing is installed now"
				if err == nil || err.Error() != want {
					t.Errorf("first installation: error %q, want %q", err, want)
				}
				c.checkList(listEmpty)
				if c.loaded || c.alive() {
					t.Error("the first installation left a service")
				}
			})
		})
	}
}

// TestGoingBackFails checks what is said and left if the old version cannot
// run either.
func TestGoingBackFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		// The old version works no more, for example because of its state.
		c.writeFile(programName, programText("silent-1"), 0o755)
		_, err := c.install("silent-2")
		if err == nil || !strings.HasSuffix(err.Error(), "The version before is installed again, but does not run either: it did not answer within 30s. The system keeps trying to start it") {
			t.Errorf("error %q", err)
		}
		if c.installed() != "silent-1" || !c.loaded {
			t.Errorf("version %q is installed, loaded %t; want the old one, loaded", c.installed(), c.loaded)
		}
		c.checkList(listInstalled)
	})
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		bootstraps := 0
		c.broken = func(step int) bool {
			if strings.HasPrefix(c.steps[step-1], "launchctl bootstrap") {
				bootstraps++
			}
			return bootstraps > 0 // from then on
		}
		_, err := c.install("good-2")
		if err == nil || !strings.Contains(err.Error(), "The version before could not be put back: broken by the test. Polynet is not running now; run 'sudo polynet install' again") {
			t.Errorf("error %q", err)
		}
		c.broken = nil
		c.mustInstall("good-2")
	})
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.broken = func(step int) bool { return strings.HasPrefix(c.steps[step-1], "launchctl bootstrap") }
		_, err := c.install("good-2")
		if err == nil || !strings.Contains(err.Error(), "The version before is installed again, but could not be started: broken by the test. Polynet is not running now; try 'sudo polynet start', or restart the computer") {
			t.Errorf("error %q", err)
		}
		if c.installed() != "good-1" {
			t.Errorf("version %q is installed", c.installed())
		}
		c.checkList(listInstalled)
	})
}

// TestSameVersionFails: with the same version, there is nothing to go back to.
func TestSameVersionFails(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.writeFile(programName, programText("silent-1"), 0o755)
		_, err := c.install("silent-1")
		want := "version silent-1 did not start: it did not answer within 30s ('sudo polynet logs' may show why). It was installed before, so there is no other version to go back to. The system keeps trying to start it"
		if err == nil || err.Error() != want {
			t.Errorf("error %q, want %q", err, want)
		}
		if !c.loaded {
			t.Error("the service is not loaded any more")
		}
		c.checkList(listInstalled)
	})
}

// TestInterrupted cuts an installation off before each of its steps, as the
// loss of power does or a kill, and installs again.
func TestInterrupted(t *testing.T) {
	for _, tt := range []struct {
		name       string
		old, new   string // old "" is a first installation
		otherPlist bool   // the old version has another plist
	}{
		{"first", "", "good-2", false},
		{"first fails", "", "silent-2", false},
		{"upgrade", "good-1", "good-2", true},
		{"upgrade fails", "good-1", "silent-2", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			done := false
			for step := 1; !done; step++ {
				for _, boot := range []bool{false, true} {
					// The user tries the same version again, or another.
					for _, next := range []string{"good-2", "good-3", "silent-3"} {
						synctest.Test(t, func(t *testing.T) {
							c := newComputer(t)
							if tt.old != "" {
								c.mustInstall(tt.old)
								if tt.otherPlist {
									c.writeFile(plistName, "<!-- old -->"+string(plistContent(c.path(programName))), 0o644)
								}
							}
							// No step after the cut does anything, whatever
							// the code still tries.
							c.broken = func(n int) bool { return n >= step }
							c.install(tt.new)
							cut := "after the last step"
							done = len(c.steps) < step
							if !done {
								cut = "before " + c.steps[step-1]
							}
							c.broken = nil
							if boot {
								c.reboot()
								time.Sleep(time.Second)
								// Except for a new version that does not run,
								// booting is enough.
								v := c.runs()
								unknown := tt.new == "silent-2" && c.installed() == tt.new
								if tt.old != "" && v != tt.old && v != tt.new && !unknown {
									t.Errorf("cut %s, then a boot: version %q runs", cut, v)
								}
							}
							_, err := c.install(next)
							switch {
							case next != "silent-3":
								if err != nil {
									t.Errorf("cut %s, boot %t: installing %s: %v", cut, boot, next, err)
								}
								c.checkRuns(next)
								c.checkList(listInstalled)
							case err == nil:
								t.Errorf("cut %s, boot %t: installing %s worked", cut, boot, next)
							case tt.old != "":
								// Some version that works is back.
								if v := c.runs(); v != tt.old && (v != tt.new || tt.new != "good-2") {
									t.Errorf("cut %s, boot %t: after %s failed, version %q runs: %v", cut, boot, next, v, err)
								}
							}
							if t.Failed() {
								t.Logf("cut %s, boot %t, next %s", cut, boot, next)
							}
						})
						if t.Failed() {
							return
						}
					}
				}
			}
		})
	}
}

// TestOneStepFails has each step of an upgrade fail, one at a time. Whatever
// it is, a working version runs afterwards.
func TestOneStepFails(t *testing.T) {
	for _, old := range []string{"", "good-1"} {
		done := false
		for step := 1; !done; step++ {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				if old != "" {
					c.mustInstall(old)
					c.writeFile(plistName, "<!-- old -->"+string(plistContent(c.path(programName))), 0o644)
				}
				c.broken = func(n int) bool { return n == step }
				res, err := c.install("good-2")
				c.broken = nil
				if done = len(c.steps) < step; done {
					return
				}
				failed := c.steps[step-1]
				switch {
				case err == nil:
					c.checkRuns("good-2")
					if strings.Contains(failed, "usr/local/bin") != (res.NoCommand != nil) {
						t.Errorf("%q failed: NoCommand is %v", failed, res.NoCommand)
					}
				case old != "":
					if c.runs() != old || c.installed() != old {
						t.Errorf("%q failed: version %q runs and %q is installed: %v", failed, c.runs(), c.installed(), err)
					}
				default:
					if c.loaded || c.alive() || strings.HasPrefix(failed, "remove") == (c.list() == listEmpty) {
						t.Errorf("%q failed: loaded %t, files:\n%s%v", failed, c.loaded, c.list(), err)
					}
				}
			})
		}
	}
}

// TestRefused checks everything that has to be right before the daemon is
// touched.
func TestRefused(t *testing.T) {
	const good = "good-2"
	for _, tt := range []struct {
		name    string
		prepare func(c *computer) (path string)
		want    string
	}{
		{"program directory writable for the group", func(c *computer) string {
			os.Chmod(c.path(programDir), 0o775)
			return c.download(good)
		}, "PrivilegedHelperTools must be writable only for root"},
		{"program directory writable for all", func(c *computer) string {
			os.Chmod(c.path(programDir), 0o757|os.ModeSticky)
			return c.download(good)
		}, "PrivilegedHelperTools must be writable only for root"},
		{"program directory is a link", func(c *computer) string {
			os.Rename(c.path(programDir), c.path("Library/elsewhere"))
			os.Symlink(c.path("Library/elsewhere"), c.path(programDir))
			return c.download(good)
		}, "PrivilegedHelperTools must be a directory"},
		{"directory above writable for all", func(c *computer) string {
			os.Chmod(c.path("Library"), 0o777)
			return c.download(good)
		}, "Library must be writable only for root"},
		{"plist directory writable for the group", func(c *computer) string {
			os.Chmod(c.path(plistDir), 0o775)
			return c.download(good)
		}, "LaunchDaemons must be writable only for root"},
		{"no plist directory", func(c *computer) string {
			os.Rename(c.path(plistDir), c.path("Library/elsewhere"))
			return c.download(good)
		}, "no such file or directory"},
		{"does not run", func(c *computer) string {
			return c.writeFile("polynet-x", "\x00\x01 not a program", 0o755)
		}, "polynet-x cannot be installed: it does not run: "},
		{"missing", func(c *computer) string { return c.path("polynet-x") }, "no such file or directory"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				path := tt.prepare(c)
				before := c.list()
				c.steps = nil
				m := c.manager()
				m.try = try
				_, err := m.install(t.Context(), path, good)
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("error %v, want %q", err, tt.want)
				}
				for _, step := range c.steps {
					if strings.HasPrefix(step, "launchctl") {
						t.Errorf("step %q", step)
					}
				}
				c.checkList(before)
				if c.runs() != "good-1" {
					t.Errorf("version %q runs", c.runs())
				}
			})
		})
	}
}

func TestTry(t *testing.T) {
	c := newComputer(t)
	for _, tt := range []struct{ program, want string }{
		{"echo Client: v2; echo Daemon: v1", ""},
		// It could not talk to the daemon, but it runs.
		{"echo Client: v2; echo denied >&2; exit 1", ""},
		{"echo Client: v3; echo Daemon: v2", `it is not version v2, but says "Client: v3"; if it was just updated, try again`},
		{"echo Client: v22", `it is not version v2, but says "Client: v22"`},
		{"echo broken >&2; exit 3", "it does not run: exit status 3: broken"},
		{"kill -9 $$", "it does not run: signal: killed"},
		{"[ $# = 1 ] && [ $1 = version ] && [ $(pwd) = / ] && [ -z $HOME ] && echo Client: v2", ""},
	} {
		path := c.writeFile("polynet-x", "#!/bin/sh\n"+tt.program+"\n", 0o755)
		err := try(t.Context(), path, "v2")
		if (tt.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error %v, want %q", tt.program, err, tt.want)
		}
	}
}

func TestDirectoryOwner(t *testing.T) {
	c := newComputer(t)
	m := c.manager()
	m.uid++ // root is someone else
	if err := m.checkDir(c.path(plistDir)); err == nil || !strings.Contains(err.Error(), "LaunchDaemons must belong to root") {
		t.Errorf("error %v", err)
	}
	if _, err := m.install(t.Context(), c.download("good-1"), "good-1"); err == nil {
		t.Error("installed into a directory of another user")
	}
	c.checkList(listEmpty)
}

func TestOtherDaemon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.other = "good-1"
		if _, err := c.install("good-1"); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("first installation: %v", err)
		}
		c.checkList(listEmpty)

		c.other = ""
		c.mustInstall("good-1")
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		c.other = "good-1"
		if _, err := c.install("good-1"); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("installed: %v", err)
		}
		if _, err := c.manager().start(t.Context()); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("start: %v", err)
		}
	})
}

// TestCommand checks that only the link that is ours is created and removed.
func TestCommand(t *testing.T) {
	for name, tt := range map[string]struct {
		prepare func(c *computer)
		left    string // in usr/local, after installing and removing
	}{
		"file": {func(c *computer) {
			c.mkdir("usr/local/bin", 0o755)
			c.writeFile(linkName, "mine", 0o755)
		}, "-rwxr-xr-x usr/local/bin/polynet\n"},
		"other link": {func(c *computer) {
			c.mkdir("usr/local/bin", 0o755)
			os.Symlink("/elsewhere/polynet", c.path(linkName))
		}, "link usr/local/bin/polynet -> /elsewhere/polynet\n"},
		"not a directory": {func(c *computer) {
			c.writeFile("usr/local/bin", "mine", 0o644)
		}, "-rw-r--r-- usr/local/bin\n"},
		"directory above writable for all": {func(c *computer) {
			os.Chmod(c.path("usr/local"), 0o777)
		}, "drwxrwxrwx usr/local\n"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				tt.prepare(c)
				res, err := c.install("good-1")
				if err != nil || res.NoCommand == nil {
					t.Fatalf("%+v, %v", res, err)
				}
				c.checkRuns("good-1")
				if _, err := c.manager().uninstall(t.Context()); err != nil {
					t.Fatal(err)
				}
				if got := c.list(); !strings.HasSuffix(got, tt.left) {
					t.Errorf("files:\n%s\nwant at the end:\n%s", got, tt.left)
				}
			})
		})
	}
}

// TestHomebrew installs a program that has a command from Homebrew.
func TestHomebrew(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		brew := func(version string) string {
			t.Helper()
			for _, dir := range []string{"brew", "brew/bin", "brew/Cellar", "brew/Cellar/" + version} {
				if !exists(c.path(dir)) {
					c.mkdir(dir, 0o755)
				}
			}
			c.writeFile("brew/Cellar/"+version+"/polynet", programText(version), 0o755)
			command := c.path("brew/bin/polynet")
			os.Remove(command)
			if err := os.Symlink("../Cellar/"+version+"/polynet", command); err != nil {
				t.Fatal(err)
			}
			return command
		}
		check := func(version string, command bool) {
			t.Helper()
			if got := c.runs(); got != version {
				t.Errorf("version %q runs, want %q", got, version)
			}
			if got := exists(c.path(linkName)); got != command {
				t.Errorf("version %s: %s is there: %t, want %t", version, linkName, got, command)
			}
		}
		for range 2 { // the second time, nothing changes
			if res, err := c.installFrom(brew("good-1"), "good-1"); err != nil || res.NoCommand != nil {
				t.Fatalf("%+v, %v", res, err)
			}
			check("good-1", false)
		}
		// The command from another way to install is one too many.
		if res, err := c.install("good-2"); err != nil || res.NoCommand != nil {
			t.Fatalf("%+v, %v", res, err)
		}
		check("good-2", true)
		if res, err := c.installFrom(brew("good-3"), "good-3"); err != nil || res.NoCommand != nil {
			t.Fatalf("%+v, %v", res, err)
		}
		check("good-3", false)
	})
}

// TestReceivedCommand updates a service without touching the command, whether there
// is one or not, or something else in its place.
func TestReceivedCommand(t *testing.T) {
	for name, prepare := range map[string]func(c *computer){
		"none":  func(c *computer) { os.Remove(c.path(linkName)) },
		"ours":  func(*computer) {},
		"other": func(c *computer) { os.Remove(c.path(linkName)); c.writeFile(linkName, "mine", 0o755) },
		"other directory": func(c *computer) {
			os.RemoveAll(c.path("usr/local/bin"))
			c.writeFile("usr/local/bin", "mine", 0o644)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				prepare(c)
				before := c.list()
				// The second time, nothing changes.
				for _, unchanged := range []bool{false, true} {
					// Homebrew's path does not count either.
					c.mkdirAll("brew/Cellar/2")
					path := c.writeFile("brew/Cellar/2/polynet", programText("good-2"), 0o755)
					m := c.manager()
					m.Received = true
					res, err := m.install(t.Context(), path, "good-2")
					if err != nil || res.NoCommand != nil || res.Unchanged != unchanged {
						t.Errorf("%+v, %v; want unchanged %t", res, err, unchanged)
					}
					c.checkRuns("good-2")
					os.RemoveAll(c.path("brew"))
					c.checkList(before)
				}
			})
		})
	}
}

// TestCommandDirectory has directories for the command that other users can
// write to.
func TestCommandDirectory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		// Like Homebrew on an Intel Mac.
		c.mkdir("usr/local/bin", 0o777)
		if res, err := c.install("good-1"); err != nil || res.NoCommand != nil {
			t.Errorf("%+v, %v", res, err)
		}
		if !c.manager().linked() {
			t.Error("no command")
		}

		// Now the directory itself could be replaced at any time.
		os.Chmod(c.path("usr/local"), 0o777)
		c.steps = nil
		_, err := c.manager().uninstall(t.Context())
		if err == nil || !strings.HasPrefix(err.Error(), "everything is removed except "+c.path(linkName)+": "+c.path("usr/local")+" must be writable only for root") {
			t.Errorf("uninstall: %v", err)
		}
		if !c.manager().linked() || exists(c.path(programName)) || exists(c.path(plistName)) {
			t.Errorf("files:\n%s", c.list())
		}
		os.Chmod(c.path("usr/local"), 0o755)
		if found, err := c.manager().uninstall(t.Context()); !found || err != nil || exists(c.path(linkName)) {
			t.Errorf("uninstall again: %t, %v; files:\n%s", found, err, c.list())
		}
	})
}

func TestUninstall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		if found, err := c.manager().uninstall(t.Context()); found || err != nil {
			t.Errorf("not installed: %t, %v", found, err)
		}
		c.checkList(listEmpty)

		c.mustInstall("stopping-1")
		c.steps, c.ignored = nil, -1
		if found, err := c.manager().uninstall(t.Context()); !found || err != nil {
			t.Errorf("%t, %v", found, err)
		}
		want := []string{
			"launchctl bootout system/io.github.liangbai2333.polynet",
			"remove Library/LaunchDaemons/io.github.liangbai2333.polynet.plist",
			"remove Library/PrivilegedHelperTools/polynet",
			"remove usr/local/bin/polynet",
			"remove Library/PrivilegedHelperTools/.polynet.lock",
		}
		if !slices.Equal(c.steps, want) || c.ignored != 0 {
			t.Errorf("steps %q, want %q; signals ignored after %d", c.steps, want, c.ignored)
		}
		if c.alive() {
			t.Error("the daemon is still there")
		}
		c.checkList(listUninstalled)
	})
}

// TestUninstallInterrupted cuts removing Polynet off before each step, and
// then removes it.
func TestUninstallInterrupted(t *testing.T) {
	done := false
	for step := 1; !done; step++ {
		synctest.Test(t, func(t *testing.T) {
			c := newComputer(t)
			c.mustInstall("good-1")
			// What an interrupted installation leaves goes too.
			for _, name := range []string{".polynet.new", ".polynet.old", ".polynet.plist.new", ".polynet.plist.old"} {
				c.writeFile(filepath.Join(programDir, name), "", 0o644)
			}
			c.steps = nil
			c.broken = func(n int) bool { return n >= step }
			_, err := c.manager().uninstall(t.Context())
			done = len(c.steps) < step
			// The last step removes the lock, which nobody waits for.
			if (err == nil) != (len(c.steps) <= step) && !strings.HasSuffix(c.steps[step-1], lockName) {
				t.Errorf("step %d: %v", step, err)
			}
			c.broken = nil
			if _, err := c.manager().uninstall(t.Context()); err != nil {
				t.Errorf("after step %d: %v", step, err)
			}
			c.checkList(listUninstalled)
			if c.loaded || c.alive() {
				t.Errorf("after step %d, the service is still there", step)
			}
			// And it can be installed after that.
			c.mustInstall("good-2")
		})
	}
}

func TestStartStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		if _, err := c.manager().start(t.Context()); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("start: %v", err)
		}
		if _, err := c.manager().stop(t.Context()); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("stop: %v", err)
		}
		c.mustInstall("stopping-1")

		check := func(what string, f func(context.Context) (bool, error), already, runs bool) {
			t.Helper()
			got, err := f(t.Context())
			if err != nil || got != already {
				t.Errorf("%s: already %t, %v; want %t", what, got, err, already)
			}
			if c.alive() != runs || c.loaded != runs {
				t.Errorf("%s: running %t, loaded %t; want %t", what, c.alive(), c.loaded, runs)
			}
			c.checkList(listInstalled)
		}
		check("start when running", c.manager().start, true, true)
		check("stop", c.manager().stop, false, false)
		check("stop again", c.manager().stop, true, false)
		c.disabled = true
		check("start", c.manager().start, false, true)
		check("stop", c.manager().stop, false, false)
		c.reboot()
		check("start after a boot", c.manager().start, true, true)

		// A daemon that is still stopping, because stop was interrupted.
		c.steps = nil
		c.launchctl(t.Context(), "bootout", "system/"+label)
		check("start while stopping", c.manager().start, false, true)
		want := []string{
			"launchctl bootout system/" + label, // the one above
			"launchctl enable system/" + label,
			"launchctl bootstrap system " + plistName,
			"remove " + programDir + "/" + lockName,
		}
		if !slices.Equal(c.steps, want) {
			t.Errorf("steps %q, want %q", c.steps, want)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.writeFile(programName, programText("silent-1"), 0o755)
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, err := c.manager().start(t.Context())
		if took := time.Since(start); err == nil || took != startTimeout ||
			!strings.HasPrefix(err.Error(), "the daemon did not start: it did not answer within 30s") {
			t.Errorf("start: %v after %v", err, took)
		}
	})
}

// TestStuck has a daemon that cannot even be killed.
func TestStuck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.launchctl(t.Context(), "bootout", "system/"+label)
		c.daemon.ends = time.Now().Add(time.Hour)
		_, err := c.install("good-2")
		if want := "the running version could not be stopped, so it was not replaced: the daemon, process 1, is still there after 30s. If Polynet does not run now, try 'sudo polynet start', or restart the computer"; err == nil || err.Error() != want {
			t.Errorf("error %q, want %q", err, want)
		}
		if c.installed() != "good-1" {
			t.Errorf("version %q is installed", c.installed())
		}
		c.checkList(listInstalled)
		if _, err := c.manager().uninstall(t.Context()); err == nil {
			t.Error("removed a service whose daemon runs")
		}
		c.checkList(listInstalled)
	})
}

// TestLaunchdNeedsAMoment has launchd refuse the service a little longer than
// the last daemon runs.
func TestLaunchdNeedsAMoment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		m := c.manager()
		refusals := 0
		m.launchctl = func(ctx context.Context, args ...string) (int, string, error) {
			if args[0] == "bootstrap" && refusals < 5 {
				refusals++
				return exitIO, "Bootstrap failed: 5: Input/output error", nil
			}
			return c.launchctl(ctx, args...)
		}
		if _, err := m.install(t.Context(), c.download("good-2"), "good-2"); err != nil {
			t.Error(err)
		}
		c.checkRuns("good-2")

		// It does not try forever, and says what launchd says.
		refusals = -1000
		_, err := m.install(t.Context(), c.download("good-3"), "good-3")
		if err == nil || !strings.Contains(err.Error(), "launchctl bootstrap failed with exit code 5: Bootstrap failed: 5: Input/output error") {
			t.Errorf("error %v", err)
		}
	})
}

func TestLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		unlock, err := c.manager().lock()
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		before := c.list()
		if _, err := c.install("good-2"); err == nil || !strings.Contains(err.Error(), "another command is") {
			t.Errorf("install: %v", err)
		}
		for name, f := range map[string]func(context.Context) (bool, error){
			"uninstall": c.manager().uninstall, "start": c.manager().start, "stop": c.manager().stop,
		} {
			if _, err := f(t.Context()); err == nil || !strings.Contains(err.Error(), "another command is") {
				t.Errorf("%s: %v", name, err)
			}
		}
		c.checkList(before)
		c.checkRuns("good-1")
	})
}

// TestLockExclusive has several commands at a time create, lock and remove the
// file.
func TestLockExclusive(t *testing.T) {
	c := newComputer(t)
	c.mkdir(programDir, 0o755)
	m := c.manager()
	m.before = func(string) error { return nil }
	var holders, locked atomic.Int32
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			for range 2000 {
				unlock, err := m.lock()
				if err != nil {
					continue
				}
				locked.Add(1)
				if n := holders.Add(1); n != 1 {
					t.Errorf("%d commands have the lock", n)
				}
				runtime.Gosched()
				holders.Add(-1)
				unlock()
			}
		})
	}
	all.Wait()
	if locked.Load() == 0 {
		t.Error("nobody got the lock")
	}
	c.checkList(strings.Replace(listEmpty, "drwxr-xr-x usr\n", "drwxr-xr-x Library/PrivilegedHelperTools\ndrwxr-xr-x usr\n", 1))
}

// TestCancelled checks that Ctrl-C has an effect until the daemon stops.
func TestCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		ctx, cancel := context.WithCancel(t.Context())
		m := c.manager()
		m.ignoreSignals = cancel // at the last moment
		if _, err := m.install(ctx, c.download("good-2"), "good-2"); !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
		c.checkRuns("good-1")
		c.checkList(listInstalled)

		// But not after that.
		ctx, cancel = context.WithCancel(t.Context())
		m = c.manager()
		launchctl := m.launchctl
		m.launchctl = func(ctx context.Context, args ...string) (int, string, error) {
			cancel()
			return launchctl(ctx, args...)
		}
		if _, err := m.install(ctx, c.download("good-2"), "good-2"); err != nil {
			t.Error(err)
		}
		c.checkRuns("good-2")
	})
}

func TestProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.install("silent-2")
		want := []string{
			"Checking version silent-2.",
			"Stopping the daemon. This can take 20 seconds.",
			"Starting version silent-2.",
			"That did not work. Going back to the version before.",
		}
		if !slices.Equal(c.progress, want) {
			t.Errorf("progress %q, want %q", c.progress, want)
		}
	})
}

// TestPlist checks the settings of ADR-035.
func TestPlist(t *testing.T) {
	plist := string(plistContent("/x/polynet"))
	for key, value := range map[string]string{
		"Label":            "<string>io.github.liangbai2333.polynet</string>",
		"ProgramArguments": "<array>\n\t\t<string>/x/polynet</string>\n\t\t<string>daemon</string>\n\t</array>",
		"KeepAlive":        "<true/>",
		"ExitTimeOut":      "<integer>20</integer>",
		"ProcessType":      "<string>Interactive</string>",
	} {
		if want := fmt.Sprintf("\t<key>%s</key>\n\t%s\n", key, value); !strings.Contains(plist, want) {
			t.Errorf("the plist has no %s:\n%s", key, plist)
		}
	}
}
