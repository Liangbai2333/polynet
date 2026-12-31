//go:build unix

package service

import (
	"os"
	"path/filepath"
	"testing"
)

// The files are from macOS 26.5.2.
func TestParsePrint(t *testing.T) {
	for file, want := range map[string]State{
		"running.txt": Running,
		"failing.txt": Failing, // with an invalid configuration file
		"stopped.txt": Unknown, // launchctl's exit code tells
	} {
		out, err := os.ReadFile(filepath.Join("testdata", file))
		if err != nil {
			t.Fatal(err)
		}
		if got := parsePrint(string(out)); got != want {
			t.Errorf("%s: %v, want %v", file, got, want)
		}
	}
	if got := parsePrint("\tstate = something new\n\tstate = running\n"); got != Unknown {
		t.Errorf("a new state: %v, want %v", got, Unknown)
	}
	if got := parsePrint("\tstate = SIGTERMed\n"); got != Stopped {
		t.Errorf("while it stops: %v, want %v", got, Stopped)
	}
	if got := parsePrint("\t\tstate = active\n\tstate = running\n"); got != Running {
		t.Errorf("after the state of a part: %v, want %v", got, Running)
	}
}
