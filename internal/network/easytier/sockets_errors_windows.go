package easytier

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// temporaryUDPErrors are those that dropUDPWriteError is about.
var temporaryUDPErrors = []syscall.Errno{
	windows.WSAENOBUFS, windows.WSAEHOSTUNREACH, windows.WSAEHOSTDOWN,
	windows.WSAENETUNREACH, windows.WSAENETDOWN, windows.WSAEADDRNOTAVAIL,
	windows.WSAEINVAL, windows.WSAEACCES, windows.WSAEAFNOSUPPORT,
}
