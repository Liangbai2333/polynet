package service

import (
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/liangbai2333/polynet/internal/files/filestest"
)

// The steps are the same as on macOS, whose tests have more of the cases that do
// not depend on the system. These have what Windows does with each step, and cut
// off and fail each of them too.
//
// Time in these tests is synctest's, so that waiting takes no time.

func checkSteps(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("steps:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestInstall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		checkSteps(t, c.steps,
			`mkdir Program Files\Polynet`,
			`write Program Files\Polynet\.polynet.new.exe`,
			`write Program Files\Polynet\.wintun.dll.new`,
			`rename Program Files\Polynet\.polynet.new.exe Program Files\Polynet\polynet.exe`,
			`rename Program Files\Polynet\.wintun.dll.new Program Files\Polynet\wintun.dll`,
			"set the service up",
			"start the service",
			"change PATH",
			"add the firewall's rule",
		)
		if c.ignored != 3 {
			t.Errorf("signals ignored after step %d, want 3, before anything is in place", c.ignored)
		}
		if c.announced != 1 {
			t.Errorf("PATH was announced %d times", c.announced)
		}

		// Again: nothing happens to the daemon, but what is missing comes back.
		if err := c.manager().path.set(t, otherPath); err != nil {
			t.Fatal(err)
		}
		c.allowed, c.blocked = false, true
		pid := c.daemon.pid
		if res, err := c.install("good-1"); err != nil || res != (Installed{Unchanged: true}) {
			t.Errorf("again: %+v, %v", res, err)
		}
		checkSteps(t, c.steps, "change PATH", "add the firewall's rule")
		c.checkRuns("good-1")
		c.checkList(listInstalled...)
		if c.daemon.pid != pid {
			t.Error("installing the same version restarted the daemon")
		}
	})
}

func TestUpgrade(t *testing.T) {
	for _, old := range []string{"good-1", "stopping-1", "stuck-1", "slow-1", "exits-1", "crashing-1"} {
		t.Run(old, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				c.writeFile(programPath, programText(old))
				c.end(c.daemon.pid)
				if old != "stuck-1" {
					time.Sleep(3500 * time.Millisecond) // in the middle of whatever it does
				} else {
					time.Sleep(time.Second)
				}
				c.steps = nil
				if _, err := c.manager().install(t.Context(), c.download("good-2"), "good-2"); err != nil {
					t.Fatal(err)
				}
				want := []string{
					`write Program Files\Polynet\.polynet.new.exe`,
					"stop the service",
					`link Program Files\Polynet\polynet.exe Program Files\Polynet\.polynet.old.exe`,
					`rename Program Files\Polynet\.polynet.new.exe Program Files\Polynet\polynet.exe`,
					"set the service up",
					"start the service",
					`remove Program Files\Polynet\.polynet.old.exe`,
					"add the firewall's rule",
				}
				if old == "stuck-1" {
					want = slices.Insert(want, 2, "kill the daemon")
				}
				checkSteps(t, c.steps, want...)
				c.checkRuns("good-2")
				c.checkList(listInstalled...)
				time.Sleep(time.Minute) // nothing that was due does any harm
				c.checkRuns("good-2")
			})
		})
	}
}

