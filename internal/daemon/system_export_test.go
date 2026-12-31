//go:build systest

package daemon

// Helpers that the system tests share with the other tests. The system tests
// are in package daemon_test, because they import cli, which imports daemon.
var (
	WaitFor = waitFor
	HasPeer = hasPeer
	Serve   = serve
	RCode   = rcode
)
