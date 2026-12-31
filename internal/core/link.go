package core

import (
	"sync"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
)

// keepHostsFor is how long the names of a network's hosts are still answered
// after it lost its connection. Most of the time it is back sooner, and the
// system would keep an error for longer than that (ADR-032).
//
// The clock that this goes by stops while the device sleeps. So the names of a
// network that lost its connection right before that are there when the device
// wakes up, while the network connects again.
const keepHostsFor = 30 * time.Second

// link notes when a network lost its connection. Safe for concurrent use.
type link struct {
	mu   sync.Mutex
	up   bool      // the network was Connected in the last status
	lost time.Time // see look
}

// look returns what status does, the network's current status. lost is when
// the network lost the connection that it is trying to get back: when it went
// from Connected to Connecting. It is zero in any other case, such as when
// the network was not Connected before.
//
// look must see each change of the state. Several goroutines may call it.
func (l *link) look(status func() network.Status) (s network.Status, lost time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	s = status() // under the lock, so that l sees the statuses in order
	switch {
	case s.State != network.Connecting:
		l.lost = time.Time{}
	case l.up:
		l.lost = time.Now()
	}
	l.up = s.State == network.Connected
	return s, l.lost
}