// TestInstallChanged checks that what is not as it was installed is replaced.
func TestInstallChanged(t *testing.T) {
	for name, change := range map[string]func(c *computer){
		"library":         func(c *computer) { c.writeFile(dllPath, "old") },
		"no library":      func(c *computer) { os.Remove(c.at(dllPath)) },
		"no program":      func(c *computer) { os.Remove(c.at(programPath)) },
		"started by hand": func(c *computer) { c.service.start = mgr.StartManual },
		"turned off":      func(c *computer) { c.service.start = mgr.StartDisabled },
		"another program": func(c *computer) { c.service.command = `C:\x.exe` },
		"another account": func(c *computer) { c.service.account = `.\alice` },
		"no restarts":     func(c *computer) { c.service.restarts = nil },
		"too early":       func(c *computer) { c.service.needs = nil },
		"open to all":     func(c *computer) { c.service.access = "D:(A;;0xf01ff;;;WD)" },
		"no service":      func(c *computer) { c.daemon, c.service = nil, nil },
		"marked":          func(c *computer) { c.stopped = true; c.daemon = nil },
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
		"exits-2":    "it did not answer within 30s",
		"crashing-2": "it answered, but not for long",
		"wrong-2":    "version another answered instead",
	} {
		t.Run(version, func(t *testing.T) {
			start := "version " + version + " did not start: " + reason + " ('polynet logs' in a terminal opened as administrator may show why). "
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				_, err := c.install(version)
				if want := start + "The version before, good-1, is running again"; err == nil || err.Error() != want {
					t.Errorf("error %q, want %q", err, want)
				}
				c.checkRuns("good-1")
				c.checkList(listInstalled...)
				time.Sleep(time.Minute)
				c.checkRuns("good-1")
				c.mustInstall("good-3")
			})
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				_, err := c.install(version)
				if want := start + "Nothing is installed now"; err == nil || err.Error() != want {
					t.Errorf("first installation: error %q, want %q", err, want)
				}
				time.Sleep(time.Minute)
				c.checkNothing()
			})
		})
	}
}

// TestOldSettings goes back to a version that Windows ran in another way.
func TestOldSettings(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.service.title, c.service.start = "Polynet of old", mgr.StartDisabled
		if _, err := c.install("silent-2"); err == nil || !strings.HasSuffix(err.Error(), "good-1, is running again") {
			t.Errorf("error %v", err)
		}
		if c.service.title != "Polynet of old" || c.service.start != mgr.StartAutomatic {
			t.Errorf("the service is %+v", c.service)
		}
	})
}

