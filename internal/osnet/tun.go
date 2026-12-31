package osnet

import (
	"errors"
	"os"

	"github.com/tailscale/wireguard-go/tun"
)

// Close withdraws DNS before closing the device and waking pending reads.
func (t *TUN) Close() error {
	t.stopWatching()
	err := errors.Join(t.closeInbound(), t.closeDNS())
	t.closed.Store(true)
	return errors.Join(err, t.Device.Close())
}

// Read preserves the device's packet count. During shutdown wireguard-go
// can return a routing socket error such as EBADF before the file error.
func (t *TUN) Read(slab []byte, packets []tun.ReadPacket) (int, error) {
	n, err := t.Device.Read(slab, packets)
	if err != nil && t.closed.Load() {
		err = os.ErrClosed
	}
	return n, err
}
