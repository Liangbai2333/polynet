//go:build unix

package daemon

import (
	"os"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// socketThere reports whether there is a socket at path.
func socketThere(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// signals are those that TestStop can send to this process.
var signals = []string{"SIGTERM", "SIGINT"}

// raise sends sig to this process.
func raise(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), sig); err != nil {
		t.Fatal(err)
	}
}

// keepOpen gives this process another descriptor for the open file f, as a child
// process has one, until the test ends.
func keepOpen(t *testing.T, f *os.File) {
	t.Helper()
	fd, err := unix.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unix.Close(fd) })
}

// failingProgram returns a program that prints result and fails.
func failingProgram(_ *testing.T, result string) string {
	return "#!/bin/sh\ncat <<'END'\n" + result + "END\nexit 1\n"
}
