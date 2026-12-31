package easytier_test

import (
	"testing"

	"golang.org/x/sys/windows"
)

// openFiles returns how many files and sockets this process has open. There are
// many other handles, for the threads of the Go runtime most of all, and their
// number changes all the time.
func openFiles(testing.TB) int {
	const last = 1 << 16 // handles are small multiples of 4
	n := 0
	for h := windows.Handle(4); h < last; h += 4 {
		// This fails for anything else.
		if typ, err := windows.GetFileType(h); err == nil && typ != windows.FILE_TYPE_UNKNOWN {
			n++
		}
	}
	return n
}
