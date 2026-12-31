package model_test

import (
	"context"
	"iter"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/fixtures"
	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

// scripted is a daemon whose answers the test gives. Each request takes the next
// ones, up to an error, or hangs if there is none.
type scripted struct {
	Daemon
	answers  chan any // Status or error
	requests atomic.Int32
}

func (d *scripted) WatchStatus(ctx context.Context) iter.Seq2[Status, error] {
	d.requests.Add(1)
	return func(yield func(Status, error) bool) {
		for {
			select {
			case <-ctx.Done():
				return
			case a := <-d.answers:
				switch a := a.(type) {
				case Status:
					if !yield(a, nil) {
						return
					}
				case error:
					yield(Status{}, a)
					return
				}
			}
		}
	}
}

// following runs Follow while the test goes on, in a bubble whose clock moves by
// itself.
func following(t *testing.T, test func(d *scripted, now func() Connection)) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer synctest.Wait()
		defer cancel()
		d := &scripted{answers: make(chan any)}
		var last atomic.Pointer[Connection]
		last.Store(new(Connection))
		go Follow(ctx, d, func(c Connection) { last.Store(&c) })
		test(d, func() Connection { synctest.Wait(); return *last.Load() })
	})
}

func wantLost(t *testing.T, c Connection, k ErrorKind) {
	t.Helper()
	if c.Kind != Lost || c.Err.Kind != k {
		t.Errorf("connection %v, %v; want lost, %v", c.Kind, c.Err, k)
	}
}

var unreachable = &DaemonError{Kind: Unreachable}

func TestFirstFailureCountsAtOnce(t *testing.T) {
	following(t, func(d *scripted, now func() Connection) {
		d.answers <- unreachable
		wantLost(t, now(), Unreachable)
	})
}

func TestFirstAnswerNeverComes(t *testing.T) {
	following(t, func(d *scripted, now func() Connection) {
		time.Sleep(Patience - time.Millisecond)
		if c := now(); c.Kind != NotYet {
			t.Errorf("connection %v before the time is over", c.Kind)
		}
		time.Sleep(2 * time.Millisecond)
		wantLost(t, now(), Unreachable)
	})
}

func TestRestartChangesNothing(t *testing.T) {
	following(t, func(d *scripted, now func() Connection) {
		d.answers <- fixtures.Status()
		for range 4 { // about 3 seconds
			d.answers <- unreachable
			if c := now(); c.Kind != Answering {
				t.Fatalf("lost at once: %v", c.Err)
			}
		}
		d.answers <- fixtures.Status(fixtures.Home())
		// The time from before does not count any more.
		time.Sleep(time.Minute)
		if c := now(); c.Kind != Answering || len(c.Status.Networks) != 1 {
			t.Errorf("connection %v with %d networks", c.Kind, len(c.Status.Networks))
		}
	})
}

func TestLostAfterAWhile(t *testing.T) {
	following(t, func(d *scripted, now func() Connection) {
		d.answers <- fixtures.Status()
		start := time.Now()
		for time.Since(start) < Patience {
			d.answers <- unreachable
		}
		c := now()
		wantLost(t, c, Unreachable)
		if len(c.Status.Networks) != 3 {
			t.Error("what the daemon said last is gone")
		}
	})
}

// The daemon has its socket but neither answers nor fails.
func TestLostWhileARequestHangs(t *testing.T) {
	following(t, func(d *scripted, now func() Connection) {
		d.answers <- fixtures.Status()
		d.answers <- unreachable
		time.Sleep(Patience - time.Millisecond)
		if c := now(); c.Kind != Answering || d.requests.Load() != 2 {
			t.Errorf("connection %v after %d requests", c.Kind, d.requests.Load())
		}
		time.Sleep(2 * time.Millisecond)
		wantLost(t, now(), Unreachable)
	})
}

func TestAnswersThatWaitingDoesNotChange(t *testing.T) {
	for _, k := range []ErrorKind{NotAllowed, Outdated, Misconfigured} {
		following(t, func(d *scripted, now func() Connection) {
			d.answers <- fixtures.Status()
			d.answers <- &DaemonError{Kind: k}
			wantLost(t, now(), k)
		})
	}
}

// When the file is right again, the daemon is away for a moment before it has
// started everything. That is not the time to say that it does not run.
func TestConfigurationIsFixed(t *testing.T) {
	mistakes := func(n int) error { return &DaemonError{Kind: Misconfigured, Problems: fixtures.Mistakes()[:n]} }
	following(t, func(d *scripted, now func() Connection) {
		d.answers <- mistakes(2)
		wantLost(t, now(), Misconfigured)
		d.answers <- mistakes(1)
		if c := now(); len(c.Err.Problems) != 1 {
			t.Errorf("mistakes %v", c.Err.Problems)
		}
		for range 3 {
			d.answers <- unreachable
			wantLost(t, now(), Misconfigured)
		}
		d.answers <- fixtures.Status()
		if c := now(); c.Kind != Answering {
			t.Errorf("connection %v, %v", c.Kind, c.Err)
		}
	})
	following(t, func(d *scripted, now func() Connection) {
		d.answers <- mistakes(1)
		d.answers <- unreachable
		time.Sleep(Patience - time.Millisecond)
		wantLost(t, now(), Misconfigured)
		time.Sleep(2 * time.Millisecond)
		wantLost(t, now(), Unreachable)
	})
}