// TestInterrupted cuts an installation off before each of its steps, as the loss of
// power does or a kill, and installs again.
func TestInterrupted(t *testing.T) {
	for _, tt := range []struct{ name, old, new string }{ // old "" is a first installation
		{"first", "", "good-2"},
		{"first fails", "", "silent-2"},
		{"upgrade", "good-1", "good-2"},
		{"upgrade fails", "good-1", "silent-2"},
		{"upgrade of one that does not stop", "stuck-1", "good-2"},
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
								c.writeFile(dllPath, "old")
								c.service.title = "Polynet of old"
							}
							// No step after the cut does anything, whatever the
							// code still tries.
							c.broken = func(n int) bool { return n >= step }
							c.install(tt.new)
							cut := "after the last step"
							if done = len(c.steps) < step; !done {
								cut = "before " + c.steps[step-1]
							}
							c.broken = nil
							if boot {
								c.reboot()
								time.Sleep(time.Second)
								// Except for a new version that does not run, booting
								// is enough.
								v := c.runs()
								if unknown := tt.new == "silent-2" && c.installed() == tt.new; tt.old != "" && v != tt.old && v != tt.new && !unknown {
									t.Errorf("cut %s, then a boot: version %q runs", cut, v)
								}
							}
							_, err := c.install(next)
							switch {
							case next != "silent-3":
								if err != nil {
									t.Errorf("installing %s: %v", next, err)
								}
								c.checkRuns(next)
								c.checkList(listInstalled...)
							case err == nil:
								t.Errorf("installing %s worked", next)
							case tt.old != "":
								// Some version that works is back.
								if v := c.runs(); v != tt.old && (v != tt.new || tt.new != "good-2") {
									t.Errorf("after %s failed, version %q runs: %v", next, v, err)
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

// TestOneStepFails has each step of an installation fail, one at a time. Whatever
// it is, a working version runs afterwards.
func TestOneStepFails(t *testing.T) {
	for _, old := range []string{"", "good-1"} {
		done := false
		for step := 1; !done; step++ {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				if old != "" {
					c.mustInstall(old)
					c.writeFile(dllPath, "old")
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
					if (failed == "change PATH") != (res.NoCommand != nil) || (failed == "add the firewall's rule") != (res.NoFirewall != nil) {
						t.Errorf("%q failed: %+v", failed, res)
					}
				case old != "":
					if c.runs() != old || c.installed() != old {
						t.Errorf("%q failed: version %q runs and %q is installed: %v", failed, c.runs(), c.installed(), err)
					}
				default:
					if c.alive() || c.service != nil || len(c.list()) > 0 {
						t.Errorf("%q failed: there is %q: %v", failed, c.list(), err)
					}
				}
			})
		}
	}
}

// TestRefused has folders and files that others could change, which is found out
// before anything happens.
func TestRefused(t *testing.T) {
	const everybody = "D:P(A;OICI;FA;;;WD)"
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	mine := "(A;OICI;FA;;;" + user.User.Sid.String() + ")"
	for _, tt := range []struct {
		name    string
		prepare func(t *testing.T, c *computer)
		want    string
	}{
		{"folder open to all", func(t *testing.T, c *computer) { filestest.Describe(t, c.at(programDir), everybody) },
			`others than administrators can change .*\Program Files\Polynet.`},
		{"others can add files", func(t *testing.T, c *computer) {
			filestest.Describe(t, c.at(programDir), "D:P"+mine+"(A;;0x1200ab;;;BU)")
		}, `others than administrators can change .*\Program Files\Polynet.`},
		{"others can change new files", func(t *testing.T, c *computer) {
			filestest.Describe(t, c.at(programDir), "D:P"+mine+"(A;OICIIO;GW;;;BU)(A;;0x1200a9;;;BU)")
		}, `others than administrators can change .*\Program Files\Polynet.`},
		{"program open to all", func(t *testing.T, c *computer) { filestest.Describe(t, c.at(programPath), everybody) },
			`others than administrators can change .*\polynet.exe.`},
		{"library of somebody else", func(t *testing.T, c *computer) {
			filestest.Describe(t, c.writeFile(programDir+`\version.dll`, "x"), everybody)
		}, `others than administrators can change .*\version.dll.`},
		{"folder above", func(t *testing.T, c *computer) {
			filestest.Describe(t, c.at("Program Files"), "D:P"+mine+"(A;;0x1200e9;;;BU)") // to delete what is in it
		}, `others than administrators can change .*\Program Files.`},
		{"folder is a junction", func(t *testing.T, c *computer) {
			if err := os.Rename(c.at(programDir), c.at("elsewhere")); err != nil {
				t.Fatal(err)
			}
			filestest.Link(t, c.at("elsewhere"), c.at(programDir))
		}, `\Program Files\Polynet is a link to something else.`},
		{"program is a folder", func(t *testing.T, c *computer) {
			os.Remove(c.at(programPath))
			c.mkdir(programPath)
		}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				tt.prepare(t, c)
				_, err := c.install("good-2")
				for _, part := range strings.Split(tt.want, ".*") {
					if err == nil || !strings.Contains(err.Error(), part) {
						t.Errorf("error %v, want %q", err, tt.want)
					}
				}
				checkSteps(t, c.steps)
				if c.runs() != "good-1" {
					t.Errorf("version %q runs", c.runs())
				}
			})
		})
	}
	// What others may do in the folders above, like in the root of the disk.
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		filestest.Describe(t, c.dir, "D:P"+mine+"(A;OICI;0x1200a9;;;BU)(A;;0x4;;;AU)(A;OICIIO;SDGWGR;;;AU)")
		c.mustInstall("good-1")
	})
}

// TestAccess checks what new files allow.
func TestAccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		for _, path := range []string{programDir, programPath, dllPath} {
			got := filestest.Descriptor(t, c.at(path))
			list := got[strings.Index(got, "D:"):]
			if !strings.HasPrefix(list, "D:P(A;") || strings.Count(list, "(") != 2 || !strings.HasSuffix(list, ";0x1200a9;;;BU)") {
				t.Errorf("%s: %s, want everything for one and reading for BU", path, got)
			}
		}
	})
}

