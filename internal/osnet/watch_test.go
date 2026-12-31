package osnet

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func neverAsleep() (time.Duration, error) { return 0, nil }

// recorder reads the signals of a watcher at once, and notes when they came.
type recorder struct {
	w     *watcher
	began time.Time

	mu sync.Mutex
	at []time.Duration
}

func (r *recorder) signals() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.at)
}

// record starts a watcher that stops with the test. Call it in a bubble.
func record(t *testing.T, asleep func() (time.Duration, error), sources ...source) *recorder {
	t.Helper()
	r := &recorder{w: startWatcher(slog.New(slog.DiscardHandler), asleep, sources...), began: time.Now()}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.w.signals:
				r.mu.Lock()
				r.at = append(r.at, time.Since(r.began))
				r.mu.Unlock()
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		r.w.stop()
		r.w.stop() // safe
	})
	return r
}

// check waits for d, then compares the times of all signals so far.
func (r *recorder) check(t *testing.T, d time.Duration, want ...time.Duration) {
	t.Helper()
	time.Sleep(d)
	synctest.Wait()
	if got := r.signals(); !slices.Equal(got, want) {
		t.Fatalf("signals at %v, want %v", got, want)
	}
}

const ms = time.Millisecond

func TestSignalOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := record(t, neverAsleep)
		r.check(t, time.Minute)
		r.w.changed("test")
		r.check(t, 199*ms)
		r.check(t, time.Minute, time.Minute+200*ms)
	})
}

func TestSignalBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := record(t, neverAsleep)
		for range 19 { // for 190 ms
			r.w.changed("test")
			time.Sleep(10 * ms)
		}
		r.check(t, 700*ms, 200*ms)
		// Now the last signal is 690 ms ago, so this one has to wait.
		r.w.changed("test")
		r.check(t, time.Minute, 200*ms, 1200*ms)
		r.w.changed("test")
		r.check(t, time.Minute, 200*ms, 1200*ms, 60890*ms+200*ms)
	})
}

// Endless changes must not put the signals off.
func TestSignalEndless(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := record(t, neverAsleep)
		var want []time.Duration
		for i := range 1000 { // until 9.99 s
			r.w.changed("test")
			time.Sleep(10 * ms)
			if i%100 == 0 {
				want = append(want, time.Duration(i)*10*ms+200*ms)
			}
		}
		r.check(t, time.Minute, append(want, 10200*ms)...)
	})
}

// Whatever the times of the changes, a signal follows each of them, and the
// signals keep their distance.
func TestSignalFollows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		seed := rand.Uint64()
		rng := rand.New(rand.NewPCG(seed, 0))
		r := record(t, neverAsleep)
		var changes []time.Duration
		for range 5000 {
			time.Sleep(time.Duration(rng.ExpFloat64() * float64(400*ms)))
			changes = append(changes, time.Since(r.began))
			r.w.changed("test")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		signals := r.signals()
		for i, at := range signals {
			if i > 0 && at-signals[i-1] < time.Second {
				t.Fatalf("seed %d: signals at %v and %v", seed, signals[i-1], at)
			}
		}
		next := 0
		for _, at := range changes {
			for next < len(signals) && signals[next] < at {
				next++
			}
			if next == len(signals) || signals[next]-at > time.Second {
				t.Fatalf("seed %d: no signal soon after the change at %v", seed, at)
			}
		}
	})
}

// Without a reader, changes do not block, and one signal waits.
func TestSignalUnread(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := startWatcher(slog.New(slog.DiscardHandler), neverAsleep)
		defer w.stop()
		began := time.Now()
		for range 1000 {
			w.changed("test")
		}
		if d := time.Since(began); d != 0 {
			t.Fatalf("blocked for %v", d)
		}
		for range 10 {
			time.Sleep(time.Second)
			w.changed("test")
		}
		time.Sleep(time.Minute)
		<-w.signals
		select {
		case <-w.signals:
			t.Fatal("two signals waited")
		case <-time.After(time.Minute):
		}
		w.changed("test")
		time.Sleep(settleDelay)
		synctest.Wait()
		select {
		case <-w.signals:
		default:
			t.Fatal("no signal for the change after that")
		}
	})
}

