//go:build darwin || windows

package easytier

import (
	"context"
	"errors"
	"fmt"
	"net"
	"syscall"

	"github.com/easytier/easytier/easytier-go/platform"
)

var errNoInterface = errors.New("easytier: no physical interface")

func bindUDP(pc net.PacketConn, on bool, index int) error {
	raw, err := pc.(*net.UDPConn).SyscallConn()
	if err != nil {
		return err
	}
	if on && index <= 0 {
		return errNoInterface
	}
	return setInterface(raw, pc.LocalAddr().(*net.UDPAddr).IP.To4() == nil, index)
}

func udpControl(index int) func(string, string, syscall.RawConn) error {
	return func(network, _ string, raw syscall.RawConn) error {
		if index <= 0 {
			return errNoInterface
		}
		return setInterface(raw, network == "udp6", index)
	}
}

// netstd has no pre-connect hook. Match its TCP options here so that STUN
// and hole punching can share a source port on the bound interface.
func tcpControl(o platform.TCPBindOptions, index int) func(string, string, syscall.RawConn) error {
	return func(network, _ string, raw syscall.RawConn) error {
		if index <= 0 {
			return errNoInterface
		}
		if err := setInterface(raw, network == "tcp6", index); err != nil {
			return err
		}
		var sockErr error
		if err := raw.Control(func(fd uintptr) { sockErr = setTCPOptions(fd, network, o) }); err != nil {
			return err
		}
		return sockErr
	}
}

func connectBoundTCP(ctx context.Context, o platform.TCPConnectOptions, index int) (net.Conn, error) {
	if o.Bind.Context.NetNS != nil || o.Bind.BindDevice != nil {
		return nil, errSocketDenied
	}
	dialer := net.Dialer{LocalAddr: o.Bind.LocalAddr, Control: tcpControl(o.Bind, index)}
	conn, err := dialer.DialContext(ctx, "tcp", o.RemoteAddr.String())
	if err != nil {
		return nil, err
	}
	if o.Purpose == platform.TCPConnectSTUNProbe {
		if err := conn.(*net.TCPConn).SetLinger(0); err != nil {
			conn.Close()
			return nil, fmt.Errorf("set TCP STUN probe linger: %w", err)
		}
	}
	return conn, nil
}

func listenBoundTCP(ctx context.Context, o platform.TCPListenOptions, index int) (net.Listener, error) {
	if o.Bind.Context.NetNS != nil || o.Bind.BindDevice != nil {
		return nil, errSocketDenied
	}
	config := net.ListenConfig{Control: tcpControl(o.Bind, index)}
	// EasyTier sets OnlyV6 even on IPv4 hole punches. With "tcp" Go
	// may open an AF_INET6 socket for 0.0.0.0 and then IPV6_V6ONLY
	// would make the requested IPv4 listener unreachable.
	network := "tcp"
	if o.Bind.LocalAddr != nil && o.Bind.LocalAddr.IP.To4() != nil {
		network = "tcp4"
	}
	return config.Listen(ctx, network, o.Bind.LocalAddr.String())
}
