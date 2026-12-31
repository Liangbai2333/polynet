package osnet

import (
	"errors"
	"testing"
	"time"
)

func TestRouteGate(t *testing.T) {
	var g routeGate
	failure := errors.New("no route")
	started, result := make(chan struct{}), make(chan error, 1)
	changed := false // guarded by the gate
	go func() {
		result <- g.change(func() error {
			close(started)
			time.Sleep(50 * time.Millisecond)
			changed = true
			return failure
		})
	}()
	<-started
	g.wait()
	if !changed {
		t.Error("a reader got in during a change")
	}
	if err := <-result; err != failure {
		t.Errorf("change = %v, want the function's error", err)
	}

	read := time.Now()
	g.wait()
	g.change(func() error {
		if d := time.Since(read); d < readTime {
			t.Errorf("a change began %v after a reader got in, want %v", d, readTime)
		}
		return nil
	})
}