// fakeClocks is how far the clock that stops during sleep is behind.
type fakeClocks struct {
	mu     sync.Mutex
	asleep time.Duration
	err    error
}

func (c *fakeClocks) read() (time.Duration, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.asleep, c.err
}

func (c *fakeClocks) sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asleep += d
}

func (c *fakeClocks) fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

func TestSlept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := &fakeClocks{asleep: 100 * time.Hour} // before Polynet started
		r := record(t, c.read)
		take := func(want bool) {
			t.Helper()
			if got := r.w.slept(); got != want {
				t.Fatalf("slept = %t, want %t", got, want)
			}
		}
		take(false)
		r.check(t, time.Hour) // awake
		take(false)

		// Short sleeps do not count, and do not add up over the looks.
		c.sleep(29 * time.Second)
		take(false)
		c.sleep(29 * time.Second)
		r.check(t, 6*time.Second)
		take(false)

		// slept sees it by itself, and reports it once. A signal follows.
		c.sleep(31 * time.Second)
		take(true)
		take(false)
		want := []time.Duration{time.Hour + 6*time.Second + 200*ms}
		r.check(t, 14*time.Second, want...) // until 1:00:20
		take(false)

		// Without any other message, it takes 5 s at most.
		time.Sleep(time.Second)
		c.sleep(8 * time.Hour)
		want = append(want, time.Hour+25*time.Second+200*ms)
		r.check(t, 9*time.Second, want...) // until 1:00:30
		take(true)
		take(false)

		// Two sleeps before the question are one answer.
		time.Sleep(time.Second)
		c.sleep(time.Minute)
		r.w.changed("test")
		time.Sleep(2 * time.Second)
		c.sleep(time.Minute)
		r.w.changed("test")
		take(true)
		take(false)

		// An error is no sleep, and hides none.
		c.fail(errors.New("no clock"))
		c.sleep(time.Minute)
		take(false)
		c.fail(nil)
		take(true)
	})
}

func TestSourceRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var (
			log   lockedBuffer
			mu    sync.Mutex
			runs  []time.Duration // since the last step
			works bool
			lasts time.Duration
		)
		began := time.Now()
		logger := slog.New(slog.NewTextHandler(&log, nil))
		w := startWatcher(logger, neverAsleep, source{"test", func(ctx context.Context, started func(), _ func(string)) error {
			mu.Lock()
			runs = append(runs, time.Since(began))
			works, lasts := works, lasts
			mu.Unlock()
			if !works {
				return errors.New("no such program")
			}
			started()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(lasts):
				return errors.New("exited")
			}
		}})
		defer w.stop()
		step := func(name string, d time.Duration, signals int, logs string, starts ...time.Duration) {
			t.Helper()
			time.Sleep(d)
			synctest.Wait()
			got := 0
			for len(w.signals) > 0 {
				<-w.signals
				got++
			}
			if got != signals {
				t.Errorf("%s: %d signals, want %d", name, got, signals)
			}
			mu.Lock()
			defer mu.Unlock()
			for i := range starts {
				starts[i] *= time.Second
			}
			if !slices.Equal(runs, starts) {
				t.Errorf("%s: started at %v, want %v", name, runs, starts)
			}
			var errs []string
			for line := range strings.Lines(log.take()) {
				if _, err, ok := strings.Cut(line, "source=test err="); ok {
					errs = append(errs, strings.TrimSpace(err))
				}
			}
			if got := strings.Join(errs, ","); got != logs {
				t.Errorf("%s: logged %s, want %s", name, got, logs)
			}
			runs = nil
		}
		set := func(ok bool, d time.Duration) {
			mu.Lock()
			defer mu.Unlock()
			works, lasts = ok, d
		}
		// Everything may have changed once it works again, not before.
		step("cannot start", 100*time.Second, 0, `"no such program"`, 0, 1, 3, 7, 15, 31, 61, 91)
		set(true, 40*time.Second)
		step("starts", 22*time.Second, 1, "", 121)
		step("exits", 39500*ms, 0, "exited") // at 161 s
		// It ran long enough to try again soon.
		step("starts again", time.Second, 1, "", 162)
		set(true, 0)
		step("exits at once", 60*time.Second, 1, "exited", 203, 205, 209, 217)
	})
}

