//go:build unix

package easytier

import "syscall"

// temporaryUDPErrors are those that dropUDPWriteError is about.
var temporaryUDPErrors = []syscall.Errno{
	syscall.ENOBUFS, syscall.EHOSTUNREACH, syscall.EHOSTDOWN,
	syscall.ENETUNREACH, syscall.ENETDOWN, syscall.EADDRNOTAVAIL,
	syscall.EINVAL, syscall.EACCES, syscall.EAFNOSUPPORT,
}
