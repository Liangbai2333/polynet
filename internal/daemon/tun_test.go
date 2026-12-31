package daemon

import (
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/core"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/nat/nattest"
	"github.com/liangbai2333/polynet/internal/problem"
)

// fakeTUN is a local TUN in memory. It only remembers the routes and the DNS
// domains; lookup asks for names in those.
type fakeTUN struct {
	*nattest.Device
	lan     []netip.Prefix // what LAN returns; set it before starting the daemon
	changed chan struct{}  // see signal

	mu      sync.Mutex
	routes  []netip.Prefix
	domains []string
	syncs   int            // calls of SyncDNS
	dns     netip.AddrPort // where it listens for queries, over UDP and TCP
	closed  bool
}

func newFakeTUN() *fakeTUN {
	return &fakeTUN{Device: nattest.New(), changed: make(chan struct{}, 1)}
}

func (*fakeTUN) Interface() string { return "utun-test" }

func (d *fakeTUN) Sync(want []netip.Prefix) ([]problem.Problem, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.routes = want
	return nil, nil
}

func (*fakeTUN) SetInbound(bool) error { return nil }

func (*fakeTUN) PermitOwn(tcp, udp []netip.AddrPort) error { return nil }

func (d *fakeTUN) currentRoutes() []netip.Prefix {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.routes
}

func (d *fakeTUN) Close() error {
	d.mu.Lock()
	d.closed = true
	d.mu.Unlock()
	return d.Device.Close()
}

func (d *fakeTUN) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

// open is a TUNOpener that returns d.
func (d *fakeTUN) open(*config.Config, *slog.Logger) (core.TUN, error) { return d, nil }

func asRoot() bool    { return true }
func asNonRoot() bool { return false }

func forwardingOf(t *testing.T, r *running) *pb.Forwarding {
	t.Helper()
	return status(t, r.client()).GetForwarding()
}

// TestOpenTUNAsRoot checks that the TUN is opened for the configuration in
// the file, before any network starts, and that status shows it.
func TestOpenTUNAsRoot(t *testing.T) {
	paths := testPaths(t)
	writeFirstConfig(t, paths, `{"fakeipRange": "198.18.64.0/20", "networks": [{"name": "home", "tailscale": {"controlUrl": "http://127.0.0.1:1"}}]}`)
	dev := newFakeTUN()
	calls := 0
	r := start(t, paths, Options{root: asRoot, OpenTUN: func(cfg *config.Config, logger *slog.Logger) (core.TUN, error) {
		calls++
		if got := cfg.LocalAddr().String(); got != "198.18.64.1" {
			t.Errorf("local address %s", got)
		}
		if log := readLog(t, paths); strings.Contains(log, "starting network") {
			t.Errorf("a network started before the TUN was open:\n%s", log)
		}
		return dev, nil
	}})
	f := forwardingOf(t, r)
	if calls != 1 || !f.Enabled || f.Interface != "utun-test" || f.Address != "198.18.64.1" || len(f.Problems) != 0 {
		t.Errorf("%d calls, forwarding %v", calls, f)
	}
	if log := readLog(t, paths); !strings.Contains(log, `msg="starting network" network=home`) {
		t.Errorf("home did not start:\n%s", log)
	}
	if err := r.stop(); err != nil {
		t.Fatal(err)
	}
	if !dev.isClosed() {
		t.Error("the TUN is still open")
	}
}

