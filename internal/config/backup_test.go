package config

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/filelock"
	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/files/filestest"
)

// These are no valid configurations: a backup is for any file.
const (
	backupBefore = "// hunter2\n{\"new in\": \"the old version\""
	backupAfter  = "// hunter2\n{\"new in\": \"the new version\""
)

// checkNames checks what is in dir, besides the file that lockDir locks on
// Windows.
func checkNames(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Error(err)
	}
	var names []string
	for _, e := range entries {
		if runtime.GOOS != "windows" || e.Name() != ".lock" {
			names = append(names, e.Name())
		}
	}
	if !slices.Equal(names, want) {
		t.Errorf("%s has %q, want %q", dir, names, want)
	}
}

// stat is os.Stat, but finds out at once which file it is. On Windows, os.SameFile
// does that, and by then there can be another file at path.
func stat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	os.SameFile(info, info)
	return info
}

func TestBackup(t *testing.T) {
	path := writeTemp(t, backupBefore)
	copied := BackupPath(path)
	if filepath.Dir(copied) != filepath.Dir(path) || copied == path {
		t.Fatalf("the copy of %s is %s", path, copied)
	}
	// Neither the mode of the file nor what is there already counts.
	filestest.Share(t, path)
	if err := os.WriteFile(copied, []byte("another"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := TakeBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	checkUnchanged(t, copied, backupBefore)
	filestest.Private(t, copied)
	checkNames(t, filepath.Dir(path), filepath.Base(copied), filepath.Base(path))

	// Nothing has changed.
	before := stat(t, path)
	restore(t, b, false)
	if after, err := os.Stat(path); err != nil || !os.SameFile(before, after) || after.Mode() != before.Mode() {
		t.Errorf("a file that is the same was touched: %v, %v", after, err)
	}

	// Another file, and none.
	for _, change := range []func() error{
		func() error { return files.WriteFile(path, []byte(backupAfter)) },
		func() error { return os.WriteFile(path, nil, 0o600) },
		func() error { return os.Remove(path) },
	} {
		if err := change(); err != nil {
			t.Fatal(err)
		}
		restore(t, b, true)
		checkUnchanged(t, path, backupBefore)
		filestest.Private(t, path)
		checkNames(t, filepath.Dir(path), filepath.Base(copied), filepath.Base(path))
	}
}

// restore restores the file, and checks whether that says that it was different.
func restore(t *testing.T, b Backup, want bool) {
	t.Helper()
	if changed, err := b.Restore(); err != nil || changed != want {
		t.Errorf("changed %t, %v; want %t", changed, err, want)
	}
}

func TestBackupOfNothing(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "Polynet")
	path := filepath.Join(dir, "config.json")
	b, err := TakeBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	restore(t, b, false)
	checkNames(t, root) // not even the directory

	// Restoring removes a file that is new.
	if err := files.WriteFile(path, []byte(backupAfter)); err != nil {
		t.Fatal(err)
	}
	for _, changed := range []bool{true, false} {
		restore(t, b, changed)
		checkNames(t, dir)
	}

	// An old copy is not one of this file, and must not come back as one.
	if err := os.WriteFile(BackupPath(path), []byte(backupBefore), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err = TakeBackup(path); err != nil {
		t.Fatal(err)
	}
	checkNames(t, dir)
	restore(t, b, false)
	checkNames(t, dir)
}

// TestBackupErrors checks that the file and the copy stay when something fails,
// and that no error has what is in them.
func TestBackupErrors(t *testing.T) {
	check := func(what string, err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: error %v", what, err)
		}
	}
	// The copy is gone. That does not mean that there was no file.
	path := writeTemp(t, backupBefore)
	b, err := TakeBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := files.WriteFile(path, []byte(backupAfter)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(BackupPath(path)); err != nil {
		t.Fatal(err)
	}
	_, err = b.Restore()
	check("no copy", err)
	checkUnchanged(t, path, backupAfter)

	// Something that is not a file.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(BackupPath(path), []byte(backupBefore), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = TakeBackup(path)
	check("a directory", err)
	checkUnchanged(t, BackupPath(path), backupBefore)

	path = writeTemp(t, backupBefore)
	if b, err = TakeBackup(path); err != nil {
		t.Fatal(err)
	}
	if err := files.WriteFile(path, []byte(backupAfter)); err != nil {
		t.Fatal(err)
	}
	filestest.ReadOnly(t, filepath.Dir(path))
	_, err = b.Restore()
	check("restoring into a directory that is read-only", err)
	_, err = TakeBackup(path)
	check("copying into it", err)
	checkUnchanged(t, path, backupAfter)
	checkUnchanged(t, BackupPath(path), backupBefore)
}

// TestBackupWaits checks that copying and restoring wait for whoever is changing
// the file, and let go of the lock.
func TestBackupWaits(t *testing.T) {
	path := writeTemp(t, "{}")
	d, err := openLock(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	b, err := TakeBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, do := range map[string]func() error{
		"TakeBackup": func() error { _, err := TakeBackup(path); return err },
		"Restore":    func() error { _, err := b.Restore(); return err },
	} {
		if err := filelock.Lock(d); err != nil {
			t.Fatal(err)
		}
		done := make(chan error)
		go func() { done <- do() }()
		select {
		case err := <-done:
			t.Fatalf("%s did not wait: %v", name, err)
		case <-time.After(100 * time.Millisecond):
		}
		if err := filelock.Unlock(d); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if err := filelock.TryLock(d); err != nil {
			t.Fatalf("%s: the directory is still locked: %v", name, err)
		}
		filelock.Unlock(d)
	}
}
