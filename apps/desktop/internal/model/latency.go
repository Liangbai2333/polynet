package model

import (
	"math"
	"slices"
	"strconv"
	"time"
)

// Latency is one measurement of how far away a device is.
type Latency struct {
	// At is when it began, after the first one did.
	At     time.Duration
	Result LatencyResult
	Time   time.Duration // if the device answered
}

type LatencyResult int

const (
	Answered LatencyResult = iota
	// NoAnswer: the device did not answer in time.
	NoAnswer
	// NotMeasured: the daemon could not even try.
	NotMeasured
)

const (
	// LatencyInterval is from the start of one measurement to that of the next.
	LatencyInterval = time.Second
	// latencyHistory is how long one is kept.
	latencyHistory = time.Minute
)

// Latencies are the measurements of the last minute, the oldest first. They are
// empty until the first one is over.
type Latencies []Latency

// Add returns another list, without those that are too old.
func (l Latencies) Add(at time.Duration, latency time.Duration, answered bool, err error) Latencies {
	next := Latency{At: at, Time: latency}
	switch {
	case err != nil:
		next = Latency{At: at, Result: NotMeasured}
	case !answered:
		next = Latency{At: at, Result: NoAnswer}
	}
	return append(slices.DeleteFunc(slices.Clone(l), func(old Latency) bool { return at-old.At > latencyHistory }), next)
}

// Now is the latest latency. Not ok if there was no answer.
func (l Latencies) Now() (latency time.Duration, ok bool) {
	if len(l) == 0 || l[len(l)-1].Result != Answered {
		return 0, false
	}
	return l[len(l)-1].Time, true
}

// FormatLatency writes "8 ms".
func FormatLatency(d time.Duration) string { return FormatMilliseconds(d) + " ms" }

// FormatMilliseconds writes the same without the unit.
func FormatMilliseconds(d time.Duration) string {
	if d < time.Millisecond {
		return "<1"
	}
	text := strconv.Itoa(int(math.RoundToEven(milliseconds(d))))
	if n := len(text); n > 3 {
		text = text[:n-3] + "," + text[n-3:]
	}
	return text
}

func milliseconds(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

// LatencyScale says which times and latencies are where in the chart.
//
// The middle latency is halfway up, so that the line stays where it is when a
// single answer takes long. Small differences are not made to look large.
type LatencyScale struct {
	latest time.Duration // at the right end
	time   time.Duration // from the left edge to there
	median float64       // in milliseconds
	reach  float64       // from halfway up to the top
}

// latencyStart is how much time there is on the chart at least. In the beginning
// the seconds are farther apart, so that there is something to see soon.
const latencyStart = 15 * time.Second

// Scale is not ok if nothing was answered.
func (l Latencies) Scale() (scale LatencyScale, ok bool) {
	var sorted []float64
	for _, m := range l {
		if m.Result == Answered {
			sorted = append(sorted, milliseconds(m.Time))
		}
	}
	if len(sorted) == 0 {
		return LatencyScale{}, false
	}
	slices.Sort(sorted)
	median, last := sorted[len(sorted)/2], l[len(l)-1].At
	return LatencyScale{
		latest: last, time: max(last-l[0].At, latencyStart), median: median,
		reach: max(sorted[len(sorted)-1]-median, median-sorted[0], median/2, 1),
	}, true
}

// Point is where an answer is: x from 0 at the left edge to 1 at the right, and
// y from 0 at the top to 1.
func (s LatencyScale) Point(l Latency) (x, y float64) {
	return 1 - float64(s.latest-l.At)/float64(s.time), (1 - (milliseconds(l.Time)-s.median)/s.reach) / 2
}
