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
)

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
	// Without a crash, it would have gone back.
	if err := os.Link(c.path(programName), c.path(programDir+"/.polynet.old")); err != nil && !os.IsExist(err) {
		t.Fatal(err)
	}
	c.writeFile(programDir+"/.polynet.old", programText(older), 0o755)
	os.Remove(c.path(programName))
	c.writeFile(programName, programText(mid), 0o755)
	c.reboot()
	if got := c.runs(); got != mid {
		t.Fatalf("%q runs, want %s", got, mid)
	}
	return c
}

// TestReceivedKept has clients keep the daemon from answering while a version is
// installed that the daemon received, after an installation that was interrupted.
// That must not bring back the version from before that one.
func TestReceivedKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := interrupted(t)
		m := c.manager()
		m.Received = true
		m.Answering = func(ctx context.Context) (string, error) {
			// Until it has given up on the new version.
			if c.installed() != mid || len(c.steps) == 0 || !slices.ContainsFunc(c.steps, func(s string) bool { return strings.HasPrefix(s, "launchctl bootstrap") }) {
				return "", errors.New("connection refused")
			}
			return c.answering(ctx)
		}
		c.steps = nil
		if _, err := m.install(t.Context(), c.download(newer), newer); err == nil {
			t.Error("the new version answers although nobody can connect")
		}
		c.checkRuns(mid)
		c.checkList(listInstalled)
	})
}

// TestReceivedOther installs a version that the daemon received when the service
// is not what it was then.
func TestReceivedOther(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(c *computer)
		want   error // nil for any
	}{
		{"uninstalled", func(c *computer) {
			if _, err := c.manager().uninstall(c.t.Context()); err != nil {
				c.t.Fatal(err)
			}
		}, ErrNotInstalled},
		{"no plist", func(c *computer) { os.Remove(c.path(plistName)) }, ErrNotInstalled},
		{"no version", func(c *computer) {
			c.daemon, c.loaded = nil, false
			c.writeFile(programName, "#!/bin/sh\n", 0o755)
		}, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := newComputer(t)
				c.mustInstall(mid)
				tt.change(c)
				before := c.list()
				m := c.manager()
				m.Received = true
				_, err := m.install(t.Context(), c.download(newer), newer)
				if err == nil || tt.want != nil && !errors.Is(err, tt.want) {
					t.Errorf("error %v, want %v", err, tt.want)
				}
				c.checkList(before)
				if program, _ := os.ReadFile(c.path(programName)); string(program) == programText(newer) {
					t.Error("it was installed")
				}
			})
		})
	}
}

// TestReceivedSame has somebody install the same version by hand first. The daemon
// need not answer for that to be all right.
func TestReceivedSame(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		c.mustInstall(newer)
		m := c.manager()
		m.Received = true
		asked := false
		m.Answering = func(ctx context.Context) (string, error) {
			if !asked {
				asked = true
				return "", errors.New("connection refused")
			}
			return c.answering(ctx)
		}
		if _, err := m.install(t.Context(), c.download(newer), newer); err != nil {
			t.Error(err)
		}
		c.checkRuns(newer)
		c.checkList(listInstalled)
	})
}

// TestCleanUp removes the version that an interrupted installation kept, but not
// while another command may need it.
func TestCleanUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := interrupted(t)
		c.writeFile(programDir+"/.polynet.plist.old", "old", 0o644)
		unlock, err := c.manager().lock()
		if err != nil {
			t.Fatal(err)
		}
		before := c.list()
		if err := c.manager().cleanUp(); !errors.Is(err, ErrBusy) {
			t.Errorf("error %v, want %v", err, ErrBusy)
		}
		c.checkList(before)
		unlock()
		for range 2 {
			if err := c.manager().cleanUp(); err != nil {
				t.Error(err)
			}
			c.checkRuns(mid)
			c.checkList(listInstalled)
		}
		c.broken = func(int) bool { return true }
		c.writeFile(programDir+"/.polynet.old", programText(older), 0o755)
		if err := c.manager().cleanUp(); !errors.Is(err, errBroken) {
			t.Errorf("error %v, want %v", err, errBroken)
		}
	})
}
