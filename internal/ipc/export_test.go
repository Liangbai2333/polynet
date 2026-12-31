package ipc

import (
	"testing"
	"time"
)

// Dial connects to the local API without a client.
var Dial = dial

// SetUpdateLimits changes the limits of UpdateDaemon for a test. Call it before
// there is a server.
func SetUpdateLimits(t *testing.T, size int64, message, total time.Duration) {
	old := updateLimits
	t.Cleanup(func() { updateLimits = old })
	updateLimits.size, updateLimits.message, updateLimits.total = size, message, total
}
