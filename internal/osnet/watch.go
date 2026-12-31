package osnet

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const (
	// Changes come in bursts. Wait this long after the first one, so that
	// one signal covers them, and leave signalInterval between signals.
	settleDelay    = 200 * time.Millisecond
	signalInterval = time.Second

	sleepInterval = 5 * time.Second
	// Peers rarely give up on a connection in less (ADR-032).
	minSleep = 30 * time.Second

	minRetry = time.Second
	maxRetry = 30 * time.Second
)

// watcher turns changes in the system's network settings, and sleep, into
// signals for core. The sources that notice them differ by platform.
type watcher struct {
	logger  *slog.Logger
	noticed chan struct{} // capacity 1
	signals chan struct{} // capacity 1
	sleep   sleepClock

	mu     sync.Mutex
	reason string // the first change since the last signal, for the log
	count  int    // of changes since then

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// A source calls started when it is watching, and changed for each change,
// until it fails or ctx is done. It leaves nothing running.
type source struct {
	name string
	run  func(ctx context.Context, started func(), changed func(what string)) error
}

// startWatcher starts the sources. asleep returns how long the machine has
// slept since some fixed time.
func startWatcher(logger *slog.Logger, asleep func() (time.Duration, error), sources ...source) *watcher {
	ctx, cancel := context.WithCancel(context.Background())
	w := &watcher{
		logger:  logger,
		noticed: make(chan struct{}, 1),
		signals: make(chan struct{}, 1),
		sleep:   sleepClock{asleep: asleep},
		cancel:  cancel,
	}
	w.sleep.look()
	w.wg.Go(func() { w.signal(ctx) })
	w.wg.Go(func() { w.watchSleep(ctx) })
	for _, s := range sources {
		w.wg.Go(func() { w.watch(ctx, s) })
	}
	return w
}

// stop returns when the sources have stopped. Safe to call twice.
func (w *watcher) stop() {
	w.cancel()
	w.wg.Wait()
}

// changed notes a change. It never blocks.
func (w *watcher) changed(what string) {
	w.sleep.look()
	w.notice(what)
}

func (w *watcher) notice(what string) {
	w.mu.Lock()
	if w.count == 0 {
		w.reason = what
	}
	w.count++
	w.mu.Unlock()
	notify(w.noticed)
}

// notify leaves a value in c, which has a capacity of 1.
func notify(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default: // the last one is still unread
	}
}

// signal merges the changes into signals. Each change is followed by one.
func (w *watcher) signal(ctx context.Context) {
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.noticed:
		}
		// The delay starts at the first change, so that endless changes
		// cannot put the signal off.
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(settleDelay, signalInterval-time.Since(last))):
		}
		// Whoever gets this signal sees everything up to here. A change
		// after this gets another one.
		select {
		case <-w.noticed:
		default:
		}
		w.mu.Lock()
		w.logger.Debug("the system's network settings changed", "first", w.reason, "changes", w.count)
		w.count = 0
		w.mu.Unlock()
		notify(w.signals)
		last = time.Now()
	}
}

func (w *watcher) watchSleep(ctx context.Context) {
	t := time.NewTicker(sleepInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if w.sleep.look() {
				w.notice("sleep")
			}
		}
	}
}

func (w *watcher) slept() bool {
	if w.sleep.look() {
		w.notice("sleep")
	}
	return w.sleep.take()
}

// watch keeps s running. Anything may have changed while it was not, so
// that counts as a change.
func (w *watcher) watch(ctx context.Context, s source) {
	delay := minRetry
	failure, restarted := "", false
	for {
		began := time.Now()
		err := s.run(ctx, func() {
			if restarted {
				w.changed("a new watch of the " + s.name)
			}
		}, w.changed)
		if ctx.Err() != nil {
			return
		}
		if time.Since(began) >= maxRetry {
			delay, failure = minRetry, "" // it did work
		}
		if text := err.Error(); text != failure {
			w.logger.Warn("cannot watch all of the system's network settings; trying again", "source", s.name, "err", text)
			failure = text
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(2*delay, maxRetry)
		restarted = true
	}
}

// sleepClock notices when the machine has slept, for minSleep or more
// between two looks. Changing the time of day does not count.
type sleepClock struct {
	asleep func() (time.Duration, error)

	mu    sync.Mutex
	known bool // last is set
	last  time.Duration
	slept bool
}

// look reports whether the machine has slept since the last look.
func (c *sleepClock) look() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	now, err := c.asleep()
	if err != nil {
		return false
	}
	slept := c.known && now-c.last >= minSleep
	c.known, c.last = true, now
	c.slept = c.slept || slept
	return slept
}

// take reports whether any look since the last take noticed sleep.
func (c *sleepClock) take() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	slept := c.slept
	c.slept = false
	return slept
}

// The keys to watch in the system's dynamic store. The system reports
// Global/DNS for any change of its DNS configuration, such as a file in
// /etc/resolver. It reports both Global keys for our own entries too: see
// storeWatch. The last command shows that the watch is on: nothing else
// prints a notifier.
const (
	globalDNS     = "State:/Network/Global/DNS"
	globalIPv4    = "State:/Network/Global/IPv4"
	watchCommands = "n.add " + globalDNS + "\n" +
		"n.add " + globalIPv4 + "\n" +
		"n.add State:/Network/Service/[^/]+/DNS pattern\n" +
		"n.add Setup:/Network/Service/[^/]+/DNS pattern\n" +
		"n.watch\n" +
		"n.list\n"
)

type storeEvent int

const (
	storeOther   storeEvent = iota // nothing of interest
	storeReady                     // the watch is on
	storeChanged                   // by someone else
	storeDNS                       // globalDNS, maybe because of our entries
	storeIPv4                      // globalIPv4, likewise
)

// parseEvent reads a line that scutil prints while watching. macOS 27 has the
// time before "changedKey", macOS 26 does not. A key that it cannot read
// counts as changed by someone else.
func parseEvent(line string) storeEvent {
	if strings.Contains(line, "notifier key [0]") {
		return storeReady
	}
	_, change, ok := strings.Cut(line, "changedKey [")
	if !ok {
		return storeOther
	}
	_, key, _ := strings.Cut(change, "] = ")
	key = strings.TrimSpace(key)
	switch key {
	case globalDNS:
		return storeDNS
	case globalIPv4:
		return storeIPv4
	}
	_, service, _ := strings.Cut(key, ":/Network/Service/")
	if strings.HasPrefix(service, servicePrefix) {
		return storeOther
	}
	return storeChanged
}

// readLines calls f with each line of r until r fails. It drops the rest of
// a line longer than its buffer.
func readLines(r io.Reader, f func(line string)) {
	b := bufio.NewReaderSize(r, 4096)
	for {
		line, long, err := b.ReadLine()
		if err != nil {
			return
		}
		f(string(line))
		for long && err == nil {
			_, long, err = b.ReadLine()
		}
	}
}
