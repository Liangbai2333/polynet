package service

import (
	"os"
	"testing"
)

// actors are other programs that this test binary can be, for tests that need
// a process. Each exits if it is the one that was started, and returns if not.
var actors []func()

func TestMain(m *testing.M) {
	for _, act := range actors {
		act()
	}
	os.Exit(m.Run())
}
