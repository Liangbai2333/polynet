//go:build !darwin && !windows

package osnet

import (
	"errors"
	"testing"
)

func TestUnsupported(t *testing.T) {
	if err := CheckRange(prefix("198.19.0.0/18"), nil); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("CheckRange = %v", err)
	}
	if tun, err := Open(localIP, 1280, prefix("198.19.0.0/18"), "", nil); tun != nil || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Open = %v, %v", tun, err)
	}
}
