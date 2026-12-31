//go:build !darwin && !windows

package daemon

import (
	"errors"
	"testing"

	"github.com/liangbai2333/polynet/internal/config"
)

// TestOpenTUNUnsupported checks that the daemon can tell that a system is
// not supported from a real failure.
func TestOpenTUNUnsupported(t *testing.T) {
	dev, err := OpenTUN(&config.Config{}, nil)
	if dev != nil || !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("OpenTUN = %v, %v", dev, err)
	}
}