// lockedBuffer collects a log.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(b)
}

// take returns what was written since the last take.
func (l *lockedBuffer) take() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	defer l.b.Reset()
	return l.b.String()
}

// The first start is not a change, and the sources stop before stop returns.
func TestSourceStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stopped := 0
		run := func(ctx context.Context, started func(), _ func(string)) error {
			started()
			<-ctx.Done()
			time.Sleep(time.Second)
			stopped++
			return ctx.Err()
		}
		r := record(t, neverAsleep, source{"a", run})
		r.check(t, time.Minute)
		r.w.stop()
		if stopped != 1 {
			t.Fatal("stop did not wait")
		}
	})
}

func TestParseEvent(t *testing.T) {
	const id = "8D1C0483-0DA5-4646-A055-4985391148C1"
	for _, tc := range []struct {
		line string
		want storeEvent
	}{
		// macOS 26
		{"  changedKey [0] = State:/Network/Global/DNS", storeDNS},
		{"changedKey [1] = State:/Network/Global/IPv4", storeIPv4},
		{"  changedKey [10] = Setup:/Network/Service/" + id + "/DNS", storeChanged},
		{"  changedKey [0] = State:/Network/Service/polynet-12-34-home/DNS", storeOther},
		// macOS 27
		{"notification callback (store address = 0x1013af2c0).", storeOther},
		{"  14:17:03.676 changedKey [0] = State:/Network/Global/DNS", storeDNS},
		{"  14:17:03.676 (+0.000) changedKey [1] = State:/Network/Global/IPv4 ", storeIPv4},
		{"  14:17:03.676 (+0.000) changedKey [2] = State:/Network/Service/" + id + "/DNS", storeChanged},
		{"  14:17:03.676 (+0.000) changedKey [3] = State:/Network/Service/polynet-12-34-home/DNS", storeOther},
		// Services that only look like ours
		{"  changedKey [0] = State:/Network/Service/polynet/DNS", storeChanged},
		{"  changedKey [0] = State:/Network/Service/x-polynet-1-2-home/DNS", storeChanged},
		// Truncated: it did change, but who knows what.
		{"  changedKey [0] = State:/Network/Global/DN", storeChanged},
		{"  changedKey [0] = State:/Network/Global/IPv", storeChanged},
		{"  changedKey [0] = State:/Network/Serv", storeChanged},
		{"  changedKey [0", storeChanged},
		{"  changedKey [0] = ", storeChanged},
		// Other output
		{"", storeOther},
		{"  notifier key [0] = State:/Network/Global/DNS", storeReady},
		{"  notifier key [1] = State:/Network/Global/IPv4", storeOther},
		{"  notifier pattern [0] = Setup:/Network/Service/[^/]+/DNS", storeOther},
		{"  no notifier keys.", storeOther},
		{"  Permission denied", storeOther},
		{"State:/Network/Global/DNS", storeOther},
	} {
		if got := parseEvent(tc.line); got != tc.want {
			t.Errorf("parseEvent(%q) = %d, want %d", tc.line, got, tc.want)
		}
	}
}

func TestReadLines(t *testing.T) {
	long := "changedKey [0] = State:/" + strings.Repeat("x", 100_000)
	input := "a\n\n" + long + "\nb\r\n" + long + long + "\nc"
	for _, r := range []io.Reader{strings.NewReader(input), &slowReader{input}} {
		var got []string
		readLines(r, func(line string) {
			got = append(got, line[:min(len(line), 20)])
			if len(line) > 4096 {
				t.Errorf("a line of %d bytes", len(line))
			}
		})
		if want := []string{"a", "", long[:20], "b", long[:20], "c"}; !slices.Equal(got, want) {
			t.Errorf("lines = %q, want %q", got, want)
		}
	}
}

// slowReader returns a few bytes at a time, like a pipe can.
type slowReader struct{ rest string }

func (r *slowReader) Read(b []byte) (int, error) {
	if r.rest == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), 7)], r.rest)
	r.rest = r.rest[n:]
	return n, nil
}
