package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/update"
)

// The steps of installing, updating, starting, stopping and removing the service
// are in this file, and are the same on every system (docs/decisions.md ADR-035,
// ADR-041). The files for each system have the type manager, and what a step does
// there. The methods of manager that every system has are:
//
//	prepareDir   checks where the program goes, and makes the directory
//	lock         keeps other commands away
//	hasService   whether the system knows of the service
//	companion    the file that the service needs besides the program
//	settled      whether the system has the service as this version wants it
//	restoreSettings   has load make that what it was before
//	files        the program and its companion
//	inPlace, write, rename, delete, syncDirs       look at and change files
//	daemons, running, unload, gone, load           ask about, stop and start the service
//	cleanSystem  undoes what a daemon that was killed left in the system
//	makeCommand  makes the polynet command work
//	openFirewall lets other devices connect to the program
//	discard      undoes a first installation
//	removeAll    removes everything that installing puts somewhere
//	close        ends what a command needed only while it was at work

const (
	// exitTimeout is how long the daemon may take to stop before it is killed. The
	// daemon gives up by itself after 15 seconds.
	exitTimeout = 20 * time.Second

	// stopTimeout is when to stop waiting for the daemon to be gone.
	stopTimeout = exitTimeout + 10*time.Second

	// startTimeout is how long the daemon may take to answer, and steadyTime
	// how long it then has to keep answering, within startTimeout.
	startTimeout = 30 * time.Second
	steadyTime   = 3 * time.Second

	// loadTimeout is how long the system may refuse to start the service.
	loadTimeout = 5 * time.Second

	// tryTimeout is how long the new program may take to say its version.
	// The system checks a program before it runs for the first time.
	tryTimeout = 30 * time.Second

	pollInterval = 200 * time.Millisecond
)

func (m *manager) progress(format string, args ...any) {
	if m.Progress != nil {
		m.Progress(fmt.Sprintf(format, args...))
	}
}

func (m *manager) install(ctx context.Context, path, version string) (res Installed, err error) {
	undo, err := m.prepareDir()
	defer func() {
		if err != nil {
			undo()
		}
	}()
	if err != nil {
		return res, err
	}
	unlock, err := m.lock()
	if err != nil {
		return res, err
	}
	defer unlock()
	if m.Received {
		if there, err := m.installed(); err != nil {
			return res, err
		} else if !there {
			return res, ErrNotInstalled
		}
	}

	running, err := m.Answering(ctx)
	answering := err == nil
	if answering || waits(err) != nil {
		if pids, err := m.daemons(); err != nil {
			return res, err
		} else if len(pids) == 0 {
			return res, ErrOtherDaemon
		}
	}
	src, err := os.Open(path)
	if err != nil {
		return res, err
	}
	defer src.Close()
	companion, content := m.companion()
	sameProgram, err := m.inPlace(m.program, src)
	if err != nil {
		return res, err
	}
	sameCompanion, err := m.inPlace(companion, bytes.NewReader(content))
	if err != nil {
		return res, err
	}
	settled, err := m.settled()
	if err != nil {
		return res, err
	}
	if sameProgram && sameCompanion && settled && answering && running == version {
		m.clean() // after an installation that was interrupted at the end
		return Installed{Unchanged: true, NoCommand: m.makeCommand(path), NoFirewall: m.openFirewall()}, nil
	}
	// Not before locking: another command may have installed a later version right
	// before this one got its turn.
	if !m.AllowOlder {
		installed := running
		if !answering && !sameProgram && m.program.exists() {
			m.progress("Checking the installed version.")
			installed = m.versionOf(ctx, m.program.path)
		}
		// A program that does not say its version is broken, and this is the
		// way to repair it. But the one that received this version was not.
		if m.Received && installed == "" && !sameProgram {
			return res, errors.New("nothing was changed, because the installed program does not say which version it is")
		}
		if update.Newer(installed, version) {
			return res, &OlderError{installed, version}
		}
	}

	// An interrupted installation may have left files. What it put in place
	// need not work, but the version before that, which it kept, does. So that
	// one is of no use only if the version in place answers, now or when it
	// received this one.
	//
	// A copy of the configuration file that it left is never of use; see backUp.
	if err := m.remove(m.program.next, companion.next); err != nil {
		return res, err
	}
	if answering || m.Received {
		if err := m.remove(m.program.previous, companion.previous); err != nil {
			return res, err
		}
	}
	defer func() {
		if err != nil {
			m.remove(m.program.next, companion.next)
			if !m.keepBackup {
				m.removeBackup()
			}
		}
	}()
	if !sameProgram {
		m.progress("Checking version %s.", version)
		if _, err := src.Seek(0, 0); err != nil {
			return res, err
		}
		if err := m.write(m.program.next, src, m.program.mode); err != nil {
			return res, err
		}
		if err := m.try(ctx, m.program.next, version); ctx.Err() != nil {
			return res, ctx.Err()
		} else if err != nil {
			return res, fmt.Errorf("%s cannot be installed: %w", path, err)
		}
	}
	if !sameCompanion {
		if err := m.write(companion.next, bytes.NewReader(content), companion.mode); err != nil {
			return res, err
		}
	}

	m.ignoreSignals()
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if err := m.replace(context.WithoutCancel(ctx), version); err != nil {
		return res, err
	}
	m.clean()
	return Installed{NoCommand: m.makeCommand(path), NoFirewall: m.openFirewall()}, nil
}

