//go:build unix

package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/liangbai2333/polynet/internal/filelock"
)

// lockName is a file next to the program, locked by a command that changes
// the service.
const lockName = ".polynet.lock"

func newFile(path string, mode fs.FileMode, dir, name string) file {
	return file{path, mode, filepath.Join(dir, "."+name+".new"), filepath.Join(dir, "."+name+".old")}
}

// setPaths sets the paths of everything that is installed.
func (m *manager) setPaths(program, plist, link string) {
	dir := filepath.Dir(program)
	m.program = newFile(program, 0o755, dir, "polynet")
	m.plist = newFile(plist, 0o644, dir, "polynet.plist")
	m.link = link
}

func (m *manager) files() []file { return []file{m.program, m.plist} }

// prepareDir checks the directories of the two files: whoever can change them can
// have root run a program. It makes the program's if there is none, and undo
// removes that one again.
func (m *manager) prepareDir() (undo func(), err error) {
	undo = func() {}
	if err := m.checkDir(filepath.Dir(m.plist.path)); err != nil {
		return undo, err
	}
	dir := filepath.Dir(m.program.path)
	switch missing := m.checkDir(dir); {
	case errors.Is(missing, fs.ErrNotExist):
		if err := m.checkDir(filepath.Dir(dir)); err != nil {
			return undo, err
		}
		undo = func() { m.remove(dir) }
		return undo, m.makeDir(dir)
	case missing != nil:
		return undo, missing
	}
	return undo, nil
}

// checkDir returns an error if someone other than root could replace a file in
// dir: dir and all directories above it must be real ones, belong to root and
// be writable only for it. Otherwise, another user could have root run,
// overwrite or remove a file of their choice.
func (m *manager) checkDir(dir string) error {
	for {
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		switch {
		case !info.IsDir():
			return fmt.Errorf("%s must be a directory, not a link or a file", dir)
		case !m.owns(info):
			return fmt.Errorf("%s must belong to root. If nothing else needs it that way, run 'sudo chown root %[1]s'", dir)
		case info.Mode().Perm()&0o022 != 0:
			return fmt.Errorf("%s must be writable only for root. If nothing else needs it that way, run 'sudo chmod go-w %[1]s'", dir)
		}
		if dir == m.top {
			return nil
		}
		dir = filepath.Dir(dir)
	}
}

func (m *manager) owns(info fs.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == m.uid
}

// makeDir creates dir, for everyone to read.
func (m *manager) makeDir(dir string) error {
	if err := m.before("mkdir " + dir); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return err
	}
	// The umask can have made it private, and the group comes from the
	// directory above. Whoever can write there could have put a link in place
	// of dir by now.
	f, err := os.OpenFile(dir, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return m.setOwner(f, 0o755)
}

func (m *manager) setOwner(f *os.File, mode fs.FileMode) error {
	if err := f.Chown(m.uid, m.gid); err != nil {
		return err
	}
	return f.Chmod(mode)
}

// inPlace reports whether f is there with this content, owner and mode.
func (m *manager) inPlace(f file, content io.Reader) (bool, error) {
	info, err := os.Lstat(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if info.Mode() != f.mode || !m.owns(info) {
		return false, nil
	}
	installed, err := os.Open(f.path)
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

// write creates the file at path, in the program's directory, and has it on
// the disk when it returns.
func (m *manager) write(path string, content io.Reader, mode fs.FileMode) error {
	if err := m.before("write " + path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, content)
	if err == nil {
		err = m.setOwner(f, mode)
	}
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func (m *manager) rename(from, to string) error {
	if err := m.before("rename " + from + " " + to); err != nil {
		return err
	}
	return os.Rename(from, to)
}

func (m *manager) delete(path string) error { return os.Remove(path) }

// syncDirs makes the names of the files last. Should it fail, only losing
// power now could bring the old ones back, and install copes with that.
func (m *manager) syncDirs() {
	for _, f := range m.files() {
		if d, err := os.Open(filepath.Dir(f.path)); err == nil {
			d.Sync()
			d.Close()
		}
	}
}

// lock keeps other commands from changing the service until unlock is called.
// An installation goes on when its terminal is gone, so the user may well run
// the next command too early. Without the program's directory, there is nothing
// to lock.
func (m *manager) lock() (unlock func(), err error) {
	path := filepath.Join(filepath.Dir(m.program.path), lockName)
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0o600)
		if errors.Is(err, fs.ErrNotExist) {
			return func() {}, nil
		}
		if err != nil {
			return nil, err
		}
		if err := filelock.TryLock(f); err != nil {
			f.Close()
			if err == filelock.ErrLocked {
				return nil, ErrBusy
			}
			return nil, err
		}
		// Whoever had the lock may have removed the file since it was opened.
		opened, openedErr := f.Stat()
		there, thereErr := os.Lstat(path)
		if openedErr == nil && thereErr == nil && os.SameFile(opened, there) {
			return func() {
				m.remove(path)
				filelock.Unlock(f)
				f.Close()
			}, nil
		}
		f.Close()
	}
}

// linked reports whether the polynet command is the link that makeLink
// creates. It can lead nowhere, if removing Polynet was interrupted.
func (m *manager) linked() bool {
	target, err := os.Readlink(m.link)
	return err == nil && target == m.program.path
}

// makeCommand sets up the polynet command after the program at path was
// installed. Homebrew has a command of its own, which its upgrades change. With
// a second one that the shell finds first, `sudo polynet install` after an
// upgrade would install the old version again.
func (m *manager) makeCommand(path string) error {
	if m.Received {
		return nil
	}
	if !fromHomebrew(path) {
		return m.makeLink()
	}
	m.removeLink()
	return nil
}

// checkLinkDir returns an error if someone other than root could replace the
// directory with the polynet command by a link to another one, and so have
// root create or remove a file called polynet there. That they can write in the
// directory itself is no problem, and is so with Homebrew on Intel Macs: they
// decide anyway what the commands in it are, and links in it are not followed.
func (m *manager) checkLinkDir() error {
	return m.checkDir(filepath.Dir(filepath.Dir(m.link)))
}

// removeLink removes the polynet command if it is the link that makeLink
// creates.
func (m *manager) removeLink() error {
	if !m.linked() {
		return nil
	}
	if err := m.checkLinkDir(); err != nil {
		return err
	}
	return m.remove(m.link)
}

// fromHomebrew reports whether the program at path is one that Homebrew
// installed: those are all in a directory called Cellar.
func fromHomebrew(path string) bool {
	path, err := filepath.EvalSymlinks(path)
	return err == nil && strings.Contains(path, "/Cellar/")
}

// makeLink creates the polynet command, unless something else is there.
func (m *manager) makeLink() error {
	if m.linked() {
		return nil
	}
	if exists(m.link) {
		return fmt.Errorf("%s is something else, so it was left alone. The installed program is %s", m.link, m.program.path)
	}
	if err := m.checkLinkDir(); err != nil {
		return err
	}
	if dir := filepath.Dir(m.link); !exists(dir) {
		if err := m.makeDir(dir); err != nil {
			return err
		}
	}
	if err := m.before("symlink " + m.link); err != nil {
		return err
	}
	return os.Symlink(m.program.path, m.link)
}
