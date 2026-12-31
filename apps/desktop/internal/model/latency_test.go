package model_test

import (
	"errors"
	"testing"
	"time"

	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

func TestLatencies(t *testing.T) {
	var l Latencies
	if _, ok := l.Now(); ok {
		t.Error("there is a latency before the first measurement")
	}
	l = l.Add(0, 8*time.Millisecond, true, nil)
	first := l
	l = l.Add(time.Second, 0, false, nil).Add(2*time.Second, 0, false, errors.New("no daemon"))
	for i, want := range []Latency{{Time: 8 * time.Millisecond}, {At: time.Second, Result: NoAnswer}, {At: 2 * time.Second, Result: NotMeasured}} {
		if l[i] != want {
			t.Errorf("measurement %d is %+v, want %+v", i, l[i], want)
		}
	}
	if _, ok := l.Now(); ok {
		t.Error("the latency from before a measurement that failed")
	}
	if got, ok := first.Now(); !ok || got != 8*time.Millisecond || len(first) != 1 {
		t.Errorf("the list before is %+v", first)
	}

	l = nil
	for second := range 100 {
		l = l.Add(time.Duration(second)*time.Second, time.Millisecond, true, nil)
	}
	if len(l) != 61 || l[0].At != 39*time.Second {
		t.Errorf("%d measurements since %v, want a minute", len(l), l[0].At)
	}
	// What draws the list before still has it.
	l.Add(200*time.Second, time.Millisecond, true, nil)
	if l[0].At != 39*time.Second {
		t.Errorf("the list before begins with %+v", l[0])
	}
}

func TestFormatLatency(t *testing.T) {
	for d, want := range map[time.Duration]string{
		400 * time.Microsecond: "<1 ms", time.Millisecond: "1 ms", 8400 * time.Microsecond: "8 ms",
		86600 * time.Microsecond: "87 ms", 1200 * time.Millisecond: "1,200 ms", 10 * time.Second: "10,000 ms",
	} {
		if got := FormatLatency(d); got != want {
			t.Errorf("%v is %q, want %q", d, got, want)
		}
	}
}

func TestLatencyScale(t *testing.T) {
	const none = -1
	type point struct{ x, y float64 }
	for _, test := range []struct {
		name         string
		every        time.Duration
		milliseconds []int
		want         []point
	}{
		{"the latest at the right, a minute earlier at the left", 30 * time.Second, []int{10, 10, 10}, []point{{0, .5}, {.5, .5}, {1, .5}}},
		{"longer is higher, the usual one stays halfway up", 30 * time.Second, []int{10, 30, 5}, []point{{0, .5}, {.5, 0}, {1, .625}}},
		{"a small difference is not drawn as a large one", 30 * time.Second, []int{10, 11, 10}, []point{{0, .5}, {.5, .4}, {1, .5}}},
		{"no answer has no place", 30 * time.Second, []int{10, none, 10}, []point{{0, .5}, {none, none}, {1, .5}}},
		{"nothing was answered", time.Second, []int{none}, nil},
		{"15 seconds at least", 3 * time.Second, []int{10, 10}, []point{{.8, .5}, {1, .5}}},
		{"no more than there have been", 20 * time.Second, []int{10, 10}, []point{{0, .5}, {1, .5}}},
	} {
		var l Latencies
		for i, ms := range test.milliseconds {
			l = l.Add(time.Duration(i)*test.every, time.Duration(ms)*time.Millisecond, ms != none, nil)
		}
		scale, ok := l.Scale()
		if ok != (test.want != nil) {
			t.Errorf("%s: ok is %v", test.name, ok)
		}
		for i, want := range test.want {
			if want.x == none {
				continue
			}
			x, y := scale.Point(l[i])
			if (point{x, y}) != want {
				t.Errorf("%s: point %d is %v %v, want %v", test.name, i, x, y, want)
			}
		}
	}
}
