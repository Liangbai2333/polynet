//go:build unix

package filestest

import (
	"os"
	"testing"
)

func private(t testing.TB, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Error(err)
		return
	}
	want := os.FileMode(0o600)
	if info.IsDir() {
		want = 0o700 | os.ModeDir
	}
	if info.Mode() != want {
		t.Errorf("%s has mode %v, want %v", path, info.Mode(), want)
	}
}

func descriptor(t testing.TB, path string) string {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().String()
}

func share(t testing.TB, path string) {
	t.Helper()
	info, err := os.Lstat(path)
	if err == nil {
		mode := os.FileMode(0o666)
		if info.IsDir() {
			mode = 0o777
		}
		err = os.Chmod(path, mode)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func restrict(t testing.TB, path string, reading bool) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can do everything in every directory")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	without := os.FileMode(0o222)
	if reading {
		without = 0o444
	}
	if err := os.Chmod(path, info.Mode()&^without); err != nil {
		t.Fatal(err)
	}
	undo := func() { os.Chmod(path, info.Mode()) }
	t.Cleanup(undo)
	return undo
}

func link(t testing.TB, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}
