package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// The functions of os.Root open files so that others can delete and rename them
// meanwhile, and rename like on Unix: over a file that is open, whose readers keep
// the old one. os.Rename cannot do that, however the others opened the file.
//
// The file system writes down a rename before it does it. So after losing power
// there is the old file or the new one, never half of one or none.

func readFile(path string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	data, err := root.ReadFile(filepath.Base(path))
	if e, ok := errors.AsType[*fs.PathError](err); ok {
		return nil, &fs.PathError{Op: strings.TrimSuffix(e.Op, "at"), Path: path, Err: e.Err}
	}
	return data, err
}

// openAppend opens a link itself. As with any other file, what is written then
// stays there.
func openAppend(path string) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.OpenFile(filepath.Base(path), os.O_WRONLY|os.O_APPEND|os.O_CREATE|windows.O_FILE_FLAG_OPEN_REPARSE_POINT, 0o600)
}

func rename(from, to string) error {
	root, err := os.OpenRoot(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer root.Close()
	err = root.Rename(filepath.Base(from), filepath.Base(to))
	if e, ok := errors.AsType[*os.LinkError](err); ok {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: e.Err}
	}
	return err
}

// replaceTimeout is how long insist waits for other programs, such as an editor or
// a virus scanner, to close the file.
const replaceTimeout = time.Second

// insist calls change until it does not fail because of others who have a file
// open, but not for longer than replaceTimeout.
func insist(change func() error) error {
	for end := time.Now().Add(replaceTimeout); ; time.Sleep(10 * time.Millisecond) {
		if err := change(); !inUse(err) || time.Now().After(end) {
			return err
		}
	}
}

func replace(from, to string) error {
	if err := insist(func() error { return rename(from, to) }); err != nil {
		return err
	}
	// Until the rename is on the disk, losing power brings the old file back.
	// Flushing the file writes that too, but only for a file open for writing.
	if f, err := os.OpenFile(to, os.O_WRONLY, 0); err == nil {
		f.Sync()
		f.Close()
	}
	return nil
}

func removeAll(path string) error {
	return insist(func() error { return os.RemoveAll(path) })
}

// inUse reports whether err can mean that somebody has the file open. Windows
// also says so with ERROR_ACCESS_DENIED.
func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_USER_MAPPED_FILE)
}
