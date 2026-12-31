// Package ipctest runs the local API on a private test socket.
package ipctest

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/problem"
)

// Backend delegates calls to test functions. Unexpected calls panic.
type Backend struct {
	StatusFunc    func() ipc.Status
	SubscribeFunc func() (<-chan struct{}, func())
	TrafficFunc   func() ipc.Traffic
	PingFunc      func(name, peerID string) (time.Duration, bool, error)
	AddFunc       func(config.Network) error
	RemoveFunc    func(string) error
	ConfigFunc    func(string) (config.Network, string, error)
	UpdateFunc    func(config.Network) error
	LoginFunc     func(string, string) error
	LogoutFunc    func(string) error
	InboundFunc   func(string, bool) error
	PausedFunc    func(string, bool) error
	ReloadFunc    func() error
	ResolveFunc   func(string) ([]ipc.Destination, error)
	LogsFunc      func(int, bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func())
	InstallFunc   func(signature []byte, program io.Reader) error
}

func (b *Backend) Status() ipc.Status                         { return b.StatusFunc() }
func (b *Backend) SubscribeStatus() (<-chan struct{}, func()) { return b.SubscribeFunc() }
func (b *Backend) Operators() []string                        { return nil }
func (b *Backend) Traffic() ipc.Traffic                       { return b.TrafficFunc() }
func (b *Backend) PingPeer(_ context.Context, name, peerID string) (time.Duration, bool, error) {
	return b.PingFunc(name, peerID)
}
func (b *Backend) AddNetwork(_ context.Context, n config.Network) error { return b.AddFunc(n) }
func (b *Backend) RemoveNetwork(_ context.Context, name string) error   { return b.RemoveFunc(name) }
func (b *Backend) NetworkConfig(name string) (config.Network, string, error) {
	return b.ConfigFunc(name)
}
func (b *Backend) UpdateNetwork(_ context.Context, n config.Network) error { return b.UpdateFunc(n) }
func (b *Backend) Login(_ context.Context, name, key string) error         { return b.LoginFunc(name, key) }
func (b *Backend) Logout(_ context.Context, name string) error             { return b.LogoutFunc(name) }
func (b *Backend) SetInbound(_ context.Context, name string, inbound bool) error {
	return b.InboundFunc(name, inbound)
}
func (b *Backend) SetPaused(_ context.Context, name string, paused bool) error {
	return b.PausedFunc(name, paused)
}
func (b *Backend) Reload(context.Context) error { return b.ReloadFunc() }
func (b *Backend) Resolve(_ context.Context, query string) ([]ipc.Destination, error) {
	return b.ResolveFunc(query)
}
func (b *Backend) Logs(n int, follow bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func()) {
	return b.LogsFunc(n, follow)
}
func (b *Backend) UpdateDaemon(_ context.Context, signature []byte, program io.Reader) error {
	return b.InstallFunc(signature, program)
}

// SocketPath returns an unused path for the local API: of a socket, short even on
// macOS, or on Windows of a pipe.
func SocketPath(t testing.TB) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return `\\.\pipe\polynet-test-` + rand.Text()
	}
	return filepath.Join(ShortDir(t), "api")
}

// ShortDir is t.TempDir, but with a path short enough for a socket in it.
func ShortDir(t testing.TB) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return t.TempDir() // no sockets there
	}
	dir, err := os.MkdirTemp("/tmp", "pn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// Serve starts a dev server and returns its socket path.
func Serve(t testing.TB, b ipc.Backend, logger *slog.Logger) string {
	t.Helper()
	path := SocketPath(t)
	ServeAt(t, path, b, logger)
	return path
}

// ServeAt starts a dev server at path.
func ServeAt(t testing.TB, path string, b ipc.Backend, logger *slog.Logger) {
	t.Helper()
	serveAt(t, path, ipc.NewServer(b, true, logger))
}

// ServeWaiting starts a dev server at path for a daemon that waits until its
// configuration file does not have these problems any more.
func ServeWaiting(t testing.TB, path string, problems ...problem.Problem) {
	t.Helper()
	serveAt(t, path, ipc.NewWaitingServer(func() []problem.Problem { return problems }, true, slog.New(slog.DiscardHandler)))
}

func serveAt(t testing.TB, path string, srv *http.Server) {
	t.Helper()
	l, err := ipc.Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(l) }()
	t.Cleanup(func() {
		srv.Close()
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
}
