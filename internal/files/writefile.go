package files

import (
	"os"
	"path/filepath"
)

// WriteFile replaces the file at path with data, so that the file is
// either the old or the new content even after a crash: a temporary file
// in the same directory is written, synced and renamed over path, and then
// the directory is synced. The file has mode 0600; a missing directory is
// created with mode 0700. On Windows, which has no modes, the file gets the
// access list that new files in the directory get, not that of the old one, and
// reading it with ReadFile does not keep it from being replaced.
//
// An error means that the file has not changed. So WriteFile does not report
// that syncing the directory failed: the file has its new content by then, and
// only losing power at that moment could bring the old one back.
func WriteFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := MkdirAll(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	if err := writeSynced(f, data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(f.Name())
		return err
	}
	if err := Replace(f.Name(), path); err != nil {
		os.Remove(f.Name())
		return err
	}
	return nil
}

func writeSynced(f *os.File, data []byte) error {
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	return f.Sync()
}