// try runs the program and checks that it is version. A program for another
// processor, an incomplete one or one with a broken signature does not run.
func try(ctx context.Context, program, version string) error {
	first, err := askVersion(ctx, program)
	switch {
	case strings.HasSuffix(first, " "+version):
		return nil
	case err != nil:
		if exit := new(exec.ExitError); errors.As(err, &exit) && len(exit.Stderr) > 0 {
			return fmt.Errorf("it does not run: %w: %s", err, bytes.TrimSpace(exit.Stderr))
		}
		return fmt.Errorf("it does not run: %w", err)
	}
	return fmt.Errorf("it is not version %s, but says %q; if it was just updated, try again", version, first)
}

// versionOf returns the version that the program says it is, "" if it does not
// say one. Versions with a space in them cannot be compared anyway.
func versionOf(ctx context.Context, program string) string {
	first, _ := askVersion(ctx, program)
	return first[strings.LastIndexByte(first, ' ')+1:]
}

// askVersion returns the first line of what the program says to `version`: some
// words and its version. The error need not mean that it does not run, because
// its exit code also depends on the daemon that is running.
func askVersion(ctx context.Context, program string) (first string, err error) {
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "version")
	setUp(cmd)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	first, _, _ = strings.Cut(string(out), "\n")
	return first, err
}

// replace stops the daemon, puts the new files in place and starts the new
// version. If that fails, it goes back. Interrupted at any point, it leaves
// files that the system can start at the next boot, and that install can go on
// from.
func (m *manager) replace(ctx context.Context, version string) error {
	old, err := m.installed()
	if err != nil {
		return err
	}
	if old {
		if err := m.backUp(); err != nil {
			return fmt.Errorf("nothing was changed, because the configuration file could not be copied: %w", err)
		}
		m.progress("Stopping the daemon. This can take %d seconds.", int(exitTimeout.Seconds()))
	}
	if _, err := m.unload(ctx); err != nil {
		err = fmt.Errorf("the running version could not be stopped, so it was not replaced: %w", err)
		if old {
			// This can work without an effect; see gone.
			m.load(ctx)
			err = fmt.Errorf("%w. If Polynet does not run now, try %s, or restart the computer", err, privilege.Command("polynet start"))
		}
		return err
	}
	if old {
		// Until it was gone, the old version could still change the file.
		// Without this copy, there is the one from before.
		m.backUp()
	}
	changed := false
	for _, f := range m.files() {
		replaced, err := m.place(f)
		if err != nil {
			return m.goBack(ctx, old, fmt.Errorf("version %s could not be put in place: %w", version, err))
		}
		changed = changed || replaced || exists(f.previous)
	}
	m.syncDirs()

	m.progress("Starting version %s.", version)
	starting, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	err = m.load(starting)
	if err == nil {
		_, err = m.wait(starting, version, steadyTime)
	}
	if err == nil {
		return nil
	}
	next := whatNext(err)
	err = fmt.Errorf("version %s did not start: %w%s", version, err, whereToLook(err))
	if !changed {
		return fmt.Errorf("%w. It was installed before, so there is no other version to go back to. %s", err, next)
	}
	return m.goBack(ctx, old, err)
}

