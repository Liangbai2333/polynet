package easytier

import (
	"syscall"
	"testing"

	"golang.org/x/sys/windows"
)

func checkSocketOption(t *testing.T, c syscall.Conn, level, name, want int) {
	t.Helper()
	raw, err := c.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var got int
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		got, sockErr = windows.GetsockoptInt(windows.Handle(fd), level, name)
	}); err != nil {
		t.Fatal(err)
	}
	if sockErr != nil || got != want {
		t.Errorf("getsockopt(%d, %d) = %#x, %v, want %#x", level, name, got, sockErr, want)
	}
}

// checkBound checks which interface the socket is bound to, 0 for none.
func checkBound(t *testing.T, c syscall.Conn, ipv6 bool, index int) {
	t.Helper()
	// Windows takes the index in network byte order, but returns it in this
	// computer's.
	checkSocketOption(t, c, windows.IPPROTO_IP, ipUnicastIF, index)
	if ipv6 {
		checkSocketOption(t, c, windows.IPPROTO_IPV6, ipv6UnicastIF, index)
	}
}

func checkV6Only(t *testing.T, c syscall.Conn, only bool) {
	t.Helper()
	want := 0
	if only {
		want = 1
	}
	checkSocketOption(t, c, windows.IPPROTO_IPV6, windows.IPV6_V6ONLY, want)
}

// checkShared checks that other sockets can use the same port.
func checkShared(t *testing.T, c syscall.Conn) {
	t.Helper()
	checkSocketOption(t, c, windows.SOL_SOCKET, windows.SO_REUSEADDR, 1)
}
