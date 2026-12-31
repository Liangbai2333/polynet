package logs

import (
	"log/slog"
	"strconv"
	"sync"
	"time"
)

// Text of the entry that tells a follower it lost entries.
const (
	droppedMessage = "log entries dropped"
	droppedKey     = "dropped"
)

// follower passes entries to one reader through its own queue, so that
// logging never waits for the reader.
type follower struct {
	out  chan Entry    // unbuffered; the reader's channel
	wake chan struct{} // signals run that the queue may have changed
	done chan struct{}
	once sync.Once

	mu      sync.Mutex
	queue   []Entry
	max     int
	dropped int // entries lost since the reader last caught up
}

func newFollower(max int) *follower {
	return &follower{
		out:  make(chan Entry),
		wake: make(chan struct{}, 1),
		done: make(chan struct{}),
		max:  max,
	}
}

// push queues e for the reader without blocking. Once the queue is full,
// entries are dropped until the reader has emptied it.
func (f *follower) push(e Entry) {
	f.mu.Lock()
	if f.dropped > 0 || len(f.queue) >= f.max {
		f.dropped++
	} else {
		f.queue = append(f.queue, e)
	}
	f.mu.Unlock()
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// run sends the queued entries to the reader until stop. When the queue is
// empty after entries were dropped, it sends an entry saying how many.
func (f *follower) run() {
	for {
		f.mu.Lock()
		var e Entry
		ok := true
		switch {
		case len(f.queue) > 0:
			e = f.queue[0]
			f.queue[0] = Entry{}
			f.queue = f.queue[1:]
		case f.dropped > 0:
			e = Entry{
				Time:    time.Now(),
				Level:   slog.LevelWarn,
				Message: droppedMessage,
				Attrs:   map[string]string{droppedKey: strconv.Itoa(f.dropped)},
			}
			f.dropped = 0
		default:
			ok = false
		}
		f.mu.Unlock()

		if !ok {
			select {
			case <-f.wake:
				continue
			case <-f.done:
				return
			}
		}
		select {
		case f.out <- e:
		case <-f.done:
			return
		}
	}
}

func (f *follower) stop() {
	f.once.Do(func() { close(f.done) })
}
