//go:build unix

package ipc_test

import (
	"errors"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
)

func TestListen(t *testing.T) {
	path := ipctest.SocketPath(t)
	target := path + ".target"
	if err := os.WriteFile(target, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, target} {
		if l, err := ipc.Listen(p); err == nil {
			l.Close()
			t.Errorf("replaced %s", p)
		}
	}
	if got, err := os.Readlink(path); err != nil || got != target {
		t.Error("symlink lost")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "keep" {
		t.Error("file lost")
	}

	limit := len(unix.RawSockaddrUnix{}.Path)
	long := path + strings.Repeat("x", limit-len(path))
	if l, err := ipc.Listen(long); err == nil {
		l.Close()
		t.Error("accepted overlong path")
	} else if !strings.Contains(err.Error(), "too long") {
		t.Errorf("unexpected error: %v", err)
	}

	valid := long[:len(long)-1]
	stale, err := ipc.Listen(valid)
	if err != nil {
		t.Fatal(err)
	}
	stale.Close()
	if _, err := os.Lstat(valid); err != nil {
		t.Errorf("the socket went with the listener: %v", err)
	}
	l, err := ipc.Listen(valid)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if info, err := os.Lstat(valid); err != nil || info.Mode().Perm() != 0666 {
		t.Error("expected 0666")
	}
	for range 2 {
		if err := ipc.Remove(valid); err != nil {
			t.Error(err)
		}
	}
	if _, err := os.Lstat(valid); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after Remove: %v", err)
	}
}
