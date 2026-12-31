//go:build unix

package service

import (
	"errors"
	"os"
	"testing"
)

func TestIsService(t *testing.T) {
	// launchd did not start this test from the place of the program.
	if IsService() {
		t.Error("a test counts as the service")
	}
	me := os.Getpid()
	for _, tt := range []struct {
		name    string
		daemons []int
		err     error
		want    bool
	}{
		{"it", []int{me}, nil, true},
		{"it, while another one stops", []int{me + 1, me}, nil, true},
		{"another one", []int{me + 1}, nil, false},
		{"none", nil, nil, false},
		{"unknown", []int{me}, errors.New("no list"), false},
	} {
		m := &manager{daemons: func() ([]int, error) { return tt.daemons, tt.err }}
		if got := m.runs(me); got != tt.want {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}
