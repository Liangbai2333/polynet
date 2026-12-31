//go:build unix

package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// kinds returns what a caller can tell about err without reading it.
func kinds(err error) string {
	var kinds []string
	for name, sentinel := range map[string]error{"not installed": ErrNotInstalled, "other daemon": ErrOtherDaemon, "busy": ErrBusy} {
		if errors.Is(err, sentinel) {
			kinds = append(kinds, name)
		}
	}
	if e, ok := errors.AsType[*RefusedError](err); ok {
		kinds = append(kinds, "refused: "+e.Error())
	}
	if e, ok := errors.AsType[*StartError](err); ok {
		kinds = append(kinds, "start "+e.Version+": "+e.Error())
	}
	return strings.Join(kinds, " and ")
}

const (
	refusal = "refused: launchctl bootstrap failed with exit code 5: Bootstrap failed: 5: Input/output error. If polynet is turned off in System Settings > General > Login Items & Extensions, turn it on"
	silence = ": it did not answer within 30s"
)

// refuse makes launchd refuse a version for good, or every one.
func (c *computer) refuse(m *manager, version string) {
	launchctl := m.launchctl
	m.launchctl = func(ctx context.Context, args ...string) (int, string, error) {
		if args[0] == "bootstrap" && (version == "" || c.installed() == version) {
			return exitIO, "Bootstrap failed: 5: Input/output error", nil
		}
		return launchctl(ctx, args...)
	}
}

// TestInstallErrorKinds has installations fail that change something. The kind
// is that of the first error, whatever happens when going back.
func TestInstallErrorKinds(t *testing.T) {
	for _, tt := range []struct {
		name     string
		old, new string
		refused  string // the version that launchd refuses, or "*"
		want     string
		text     string // at the end
		runs     string // afterwards
	}{
		{"silent, old one back", "good-1", "silent-2", "", "start silent-2" + silence, "The version before, good-1, is running again", "good-1"},
		{"brief, old one back", "good-1", "brief-2", "", "start brief-2: it answered, but not for long", "The version before, good-1, is running again", "good-1"},
		{"silent, first", "", "silent-2", "", "start silent-2" + silence, "Nothing is installed now", ""},
		{"refused, old one back", "good-1", "good-2", "good-2", refusal, "The version before, good-1, is running again", "good-1"},
		{"refused, first", "", "good-2", "*", refusal, "Nothing is installed now", ""},
		{"silent, old one refused", "good-1", "silent-2", "good-1", "start silent-2" + silence, "try 'sudo polynet start', or restart the computer", ""},
		{"refused, old one silent", "silent-1", "good-2", "good-2", refusal, "The system keeps trying to start it", ""},
		{"silent, the same version", "silent-1", "silent-1", "", "start silent-1" + silence, "The system keeps trying to start it", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				if tt.old != "" {
					c.mustInstall("good-0")
					c.writeFile(programName, programText(tt.old), 0o755)
				}
				m := c.manager()
				if tt.refused != "" {
					c.refuse(m, strings.TrimPrefix(tt.refused, "*"))
				}
				_, err := m.install(t.Context(), c.download(tt.new), tt.new)
				if got := kinds(err); got != tt.want {
					t.Errorf("got  %s\nwant %s", got, tt.want)
				}
				if err == nil || !strings.HasSuffix(err.Error(), tt.text) {
					t.Errorf("error %v, want %q at the end", err, tt.text)
				}
				if v := c.runs(); v != tt.runs {
					t.Errorf("version %q runs, want %q", v, tt.runs)
				}
				if tt.old == "" {
					c.checkList(listEmpty)
				} else {
					c.checkList(listInstalled)
				}
			})
		})
	}
}

func TestStartErrorKinds(t *testing.T) {
	for version, want := range map[string]string{"silent-1": "start " + silence, "good-1": refusal} {
		synctest.Test(t, func(t *testing.T) {
			c := newComputer(t)
			c.mustInstall("good-0")
			if _, err := c.manager().stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			c.writeFile(programName, programText(version), 0o755)
			m := c.manager()
			if want == refusal {
				c.refuse(m, "")
			}
			if _, err := m.start(t.Context()); kinds(err) != want {
				t.Errorf("%s: got  %s\nwant %s", version, kinds(err), want)
			}
		})
	}
}

// TestBusy checks that every command says that another one is at work.
func TestBusy(t *testing.T) {
	c := newComputer(t)
	c.mkdir(programDir, 0o755)
	c.writeFile(programName, programText("good-1"), 0o755)
	c.writeFile(plistName, "", 0o644)
	unlock, err := c.manager().lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	_, err = c.install("good-2")
	if kinds(err) != "busy" {
		t.Errorf("install: %v", err)
	}
	for name, f := range map[string]func(context.Context) (bool, error){
		"uninstall": c.manager().uninstall, "start": c.manager().start, "stop": c.manager().stop,
	} {
		if _, err := f(t.Context()); kinds(err) != "busy" {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestOtherErrors has what fails for another reason. A daemon that was not
// started did not fail to answer, and a launchctl that does not run is no
// answer of the system's.
func TestOtherErrors(t *testing.T) {
	for name, change := range map[string]func(c *computer, m *manager){
		"program": func(_ *computer, m *manager) {
			m.try = func(context.Context, string, string) error { return errBroken }
		},
		"file": func(c *computer, _ *manager) {
			c.broken = func(step int) bool { return strings.HasPrefix(c.steps[step-1], "rename") }
		},
		"launchctl": func(c *computer, _ *manager) {
			c.broken = func(step int) bool { return strings.HasPrefix(c.steps[step-1], "launchctl bootstrap") }
		},
		"stuck": func(c *computer, _ *manager) {
			c.launchctl(c.t.Context(), "bootout", "system/"+label)
			c.daemon.ends = time.Now().Add(time.Hour)
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall("good-1")
				c.steps = nil
				m := c.manager()
				change(c, m)
				if _, err := m.install(t.Context(), c.download("good-2"), "good-2"); err == nil || kinds(err) != "" {
					t.Errorf("%v is %q, want an error of no kind", err, kinds(err))
				}
			})
		})
	}
	// Ctrl-C while waiting for the daemon.
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall("good-1")
		c.writeFile(programName, programText("silent-1"), 0o755)
		if _, err := c.manager().stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(5*time.Second, cancel)
		if _, err := c.manager().start(ctx); !errors.Is(err, context.Canceled) || kinds(err) != "" {
			t.Errorf("%v is %q", err, kinds(err))
		}
	})
}
