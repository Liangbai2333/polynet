//go:build unix

package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"

	"golang.org/x/sys/unix"
)

// listen replaces a stale socket. The daemon must own the parent directory.
func listen(path string) (net.Listener, error) {
	const maxPath = len(unix.RawSockaddrUnix{}.Path) - 1
	if len(path) > maxPath {
		return nil, fmt.Errorf("socket path is too long (%d bytes, maximum %d): %s", len(path), maxPath, path)
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("refusing to replace non-socket %s", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	l.SetUnlinkOnClose(false) // see Remove
	if err := os.Chmod(path, 0666); err != nil {
		l.Close()
		remove(path)
		return nil, err
	}
	return l, nil
}

func remove(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// dial connects to the local API at path.
func dial(ctx context.Context, path string) (net.Conn, error) {
	return new(net.Dialer).DialContext(ctx, "unix", path)
}
