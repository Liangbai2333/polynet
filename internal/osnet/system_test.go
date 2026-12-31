//go:build systest && (darwin || windows)

package osnet

import (
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/problem"
)

var testRange = prefix("198.19.0.0/18")

// routeOwner returns the interface of the exact route, or "" if absent.
func routeOwner(t *testing.T, dst netip.Prefix) string {
	t.Helper()
	s, err := readState()
	if err != nil {
		t.Fatal(err)
	}
	var owner string
	for _, r := range s.routes {
		if r.dst != dst {
			continue
		}
		if owner != "" || s.names[r.index] == "" {
			t.Fatalf("ambiguous or unknown owner of %v", dst)
		}
		owner = s.names[r.index]
	}
	return owner
}

func checkRoute(t *testing.T, dst netip.Prefix, want string) {
	t.Helper()
	if got := routeOwner(t, dst); got != want {
		t.Fatalf("route %v via %q, want %q", dst, got, want)
	}
}

func syncRoutes(t *testing.T, dev *TUN, want []netip.Prefix, conflicts ...problem.Problem) {
	t.Helper()
	got, err := dev.Sync(want)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, conflicts) {
		t.Fatalf("Sync(%v) conflicts = %v, want %v", want, got, conflicts)
	}
}

// quiet waits until no signal has come for a while.
func quiet(t *testing.T, dev *TUN) {
	t.Helper()
	until := time.Now().Add(20 * time.Second)
	for {
		select {
		case <-dev.Changed():
			if time.Now().After(until) {
				t.Fatal("the signals do not end")
			}
		case <-time.After(1500 * time.Millisecond):
			return
		}
	}
}

// checkSignal expects a signal within a second of the start of change. One
// that comes before settleDelay is about something earlier: the signal for
// change comes at least signalInterval after it.
func checkSignal(t *testing.T, dev *TUN, name string, change func()) {
	t.Helper()
	quiet(t, dev)
	began := time.Now()
	type result struct{ at, early time.Duration }
	came := make(chan result, 1)
	go func() {
		var r result
		timeout := time.After(5 * time.Second)
		for {
			select {
			case <-dev.Changed():
				if r.at = time.Since(began); r.at < settleDelay {
					r.early = r.at
					continue
				}
			case <-timeout:
				r.at = 0
			}
			came <- r
			return
		}
	}()
	change()
	r := <-came
	limit := time.Second
	if r.early > 0 {
		t.Logf("%s: skipped a signal after %v", name, r.early.Round(time.Millisecond))
		limit = r.early + signalInterval + settleDelay
	}
	switch at := r.at.Round(time.Millisecond); {
	case at == 0:
		t.Errorf("%s: no signal", name)
	case r.at > limit:
		t.Errorf("%s: a signal after %v", name, at)
	default:
		t.Logf("%s: a signal after %v", name, at)
	}
}

// checkQuiet expects no signal after change.
func checkQuiet(t *testing.T, dev *TUN, name string, change func()) {
	t.Helper()
	quiet(t, dev)
	change()
	select {
	case <-dev.Changed():
		t.Errorf("%s: a signal; see its reason in the log", name)
	case <-time.After(1500 * time.Millisecond):
	}
}
