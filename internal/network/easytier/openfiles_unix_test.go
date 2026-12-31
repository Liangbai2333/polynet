//go:build unix

package easytier_test

import (
	"os"
	"runtime"
	"testing"
)

// openFiles returns how many files and sockets this process has open.
func openFiles(t testing.TB) int {
	t.Helper()
	dir := "/dev/fd"
	if runtime.GOOS == "linux" {
		dir = "/proc/self/fd"
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(files)
}
