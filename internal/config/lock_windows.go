package config

import (
	"os"
	"path/filepath"
)

// openLock opens what lockDir locks. Windows cannot lock a directory.
func openLock(dir string) (*os.File, error) {
	return os.OpenFile(filepath.Join(dir, ".lock"), os.O_RDWR|os.O_CREATE, 0o600)
}
