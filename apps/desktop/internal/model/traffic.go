package model

import (
	"cmp"
	"maps"
	"slices"
	"time"
)

// Bytes is how much went out and came in.
type Bytes struct{ Sent, Received uint64 }

func (b Bytes) Add(c Bytes) Bytes { return Bytes{b.Sent + c.Sent, b.Received + c.Received} }

// Traffic is all traffic since the daemon started. A new one comes every
// second.
type Traffic struct {
	// Elapsed is how long the daemon has run, without the time that the computer
	// slept.
	Elapsed  time.Duration
	Networks map[string]NetworkTraffic // by name
}

type NetworkTraffic struct {
	Total Bytes
	// Devices are by Device.ID. Those without any traffic are left out.
	Devices map[string]Bytes
	// Minutes are the last hour, oldest first. The last minute is not over yet.
	Minutes []Bytes
}

// Speed is in bytes per second.
type Speed struct{ Sent, Received float64 }

func (s Speed) Add(t Speed) Speed { return Speed{s.Sent + t.Sent, s.Received + t.Received} }

// speed is that between two totals. None if the later one is smaller, because
// the network was logged out in between, or if it took no time, because the
// daemon was started again and counts from zero.
func speed(old, new Bytes, past time.Duration) Speed {
	if past <= 0 || new.Sent < old.Sent || new.Received < old.Received {
		return Speed{}
	}
	return Speed{float64(new.Sent-old.Sent) / past.Seconds(), float64(new.Received-old.Received) / past.Seconds()}
}

// Quiet is how long a device stays in use after the last packet. Many programs
// send something only now and then.
const Quiet = time.Minute

// Meter is the traffic now and a moment ago, which together give the speeds. A
// Meter does not change: Add returns another.
type Meter struct {
	Latest   *Traffic // nil as long as nothing is known
	previous *Traffic
	// InUse are the devices that this computer exchanges something with, in the
	// order in which that began, so that none changes its place.
	InUse []DeviceKey
	// active is when something last came or went, in Traffic.Elapsed.
	active map[DeviceKey]time.Duration
}

func (m Meter) Add(t Traffic) Meter {
	next := Meter{Latest: &t, previous: m.Latest}
	if m.Latest == nil {
		return next
	}
	// Else nobody looked for a while, or the daemon was started again.
	if past := t.Elapsed - m.Latest.Elapsed; past <= 0 || past >= Quiet {
		return next
	}
	next.active = maps.Clone(m.active)
	if next.active == nil {
		next.active = map[DeviceKey]time.Duration{}
	}
	for name, n := range t.Networks {
		for id, total := range n.Devices {
			if before, ok := m.Latest.Networks[name].Devices[id]; !ok || before != total {
				next.active[DeviceKey{name, id}] = t.Elapsed
			}
		}
	}
	maps.DeleteFunc(next.active, func(_ DeviceKey, at time.Duration) bool { return t.Elapsed-at >= Quiet })
	for _, key := range m.InUse {
		if _, ok := next.active[key]; ok {
			next.InUse = append(next.InUse, key)
		}
	}
	started := slices.SortedFunc(maps.Keys(next.active), func(a, b DeviceKey) int {
		return cmp.Or(cmp.Compare(a.Network, b.Network), cmp.Compare(a.Device, b.Device))
	})
	for _, key := range started {
		if !slices.Contains(next.InUse, key) {
			next.InUse = append(next.InUse, key)
		}
	}
	return next
}

func (m Meter) NetworkSpeed(name string) Speed {
	return m.speed(func(t *Traffic) (Bytes, bool) {
		n, ok := t.Networks[name]
		return n.Total, ok
	})
}

// DeviceSpeed is none in the first moment of a device: it may have moved a lot
// before.
func (m Meter) DeviceSpeed(key DeviceKey) Speed {
	return m.speed(func(t *Traffic) (Bytes, bool) {
		b, ok := t.Networks[key.Network].Devices[key.Device]
		return b, ok
	})
}

func (m Meter) TotalSpeed() (total Speed) {
	if m.Latest != nil {
		for name := range m.Latest.Networks {
			total = total.Add(m.NetworkSpeed(name))
		}
	}
	return total
}

func (m Meter) speed(total func(*Traffic) (Bytes, bool)) Speed {
	if m.Latest == nil || m.previous == nil {
		return Speed{}
	}
	new, ok1 := total(m.Latest)
	old, ok2 := total(m.previous)
	if !ok1 || !ok2 {
		return Speed{}
	}
	return speed(old, new, m.Latest.Elapsed-m.previous.Elapsed)
}

// Hour is the traffic of the last hour, as the chart shows it.
type Hour struct {
	// Minutes are the oldest first. The last one is not over yet.
	Minutes [60]Bytes
}

// Hour is the sum of several networks. Not ok as long as nothing is known. A
// daemon may know less than an hour, or, in a later version, more: what it sends
// always ends now.
func (m Meter) Hour(networks []string) (hour Hour, ok bool) {
	if m.Latest == nil {
		return hour, false
	}
	for _, name := range networks {
		minutes := m.Latest.Networks[name].Minutes
		for i := range min(len(minutes), len(hour.Minutes)) {
			to := &hour.Minutes[len(hour.Minutes)-1-i]
			*to = to.Add(minutes[len(minutes)-1-i])
		}
	}
	return hour, true
}

func (h Hour) Total() (total Bytes) {
	for _, m := range h.Minutes {
		total = total.Add(m)
	}
	return total
}

// Highest is the most in one minute, in both directions together.
func (h Hour) Highest() float64 {
	highest := 0.0
	for _, m := range h.Minutes {
		highest = max(highest, float64(m.Sent)+float64(m.Received))
	}
	return highest
}

// Top is what the upper line of the chart stands for: a round number, so that it
// stays the same until the traffic is clearly different, instead of changing
// every second.
func (h Hour) Top() float64 {
	highest, unit := h.Highest(), 1000.0 // FormatBytes shows nothing smaller than 1 KB
	for highest > 10*unit {
		unit *= 10
	}
	for _, n := range []float64{1, 2, 3, 4, 5, 6, 8} {
		if highest <= n*unit {
			return n * unit
		}
	}
	return 10 * unit
}
