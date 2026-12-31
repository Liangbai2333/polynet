package easytier

import (
	"errors"
	"syscall"
	"time"

	"tailscale.com/net/netmon"
)

// retryRead calls read, which is netmon.DefaultRoute, but doesn't give up while
// the system's routing table grows. netmon asks the system for the size of the
// table before it reads it, and the read fails if the table no longer fits.
// Polynet adds many routes at once when a network with many devices connects.
func retryRead(read func() (netmon.DefaultRouteDetails, error)) (netmon.DefaultRouteDetails, error) {
	const tries = 10
	for try := 1; ; try++ {
		route, err := read()
		if try == tries || !errors.Is(err, syscall.ENOMEM) {
			return route, err
		}
		time.Sleep(5 * time.Millisecond)
	}
}