// goBack undoes replace after cause, and returns an error that also says what
// is running now. Without an old version, it removes everything.
func (m *manager) goBack(ctx context.Context, old bool, cause error) error {
	if !old {
		m.progress("That did not work. Removing it again.")
		_, err := m.unload(ctx)
		if err = errors.Join(err, m.discard()); err != nil {
			return fmt.Errorf("%w. Not everything could be removed again: %v. Run %s to try once more", cause, err, privilege.Command("polynet uninstall"))
		}
		return fmt.Errorf("%w. Nothing is installed now", cause)
	}
	m.progress("That did not work. Going back to the version before.")
	// Should the new daemon hang, the old files can be put back all the same.
	_, stopErr := m.unload(ctx)
	// The configuration goes first, so that the old program is never in place with
	// settings that it does not know, wherever this is interrupted.
	switch changed, err := m.restoreConfig(); {
	case changed:
		cause = fmt.Errorf("%w. The configuration file is again as it was before; anything that was changed in it since then is undone", cause)
	case err != nil:
		cause = fmt.Errorf("%w. The configuration file could not be put back as it was: %v. The version before may not know every setting in it", cause, err)
		if path := config.BackupPath(m.Config); exists(path) {
			m.keepBackup = true
			cause = fmt.Errorf("%w; a copy from then is %s", cause, path)
		}
	}
	for _, f := range m.files() {
		if exists(f.previous) {
			if err := m.rename(f.previous, f.path); err != nil {
				return fmt.Errorf("%w. The version before could not be put back: %v. Polynet is not running now; run %s again", cause, err, privilege.Command("polynet install"))
			}
			// It stays if both names were for the same file.
			m.remove(f.previous)
		}
	}
	m.restoreSettings()
	m.syncDirs()
	starting, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	err := stopErr
	if err == nil {
		err = m.load(starting)
	}
	if err != nil {
		return fmt.Errorf("%w. The version before is installed again, but could not be started: %v. Polynet is not running now; try %s, or restart the computer", cause, err, privilege.Command("polynet start"))
	}
	version, err := m.wait(starting, "", steadyTime)
	if err != nil {
		return fmt.Errorf("%w. The version before is installed again, but does not run either: %v. %s", cause, err, whatNext(err))
	}
	return fmt.Errorf("%w. The version before, %s, is running again", cause, version)
}

// clean removes what installing needs only while it is at work. Anything that
// stays is for the next installation to remove.
func (m *manager) clean() {
	for _, f := range m.files() {
		m.remove(f.previous, f.next)
	}
	m.removeBackup()
}

func (m *manager) uninstall(ctx context.Context) (found bool, err error) {
	unlock, err := m.lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	m.ignoreSignals()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	return m.removeAll(context.WithoutCancel(ctx))
}

