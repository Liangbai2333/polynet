//go:build unix

package daemon

import "log/slog"

// holdDNS has nothing to do. On Windows, it makes sure that nobody else answers
// DNS queries for the networks from now on, until the daemon does, and release ends
// that.
func holdDNS(*slog.Logger) (release func()) { return func() {} }

// cleanDNS has nothing to do: what a daemon sets goes with its process. On Windows,
// it removes what one that was killed has left.
func cleanDNS() error { return nil }
