// Package service runs the daemon as a service of the system, which starts it
// at boot and again when it exits (docs/decisions.md ADR-035, ADR-042): launchd on
// macOS, and the Service Control Manager on Windows. Other systems are not
// supported yet.
package service

import "context"

// State is what the system does with the daemon.
type State int

const (
	// Unknown means that this package cannot tell, also because it does not
	// support this system.
	Unknown State = iota

	// NotInstalled means that there is no service.
	NotInstalled

	// Stopped means that the service is installed, but that the system does
	// not run it before the next start or boot. The daemon may still be
	// stopping.
	Stopped

	// Running means that the daemon runs. It may not answer yet.
	Running

	// Failing means that the daemon exited by itself. The system starts it
	// again within a few seconds.
	Failing
)

func (s State) String() string {
	switch s {
	case NotInstalled:
		return "not installed"
	case Stopped:
		return "stopped"
	case Running:
		return "running"
	case Failing:
		return "failing"
	}
	return "unknown"
}

// Status returns the state of the service. It does not need root.
func Status(ctx context.Context) State { return status(ctx) }
