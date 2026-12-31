//go:build unix

package service

import "context"

// Run calls daemon, which runs until ctx is done, and returns what it returns.
//
// On Windows, a process that the system has started as the service has to talk to
// it, and Run does that: it says that the service is running as soon as daemon
// calls ready, and ends ctx when the service is to stop. On other systems, ready
// means nothing.
func Run(ctx context.Context, daemon func(ctx context.Context, ready func()) error) error {
	return daemon(ctx, func() {})
}
