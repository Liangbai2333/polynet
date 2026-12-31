package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/files/filestest"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
)

// testPaths returns private paths with a socket path short enough for
// macOS.
func testPaths(t *testing.T) config.Paths {
	dir := t.TempDir()
	return config.Paths{
		Config: filepath.Join(dir, "etc", "config.json"),
		State:  filepath.Join(dir, "state"),
		Log:    filepath.Join(dir, "log", "polynet.log"),
		Socket: ipctest.SocketPath(t),
	}
}

// syncBuffer is a bytes.Buffer safe for concurrent use.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// running is a daemon started by start.
type running struct {
	t      *testing.T
	paths  config.Paths
	cancel context.CancelFunc
	done   chan error
	stderr *syncBuffer
}

// start runs a dev daemon with opts and waits until its API answers.
func start(t *testing.T, paths config.Paths, opts Options) *running {
	t.Helper()
	r := launch(t, paths, opts)
	r.waitReady()
	return r
}

// launch runs a dev daemon with opts without waiting.
func launch(t *testing.T, paths config.Paths, opts Options) *running {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &running{t: t, paths: paths, cancel: cancel, done: make(chan error, 1), stderr: new(syncBuffer)}
	opts.Dev = true
	opts.paths = &r.paths
	opts.Stderr = r.stderr
	go func() { r.done <- Run(ctx, opts) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.done:
		case <-time.After(30 * time.Second):
			t.Error("the daemon did not stop")
		}
	})
	return r
}

func (r *running) client() rpc.PolynetServiceClient { return ipc.NewClient(r.paths.Socket) }

// waitReady waits until the API answers, failing if Run returns first.
func (r *running) waitReady() {
	r.t.Helper()
	c := r.client()
	deadline := time.Now().Add(30 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err := c.GetStatus(ctx, &pb.GetStatusRequest{})
		cancel()
		if err == nil {
			return
		}
		select {
		case err := <-r.done:
			r.t.Fatalf("the daemon stopped: %v\n%s", err, r.stderr)
		default:
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("the daemon is not ready: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// stop cancels the daemon's context and returns Run's error.
func (r *running) stop() error {
	r.t.Helper()
	r.cancel()
	return r.wait()
}

func (r *running) wait() error {
	r.t.Helper()
	select {
	case err := <-r.done:
		r.done <- err // for the cleanup
		return err
	case <-time.After(30 * time.Second):
		r.t.Fatal("the daemon did not stop")
		return nil
	}
}

func readLog(t *testing.T, paths config.Paths) string {
	t.Helper()
	b, err := os.ReadFile(paths.Log)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNotRoot(t *testing.T) {
	paths := testPaths(t)
	err := Run(context.Background(), Options{paths: &paths, root: asNonRoot})
	if err == nil || !strings.Contains(err.Error(), "--dev") {
		t.Errorf("Run without --dev: %v", err)
	}
	if _, err := os.Stat(paths.State); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Run without --dev touched the state directory: %v", err)
	}
}

func TestSingleInstance(t *testing.T) {
	paths := testPaths(t)
	first := start(t, paths, Options{})

	second := launch(t, paths, Options{})
	err := second.wait()
	if err == nil || !strings.Contains(err.Error(), "another polynet daemon is running") {
		t.Fatalf("second daemon: %v", err)
	}
	if _, err := first.client().GetStatus(context.Background(), &pb.GetStatusRequest{}); err != nil {
		t.Errorf("the first daemon stopped answering: %v", err)
	}
	if err := first.stop(); err != nil {
		t.Fatal(err)
	}
	// The lock goes with the daemon.
	third := start(t, paths, Options{})
	if err := third.stop(); err != nil {
		t.Fatal(err)
	}
}

func TestLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), lockName)
	l, err := acquireLock(path)
	if err != nil {
		t.Fatal(err)
	}
	// As a child process has it until it runs its program.
	keepOpen(t, l.(instanceLock).f)
	if _, err := acquireLock(path); err == nil || !strings.Contains(err.Error(), "another polynet daemon is running") || !strings.Contains(err.Error(), path) {
		t.Errorf("second lock: %v", err)
	}
	l.Close()
	l, err = acquireLock(path)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	l.Close()
	if _, err := acquireLock(filepath.Join(path, "x")); err == nil {
		t.Error("locking in a file succeeded")
	}
}

// stopOrder is the order of the steps of stopping.
var stopOrder = []string{"api", "core", "log", "socket"}

// TestStop checks the order of stopping, on a signal and when the context
// ends: the API, forwarding, the networks, the log, the socket.
func TestStop(t *testing.T) {
	for _, how := range append([]string{"context"}, signals...) {
		t.Run(how, func(t *testing.T) {
			paths := testPaths(t)
			writeFirstConfig(t, paths, `{"networks": [{"name": "home", "tailscale": {"controlUrl": "http://127.0.0.1:1"}}]}`)
			var mu sync.Mutex
			var steps []string
			socketKept := false
			dev := newFakeTUN()
			r := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, trace: func(s string) {
				mu.Lock()
				defer mu.Unlock()
				steps = append(steps, s)
				if closed := dev.isClosed(); closed != (s != "api" && s != "core") {
					t.Errorf("before the step %q, the TUN is closed: %v", s, closed)
				}
				if s == "socket" {
					// The socket stays until the end, not just until the
					// API stops.
					socketKept = socketThere(paths.Socket)
				}
			}})
			if !socketThere(paths.Socket) {
				t.Fatal("there is no socket")
			}

			switch how {
			case "context":
				r.cancel()
			default:
				sig := map[string]syscall.Signal{"SIGTERM": syscall.SIGTERM, "SIGINT": syscall.SIGINT}[how]
				// Should the daemon miss the signal, this keeps it from
				// killing the test.
				caught := make(chan os.Signal, 1)
				signal.Notify(caught, sig)
				defer signal.Stop(caught)
				raise(t, sig)
			}
			if err := r.wait(); err != nil {
				t.Fatalf("Run: %v", err)
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(steps, stopOrder) {
				t.Errorf("steps %q, want %q", steps, stopOrder)
			}
			// On Windows it goes with the API.
			if want := runtime.GOOS != "windows"; socketKept != want {
				t.Errorf("before the last step, there is a socket: %t, want %t", socketKept, want)
			}
			if socketThere(paths.Socket) {
				t.Error("there is a socket after stopping")
			}
			// Closing the TUN first releases a network that is stuck writing
			// to it.
			log := readLog(t, paths)
			end := 0
			for _, want := range []string{`msg="stopped forwarding packets"`, `msg="stopped network" network=home`, `msg="polynet daemon stopped"`} {
				i := strings.Index(log[end:], want)
				if i < 0 {
					t.Errorf("no %s, or too early, in the log:\n%s", want, log)
					break
				}
				end += i
			}
		})
	}
}