func TestOtherDaemon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.other = "good-1"
		if _, err := c.install("good-1"); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("first installation: %v", err)
		}
		c.checkList()

		c.other = ""
		c.mustInstall("good-1")
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		c.other, c.dns, c.inbound = "good-1", true, true
		if _, err := c.install("good-1"); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("installed: %v", err)
		}
		if _, err := c.manager().start(t.Context()); !errors.Is(err, ErrOtherDaemon) {
			t.Errorf("start: %v", err)
		}
		// What it has set up stays.
		if _, err := c.manager().uninstall(t.Context()); err != nil {
			t.Error(err)
		}
		if !c.dns || !c.inbound {
			t.Error("removing the service cut the other daemon off")
		}
		c.checkList()
	})
}

func TestUninstall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		if found, err := c.manager().uninstall(t.Context()); found || err != nil {
			t.Errorf("not installed: %t, %v", found, err)
		}
		c.checkNothing()

		c.mustInstall("stopping-1")
		c.steps, c.ignored, c.announced = nil, -1, 0
		if found, err := c.manager().uninstall(t.Context()); !found || err != nil {
			t.Errorf("%t, %v", found, err)
		}
		checkSteps(t, c.steps,
			"stop the service",
			"clean the system up",
			"remove the firewall's rule",
			"change PATH",
			"delete the service",
			`remove Program Files\Polynet\polynet.exe`,
			`remove Program Files\Polynet\wintun.dll`,
			`remove Program Files\Polynet`,
		)
		if c.ignored != 0 || c.announced != 1 {
			t.Errorf("signals ignored after %d, PATH announced %d times", c.ignored, c.announced)
		}
		c.checkNothing()

		// Whatever the daemon was doing, and with things that are not ours.
		for _, old := range []string{"stuck-1", "exits-1", "crashing-1", "slow-1"} {
			c.mustInstall("good-0")
			c.writeFile(programPath, programText(old))
			c.end(c.daemon.pid)
			time.Sleep(1500 * time.Millisecond)
			c.writeFile(programDir+`\notes.txt`, "mine")
			if found, err := c.manager().uninstall(t.Context()); !found || err != nil {
				t.Errorf("%s: %t, %v", old, found, err)
			}
			time.Sleep(time.Minute)
			c.checkList("Polynet", `Polynet\notes.txt`)
			os.RemoveAll(c.at(programDir))
			c.checkNothing()
		}
	})
}

