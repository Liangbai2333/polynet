package osnet

import (
	"os"
	"syscall"
	"testing"

	"github.com/tailscale/wireguard-go/tun"
)

// Simulate a routing socket error arriving before the device finishes closing.
type closingDevice struct {
	tun.Device
	readErr error
	onClose func()
}

func (d *closingDevice) Read([]byte, []tun.ReadPacket) (int, error) { return 0, d.readErr }

func (d *closingDevice) Close() error {
	d.onClose()
	return nil
}

func TestReadDuringClose(t *testing.T) {
	for _, tc := range []struct {
		name          string
		readErr, want error
	}{
		{"route socket closed", syscall.EBADF, os.ErrClosed},
		{"other read error", syscall.EIO, os.ErrClosed},
		{"success", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dev := &closingDevice{readErr: tc.readErr}
			tun := &TUN{Device: dev}
			check := func(when string, want error) {
				t.Helper()
				if _, err := tun.Read(nil, nil); err != want {
					t.Errorf("Read %s Close = %v, want %v", when, err, want)
				}
			}
			check("before", tc.readErr)
			dev.onClose = func() { check("during", tc.want) }
			if err := tun.Close(); err != nil {
				t.Fatal(err)
			}
			check("after", tc.want)
		})
	}
}
