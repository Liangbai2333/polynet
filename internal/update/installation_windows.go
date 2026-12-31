package update

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Windows runs only programs whose names end like this.
const programFile = "polynet.exe"

// createResult creates the file at path, which becomes the standard output of an
// installation. Nobody can write to it who has not got this open file. The
// installation gets it, so others can tell by that whether it still runs: Windows
// closes the file when the process is gone, however it ended.
func createResult(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "create", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// resultInUse reports whether an installation still has the file at path.
func resultInUse(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	switch {
	case err == nil:
		return false, f.Close()
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION):
		return true, nil
	}
	return false, err
}

// detach has the installation outlive the daemon, which it stops. Windows does not
// end the processes that a service has started together with it. They get the
// environment of the service, which is Windows's own.
func detach(cmd *exec.Cmd) {
	if dir, err := windows.GetSystemDirectory(); err == nil {
		cmd.Dir = dir // not the folder that is to be deleted
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP}
}
