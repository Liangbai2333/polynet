package easytier

import (
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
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
		got, sockErr = unix.GetsockoptInt(int(fd), level, name)
	}); err != nil {
		t.Fatal(err)
	}
	if sockErr != nil || got != want {
		t.Errorf("getsockopt(%d, %d) = %d, %v, want %d", level, name, got, sockErr, want)
	}
}

// checkBound checks which interface the socket is bound to, 0 for none.
func checkBound(t *testing.T, c syscall.Conn, ipv6 bool, index int) {
	t.Helper()
	if ipv6 {
		checkSocketOption(t, c, unix.IPPROTO_IPV6, unix.IPV6_BOUND_IF, index)
	} else {
		checkSocketOption(t, c, unix.IPPROTO_IP, unix.IP_BOUND_IF, index)
	}
}

func checkV6Only(t *testing.T, c syscall.Conn, only bool) {
	t.Helper()
	want := 0
	if only {
		want = 1
	}
	checkSocketOption(t, c, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, want)
}

// checkShared checks that other sockets can use the same port.
func checkShared(t *testing.T, c syscall.Conn) {
	t.Helper()
	// Darwin returns the option bit for true.
	checkSocketOption(t, c, unix.SOL_SOCKET, unix.SO_REUSEADDR, unix.SO_REUSEADDR)
	checkSocketOption(t, c, unix.SOL_SOCKET, unix.SO_REUSEPORT, unix.SO_REUSEPORT)
}