// TestStopTimeout checks that Run returns, and the socket goes, even if
// stopping gets stuck.
func TestStopTimeout(t *testing.T) {
	defer func(d time.Duration) { shutdownTimeout = d }(shutdownTimeout)
	shutdownTimeout = 200 * time.Millisecond
	stuck := make(chan struct{})
	defer close(stuck)

	paths := testPaths(t)
	r := start(t, paths, Options{trace: func(s string) {
		if s == "core" {
			<-stuck
		}
	}})
	began := time.Now()
	err := r.stop()
	if err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Errorf("Run: %v", err)
	}
	if d := time.Since(began); d > 5*time.Second {
		t.Errorf("Run took %v to give up", d)
	}
	if socketThere(paths.Socket) {
		t.Error("there is a socket after giving up")
	}
}

func TestPrivateDirs(t *testing.T) {
	paths := testPaths(t)
	for _, dir := range []string{filepath.Dir(paths.Config), paths.State} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		filestest.Share(t, dir)
	}
	r := start(t, paths, Options{})
	for _, dir := range []string{filepath.Dir(paths.Config), paths.State} {
		filestest.Private(t, dir)
	}
	if err := r.stop(); err != nil {
		t.Fatal(err)
	}
}

func TestClearsCredentials(t *testing.T) {
	const value = "tskey-auth-daemon-test-6b0f"
	for _, name := range tsnetCredentials {
		t.Setenv(name, value)
	}
	paths := testPaths(t)
	r := start(t, paths, Options{})
	for _, name := range tsnetCredentials {
		if v, ok := os.LookupEnv(name); ok {
			t.Errorf("%s=%q is still set", name, v)
		}
	}
	if err := r.stop(); err != nil {
		t.Fatal(err)
	}
	log := readLog(t, paths)
	if !strings.Contains(log, "variables="+strings.Join(tsnetCredentials, ",")) || strings.Contains(log, value) {
		t.Errorf("log:\n%s", log)
	}
}

