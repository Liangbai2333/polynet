package service

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/osnet/wintun"
)

// manager changes the service. Tests give it other folders and their own
// services.
type manager struct {
	Options

	program, dll file

	// own says that everything belongs to the account of this process, not to the
	// administrators. Folders are checked up to top, the root of the disk.
	own bool
	top string

	services services
	settings settings // what load gives the service
	old      settings // what it had before

	path     searchPath
	firewall firewall
	cleanDNS func() error
	console  *console

	// deleteAtBoot has Windows delete a file, or an empty folder, the next time that
	// it starts.
	deleteAtBoot func(path string)

	// try checks that a program runs, and that it is version. versionOf returns
	// the version of a program, or "" if it does not say one.
	try       func(ctx context.Context, program, version string) error
	versionOf func(ctx context.Context, program string) string

	ignoreSignals func()

	// before is called before each change of the system. With an error, the change
	// is not made.
	before func(change string) error

	// backup is the configuration file as the old version left it. keepBackup
	// says that its copy is of use although the installation is over.
	backup     config.Backup
	keepBackup bool

	// emptied says that nothing is left in the program's folder, which goes too.
	emptied bool
}

func (m *manager) hasService() (bool, error) {
	r, err := m.services.report()
	return r.there, err
}

func (m *manager) daemons() ([]int, error) {
	r, err := m.services.report()
	if err != nil || r.pid == 0 {
		return nil, err
	}
	return []int{r.pid}, nil
}

func (m *manager) companion() (file, []byte) { return m.dll, wintun.DLL }

func (m *manager) settled() (bool, error) {
	c, there, err := m.services.settings()
	return there && c.equal(ownSettings(m.program.path)), err
}

// running reports whether the daemon runs, and has not been told to stop. If
// Windows waits before it starts it again, starting it is quicker.
func (m *manager) running(context.Context) (bool, error) {
	r, err := m.services.report()
	return r.state == svc.Running || r.state == svc.StartPending, err
}

// unload stops the service, and waits until the daemon is gone. It reports whether
// Windows was running it, which it need not. It is not started again before load
// or the next boot, also if the daemon has to be killed.
func (m *manager) unload(ctx context.Context) (loaded bool, err error) {
	r, err := m.services.report()
	if err != nil || !r.there {
		return false, err
	}
	loaded = r.state != svc.Stopped || r.failed
	if m.old.command == "" {
		m.old, _, _ = m.services.settings()
	}
	if err := m.before("stop the service"); err != nil {
		return loaded, err
	}
	if err := m.services.markStopped(true); err != nil {
		return loaded, fmt.Errorf("telling Windows not to start the service again: %w", err)
	}
	return loaded, m.gone(ctx)
}

// gone waits until no daemon is left. Unlike macOS, Windows does not kill one that
// takes too long.
func (m *manager) gone(ctx context.Context) error {
	for start := time.Now(); ; {
		r, err := m.services.report()
		if err != nil {
			return err
		}
		if r.state == svc.Stopped && r.pid == 0 {
			return nil
		}
		switch took := time.Since(start); {
		case took >= stopTimeout:
			return fmt.Errorf("the daemon, process %d, is still there after %v", r.pid, stopTimeout)
		case took >= exitTimeout && r.pid != 0:
			if err := m.before("kill the daemon"); err == nil {
				m.services.end(r.pid)
			}
		default:
			// It does not listen while it starts, so this can take several times.
			m.services.stop()
		}
		if err := sleep(ctx, pollInterval); err != nil {
			return err
		}
	}
}

// restoreSettings has load give the service what it had before unload, but not
// that Windows does not start it. After an error there, it is what this version
// wants, with which all versions so far run.
func (m *manager) restoreSettings() {
	if m.old.command != "" {
		m.settings = m.old
		m.settings.start = mgr.StartAutomatic
	}
}

