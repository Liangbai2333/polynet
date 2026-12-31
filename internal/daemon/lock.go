package daemon

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/liangbai2333/polynet/internal/filelock"
)

// instanceLock is the single-instance lock on a file. It lasts until Close or
// until the process exits.
type instanceLock struct{ f *os.File }

// Close releases the lock.
func (l instanceLock) Close() error {
	return errors.Join(filelock.Unlock(l.f), l.f.Close())
}

// acquireLock takes the lock on the file at path, created if needed. If
// another daemon holds it, acquireLock says so.
func acquireLock(path string) (io.Closer, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("opening the lock file: %w", err)
	}
	if err := filelock.TryLock(f); err != nil {
		f.Close()
		if err == filelock.ErrLocked {
			return nil, fmt.Errorf("another polynet daemon is running: it holds the lock on %s", path)
		}
		return nil, err
	}
	return instanceLock{f}, nil
}
