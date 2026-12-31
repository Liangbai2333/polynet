package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestDevPathsUnderUserConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("AppData", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	base, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	p, err := DefaultPaths(true)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(base, "Polynet-dev") + string(filepath.Separator)
	paths := []string{p.Config, p.State, p.Log}
	if runtime.GOOS != "windows" { // where the socket is not a file
		paths = append(paths, p.Socket)
	}
	for _, path := range paths {
		if !strings.HasPrefix(path, want) {
			t.Errorf("%q is not under %q", path, want)
		}
	}
	if got, want := p.NetworkState("home"), filepath.Join(p.State, "home"); got != want {
		t.Errorf("NetworkState = %q, want %q", got, want)
	}
}
