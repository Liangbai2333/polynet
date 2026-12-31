//go:build unix

package files

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func privateDir(dir string, _ bool) error {
	if err := mkdirAll(dir); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

func mkdirAll(dir string) error { return os.MkdirAll(dir, 0o700) }

func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

func openAppend(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|unix.O_NOFOLLOW, 0o600)
}

func rename(from, to string) error { return os.Rename(from, to) }

func replace(from, to string) error {
	// Before anything changes, because it can fail.
	d, err := os.Open(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer d.Close()
	if err := os.Rename(from, to); err != nil {
		return err
	}
	d.Sync()
	return nil
}

func removeAll(path string) error { return os.RemoveAll(path) }

func inUse(error) bool { return false }
