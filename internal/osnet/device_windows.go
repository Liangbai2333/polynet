package osnet

import (
	"errors"
	"log/slog"
	"sync/atomic"

	"github.com/tailscale/wireguard-go/tun"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
)

// device is the Wintun interface. It is there to close it safely.
//
// If Windows removes the interface while it is in use, as when the user turns
// it off in the settings, Wintun's driver closes the handle that this process
// has for it. Closing the interface closes the same handle number again
// (WintunEndSession, wintun 0.14.1). By then it can be another handle's, one of
// the Go runtime for example, which ends the process some time later. So such an
// interface is not closed at all. Its memory and other handles stay until the
// process ends, which is soon: nothing can use the TUN any more.
type device struct {
	tun.Device
	luid   winipcfg.LUID
	logger *slog.Logger
	failed atomic.Bool // Read has
	own    *ownTraffic // may be nil
}

func (d *device) Read(slab []byte, packets []tun.ReadPacket) (int, error) {
	n, err := d.Device.Read(slab, packets)
	if err != nil {
		d.failed.Store(true)
	}
	return n, err
}

// Close closes the interface, unless it is gone, and then ends the rules for this
// program's connections through it. Safe to call twice.
func (d *device) Close() error {
	var err error
	if d.failed.Load() || !d.present() {
		d.logger.Debug("not closing the TUN's interface: it is gone")
	} else {
		err = d.Device.Close()
	}
	if d.own != nil {
		err = errors.Join(err, d.own.close())
	}
	return err
}

func (d *device) present() bool {
	row, err := d.luid.Interface()
	return err == nil && row.OperStatus == winipcfg.IfOperStatusUp
}
