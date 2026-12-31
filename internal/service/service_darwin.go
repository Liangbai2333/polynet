package service

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"time"
)

const (
	// Only root can write to these directories, unlike those of Homebrew.
	programPath = "/Library/PrivilegedHelperTools/polynet"
	plistPath   = "/Library/LaunchDaemons/" + label + ".plist"

	commandPath = "/usr/local/bin/polynet"

	launchctl = "/bin/launchctl"

	// launchctlTimeout is only for a launchctl that hangs. It normally returns
	// at once.
	launchctlTimeout = time.Minute
)

func newManager(opts Options) (*manager, error) {
	m := &manager{
		Options: opts, uid: 0, gid: 0, top: "/",
		launchctl:     runLaunchctl,
		daemons:       func() ([]int, error) { return daemons(programPath, 1, 0) },
		try:           try,
		versionOf:     versionOf,
		ignoreSignals: ignoreSignals,
		before:        func(string) error { return nil },
	}
	m.setPaths(programPath, plistPath, commandPath)
	return m, nil
}

func runLaunchctl(ctx context.Context, args ...string) (exitCode int, output string, err error) {
	ctx, cancel := context.WithTimeout(ctx, launchctlTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, launchctl, args...).CombinedOutput()
	if exit := new(exec.ExitError); errors.As(err, &exit) && exit.Exited() {
		return exit.ExitCode(), string(out), nil
	}
	return 0, string(out), err
}

func status(ctx context.Context) State {
	code, out, err := runLaunchctl(ctx, "print", "system/"+label)
	switch {
	case err != nil:
		return Unknown
	case code == 0:
		return parsePrint(out)
	case code != exitNotFound:
		return Unknown
	}
	if _, err := os.Stat(plistPath); errors.Is(err, fs.ErrNotExist) {
		return NotInstalled
	} else if err != nil {
		return Unknown
	}
	return Stopped
}
