package state

import (
	"context"
	"iter"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

var unreachable = &model.DaemonError{Kind: model.Unreachable}

// computer is one with a daemon that does what the test tells it.
type computer struct {
	model.Daemon

	mu      sync.Mutex
	changed chan struct{} // closed and replaced with every change
	runs    bool
	status  model.Status
}

func (c *computer) change(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f()
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *computer) stop() { c.change(func() { c.runs = false }) }

// start starts another one.
func (c *computer) start() {
	c.change(func() {
		c.runs = true
		c.status.StartedAt = c.status.StartedAt.Add(time.Minute)
	})
}

func (c *computer) WatchStatus(ctx context.Context) iter.Seq2[model.Status, error] {
	return func(yield func(model.Status, error) bool) {
		started := time.Time{}
		for {
			c.mu.Lock()
			s, runs, changed := c.status, c.runs, c.changed
			c.mu.Unlock()
			switch {
			case !runs || !started.IsZero() && !s.StartedAt.Equal(started):
				yield(model.Status{}, unreachable)
				return
			case !yield(s, nil):
				return
			}
			started = s.StartedAt
			select {
			case <-changed:
			case <-ctx.Done():
				yield(model.Status{}, ctx.Err())
				return
			}
		}
	}
}

// opened is an app in a bubble whose clock moves only in advance. Everything that
// is posted runs on the goroutine of the test, as it does on the main thread.
type opened struct {
	*App
	t     *testing.T
	pc    *computer
	posts chan func()
}

// openApp opens the app on this computer and does the test, about a second after
// that.
func openApp(t *testing.T, pc *computer, test func(a *opened)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer synctest.Wait()
		defer cancel()
		// The bubble knows only its own channels.
		pc.changed = make(chan struct{})
		a := &opened{t: t, pc: pc, posts: make(chan func())}
		a.App = New(ctx, pc, func() bool { return true }, func(f func()) {
			done := make(chan struct{})
			select {
			case a.posts <- func() { f(); close(done) }:
				<-done
			case <-ctx.Done():
			}
		})
		a.Follow()
		a.advance(time.Second)
		test(a)
	})
}

// advance lets the time go on, and then does all that is to be done at once.
func (a *opened) advance(d time.Duration) {
	end := time.After(d)
	for over := false; !over; {
		select {
		case f := <-a.posts:
			f()
		case <-end:
			over = true
		}
	}
	for {
		synctest.Wait()
		select {
		case f := <-a.posts:
			f()
		default:
			return
		}
	}
}
