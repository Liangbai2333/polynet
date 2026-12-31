package service

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// searchPath is where Windows keeps the folders in which every user's terminals
// look for programs.
type searchPath struct {
	root     registry.Key
	key      string
	announce func() // tells the programs that run
}

const pathValue = "Path"

func systemPath() searchPath {
	return searchPath{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, announceEnvironment}
}

// changePath replaces the list of folders with what f returns, unless that is the
// same. It reports whether it did.
func (m *manager) changePath(f func(list string) string) (changed bool, err error) {
	k, err := registry.OpenKey(m.path.root, m.path.key, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer k.Close()
	// Without replacing the variables in it.
	old, kind, err := k.GetStringValue(pathValue)
	if errors.Is(err, registry.ErrNotExist) {
		old, kind = "", registry.EXPAND_SZ
	} else if err != nil {
		return false, err
	}
	list := f(old)
	if list == old {
		return false, nil
	}
	if err := m.before("change PATH"); err != nil {
		return false, err
	}
	set := k.SetExpandStringValue
	if kind == registry.SZ {
		set = k.SetStringValue
	}
	if err := set(pathValue, list); err != nil {
		return false, err
	}
	m.path.announce()
	return true, nil
}

// inFolder reports whether an entry of the list is the program's folder.
func (m *manager) inFolder(entry string) bool {
	entry = strings.TrimRight(strings.Trim(strings.TrimSpace(entry), `"`), `\`)
	return strings.EqualFold(entry, m.folder())
}

// makeCommand makes the polynet command work, by adding the program's folder to
// PATH.
func (m *manager) makeCommand(string) error {
	if m.Received {
		return nil
	}
	changed, err := m.changePath(func(list string) string {
		switch {
		case slices.ContainsFunc(strings.Split(list, ";"), m.inFolder):
			return list
		case list == "" || strings.HasSuffix(list, ";"):
			return list + m.folder()
		}
		return list + ";" + m.folder()
	})
	if err != nil {
		return fmt.Errorf("adding %s to PATH: %w. The installed program is %s", m.folder(), err, m.program.path)
	}
	if changed {
		m.progress("Terminals that are opened from now on know the polynet command.")
	}
	return nil
}

// removeCommand takes the program's folder out of PATH, and leaves everything else
// as it is. It reports whether it was there.
func (m *manager) removeCommand() (found bool, err error) {
	found, err = m.changePath(func(list string) string {
		return strings.Join(slices.DeleteFunc(strings.Split(list, ";"), m.inFolder), ";")
	})
	if err != nil {
		err = fmt.Errorf("taking %s out of PATH: %w", m.folder(), err)
	}
	return found, err
}

var procSendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")

// announceEnvironment has Explorer read the environment again, for the programs
// that it starts from now on.
func announceEnvironment() {
	const (
		broadcast     = 0xffff
		settingChange = 0x1a
		abortIfHung   = 2
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		text := windows.StringToUTF16Ptr("Environment")
		procSendMessageTimeout.Call(broadcast, settingChange, 0, uintptr(unsafe.Pointer(text)), abortIfHung, 1000, 0)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second): // a window can take a second, and there can be many
	}
}

// programFolder returns the folder for the program.
func programFolder() (string, error) {
	// Not from the environment, which whoever starts a program decides.
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "", fmt.Errorf("finding the Program Files folder: %w", err)
	}
	return filepath.Join(dir, "Polynet"), nil
}
