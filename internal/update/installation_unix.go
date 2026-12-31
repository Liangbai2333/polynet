//go:build unix

package update

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"syscall"

	"github.com/liangbai2333/polynet/internal/filelock"
)

const programFile = "polynet"

// createResult creates the file at path, which becomes the standard output of an
// installation, and locks it. The installation gets the same open file, and with
// it the lock, which closing the file here does not end. Unlocking it would.
func createResult(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	if err := filelock.TryLock(f); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// resultInUse reports whether an installation still has the file at path.
func resultInUse(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	switch err := filelock.TryLock(f); err {
	case nil:
		return false, filelock.Unlock(f)
	case filelock.ErrLocked:
		return true, nil
	default:
		return false, err
	}
}

// detach has the installation outlive the daemon, which it stops.
func detach(cmd *exec.Cmd) {
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"} // like launchd
	// When launchd stops the daemon, it also ends the processes in its group.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
