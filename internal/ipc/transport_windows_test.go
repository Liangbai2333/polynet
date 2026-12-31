package ipc

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/tailscale/go-winio"
	"golang.org/x/sys/windows"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/privilege"
)

func TestListen(t *testing.T) {
	path := testPath(t)
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Listen(path); !errors.Is(err, windows.ERROR_ACCESS_DENIED) || !strings.Contains(err.Error(), "another program") {
		t.Errorf("a second listener: %v", err)
	}
	go func() {
		if conn, err := l.Accept(); err == nil {
			conn.Close()
		}
		l.Close()
	}()
	c, err := dial(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if n, err := c.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Errorf("after the server closed its end: %d, %v", n, err)
	}
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := l.Accept(); errors.Is(err, net.ErrClosed) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the listener stays open")
		}
	}
	if err := Remove(path); err != nil {
		t.Error(err)
	}
	if _, err := dial(t.Context(), path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dial after Close: %v", err)
	}
	// Although a client still has its end open.
	if l, err = Listen(path); err != nil {
		t.Fatal(err)
	}
	l.Close()

	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, `\\.\pipe`, `\\localhost\pipe\polynet`, "polynet", ""} {
		if l, err := Listen(path); err == nil || !strings.Contains(err.Error(), "is not the name of a pipe") {
			t.Errorf("Listen(%q) = %v, %v", path, l, err)
		}
		if c, err := dial(t.Context(), path); err == nil || !strings.Contains(err.Error(), "is not the name of a pipe") {
			t.Errorf("dial(%q) = %v, %v", path, c, err)
		}
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "keep" {
		t.Error("file lost")
	}
}

// serve starts a server for pipe path that only answers GetStatus.
func serve(t *testing.T, path string) {
	t.Helper()
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(&operatorBackend{}, true, nil)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	t.Cleanup(func() {
		srv.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("the server stopped: %v", err)
		}
	})
}

func status(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := NewClient(path).GetStatus(ctx, &pb.GetStatusRequest{})
	return err
}

// TestAnonymous: who does not say who they are is refused, but the server goes on.
func TestAnonymous(t *testing.T) {
	path := testPath(t)
	serve(t, path)
	call := func(level winio.PipeImpLevel) (int, error) {
		client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return winio.DialPipeAccessImpLevel(ctx, path, clientRights, level)
		}}}
		defer client.CloseIdleConnections()
		res, err := client.Post("http://localhost/polynet.v1.PolynetService/GetStatus", "application/json", strings.NewReader("{}"))
		if err != nil {
			return 0, err
		}
		res.Body.Close()
		return res.StatusCode, nil
	}
	for level, want := range map[winio.PipeImpLevel]int{
		winio.PipeImpLevelAnonymous: http.StatusForbidden,
		// The identity could be another one with each write.
		winio.PipeImpLevelIdentification | windows.SECURITY_CONTEXT_TRACKING: http.StatusForbidden,
		winio.PipeImpLevelIdentification:                                     http.StatusOK, winio.PipeImpLevelImpersonation: http.StatusOK,
	} {
		if got, err := call(level); err != nil || got != want {
			t.Errorf("level %#x: %d, %v; want %d", level, got, err, want)
		}
	}
}

// TestClientLevel: the other side of a pipe can see who we are, and no more.
func TestClientLevel(t *testing.T) {
	l := testSocket(t)
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, _ := l.Accept()
		accepted <- conn
	}()
	c, err := dial(t.Context(), l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	conn := <-accepted
	defer conn.Close()
	token, err := clientToken(conn.(*pipeConn).handle)
	if err != nil {
		t.Fatal(err)
	}
	defer token.Close()
	var level, size uint32
	if err := windows.GetTokenInformation(token, windows.TokenImpersonationLevel, (*byte)(unsafe.Pointer(&level)), 4, &size); err != nil {
		t.Fatal(err)
	}
	if level != windows.SecurityIdentification {
		t.Errorf("level %d, want %d", level, windows.SecurityIdentification)
	}
}

// TestComeAndGo connects and leaves again and again, at once or after a few
// bytes. That must not end the server, nor keep others from connecting.
func TestComeAndGo(t *testing.T) {
	path := testPath(t)
	serve(t, path)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var clients sync.WaitGroup
	for i := range 4 {
		clients.Go(func() {
			for ctx.Err() == nil {
				c, err := winio.DialPipeAccessImpLevel(ctx, path, clientRights, winio.PipeImpLevelIdentification)
				if err != nil {
					continue
				}
				if i%2 == 0 {
					c.Write([]byte("GET"))
				}
				c.Close()
			}
		})
	}
	for n := 0; ctx.Err() == nil; n++ {
		if err := status(t.Context(), path); err != nil {
			t.Fatalf("call %d: %v", n, err)
		}
	}
	clients.Wait()
}

// TestOwner: a client talks only to a pipe that an administrator or its own
// account has made.
func TestOwner(t *testing.T) {
	try := func(owner string, ok bool) {
		t.Helper()
		path := testPath(t)
		l, err := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: owner + "D:P(A;;FA;;;WD)"})
		if err != nil {
			t.Fatalf("%s: %v", owner, err)
		}
		defer l.Close()
		go l.Accept()
		c, err := dial(t.Context(), path)
		if err == nil {
			c.Close()
		}
		if ok != (err == nil) || !ok && !strings.Contains(err.Error(), "belongs to another user") {
			t.Errorf("a pipe of %q: %v", owner, err)
		}
	}
	try("O:"+ownID(), true)
	try("", true)
	if !privilege.Full() {
		t.Skip("only an administrator can make a pipe for somebody else")
	}
	try("O:BA", true)
	err := winio.RunWithPrivilege(winio.SeRestorePrivilege, func() error {
		try("O:SY", true)
		try("O:LS", false) // a service account
		try("O:BU", false) // the users
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

// TestTemporaryError: the server tries again when making an instance failed.
func TestTemporaryError(t *testing.T) {
	path := testPath(t)
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(&operatorBackend{}, true, nil)
	go srv.Serve(pipeListener{&failingListener{l.(pipeListener).Listener, 3}})
	defer srv.Close()
	if err := status(t.Context(), path); err != nil {
		t.Error(err)
	}
}

type failingListener struct {
	net.Listener
	failures int
}

func (l *failingListener) Accept() (net.Conn, error) {
	if l.failures > 0 {
		l.failures--
		return nil, windows.ERROR_NO_SYSTEM_RESOURCES
	}
	return l.Listener.Accept()
}
