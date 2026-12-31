//go:build !darwin && !windows

package easytier

import (
	"context"
	"net"
	"syscall"

	"github.com/easytier/easytier/easytier-go/platform"
	"github.com/easytier/easytier/easytier-go/platform/netstd"
)

// Polynet installs no TUN routes on these platforms.
func bindUDP(net.PacketConn, bool, int) error { return nil }

func udpControl(int) func(string, string, syscall.RawConn) error { return nil }

func connectBoundTCP(ctx context.Context, o platform.TCPConnectOptions, _ int) (net.Conn, error) {
	return netstd.SocketFactory{}.ConnectTCP(ctx, o)
}

func listenBoundTCP(ctx context.Context, o platform.TCPListenOptions, _ int) (net.Listener, error) {
	return netstd.SocketFactory{}.ListenTCP(ctx, o)
}
