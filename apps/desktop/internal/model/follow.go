package model

import (
	"context"
	"time"
)

const (
	// RetryDelay is how long to wait before asking a daemon again that did not
	// answer.
	RetryDelay = time.Second
	// Patience is how long a daemon may be away before it is lost: longer than it
	// takes to start again.
	Patience = 5 * time.Second
)

// Follow follows the daemon until ctx ends, also across restarts of the daemon.
// It calls emit with every change.
func Follow(ctx context.Context, d Daemon, emit func(Connection)) {
	type answer struct {
		status Status
		err    error
	}
	answers := make(chan answer)
	// Apart from the loop below, because a request to a daemon that hangs may
	// neither get an answer nor fail.
	go func() {
		for ctx.Err() == nil {
			for s, err := range d.WatchStatus(ctx) {
				select {
				case answers <- answer{s, err}:
				case <-ctx.Done():
					return
				}
				if err != nil {
					break
				}
			}
			wait(ctx, RetryDelay)
		}
	}()

	var c Connection
	reason := &DaemonError{Kind: Unreachable}
	// The first answer may also never come.
	countdown := time.NewTimer(Patience)
	defer countdown.Stop()
	counting := true
	lose := func() {
		countdown.Stop()
		counting = false
		// Only if it is different, so that nothing is drawn again every second while
		// the daemon is away.
		if c.Kind != Lost || c.Err.Error() != reason.Error() || c.Err.Kind != reason.Kind || c.Err.User() != reason.User() {
			c = Connection{Kind: Lost, Status: c.Status, Err: reason}
			emit(c)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-countdown.C:
			lose()
		case a := <-answers:
			if a.err == nil {
				countdown.Stop()
				counting = false
				c = Connection{Kind: Answering, Status: a.status}
				emit(c)
				continue
			}
			reason = AsDaemonError(a.err)
			switch {
			case reason.Kind == NotAllowed || reason.Kind == Outdated || reason.Kind == Misconfigured:
				lose() // it has answered
			// It also goes away for a moment when its configuration file has been fixed.
			case c.Kind != Answering && !(c.Kind == Lost && c.Err.Kind == Misconfigured):
				lose()
			case !counting:
				countdown.Reset(Patience)
				counting = true
			}
		}
	}
}

// FollowTraffic calls emit with the traffic every second until ctx ends.
func FollowTraffic(ctx context.Context, d Daemon, emit func(Traffic)) {
	for ctx.Err() == nil {
		for t, err := range d.WatchTraffic(ctx) {
			if err != nil {
				break
			}
			emit(t)
		}
		wait(ctx, RetryDelay)
	}
}

func wait(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