// load has Windows start the service, now and at every boot.
func (m *manager) load(ctx context.Context) error {
	if err := m.before("set the service up"); err != nil {
		return err
	}
	for start := time.Now(); ; {
		err := m.services.configure(m.settings)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
			return &RefusedError{fmt.Errorf("setting the service up: %w", err)}
		}
		if time.Since(start) >= loadTimeout {
			return &RefusedError{fmt.Errorf("the service that was removed is still there: %w. "+
				"Close the Services window and Task Manager, or restart the computer, and try again", err)}
		}
		if err := sleep(ctx, pollInterval); err != nil {
			return err
		}
	}
	if err := m.before("start the service"); err != nil {
		return err
	}
	for start := time.Now(); ; {
		err := m.services.start()
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
			return &RefusedError{fmt.Errorf("starting the service: %w", err)}
		}
		// Windows was about to start it again. That one ends at once and never
		// says that it is ready; see stoppedKey. If it does, somebody else has
		// started the service.
		if r, err := m.services.report(); err == nil && r.state == svc.Running || time.Since(start) >= loadTimeout {
			break
		}
		if err := sleep(ctx, pollInterval); err != nil {
			return err
		}
	}
	if err := m.services.markStopped(false); err != nil {
		return fmt.Errorf("telling Windows to start the service again when it ends: %w", err)
	}
	return nil
}

// cleanSystem removes what a daemon has left in the system's DNS settings and the
// firewall if it had to be killed. A daemon that runs needs that.
func (m *manager) cleanSystem() error {
	if _, err := m.Answering(context.Background()); err == nil {
		return nil // it is not the service's
	}
	if err := m.before("clean the system up"); err != nil {
		return err
	}
	return errors.Join(m.cleanDNS(), m.firewall.closeInbound())
}

// removeSystem removes everything except the files: what a daemon left, the
// firewall's rule, the folder in PATH, and the service. It goes on after errors.
func (m *manager) removeSystem() (found bool, err error) {
	errs := []error{m.cleanSystem()}
	if err = m.before("remove the firewall's rule"); err == nil {
		err = m.firewall.remove(m.program.path)
	}
	errs = append(errs, err)
	found, err = m.removeCommand()
	errs = append(errs, err)
	there, err := m.hasService()
	errs = append(errs, err)
	if there {
		if err = m.before("delete the service"); err == nil {
			err = m.services.remove()
		}
		errs = append(errs, err)
	}
	return found || there, errors.Join(errs...)
}

// openFirewall lets other devices connect to the program.
func (m *manager) openFirewall() error {
	if err := m.before("add the firewall's rule"); err != nil {
		return err
	}
	return m.firewall.allow(m.program.path)
}

func (m *manager) discard() error {
	_, err := m.removeSystem()
	return errors.Join(err, m.remove(m.program.path, m.program.previous, m.dll.path, m.dll.previous))
}

func (m *manager) removeAll(ctx context.Context) (found bool, err error) {
	if there, err := m.hasService(); err != nil {
		return false, err
	} else if there {
		m.progress("Stopping the daemon. This can take %d seconds.", int(exitTimeout.Seconds()))
	}
	loaded, err := m.unload(ctx)
	if err != nil {
		return loaded, err
	}
	found, err = m.removeSystem()
	errs := []error{err}
	var paths []string
	for _, f := range m.files() {
		paths = append(paths, f.path, f.previous, f.next)
	}
	if m.Config != "" {
		paths = append(paths, config.BackupPath(m.Config))
	}
	for _, path := range paths {
		found = found || exists(path)
		errs = append(errs, m.remove(path))
	}
	m.removeFolder()
	if err := errors.Join(errs...); err != nil {
		return found, fmt.Errorf("%w; run this command again to remove the rest", err)
	}
	return found, nil
}

// setUp prepares cmd to run a program in System32, as the service does, and with
// no more of an environment than Windows needs to find its folders.
func setUp(cmd *exec.Cmd) {
	if dir, err := windows.GetSystemDirectory(); err == nil {
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + dir, "SystemRoot=" + filepath.Dir(dir), "SystemDrive=" + filepath.VolumeName(dir)}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}

// close ends what newManager and ignoreSignals have begun.
func (m *manager) close() {
	m.services.close()
	m.console.back()
}