func (m *manager) start(ctx context.Context) (already bool, err error) {
	if there, err := m.installed(); err != nil {
		return false, err
	} else if !there {
		return false, ErrNotInstalled
	}
	unlock, err := m.lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	if _, err := m.Answering(ctx); err == nil || waits(err) != nil {
		if pids, err := m.daemons(); err != nil {
			return false, err
		} else if len(pids) == 0 {
			return false, ErrOtherDaemon
		}
	}
	if already, err = m.running(ctx); err != nil {
		return false, err
	}
	if !already {
		m.progress("Starting the daemon.")
		if err := m.gone(ctx); err != nil {
			return false, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	if !already {
		if err := m.load(ctx); err != nil {
			return false, err
		}
	}
	if _, err := m.wait(ctx, "", 0); err != nil {
		return already, fmt.Errorf("the daemon did not start: %w%s. %s", err, whereToLook(err), whatNext(err))
	}
	return already, nil
}

func (m *manager) stop(ctx context.Context) (already bool, err error) {
	if there, err := m.hasService(); err != nil {
		return false, err
	} else if !there {
		return false, ErrNotInstalled
	}
	unlock, err := m.lock()
	if err != nil {
		return false, err
	}
	defer unlock()
	m.progress("Stopping the daemon. This can take %d seconds.", int(exitTimeout.Seconds()))
	loaded, err := m.unload(ctx)
	if err == nil {
		err = m.cleanSystem()
	}
	return !loaded, err
}

// waits returns the problems of the configuration file if err, of
// Options.Answering, says that a daemon waits for a valid one.
func waits(err error) []problem.Problem {
	if e, ok := errors.AsType[*problem.Error](err); ok {
		return e.Problems
	}
	return nil
}

// inConfig reports whether err, of wait, is about the configuration file.
func inConfig(err error) bool {
	e, ok := errors.AsType[*StartError](err)
	return ok && len(e.Problems) > 0
}

// whereToLook and whatNext are the ends of messages about err, of a daemon that did
// not start.
func whereToLook(err error) string {
	if inConfig(err) {
		return ""
	}
	return fmt.Sprintf(" (%s may show why)", privilege.Command("polynet logs"))
}

func whatNext(err error) string {
	if inConfig(err) {
		return "It starts by itself once the file is valid"
	}
	return "The system keeps trying to start it"
}

// wait waits until the daemon has answered for as long as steady, with version
// unless that is "", and returns its version. ctx, which has a deadline of
// startTimeout, says when to give up. It does so at once if the daemon says that it
// waits for a valid configuration file.
//
// The service has been started, or runs already, and before a new version is
// started, no process of the old one is left. So a process that the service has now
// is the one to wait for.
func (m *manager) wait(ctx context.Context, version string, steady time.Duration) (string, error) {
	var since time.Time // zero while it does not answer
	failure := fmt.Errorf("it did not answer within %v", startTimeout)
	for {
		v, err := m.Answering(ctx)
		if problems := waits(err); problems != nil {
			// Without a process, it is another daemon that says so.
			if pids, err := m.daemons(); err == nil && len(pids) > 0 {
				return "", &StartError{version, errors.New("its configuration file is not valid"), problems}
			}
		}
		switch {
		case err != nil && !since.IsZero():
			failure = errors.New("it answered, but not for long")
			since = time.Time{}
		case err != nil:
		case version != "" && v != version:
			failure = fmt.Errorf("version %s answered instead", v)
			since = time.Time{}
		default:
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) >= steady {
				return v, nil
			}
		}
		switch err := sleep(ctx, pollInterval); {
		case errors.Is(err, context.DeadlineExceeded):
			return "", &StartError{Version: version, Err: failure}
		case err != nil:
			return "", err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// runs reports whether pid is a daemon of the service.
func (m *manager) runs(pid int) bool {
	pids, err := m.daemons()
	return err == nil && slices.Contains(pids, pid)
}

func (m *manager) cleanUp() error {
	unlock, err := m.lock()
	if err != nil {
		return err
	}
	defer unlock()
	var errs []error
	for _, f := range m.files() {
		errs = append(errs, m.remove(f.previous, f.next))
	}
	return errors.Join(errs...)
}

// installed reports whether there is a service with its program.
func (m *manager) installed() (bool, error) {
	there, err := m.hasService()
	return there && m.program.exists(), err
}

// file is one of the files that make up the service.
type file struct {
	path string
	mode fs.FileMode // on Windows, access lists take its place

	// next is the new version before it is put in place, and previous the old
	// one after that. Both are only there while something is being installed,
	// and in the program's directory, where only root can write and launchd
	// does not look for services.
	next, previous string
}

func (f file) exists() bool { return exists(f.path) }

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func digest(r io.Reader) ([]byte, error) {
	h := sha256.New()
	_, err := io.Copy(h, r)
	return h.Sum(nil), err
}

// place puts the new version of f in its place, if there is one, and reports
// whether there was. It keeps the old one as f.previous, unless a version is
// kept there already. There is never a moment without a file at f.path.
func (m *manager) place(f file) (replaced bool, err error) {
	if !exists(f.next) {
		return false, nil
	}
	if f.exists() && !exists(f.previous) {
		if err := m.before("link " + f.path + " " + f.previous); err != nil {
			return false, err
		}
		if err := os.Link(f.path, f.previous); err != nil {
			return false, err
		}
	}
	return true, m.rename(f.next, f.path)
}

// remove removes files and empty directories. It is no error if there are
// none, and it goes on after errors.
func (m *manager) remove(paths ...string) error {
	var errs []error
	for _, path := range paths {
		if !exists(path) {
			continue
		}
		err := m.before("remove " + path)
		if err == nil {
			err = m.delete(path)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// backUp copies the configuration file, for restoreConfig.
//
// The copy takes the place of one that an interrupted installation left, although
// a program that such an installation kept stays. The two are not alike. A program
// that was put in place need not work, but the configuration file in place is
// never the worse one: a new version writes to it only when the user changes a
// setting, and users can edit it too. So whatever is different from an old copy is
// what the user wanted later, and going back to the copy would lose that without a
// word. Should the kept program not know one of those settings, it does not start,
// and says which one it is.
func (m *manager) backUp() error {
	m.keepBackup = false
	if m.Config == "" {
		return nil
	}
	if err := m.beforeConfig("copy "); err != nil {
		return err
	}
	backup, err := config.TakeBackup(m.Config)
	if err == nil {
		m.backup = backup
	}
	return err
}

// restoreConfig makes the configuration file what it was at the last backUp, and
// reports whether it was different.
func (m *manager) restoreConfig() (changed bool, err error) {
	if m.Config == "" {
		return false, nil
	}
	if err := m.beforeConfig("restore "); err != nil {
		return false, err
	}
	return m.backup.Restore()
}

// beforeConfig is before for the configuration file and its copy, if there is
// one of them.
func (m *manager) beforeConfig(change string) error {
	if !exists(m.Config) && !exists(config.BackupPath(m.Config)) {
		return nil
	}
	return m.before(change + m.Config)
}

func (m *manager) removeBackup() {
	if m.Config != "" {
		m.remove(config.BackupPath(m.Config))
	}
}