func TestNoCredentialsNoWarning(t *testing.T) {
	for _, name := range tsnetCredentials {
		if _, ok := os.LookupEnv(name); ok {
			t.Skipf("%s is set in the test environment", name)
		}
	}
	paths := testPaths(t)
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Fatal(err)
	}
	if log := readLog(t, paths); strings.Contains(log, "credentials") {
		t.Errorf("log:\n%s", log)
	}
}

func TestLogLevelAndStderr(t *testing.T) {
	for _, debug := range []bool{false, true} {
		paths := testPaths(t)
		r := start(t, paths, Options{Debug: debug})
		if err := r.stop(); err != nil {
			t.Fatal(err)
		}
		log := readLog(t, paths)
		if strings.Contains(log, "level=DEBUG msg=paths") != debug {
			t.Errorf("debug %v, log:\n%s", debug, log)
		}
		// In dev mode, stderr gets the same lines.
		if got := r.stderr.String(); got != log {
			t.Errorf("stderr\n%s\nlog\n%s", got, log)
		}
	}
}

func TestTeeHandler(t *testing.T) {
	var a, b bytes.Buffer
	// The tee passes each record only to the handlers that take its level,
	// and WithAttrs and WithGroup to all.
	h := teeHandler{
		slog.NewTextHandler(&a, &slog.HandlerOptions{Level: slog.LevelDebug}),
		slog.NewTextHandler(&b, &slog.HandlerOptions{Level: slog.LevelError}),
	}
	logger := slog.New(h).With("network", "home").WithGroup("g")
	logger.Info("info", "k", "v")
	logger.Error("error")
	if s := a.String(); !strings.Contains(s, "msg=info network=home g.k=v") || !strings.Contains(s, "msg=error") {
		t.Errorf("first handler got:\n%s", s)
	}
	if s := b.String(); strings.Contains(s, "msg=info") || !strings.Contains(s, "msg=error network=home") {
		t.Errorf("second handler got:\n%s", s)
	}
	if !h.Enabled(context.Background(), slog.LevelDebug) || teeHandler(nil).Enabled(context.Background(), slog.LevelError) {
		t.Error("Enabled")
	}
}

func TestVersion(t *testing.T) {
	for _, tt := range []struct {
		info debug.BuildInfo
		want string
	}{
		{
			debug.BuildInfo{
				Main:     debug.Module{Version: "v0.0.0-20261221093000-d50e61d96bd4+dirty"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "d50e61d96bd4f00dd00dd00dd00dd00dd00dd00d"}, {Key: "vcs.modified", Value: "true"}},
			},
			"v0.0.0-20261221093000-d50e61d96bd4+dirty",
		},
		{debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, "v1.2.3"},
		{
			debug.BuildInfo{
				Main:     debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "d50e61d96bd4f00d"}, {Key: "vcs.modified", Value: "true"}},
			},
			"(devel) d50e61d96bd4+dirty",
		},
		{
			debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}, {Key: "vcs.modified", Value: "false"}}},
			"(devel) abc",
		},
		{debug.BuildInfo{}, "(devel)"},
	} {
		if got := version(&tt.info); got != tt.want {
			t.Errorf("version(%+v) = %q, want %q", tt.info.Main, got, tt.want)
		}
	}
}

// TestReady checks that a daemon says that it is ready once it answers, and not at
// all if it cannot start.
func TestReady(t *testing.T) {
	paths := testPaths(t)
	answers := make(chan error, 2)
	r := launch(t, paths, Options{Ready: func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := ipc.NewClient(paths.Socket).GetStatus(ctx, &pb.GetStatusRequest{})
		answers <- err
	}})
	select {
	case err := <-answers:
		if err != nil {
			t.Errorf("it is ready, but does not answer: %v", err)
		}
	case err := <-r.done:
		t.Fatalf("the daemon stopped: %v", err)
	case <-time.After(30 * time.Second):
		t.Fatal("it does not say that it is ready")
	}
	if err := r.stop(); err != nil {
		t.Error(err)
	}

	// A file that is only not valid is another matter: see TestWaitForConfig.
	if err := os.Mkdir(paths.Config, 0o700); err != nil {
		t.Fatal(err)
	}
	r = launch(t, paths, Options{Ready: func() { t.Error("it is ready without its configuration file") }})
	if err := r.wait(); err == nil {
		t.Error("it started without its configuration file")
	}
}
