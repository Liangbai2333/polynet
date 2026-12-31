package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Options are what the functions that change the service need from their
// caller.
type Options struct {
	// Answering returns the version of the daemon that answers at the local
	// API, and an error if none does. It must not take longer than a few
	// seconds.
	//
	// A daemon that waits for a valid configuration file does not count as one that
	// answers. The error has the problems of the file then, as a *problem.Error.
	Answering func(context.Context) (string, error)

	// Progress is called with a line of text before each step that can take a
	// while. Nil means that nobody wants to know.
	Progress func(string)

	// Config is the path of the configuration file, which goes back to what it
	// was together with the program. The file need not exist. "" means that
	// there is none to take care of. Only Install and Uninstall use it.
	Config string

	// AllowOlder has Install put an earlier version in the place of a later
	// one.
	AllowOlder bool

	// Received says that the daemon of the installed service took the program
	// from a client, and started Install to replace itself. So clients, who can
	// be other users than root, choose the moment. They can also keep the daemon
	// from answering, with many connections, and Install must not take that for a
	// version that does not work:
	//
	//   - There has to be a service, whose version is known. Install returns
	//     ErrNotInstalled if somebody has removed it in the meantime.
	//   - If the new version does not start, Install goes back to the version in
	//     place, not to one that an interrupted installation kept: the daemon
	//     did answer.
	//   - The polynet command stays as it is. The path of the program does not
	//     say whether it was Homebrew's.
	Received bool
}

// Installed is what Install did.
type Installed struct {
	// Unchanged means that this version was installed and running before, so
	// that nothing happened to the daemon.
	Unchanged bool

	// NoCommand says why there is no polynet command that leads to the
	// installed program. It is nil if there is one, if Homebrew has its own, or
	// with Options.Received.
	NoCommand error

	// NoFirewall says why Windows's firewall may keep other devices from
	// connecting to the program. Polynet works without that, but not as fast. It is
	// nil on other systems.
	NoFirewall error
}

var (
	// ErrNotInstalled is returned by Start and Stop.
	ErrNotInstalled = errors.New("the Polynet service is not installed; install it first with " + privilege.Command("polynet install"))

	// ErrOtherDaemon means that a daemon runs that is not the service's.
	ErrOtherDaemon = errors.New("another Polynet daemon is running, not started by the system; stop it first, for example with Ctrl-C where 'polynet daemon' runs")

	// ErrBusy means that another command is changing the service.
	ErrBusy = errors.New("another command is installing, removing, starting or stopping Polynet; try again in a minute")
)

// OlderError means that a later version is installed than the one to install, and
// that nothing has changed.
type OlderError struct {
	Installed, Version string // Version is the one to install
}

func (e *OlderError) Error() string {
	return fmt.Sprintf("nothing was changed, because version %s is installed, which is later than this one, %s. "+
		"To go back to this one all the same, run %s", e.Installed, e.Version, privilege.Command("polynet install --allow-older"))
}

// RefusedError means that the system did not take on the service.
type RefusedError struct{ Err error }

func (e *RefusedError) Error() string { return e.Err.Error() }
func (e *RefusedError) Unwrap() error { return e.Err }

// StartError means that the system started the daemon, but that it did not
// answer in time, or not for long.
type StartError struct {
	Version string // the one to install, or "" if it was installed before
	Err     error

	// Problems are what is wrong with the configuration file, if the daemon waits
	// until it is valid. The text of the error does not have them.
	Problems []problem.Problem
}

func (e *StartError) Error() string { return e.Err.Error() }
func (e *StartError) Unwrap() error { return e.Err }

// Install makes the program at path, whose daemon answers with version, the
// one that the system runs. It installs the service, or replaces the version
// that is installed. It needs root, or an administrator's rights in full.
//
// If a later version is installed, nothing happens, and the error is an
// OlderError. Options.AllowOlder prevents that. It takes two versions that can be
// compared; see update.Newer.
//
// If the new version does not start, the one before runs again, with the
// configuration file as that version left it, and the error says so. Nothing is
// left of a first installation that fails. Should that not work either, the error
// says so too, but wraps only the first one. Install can be repeated, also after
// it was interrupted at any point.
//
// From the moment it stops the running daemon, the process ignores the signals
// that would end it, until it exits: the user may be connected through that
// daemon.
func Install(ctx context.Context, path, version string, opts Options) (Installed, error) {
	m, err := newManager(opts)
	if err != nil {
		return Installed{}, err
	}
	defer m.close()
	return m.install(ctx, path, version)
}

// Uninstall stops the daemon and removes the service, the program and the
// polynet command. It reports whether there was anything to remove. The
// configuration, the state and the logs stay. It needs root, and ignores
// signals like Install.
func Uninstall(ctx context.Context, opts Options) (found bool, err error) {
	m, err := newManager(opts)
	if err != nil {
		return false, err
	}
	defer m.close()
	return m.uninstall(ctx)
}

// Start starts the installed service and waits until the daemon answers. It
// reports whether it was running before. It needs root.
func Start(ctx context.Context, opts Options) (already bool, err error) {
	m, err := newManager(opts)
	if err != nil {
		return false, err
	}
	defer m.close()
	return m.start(ctx)
}

// Stop stops the service until the next start or boot, and waits until the
// daemon is gone. It reports whether it was stopped before. It needs root.
func Stop(ctx context.Context, opts Options) (already bool, err error) {
	m, err := newManager(opts)
	if err != nil {
		return false, err
	}
	defer m.close()
	return m.stop(ctx)
}
