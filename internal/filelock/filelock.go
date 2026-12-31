// Package filelock locks files between processes. A lock lasts until Unlock,
// or until the process is gone.
package filelock

import (
	"errors"
	"os"
)

// ErrLocked means that somebody else has the lock.
var ErrLocked = errors.New("the file is locked")

// Lock takes the lock on f, waiting for it as long as necessary.
func Lock(f *os.File) error { return lock(f, true) }

// TryLock takes the lock on f, or returns ErrLocked.
func TryLock(f *os.File) error { return lock(f, false) }

// Unlock gives up the lock on f. On Unix, closing f is not enough for that: a
// child process has a copy of it from the fork until it runs its program, and
// the lock would last as long.
func Unlock(f *os.File) error { return unlock(f) }
