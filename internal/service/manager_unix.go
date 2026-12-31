//go:build unix

package service

import (
	"context"
	"fmt"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
)

// label is the service's name for launchd.
const label = "io.github.liangbai2333.polynet"

// Exit codes of launchctl, measured on macOS 26.5.2.
const (
	exitNoProcess  = 3   // bootout: launchd does not have the service
	exitIO         = 5   // bootstrap: refused, for many reasons
	exitInProgress = 36  // bootout: still stopping; reported for older versions, not measured
	exitNotFound   = 113 // print: launchd does not have the service
)

// manager changes the service. Tests give it other paths and their own
// launchd.
type manager struct {
	Options

	program, plist file
	link           string // the polynet command, which leads to program

	// Everything belongs to uid and gid, root and wheel. Directories are
	// checked up to top, the root directory.
	uid, gid int
	top      string

	// launchctl runs launchctl. The error is for when it did not run.
	launchctl func(ctx context.Context, args ...string) (exitCode int, output string, err error)

	// daemons returns the processes that launchd started for the service, also
	// those that are stopping.
	daemons func() ([]int, error)

	// try checks that a program runs, and that it is version. versionOf returns
	// the version of a program, or "" if it does not say one.
	try       func(ctx context.Context, program, version string) error
	versionOf func(ctx context.Context, program string) string

	ignoreSignals func()

	// before is called before each change to the file system. With an error,
	// the change is not made.
	before func(change string) error

	// backup is the configuration file as the old version left it. keepBackup
	// says that its copy is of use although the installation is over.
	backup     config.Backup
	keepBackup bool
}

func ignoreSignals() {
	signal.Ignore(syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGPIPE)
}

// plistContent is the service for launchd. docs/decisions.md ADR-035 has the
// reasons.
func plistContent(program string) []byte {
	return fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>daemon</string>
	</array>
	<key>KeepAlive</key>
	<true/>
	<key>ExitTimeOut</key>
	<integer>%d</integer>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
`, label, program, int(exitTimeout.Seconds()))
}

// unload has launchd stop the service, and waits until the daemon is gone. It
// reports whether launchd had the service, which it need not.
func (m *manager) unload(ctx context.Context) (loaded bool, err error) {
	code, out, err := m.launchctl(ctx, "bootout", "system/"+label)
	switch {
	case err != nil:
		return false, err
	case code == 0, code == exitInProgress:
		loaded = true
	case code != exitNoProcess:
		return false, commandError("bootout", code, out)
	}
	return loaded, m.gone(ctx)
}

// gone waits until no daemon is left and launchd has forgotten the service.
// launchctl bootout waits for neither. When launchctl bootstrap comes too
// early, it either fails or, worse, reports success although the service is
// gone a moment later.
func (m *manager) gone(ctx context.Context) error {
	for start := time.Now(); ; {
		pids, err := m.daemons()
		if err != nil {
			return err
		}
		if len(pids) == 0 {
			// launchd takes about 0.1 seconds after the daemon is gone.
			code, _, err := m.launchctl(ctx, "print", "system/"+label)
			if err != nil || code != 0 {
				return err
			}
		}
		if time.Since(start) >= stopTimeout {
			if len(pids) == 0 {
				return fmt.Errorf("the system has not let go of the service after %v", stopTimeout)
			}
			return fmt.Errorf("the daemon, process %d, is still there after %v", pids[0], stopTimeout)
		}
		if err := sleep(ctx, pollInterval); err != nil {
			return err
		}
	}
}

// load has launchd start the service, now and at every boot.
func (m *manager) load(ctx context.Context) error {
	// launchd refuses to start a service that is disabled. If this fails, the
	// next command says so.
	m.launchctl(ctx, "enable", "system/"+label)
	for start := time.Now(); ; {
		code, out, err := m.launchctl(ctx, "bootstrap", "system", m.plist.path)
		if err != nil || code == 0 {
			return err
		}
		// launchd may need a moment after the last daemon is gone.
		if code != exitIO || time.Since(start) >= loadTimeout {
			return &RefusedError{fmt.Errorf("%w. If polynet is turned off in System Settings > General > Login Items & Extensions, turn it on", commandError("bootstrap", code, out))}
		}
		if err := sleep(ctx, pollInterval); err != nil {
			return err
		}
	}
}

// hasService reports whether there is a plist, with which launchd starts the
// service at the next boot at the latest.
func (m *manager) hasService() (bool, error) { return m.plist.exists(), nil }

func (m *manager) companion() (file, []byte) { return m.plist, plistContent(m.program.path) }

// settled is about nothing but the plist, which says all that launchd knows.
func (m *manager) settled() (bool, error) { return true, nil }

// restoreSettings has nothing to do: the plist is one of the files that go back.
func (m *manager) restoreSettings() {}

// running reports whether launchd has the service, and has not been told to stop
// it.
func (m *manager) running(ctx context.Context) (bool, error) {
	code, out, err := m.launchctl(ctx, "print", "system/"+label)
	switch {
	case err != nil:
		return false, err
	case code != 0 && code != exitNotFound:
		return false, commandError("print", code, out)
	}
	return code == 0 && parsePrint(out) != Stopped, nil
}

// parsePrint returns the state in the output of launchctl print, for a service
// that launchd knows. Apple does not promise to keep the format, so anything
// unexpected is Unknown.
func parsePrint(out string) State {
	for line := range strings.Lines(out) {
		// Parts of the service have a state too, further to the right.
		switch value, ok := strings.CutPrefix(line, "\tstate = "); {
		case !ok:
		case strings.TrimSpace(value) == "running":
			return Running
		case strings.TrimSpace(value) == "spawn scheduled":
			return Failing
		case strings.HasPrefix(value, "SIG"):
			return Stopped // SIGTERMed: it was told to stop, and is about to
		default:
			return Unknown
		}
	}
	return Unknown
}

// cleanSystem has nothing to do: what the daemon changes goes with its process.
func (m *manager) cleanSystem() error { return nil }

func (m *manager) discard() error {
	return m.remove(m.plist.path, m.plist.previous, m.program.path, m.program.previous)
}

func (m *manager) removeAll(ctx context.Context) (found bool, err error) {
	if m.plist.exists() {
		m.progress("Stopping the daemon. This can take %d seconds.", int(exitTimeout.Seconds()))
	}
	found, err = m.unload(ctx)
	if err != nil {
		return found, err
	}
	// The plist goes first, so that no boot finds one without a program.
	paths := []string{m.plist.path, m.plist.previous, m.plist.next, m.program.path, m.program.previous, m.program.next}
	if m.Config != "" {
		paths = append(paths, config.BackupPath(m.Config))
	}
	found = found || m.linked()
	for _, path := range paths {
		found = found || exists(path)
		if err := m.remove(path); err != nil {
			return found, fmt.Errorf("%w; run this command again to remove the rest", err)
		}
	}
	if err := m.removeLink(); err != nil {
		return found, fmt.Errorf("everything is removed except %s: %w", m.link, err)
	}
	return found, nil
}

// openFirewall has nothing to do: macOS asks the user, if it is to.
func (m *manager) openFirewall() error { return nil }

// close has nothing to do.
func (m *manager) close() {}

// setUp prepares cmd to run a program like launchd does.
func setUp(cmd *exec.Cmd) {
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
}

func commandError(command string, code int, output string) error {
	return fmt.Errorf("launchctl %s failed with exit code %d: %s", command, code, strings.TrimSpace(output))
}