// TestNotForwarding checks the cases in which the daemon runs without a TUN.
func TestNotForwarding(t *testing.T) {
	for _, tt := range []struct {
		name string
		opts func(*testing.T) Options
		log  string // a warning, "" for none
	}{
		{"not root", func(t *testing.T) Options {
			return Options{root: asNonRoot, OpenTUN: func(*config.Config, *slog.Logger) (core.TUN, error) {
				t.Error("opened a TUN without root")
				return nil, errors.New("not root")
			}}
		}, ""},
		{"not supported", func(*testing.T) Options {
			return Options{root: asRoot, OpenTUN: func(*config.Config, *slog.Logger) (core.TUN, error) {
				return nil, fmt.Errorf("opening the local TUN: %w", errors.ErrUnsupported)
			}}
		}, "this system is not supported yet"},
		{"no OpenTUN", func(*testing.T) Options { return Options{root: asRoot} }, "Options.OpenTUN is not set"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			paths := testPaths(t)
			r := start(t, paths, tt.opts(t))
			if f := forwardingOf(t, r); f.Enabled || f.Interface != "" || f.Address != "" {
				t.Errorf("forwarding %v", f)
			}
			if err := r.stop(); err != nil {
				t.Fatal(err)
			}
			log := readLog(t, paths)
			if warned := strings.Contains(log, "not forwarding packets"); warned != (tt.log != "") || !strings.Contains(log, tt.log) {
				t.Errorf("log, want %q:\n%s", tt.log, log)
			}
		})
	}
}

// TestOpenTUNFails checks that the daemon does not start without the TUN it
// needs, and returns the problem.
func TestOpenTUNFails(t *testing.T) {
	paths := testPaths(t)
	inUse := problem.New(problem.FakeipRangeInUse, map[string]string{problem.ParamRange: "198.19.0.0/18", problem.ParamInterface: "utun9"})
	r := launch(t, paths, Options{root: asRoot, OpenTUN: func(*config.Config, *slog.Logger) (core.TUN, error) {
		return nil, fmt.Errorf("checking fakeipRange: %w", inUse)
	}})
	err := r.wait()
	var pe *problem.Error
	if !errors.As(err, &pe) || pe != inUse {
		t.Errorf("Run: %v", err)
	}
	if socketThere(paths.Socket) {
		t.Error("there is a socket")
	}
	if log := readLog(t, paths); !strings.Contains(log, "cannot start") || !strings.Contains(log, "utun9") {
		t.Errorf("log:\n%s", log)
	}
	// The lock is released.
	if err := start(t, paths, Options{}).stop(); err != nil {
		t.Fatal(err)
	}
}

// TestStartFailureClosesTUN checks that no TUN is left when a later step of
// starting fails.
func TestStartFailureClosesTUN(t *testing.T) {
	paths := testPaths(t)
	paths.Socket = filepath.Join(t.TempDir(), "no-such-directory", "s")
	dev := newFakeTUN()
	r := launch(t, paths, Options{root: asRoot, OpenTUN: dev.open})
	if err := r.wait(); err == nil || !strings.Contains(err.Error(), "listening on") {
		t.Errorf("Run: %v", err)
	}
	if !dev.isClosed() {
		t.Error("the TUN is still open")
	}
}

// TestForwardingBreaks checks that the daemon stops in order, with an error,
// when the TUN breaks.
func TestForwardingBreaks(t *testing.T) {
	paths := testPaths(t)
	dev := newFakeTUN()
	var mu sync.Mutex
	var steps []string
	r := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, trace: func(s string) {
		mu.Lock()
		defer mu.Unlock()
		steps = append(steps, s)
	}})
	dev.Device.Close() // not through core
	err := r.wait()
	if err == nil || !strings.Contains(err.Error(), "forwarding packets: reading from utun-test") {
		t.Errorf("Run: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(steps, stopOrder) {
		t.Errorf("steps %q, want %q", steps, stopOrder)
	}
	if socketThere(paths.Socket) {
		t.Error("there is a socket")
	}
	if log := readLog(t, paths); !strings.Contains(log, `level=ERROR msg="polynet daemon stopping" err="forwarding packets: reading from utun-test`) {
		t.Errorf("log:\n%s", log)
	}
}

// writeFirstConfig writes the configuration file before the daemon has
// created its directory.
func writeFirstConfig(t *testing.T, paths config.Paths, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(paths.Config), 0o700); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, paths.Config, content)
}
