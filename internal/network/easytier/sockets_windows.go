package easytier

import (
	"encoding/binary"
	"errors"
	"fmt"
	"syscall"

	"github.com/easytier/easytier/easytier-go/platform"
	"golang.org/x/sys/windows"
)

// From ws2ipdef.h. Both options have the same number.
const (
	ipUnicastIF   = 31 // IP_UNICAST_IF
	ipv6UnicastIF = 31 // IPV6_UNICAST_IF
)

// setInterface makes the socket send through the interface, or as the system's
// routes say if index is 0. Each option only covers its own family, so a
// dual-stack socket needs both.
func setInterface(raw syscall.RawConn, ipv6 bool, index int) error {
	// For IPv4 the option takes an address too. An index has the form of one
	// in 0.0.0.0/8, in network byte order.
	var addr [4]byte
	binary.BigEndian.PutUint32(addr[:], uint32(index))
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		sockErr = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IP, ipUnicastIF, int(binary.NativeEndian.Uint32(addr[:])))
		if ipv6 {
			err := windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IPV6, ipv6UnicastIF, index)
			sockErr = errors.Join(sockErr, err)
		}
	}); err != nil {
		return err
	}
	if sockErr != nil {
		return fmt.Errorf("easytier: bind interface: %w", sockErr)
	}
	return nil
}

// setTCPOptions does as netstd does on Windows, where SO_REUSEADDR stands for
// SO_REUSEPORT too: any other program can take the port of a socket that has
// it, so only those get it that ask for it.
func setTCPOptions(fd uintptr, network string, o platform.TCPBindOptions) error {
	reuse := o.ReuseAddr != nil && *o.ReuseAddr
	if o.ReusePort {
		if o.ReuseAddr != nil && !reuse {
			return errors.New("easytier: cannot share a TCP port without SO_REUSEADDR on Windows")
		}
		reuse = true
	}
	var err error
	if reuse {
		err = windows.SetsockoptInt(windows.Handle(fd), windows.SOL_SOCKET, windows.SO_REUSEADDR, 1)
	}
	if err == nil && o.OnlyV6 && network == "tcp6" {
		err = windows.SetsockoptInt(windows.Handle(fd), windows.IPPROTO_IPV6, windows.IPV6_V6ONLY, 1)
	}
	return err
}
