//go:build !darwin && !windows

package osnet

import (
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync/atomic"

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/problem"
)

// TUN is only available on macOS and Windows.
type TUN struct {
	tun.Device
	closed atomic.Bool
}

func (t *TUN) Interface() string { return "" }

func CheckRange(netip.Prefix, *slog.Logger) error { return errors.ErrUnsupported }

func Open(netip.Addr, int, netip.Prefix, string, *slog.Logger) (*TUN, error) {
	return nil, errors.ErrUnsupported
}

func (t *TUN) Sync([]netip.Prefix) ([]problem.Problem, error) { return nil, errors.ErrUnsupported }

func (t *TUN) SetInbound(bool) error { return errors.ErrUnsupported }

func (t *TUN) closeInbound() error { return nil }

func (t *TUN) PermitOwn(tcp, udp []netip.AddrPort) error { return errors.ErrUnsupported }

func (t *TUN) WaitRoutes() {}

func (t *TUN) PhysicalInterface() int { return 0 }

func (t *TUN) DefaultRoute() (bool, error) { return false, errors.ErrUnsupported }

func (t *TUN) LAN() ([]netip.Prefix, error) { return nil, errors.ErrUnsupported }

func (t *TUN) Changed() <-chan struct{} { return nil }

func (t *TUN) Slept() bool { return false }

func (t *TUN) ListenDNS() (net.PacketConn, net.Listener, error) {
	return nil, nil, errors.ErrUnsupported
}

func (t *TUN) SyncDNS([]string) ([]string, error) { return nil, errors.ErrUnsupported }

func (t *TUN) FlushDNS() error { return errors.ErrUnsupported }

func (t *TUN) stopWatching() {}

func (t *TUN) closeDNS() error { return nil }