// TestUninstallInterrupted cuts removing Polynet off before each step, and has each
// step fail, and then removes it.
func TestUninstallInterrupted(t *testing.T) {
	for _, once := range []bool{false, true} {
		done := false
		for step := 1; !done; step++ {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				// What an interrupted installation leaves goes too.
				for _, name := range []string{".polynet.new.exe", ".polynet.old.exe", ".wintun.dll.new", ".wintun.dll.old", oldPrefix + "1"} {
					c.writeFile(programDir+`\`+name, "")
				}
				c.steps = nil
				c.broken = func(n int) bool { return n == step || !once && n > step }
				_, err := c.manager().uninstall(t.Context())
				failed := ""
				if done = len(c.steps) < step; !done {
					failed = c.steps[step-1]
				}
				if (err == nil) != (done || failed == "remove "+programDir) { // which nobody waits for
					t.Errorf("%q failed: %v", failed, err)
				}
				// It goes on after an error, except if the daemon still runs.
				if there := c.service != nil; once && failed != "stop the service" && there != (failed == "delete the service") {
					t.Errorf("%q failed: the service is there: %t", failed, there)
				}
				c.broken = nil
				if _, err := c.manager().uninstall(t.Context()); err != nil {
					t.Errorf("after step %d: %v", step, err)
				}
				if !done && c.steps[step-1] == "remove "+programDir {
					os.Remove(c.at(programDir)) // it is empty, and does no harm
				}
				c.checkNothing()
				c.mustInstall("good-2")
			})
		}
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
			time.Sleep(time.Minute) // it stays like that
			if c.alive() != runs || c.stopped == runs || c.dns || c.inbound {
				t.Errorf("%s: running %t, marked %t, DNS settings %t; want running %t", what, c.alive(), c.stopped, c.dns, runs)
			}
			c.checkList(listInstalled...)
		}
		check("start when running", c.manager().start, true, true)
		check("stop", c.manager().stop, false, false)
		check("stop again", c.manager().stop, true, false)
		c.service.start = mgr.StartDisabled // by hand
		check("start", c.manager().start, false, true)
		check("stop", c.manager().stop, false, false)
		c.reboot()
		check("start after a boot", c.manager().start, true, true)

		// A daemon that is still stopping, because stop was interrupted.
		c.markStopped(true)
		c.stop()
		c.steps = nil
		check("start while stopping", c.manager().start, false, true)
		checkSteps(t, c.steps, "set the service up", "start the service")

		// One that has to be killed, one that ends by itself all the time, and one
		// that is starting.
		for _, version := range []string{"stuck-1", "exits-1", "crashing-1", "slow-1"} {
			c.writeFile(programPath, programText(version))
			c.end(c.daemon.pid)
			time.Sleep(8 * time.Second)
			check("stop "+version, c.manager().stop, false, false)
			c.writeFile(programPath, programText("good-1"))
			check("start instead of "+version, c.manager().start, false, true)
		}
	})
	// Windows waits before it starts the daemon again, and the user does not.
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.writeFile(programPath, programText("exits-1"))
		c.end(c.daemon.pid)
		time.Sleep(8 * time.Second)
		c.alive()
		c.writeFile(programPath, programText("good-1"))
		start := time.Now()
		if already, err := c.manager().start(t.Context()); already || err != nil || time.Since(start) > time.Second {
			t.Errorf("%t, %v after %v", already, err, time.Since(start))
		}
		c.writeFile(programPath, programText("silent-1"))
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		start = time.Now()
		_, err := c.manager().start(t.Context())
		if took := time.Since(start); err == nil || took != startTimeout || kinds(err) != "start : it did not answer within 30s" {
			t.Errorf("start: %v after %v", err, took)
		}
	})
}

// kinds returns what a caller can tell about err without reading it.
func kinds(err error) string {
	switch e, ok := errors.AsType[*StartError](err); {
	case ok:
		return "start " + e.Version + ": " + e.Error()
	case errors.Is(err, ErrNotInstalled):
		return "not installed"
	case errors.Is(err, ErrBusy):
		return "busy"
	}
	if _, ok := errors.AsType[*RefusedError](err); ok {
		return "refused"
	}
	return ""
}

// TestRemovedButOpen has the Services window keep a service that was removed.
func TestRemovedButOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.held = true
		if found, err := c.manager().uninstall(t.Context()); !found || err != nil {
			t.Errorf("%t, %v", found, err)
		}
		if _, err := c.manager().start(t.Context()); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("start: %v", err)
		}
		if found, err := c.manager().uninstall(t.Context()); found || err != nil {
			t.Errorf("again: %t, %v", found, err)
		}
		_, err := c.install("good-2")
		if kinds(err) != "refused" || !strings.Contains(err.Error(), "Close the Services window") || !strings.HasSuffix(err.Error(), "Nothing is installed now") {
			t.Errorf("installing: %v", err)
		}
		time.AfterFunc(2*time.Second, func() { c.held, c.deleted, c.service = false, false, nil })
		c.mustInstall("good-2")
	})
}

// TestAlreadyRunning has Windows start the service again just when a command wants
// to, because its process was gone before. Such a process ends at once if a command
// has stopped the service, and then nobody has started it.
func TestAlreadyRunning(t *testing.T) {
	for _, tt := range []struct {
		name   string
		others int // how often there is another process
		serves bool
		starts int // how often the command starts the service
		took   time.Duration
	}{
		{"nobody", 0, false, 1, 0},
		{"one that ends", 2, false, 3, 2 * pollInterval},
		{"somebody has started it", 1000, true, 1, 0},
		{"it does not end", 1000, false, 26, loadTimeout},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				if _, err := c.manager().stop(t.Context()); err != nil {
					t.Fatal(err)
				}
				m := c.manager()
				others := &restarting{computer: c, left: tt.others, serves: tt.serves}
				m.services = others
				start := time.Now()
				if err := m.load(t.Context()); err != nil {
					t.Error(err)
				}
				if took := time.Since(start); others.starts != tt.starts || took != tt.took {
					t.Errorf("started it %d times in %v, want %d in %v", others.starts, took, tt.starts, tt.took)
				}
				if c.stopped {
					t.Error("it is still marked as stopped, so Windows would not start it again")
				}
			})
		})
	}
}

// restarting is a service that Windows has started a moment ago.
type restarting struct {
	*computer
	left, starts int
	serves       bool
}

func (r *restarting) start() error {
	if r.starts++; r.left > 0 {
		r.left--
		return windows.ERROR_SERVICE_ALREADY_RUNNING
	}
	return r.computer.start()
}

func (r *restarting) report() (report, error) {
	got, err := r.computer.report()
	if r.left > 0 && r.starts > 0 {
		if got.state = svc.StartPending; r.serves {
			got.state = svc.Running
		}
	}
	return got, err
}

// TestStuck has a daemon that cannot even be killed.
func TestStuck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("stuck-1")
		m := c.manager()
		m.services = unkillable{c}
		_, err := m.install(t.Context(), c.download("good-2"), "good-2")
		if want := "the running version could not be stopped, so it was not replaced: the daemon, process 1, is still there after 30s. " +
			"If Polynet does not run now, try 'polynet start' in a terminal opened as administrator, or restart the computer"; err == nil || err.Error() != want {
			t.Errorf("error %q, want %q", err, want)
		}
		if c.installed() != "stuck-1" {
			t.Errorf("version %q is installed", c.installed())
		}
		if _, err := m.uninstall(t.Context()); err == nil {
			t.Error("removed a service whose daemon runs")
		}
		c.checkList(listInstalled...)
	})
}

type unkillable struct{ *computer }

func (unkillable) end(int) error { return windows.ERROR_ACCESS_DENIED }

func TestLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		unlock, err := c.manager().lock()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.install("good-2"); kinds(err) != "busy" {
			t.Errorf("install: %v", err)
		}
		for name, f := range map[string]func(context.Context) (bool, error){
			"uninstall": c.manager().uninstall, "start": c.manager().start, "stop": c.manager().stop,
		} {
			if _, err := f(t.Context()); kinds(err) != "busy" {
				t.Errorf("%s: %v", name, err)
			}
		}
		if err := c.manager().cleanUp(); kinds(err) != "busy" {
			t.Errorf("clean up: %v", err)
		}
		if d := filestest.Descriptor(t, c.at(programDir+`\`+lockName)); strings.Contains(d, "BU") {
			t.Errorf("everybody can open the lock: %s", d)
		}
		c.checkRuns("good-1")
		unlock()
		c.checkList(listInstalled...)
		c.writeFile(programDir+`\`+lockName, "") // from before the power was lost
		c.mustInstall("good-2")
	})
}

// TestLockExclusive has several commands at a time create, lock and remove the
// file.
func TestLockExclusive(t *testing.T) {
	c := newComputer(t)
	c.mkdir(programDir)
	m := c.manager()
	var holders, locked atomic.Int32
	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			for range 300 {
				unlock, err := m.lock()
				if err != nil {
					if err != ErrBusy {
						t.Error(err)
					}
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
	c.checkList("Polynet")
}

// TestCancelled checks that Ctrl+C has an effect until the daemon stops.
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
		c.checkList(listInstalled...)

		// But not after that.
		ctx, cancel = context.WithCancel(t.Context())
		m = c.manager()
		m.before = func(change string) error {
			if change == "stop the service" {
				cancel()
			}
			return nil
		}
		if _, err := m.install(ctx, c.download("good-2"), "good-2"); err != nil {
			t.Error(err)
		}
		c.checkRuns("good-2")
	})
}
