package easytier

import (
	"fmt"
	"syscall"

	"github.com/easytier/easytier/easytier-go/platform"
	"golang.org/x/sys/unix"
)

// A dual-stack socket is AF_INET6 even for IPv4 destinations. Darwin
// rejects IP_BOUND_IF on it; IPV6_BOUND_IF covers both families.
func setInterface(raw syscall.RawConn, ipv6 bool, index int) error {
	level, opt := unix.IPPROTO_IP, unix.IP_BOUND_IF
	if ipv6 {
		level, opt = unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF
	}
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		sockErr = unix.SetsockoptInt(int(fd), level, opt, index)
	}); err != nil {
		return err
	}
	if sockErr != nil {
		return fmt.Errorf("easytier: bind interface: %w", sockErr)
	}
	return nil
}

func setTCPOptions(fd uintptr, network string, o platform.TCPBindOptions) error {
	reuse := 1
	if o.ReuseAddr != nil && !*o.ReuseAddr {
		reuse = 0
	}
	err := unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEADDR, reuse)
	if err == nil && o.ReusePort {
		err = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_REUSEPORT, 1)
	}
	if err == nil && o.OnlyV6 && network == "tcp6" {
		err = unix.SetsockoptInt(int(fd), unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 1)
	}
	return err
}
