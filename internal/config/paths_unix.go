//go:build unix

package config

import (
	"errors"
	"path/filepath"
	"runtime"
)

func devSocket(dir string) string { return filepath.Join(dir, "polynet.sock") }

func systemPaths() (Paths, error) {
	switch runtime.GOOS {
	case "darwin":
		return Paths{
			Config: "/Library/Application Support/Polynet/config.json",
			State:  "/Library/Application Support/Polynet/state",
			Log:    "/Library/Logs/Polynet/polynet.log",
			Socket: "/var/run/polynet.sock",
		}, nil
	case "linux":
		return Paths{
			Config: "/etc/polynet/config.json",
			State:  "/var/lib/polynet/state",
			Log:    "/var/log/polynet/polynet.log",
			Socket: "/run/polynet.sock",
		}, nil
	}
	return Paths{}, errors.New("config: no default paths on " + runtime.GOOS)
}
