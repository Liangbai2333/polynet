package osnet

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDeviceName(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, script string
		want         string
		fails        bool
	}{
		{"set", `[ "$*" = "--get LocalHostName" ] && echo Test-Mac`, "Test-Mac", false},
		{"not set", "echo 'LocalHostName: not set'; exit 1", host, true},
		{"empty", "echo", host, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "scutil")
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tt.script+"\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			useScutil(t, path)
			if got, err := DeviceName(); got != tt.want || (err != nil) != tt.fails {
				t.Errorf("DeviceName() = %q, %v; want %q, an error: %v", got, err, tt.want, tt.fails)
			}
		})
	}
}
