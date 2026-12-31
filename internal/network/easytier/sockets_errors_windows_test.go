package easytier

import (
	"net"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

// udpWriteErrors are errors of a write, and whether the datagram is only
// dropped then.
var udpWriteErrors = []struct {
	err  error
	drop bool
}{
	{windows.WSAENOBUFS, true},
	{windows.WSAEHOSTUNREACH, true},
	{windows.WSAEHOSTDOWN, true},
	{windows.WSAENETUNREACH, true},
	{windows.WSAENETDOWN, true},
	{windows.WSAEADDRNOTAVAIL, true},
	{windows.WSAEINVAL, true},
	{windows.WSAEACCES, true},
	{windows.WSAEAFNOSUPPORT, true},
	{net.ErrClosed, false},
	{os.ErrDeadlineExceeded, false},
	{windows.WSAENOTSOCK, false},
	{windows.WSAEMSGSIZE, false},
	{windows.WSAECONNRESET, false},
	{syscall.ENOBUFS, false},
}
