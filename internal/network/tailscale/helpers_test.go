package tailscale

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// logBuffer collects log output.
type logBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type testNetwork struct {
	*Network
	logs     *logBuffer
	received *recorder // what came in, unless the test sets opts.Receive
}

// newTestNetwork returns a network against c with its state in dir (a new
// temporary directory if empty). It accepts subnet routes, unless the test
// changes cfg, and is closed when the test ends. Every
// dial tsnet makes over the host network (to the control server) must go to
// a loopback address, or the test fails: the tests must never reach a real
// Tailscale server. So do dials over the system's routes and lookups of the
// control server, unless the test replaces them.
func newTestNetwork(t testing.TB, c *tailscaletest.Control, hostname, dir string) *testNetwork {
	t.Helper()
	if dir == "" {
		dir = filepath.Join(t.TempDir(), "state")
	}
	logs := new(logBuffer)
	received := new(recorder)
	n, err := New(Config{Name: "home", ControlURL: c.URL, Hostname: hostname, AcceptRoutes: true}, Options{
		StateDir: dir,
		Receive:  received.receive,
		Logger:   slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}
	n.pollInterval = 100 * time.Millisecond
	n.boundDial = loopbackOnlyDial(t)
	n.routedDial = func(_ context.Context, network, addr string) (net.Conn, error) {
		t.Errorf("tsnet dialed %s %s over the system's routes; the test has no fake IPs", network, addr)
		return nil, fmt.Errorf("test refuses to dial %s", addr)
	}
	n.lookupIP = func(_ context.Context, host string) ([]netip.Addr, error) {
		t.Errorf("a lookup of %q; the test has no fake IPs", host)
		return nil, fmt.Errorf("test refuses to look up %s", host)
	}
	t.Cleanup(func() { n.Close() })
	return &testNetwork{Network: n, logs: logs, received: received}
}

func loopbackOnlyDial(t testing.TB) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err == nil {
			if ip, err := netip.ParseAddr(host); err == nil && ip.IsLoopback() {
				var d net.Dialer
				return d.DialContext(ctx, network, addr)
			}
		}
		t.Errorf("tsnet dialed %s %s; tests may only dial loopback addresses", network, addr)
		return nil, fmt.Errorf("test refuses to dial %s", addr)
	}
}

func (n *testNetwork) start(t testing.TB) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := n.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
}

// wait waits up to 30 seconds for a snapshot that satisfies ok and returns
// it. Every snapshot it sees, including ones that don't satisfy ok, goes to
// seen if it is non-nil.
func (n *testNetwork) wait(t testing.TB, what string, ok func(network.Status) bool, seen func(network.Status)) network.Status {
	t.Helper()
	timeout := time.After(30 * time.Second)
	for {
		st := n.Status()
		if seen != nil {
			seen(st)
		}
		if ok(st) {
			return st
		}
		select {
		case <-n.Changed():
		case <-time.After(time.Second): // in case another reader took the signal
		case <-timeout:
			t.Fatalf("timed out waiting for %s; status: %s", what, describe(st))
		}
	}
}

func (n *testNetwork) waitState(t testing.TB, want network.State) network.Status {
	t.Helper()
	return n.wait(t, want.String(), func(st network.Status) bool { return st.State == want }, nil)
}

// waitLog waits up to 30 seconds for text to appear in the logs.
func (n *testNetwork) waitLog(t *testing.T, text string) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for !strings.Contains(n.logs.String(), text) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %q in the logs", text)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func describe(st network.Status) string {
	var b strings.Builder
	fmt.Fprintf(&b, "state=%v login_url=%q problems=%v self=%+v peers=[", st.State, st.LoginURL, st.Problems, st.Self)
	for i, p := range st.Peers {
		if i > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%+v", p)
	}
	b.WriteString("]")
	return b.String()
}

func testCtx(t testing.TB) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}
