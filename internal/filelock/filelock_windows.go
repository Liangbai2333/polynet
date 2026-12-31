package filelock

import (
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// place is the byte that is locked. Windows keeps others from reading and
// writing what is locked, so it is far behind the end of every file.
func place() *windows.Overlapped { return &windows.Overlapped{OffsetHigh: 1 << 30} }

// lock does not work on directories. Unlike on Unix, a child process that gets
// the open file does not have the lock.
func lock(f *os.File, wait bool) error {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	switch err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, place()); err {
	case nil:
		return nil
	case windows.ERROR_LOCK_VIOLATION, windows.ERROR_IO_PENDING:
		return ErrLocked
	default:
		return &fs.PathError{Op: "lock", Path: f.Name(), Err: err}
	}
}

func unlock(f *os.File) error {
	return windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, place())
}
