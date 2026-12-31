package config

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/liangbai2333/polynet/internal/files"
)

// Backup is the configuration file as it was when TakeBackup was called. An
// installation that goes back to the version before goes back to this too,
// because that version may not know what the new one has written
// (docs/decisions.md ADR-041).
type Backup struct {
	path  string
	there bool // whether there was a file
}

// BackupPath returns where TakeBackup copies the configuration file at path to.
// That is the same directory, which only root can read for the installed
// service.
func BackupPath(path string) string {
	return filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".old")
}

// TakeBackup copies the configuration file at path to BackupPath(path), in place
// of any copy that is there. The copy has the secrets of the file, and mode
// 0600. Without a file, there is no copy either. After an error, the copy is the
// one from before.
func TakeBackup(path string) (Backup, error) {
	b := Backup{path: path}
	unlock, err := lockExistingDir(filepath.Dir(path))
	if err != nil {
		return b, err
	}
	defer unlock()
	data, err := files.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return b, removeFile(BackupPath(path))
	}
	if err != nil {
		return b, err
	}
	b.there = true
	return b, files.WriteFile(BackupPath(path), data)
}

// Restore makes the configuration file what it was, which can mean that there is
// none, and reports whether it was different. A file that is still the same is
// not touched. After an error, the file is as it was before the call. The copy
// stays.
func (b Backup) Restore() (changed bool, err error) {
	unlock, err := lockExistingDir(filepath.Dir(b.path))
	if err != nil {
		return false, err
	}
	defer unlock()
	now, nowErr := files.ReadFile(b.path)
	if !b.there {
		if errors.Is(nowErr, fs.ErrNotExist) {
			return false, nil
		}
		err := removeFile(b.path)
		return err == nil, err
	}
	data, err := files.ReadFile(BackupPath(b.path))
	if err != nil {
		return false, err
	}
	if nowErr == nil && bytes.Equal(now, data) {
		return false, nil
	}
	err = files.WriteFile(b.path, data)
	return err == nil, err
}

// lockExistingDir is lockDir, but does not create dir. If it is not there, there
// is nothing in it to lock.
func lockExistingDir(dir string) (unlock func(), err error) {
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return func() {}, nil
	}
	return lockDir(dir)
}

// removeFile removes the file at path if it is there. Like files.WriteFile, it does not
// report that syncing the directory failed.
func removeFile(path string) error {
	err := os.Remove(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}
