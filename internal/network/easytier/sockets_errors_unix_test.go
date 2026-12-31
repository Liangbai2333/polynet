//go:build unix

package easytier

import (
	"net"
	"os"
	"syscall"
)

// udpWriteErrors are errors of a write, and whether the datagram is only
// dropped then.
var udpWriteErrors = []struct {
	err  error
	drop bool
}{
	{syscall.ENOBUFS, true},
	{syscall.EHOSTUNREACH, true},
	{syscall.EHOSTDOWN, true},
	{syscall.ENETUNREACH, true},
	{syscall.ENETDOWN, true},
	{syscall.EADDRNOTAVAIL, true},
	{syscall.EINVAL, true},
	{syscall.EACCES, true},
	{syscall.EAFNOSUPPORT, true},
	{net.ErrClosed, false},
	{os.ErrDeadlineExceeded, false},
	{syscall.EBADF, false},
	{syscall.EMSGSIZE, false},
	{syscall.EPERM, false},
}
