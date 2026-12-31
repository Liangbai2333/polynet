package osnet

import (
	"sync"
	"time"
)

// readTime is how long a reader of the routing table may take after wait has
// returned. netmon lists the addresses of all interfaces first.
const readTime = 20 * time.Millisecond

// routeGate keeps Sync from adding routes while tsnet's network monitor reads
// the routing table. A program asks the system for the size of the table before
// it reads it, and the read fails if the table has grown in between. netmon
// (tailscale.com v1.106.7) tries that three times, ignores the error, and takes
// it for a system without a default route. It looks again a second later. Until
// then tsnet doesn't bind its new connections to the physical interface, and
// after that it replaces those that it has.
//
// That is likely, not rare: the first new route is what makes the monitor read
// the table, while Sync goes on with the others.
type routeGate struct {
	mu   sync.Mutex
	last time.Time // when wait returned
}

// wait returns when no change is running. The caller then has readTime.
func (g *routeGate) wait() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.last = time.Now()
}

// change calls f when the last reader is done, and makes new ones wait for it.
func (g *routeGate) change(f func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	time.Sleep(time.Until(g.last.Add(readTime)))
	return f()
}
