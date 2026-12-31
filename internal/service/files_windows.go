package service

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/files"
)

const (
	programName = "polynet.exe"

	// lockName is a file next to the program, which a command that changes the
	// service has for itself.
	lockName = ".polynet.lock"

	// A program that runs cannot be deleted, only renamed. So it gets a name with
	// this in front, and is deleted later; see sweep.
	oldPrefix = ".polynet.unused-"
)

// setPaths sets the paths of everything that is installed. The names of programs
// have to end in .exe, or Windows does not run them.
func (m *manager) setPaths(dir, dll string) {
	name := func(name string) string { return filepath.Join(dir, name) }
	m.program = file{name(programName), 0, name(".polynet.new.exe"), name(".polynet.old.exe")}
	m.dll = file{name(dll), 0, name("." + dll + ".new"), name("." + dll + ".old")}
}

func (m *manager) files() []file { return []file{m.program, m.dll} }

func (m *manager) folder() string { return filepath.Dir(m.program.path) }

// prepareDir checks that only administrators can change the program's folder and
// what is in it: whoever can do that can have the system run a program, or a
// library that Windows finds there. It makes the folder if there is none, and undo
// removes that one again.
func (m *manager) prepareDir() (undo func(), err error) {
	undo = func() {}
	dir := m.folder()
	for above := dir; above != m.top; {
		above = filepath.Dir(above)
		if err := files.CheckAbove(above, m.own); err != nil {
			return undo, err
		}
	}
	err = files.CheckShared(dir, m.own)
	if errors.Is(err, fs.ErrNotExist) {
		if err := m.before("mkdir " + dir); err != nil {
			return undo, err
		}
		undo = func() { m.remove(dir) }
		return undo, files.MkdirShared(dir, m.own)
	}
	if err != nil {
		return undo, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return undo, err
	}
	for _, e := range entries {
		// Another command can be removing its files.
		if err := files.CheckShared(filepath.Join(dir, e.Name()), m.own); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return undo, err
		}
	}
	return undo, nil
}

// inPlace reports whether f is there with this content.
func (m *manager) inPlace(f file, content io.Reader) (bool, error) {
	installed, err := os.Open(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer installed.Close()
	want, err := digest(content)
	if err != nil {
		return false, err
	}
	got, err := digest(installed)
	return bytes.Equal(got, want), err
}

// write creates the file at path, in the program's folder, and has it on the disk
// when it returns.
func (m *manager) write(path string, content io.Reader, _ fs.FileMode) error {
	if err := m.before("write " + path); err != nil {
		return err
	}
	f, err := files.CreateShared(path, m.own)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, content)
	return errors.Join(err, f.Sync(), f.Close())
}

func (m *manager) rename(from, to string) error {
	if err := m.before("rename " + from + " " + to); err != nil {
		return err
	}
	err := files.Rename(from, to)
	if !files.InUse(err) {
		return err
	}
	// Somebody may run the program at to. Windows does not take the last name of
	// such a file away, so give it another one.
	if os.Link(to, m.unusedName()) == nil {
		err = files.Rename(from, to)
	}
	if files.InUse(err) {
		return fmt.Errorf("%w (another program may have the file open)", err)
	}
	return err
}

// delete removes a file or an empty folder. A program that runs only loses its
// name.
func (m *manager) delete(path string) error {
	err := os.Remove(path)
	if !files.InUse(err) || path == m.folder() {
		return err
	}
	if os.Rename(path, m.unusedName()) != nil {
		return err
	}
	return nil
}

func (m *manager) unusedName() string {
	return filepath.Join(m.folder(), oldPrefix+strings.ToLower(rand.Text()[:12]))
}

// sweep deletes the files whose names delete and rename have taken away, unless
// they still run. It returns those.
func (m *manager) sweep() (left []string) {
	entries, _ := os.ReadDir(m.folder())
	for _, e := range entries {
		if path := filepath.Join(m.folder(), e.Name()); strings.HasPrefix(e.Name(), oldPrefix) && os.Remove(path) != nil {
			left = append(left, path)
		}
	}
	return left
}

// removeFolder removes the program's folder, as far as that is possible yet. The
// program that runs this command can be the one that was installed.
func (m *manager) removeFolder() {
	left := m.sweep()
	if len(left) == 0 {
		m.emptied = true
		return
	}
	for _, path := range append(left, m.folder()) {
		m.deleteAtBoot(path)
	}
	m.progress("The program is still running, so Windows deletes what is left in %s when the computer is restarted.", m.folder())
}

// syncDirs makes the names of the files last. Flushing a file does that on
// Windows. Should it fail, only losing power now could bring the old ones back, and
// install copes with that.
func (m *manager) syncDirs() {
	for _, f := range m.files() {
		if f, err := os.OpenFile(f.path, os.O_WRONLY, 0); err == nil {
			f.Sync()
			f.Close()
		}
	}
}

// lock keeps other commands from changing the service until unlock is called.
// Without the program's folder, there is nothing to lock.
func (m *manager) lock() (unlock func(), err error) {
	var f *os.File
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		f, err = files.Occupy(filepath.Join(m.folder(), lockName), m.own)
		// Windows refuses to open a file while it is being deleted, which it is
		// when somebody else gives up the lock.
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) || time.Since(start) > time.Second {
			break
		}
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return func() {}, nil
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION):
		return nil, ErrBusy
	case err != nil:
		return nil, fmt.Errorf("keeping other commands away: %w", err)
	}
	m.sweep()
	return func() {
		f.Close() // which deletes it
		if m.emptied {
			m.remove(m.folder()) // unless there is something that is not ours
		}
	}, nil
}
