package config

import (
	"os"
	"path/filepath"
)

// Paths are where Polynet keeps its files (docs/architecture.md). Every path
// can be overridden, which tests do.
type Paths struct {
	Config string // the configuration file
	State  string // one subdirectory per network
	Log    string // the log file; rotated files sit next to it
	Socket string // the local API: a Unix socket, or on Windows a named pipe
}

// NetworkState returns the state directory of the named network.
func (p Paths) NetworkState(name string) string {
	return filepath.Join(p.State, name)
}

// DefaultPaths returns the system-wide paths for this OS. With dev, every
// path is under the current user's configuration directory, so the daemon
// runs without root.
func DefaultPaths(dev bool) (Paths, error) {
	if dev {
		dir, err := os.UserConfigDir()
		if err != nil {
			return Paths{}, err
		}
		dir = filepath.Join(dir, "Polynet-dev")
		return Paths{
			Config: filepath.Join(dir, "config.json"),
			State:  filepath.Join(dir, "state"),
			Log:    filepath.Join(dir, "polynet.log"),
			Socket: devSocket(dir),
		}, nil
	}
	return systemPaths()
}
