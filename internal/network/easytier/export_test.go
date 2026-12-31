package easytier

import (
	"context"
	"errors"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"
)

// SetPollInterval changes how often networks poll and returns the previous
// interval. Set it before starting any.
func SetPollInterval(d time.Duration) time.Duration {
	old := pollInterval
	pollInterval = d
	return old
}

// LaneOf is which of a network's goroutines sends pkt.
func LaneOf(pkt []byte) int { return laneOf(pkt) }

// Get returns h's easytier-go Host.
func Get(ctx context.Context, h *Host) (*corehost.Host, error) { return h.get(ctx) }

// Listeners returns the listeners of n's running instance.
func Listeners(ctx context.Context, n *Network) ([]string, error) {
	n.mu.Lock()
	inst := n.inst
	n.mu.Unlock()
	if inst == nil {
		return nil, errors.New("not running")
	}
	info, err := inst.ShowNodeInfo(ctx)
	if err != nil {
		return nil, err
	}
	return info.GetListeners(), nil
}

// RaceDetector reports whether the tests run with the race detector.
func RaceDetector() bool {
	info, _ := debug.ReadBuildInfo()
	return slices.Contains(info.Settings, debug.BuildSetting{Key: "-race", Value: "true"})
}

// UseLoopback makes sockets see the loopback as the default route in tests
// that must also run without an internet connection. Set before Start.
func UseLoopback(t testing.TB, h *Host) {
	p := loopback(t)
	h.sockets.physical = func() physicalNetwork { return p }
}

// LoseRoutes installs a switch before Start. Once switched, hide the current
// instance's routes and age its observed connections instead of sleeping 8s.
func LoseRoutes(n *Network) func() {
	var lose atomic.Bool
	var old *corehost.Instance
	n.listRoutes = func(inst *corehost.Instance, ctx context.Context) ([]*corehost.Route, error) {
		if lose.Load() {
			if old == nil {
				old = inst
			}
			if inst == old {
				for k, since := range n.routes.since {
					n.routes.since[k] = since.Add(-routeTimeout)
				}
				return nil, nil
			}
		}
		return inst.ListRoute(ctx)
	}
	return func() { lose.Store(true) }
}

// AgeOffline skips only Polynet's 10s wait. Signal after the real instance
// has lost its connections and failed to dial the node again.
func AgeOffline(n *Network) <-chan struct{} {
	ready := make(chan struct{})
	aged := false
	n.listRoutes = func(inst *corehost.Instance, ctx context.Context) ([]*corehost.Route, error) {
		if !aged && !n.offline.since.IsZero() && n.lastConnectError != "" {
			n.offline.since = n.offline.since.Add(-offlineTimeout)
			aged = true
			close(ready)
		}
		return inst.ListRoute(ctx)
	}
	return ready
}

// HoldRestart makes the next start wait in Host.get until released or
// cancelled, as in TestSystemChangedLifecycle. Use a dedicated Host.
func HoldRestart(t testing.TB, n *Network) (starting func() bool, release func(error)) {
	h := n.host
	old := n.sockets.Load()
	a := &hostAttempt{done: make(chan struct{})}
	h.mu.Lock()
	host := h.host
	h.host, h.attempt = nil, a
	h.mu.Unlock()
	restore := func() {
		h.mu.Lock()
		h.host, h.attempt = host, nil
		h.mu.Unlock()
	}
	unblock := sync.OnceFunc(func() { close(a.done) })
	t.Cleanup(func() {
		restore()
		unblock()
	})
	release = func(err error) {
		// Keep a failed attempt visible even if get hasn't started yet.
		if err == nil {
			restore()
		}
		a.err = err
		unblock()
	}
	return func() bool { sn := n.sockets.Load(); return sn != nil && sn != old }, release
}

func InstanceID(n *Network) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.inst.ID()
}
