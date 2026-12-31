package service

import (
	"testing"
	"testing/synctest"

	"golang.org/x/sys/windows/registry"
)

// set replaces the list of folders, as other programs do.
func (p searchPath) set(t *testing.T, list string) error {
	t.Helper()
	k, err := registry.OpenKey(p.root, p.key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetExpandStringValue(pathValue, list)
}

// TestPath adds the folder of the program to a list, and takes it out again.
func TestPath(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newComputer(t)
		m := c.manager()
		dir := m.folder()
		for _, tt := range []struct{ before, with, without string }{
			{`C:\a;%b%\c`, `C:\a;%b%\c;` + dir, `C:\a;%b%\c`},
			{`C:\a;`, `C:\a;` + dir, `C:\a`},
			{"", dir, ""},
			// It is there already, in other words, and others look like it.
			{`C:\a;` + dir + `\;C:\b`, `C:\a;` + dir + `\;C:\b`, `C:\a;C:\b`},
			{`"` + dir + `";C:\b`, `"` + dir + `";C:\b`, `C:\b`},
			{dir + `2;` + dir + `\sub;x` + dir, dir + `2;` + dir + `\sub;x` + dir + `;` + dir, dir + `2;` + dir + `\sub;x` + dir},
		} {
			if err := c.path.set(t, tt.before); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := m.makeCommand(""); err != nil {
					t.Error(err)
				}
				if got := c.pathList(); got != tt.with {
					t.Errorf("%q becomes %q, want %q", tt.before, got, tt.with)
				}
			}
			for _, want := range []bool{true, false} {
				if found, err := m.removeCommand(); found != want || err != nil {
					t.Errorf("removing it: %t, %v; want %t", found, err, want)
				}
				if got := c.pathList(); got != tt.without {
					t.Errorf("%q becomes %q, want %q", tt.before, got, tt.without)
				}
			}
		}

		// The type stays, and a list that is none is left alone.
		k, err := registry.OpenKey(c.path.root, c.path.key, registry.ALL_ACCESS)
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		if err := k.SetStringValue(pathValue, `C:\a`); err != nil {
			t.Fatal(err)
		}
		if err := m.makeCommand(""); err != nil {
			t.Error(err)
		}
		if got, kind, err := k.GetStringValue(pathValue); got != `C:\a;`+dir || kind != registry.SZ || err != nil {
			t.Errorf("%q, type %d, %v", got, kind, err)
		}
		if err := k.SetDWordValue(pathValue, 1); err != nil {
			t.Fatal(err)
		}
		if err := m.makeCommand(""); err == nil {
			t.Error("replaced a number")
		}
		if err := c.path.set(t, otherPath); err != nil {
			t.Fatal(err)
		}

		// The service has nothing to do with it.
		m.Received = true
		if err := m.makeCommand(""); err != nil || c.pathList() != otherPath {
			t.Errorf("%q, %v", c.pathList(), err)
		}
	})
}
