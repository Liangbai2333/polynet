package core

import (
	"cmp"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// maxGone is how many IDs of devices that have left a network are kept with
// their traffic, for when they come back. The others are forgotten, the first
// to leave first: in an EasyTier network, any member can appear under one ID
// after another.
const maxGone = 1000

// traffic is what one network has carried since the daemon started, or since
// it was reset. When an entry takes the place of another one for the same
// network, it takes over its traffic too. So this goes on when the network is
// paused, restarts or gets other settings.
//
// The data plane counts in total and in the devices' counters, as the tables
// tell it to. Everything else is guarded by trafficClock.mu.
type traffic struct {
	total   *router.Bytes
	ids     map[string]*peerID // by Peer.ID
	updates uint64             // how often setPeers was called
	joined  uint64             // how often an ID got a device

	// minutes has the first counted bytes of total, by when they were counted.
	// The last of them began at minute.
	minutes [ipc.TrafficMinutes]ipc.Bytes
	minute  time.Time
	counted ipc.Bytes
}

// peerID is a Peer.ID that the network has or had. In an EasyTier network, a
// device that restarts has another one afterwards, and for a while the network
// can list both. Then both have the same device.
type peerID struct {
	id     string
	device *device
	joined uint64 // traffic.joined then: the newest ID has the highest

	last uint64     // the last update that had the ID
	addr netip.Addr // in that update, if the network is an EasyTier one
}

// device is what one device in a network has carried. Its counter stays the
// same, so it does not matter when the tables change.
type device struct {
	counter *router.Bytes
	shown   *peerID // the newest of its IDs in the last update that had any

	// addr is its address, if it has one, or the last it had before it left.
	// seen is the last update in which it had an address, 0 if it never did.
	// Both are only for EasyTier networks: see setPeers.
	addr netip.Addr
	seen uint64

	// See absorb. before can be negative, that is, wrap around.
	other  *router.Bytes // nil if there is none
	before ipc.Bytes
}

func newTraffic() *traffic {
	return &traffic{total: new(router.Bytes), ids: make(map[string]*peerID)}
}

// collect counts what has come since the last time for the minute that the
// last time was in. It must run at the start of every minute, and soon after
// the device has slept.
func (t *traffic) collect(now time.Time) {
	total := load(t.total)
	last := &t.minutes[len(t.minutes)-1]
	last.Sent += total.Sent - t.counted.Sent
	last.Received += total.Received - t.counted.Received
	t.counted = total

	minute := now.Truncate(time.Minute)
	// If the clock was set back, the minutes stay as they are and end now: they
	// are still the last ones that this device has seen.
	if n := minute.Sub(t.minute) / time.Minute; n > 0 {
		kept := copy(t.minutes[:], t.minutes[min(n, ipc.TrafficMinutes):])
		clear(t.minutes[kept:])
	}
	t.minute = minute
}

// setPeers makes peers the network's devices. Those that are gone keep their
// traffic in case they come back, up to maxGone of them.
//
// In an EasyTier network, an ID that has an address for the first time is the
// device that has this address under another ID, or had it before it left. It
// stays this device from then on, also with another address. In a tailnet, a
// device keeps its ID.
func (t *traffic) setPeers(kind network.Kind, peers []network.Peer) {
	t.updates++
	var changed []*peerID // those that are new or not where their device was
	for _, p := range peers {
		k := t.ids[p.ID]
		if k == nil {
			k = &peerID{id: p.ID}
			t.ids[p.ID] = k
		}
		k.last, k.addr = t.updates, netip.Addr{}
		if kind == network.KindEasyTier && len(p.Addrs) > 0 {
			k.addr = p.Addrs[0]
		}
		if k.device == nil || k.device.addr != k.addr {
			changed = append(changed, k)
		} else if k.addr.IsValid() {
			k.device.seen = t.updates
		}
	}
	// First those that had an address before, so that no new ID takes one for
	// the device that has just left that address.
	for _, k := range changed {
		d := k.device
		switch {
		case d == nil || d.seen == 0 || d.addr == k.addr:
		case d.seen != t.updates:
			d.addr = k.addr
			if k.addr.IsValid() {
				d.seen = t.updates
			}
		case k.addr.IsValid():
			// Another ID of the device is there with another address. So they
			// are two devices that had the same address for a while. The one
			// that still has it keeps the traffic, and this one starts from
			// zero: with that of any other device, its number could jump.
			k.device = &device{counter: new(router.Bytes), shown: k, addr: k.addr, seen: t.updates}
			t.joined++
			k.joined = t.joined
		}
	}
	var at map[netip.Addr]*device
	for _, k := range changed {
		if k.device != nil && k.device.seen != 0 {
			continue
		}
		if k.addr.IsValid() && at == nil {
			at = t.byAddr()
		}
		if d := at[k.addr]; d != nil {
			if k.device != nil {
				d.absorb(k.device)
			}
			k.device = d
		} else if k.device == nil {
			k.device = &device{counter: new(router.Bytes)}
		}
		t.joined++
		k.joined = t.joined
		if k.addr.IsValid() {
			k.device.addr, k.device.seen = k.addr, t.updates
			at[k.addr] = k.device
		}
	}
	for _, p := range peers {
		k := t.ids[p.ID]
		if s := k.device.shown; s == nil || s.device != k.device || s.last != t.updates || k.joined > s.joined {
			k.device.shown = k
		}
	}
	t.forget()
}

// byAddr returns the devices by address. If several have or had the same, it
// is the one that had it last.
func (t *traffic) byAddr() map[netip.Addr]*device {
	out := make(map[netip.Addr]*device)
	for _, k := range t.ids {
		d := k.device
		if d == nil || !d.addr.IsValid() {
			continue
		}
		if o := out[d.addr]; o == nil || d.seen > o.seen || d.seen == o.seen && d.shown.joined > o.shown.joined {
			out[d.addr] = d
		}
	}
	return out
}

// forget drops the IDs that are gone and carried nothing, and those that are
// too many.
func (t *traffic) forget() {
	var gone []*peerID
	for id, k := range t.ids {
		switch {
		case k.last == t.updates:
		case k.device.bytes() == ipc.Bytes{}:
			delete(t.ids, id)
		default:
			gone = append(gone, k)
		}
	}
	if n := len(gone) - maxGone; n > 0 {
		slices.SortFunc(gone, func(a, b *peerID) int {
			return cmp.Or(cmp.Compare(a.last, b.last), strings.Compare(a.id, b.id))
		})
		for _, k := range gone[:n] {
			delete(t.ids, k.id)
		}
	}
}

// byID returns what the devices have carried that setPeers was called with. If
// one is there with several IDs, only the newest has it.
func (t *traffic) byID(peers []network.Peer) map[string]ipc.Bytes {
	out := make(map[string]ipc.Bytes)
	for _, p := range peers {
		k := t.ids[p.ID]
		if b := k.device.bytes(); k.device.shown == k && b != (ipc.Bytes{}) {
			out[p.ID] = b
		}
	}
	return out
}

// bytes returns what d has carried so far.
func (d *device) bytes() ipc.Bytes {
	b := add(d.before, load(d.counter))
	if d.other != nil {
		b = add(b, load(d.other))
	}
	return b
}

// absorb makes d go on with what n carries, the same device under an ID that
// had no address until now. Subnets behind it can already have had traffic,
// and until there are new tables, that still counts in n's counter.
func (d *device) absorb(n *device) {
	if d.other != nil {
		d.before = add(d.before, load(d.other))
	}
	d.other = n.counter
	if load(n.counter) != (ipc.Bytes{}) {
		// The ID already has a number. With what d carried before, that would
		// jump and look like a very high speed, so forget it.
		past := load(d.counter)
		d.before = ipc.Bytes{Sent: -past.Sent, Received: -past.Received}
	}
}

func load(b *router.Bytes) ipc.Bytes {
	return ipc.Bytes{Sent: b.Sent.Load(), Received: b.Received.Load()}
}

func add(a, b ipc.Bytes) ipc.Bytes {
	return ipc.Bytes{Sent: a.Sent + b.Sent, Received: a.Received + b.Received}
}

// trafficClock is what the traffic of all networks has in common.
type trafficClock struct {
	mu  sync.Mutex
	now func() time.Time // the wall clock; tests replace it

	// timer fires when the next minute begins. It is nil if nothing is
	// forwarded, and after stop.
	timer *time.Timer
}

// next makes the timer fire when the minute after now begins. That needs
// doing whenever something is collected, not only when the timer has fired:
// the timer stands still while the device sleeps.
func (k *trafficClock) next(now time.Time) {
	if k.timer != nil {
		k.timer.Reset(now.Truncate(time.Minute).Add(time.Minute).Sub(now))
	}
}

func (k *trafficClock) stop() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.timer != nil {
		k.timer.Stop()
		k.timer = nil
	}
}

// Traffic returns what each network has carried so far; see ipc.Backend.
func (c *Core) Traffic() ipc.Traffic {
	c.mu.Lock()
	nets := c.nets
	c.mu.Unlock()
	c.trafficClock.mu.Lock()
	defer c.trafficClock.mu.Unlock()
	now := c.trafficClock.now()
	out := ipc.Traffic{Elapsed: time.Since(c.startedAt), Minute: now.Truncate(time.Minute)}
	if c.fwd == nil {
		return out
	}
	for _, e := range nets {
		n := ipc.NetworkTraffic{Name: e.cfg.Name}
		// Do not wait for the forwarder to notice that a device has another ID,
		// which would have nothing until then.
		peers := e.status().Peers
		e.traffic.setPeers(kindOf(e.cfg), peers)
		n.Peers = e.traffic.byID(peers)
		// After the devices, so that it is never less than they are together.
		e.traffic.collect(now)
		n.Total, n.Minutes = e.traffic.counted, e.traffic.minutes
		out.Networks = append(out.Networks, n)
	}
	c.trafficClock.next(now)
	return out
}

// collectTraffic runs at the start of every minute.
func (c *Core) collectTraffic() {
	c.mu.Lock()
	nets := c.nets
	c.mu.Unlock()
	c.trafficClock.mu.Lock()
	defer c.trafficClock.mu.Unlock()
	now := c.trafficClock.now()
	for _, e := range nets {
		e.traffic.collect(now)
	}
	c.trafficClock.next(now)
}

// countTraffic returns where the data plane is to count what e's network
// carries while it has these peers. The forwarder asks before it makes new
// tables. As it does so right after the device has slept, before anything else,
// this also ends the minute in which that began.
func (c *Core) countTraffic(e *entry, peers []network.Peer) router.Traffic {
	c.trafficClock.mu.Lock()
	defer c.trafficClock.mu.Unlock()
	now := c.trafficClock.now()
	e.traffic.collect(now)
	c.trafficClock.next(now)
	e.traffic.setPeers(kindOf(e.cfg), peers)
	out := router.Traffic{Total: e.traffic.total, Peers: make([]*router.Bytes, len(peers))}
	for i, p := range peers {
		out.Peers[i] = e.traffic.ids[p.ID].device.counter
	}
	return out
}

// trafficOf returns the traffic for a new entry for n: that of the entry whose
// place it takes, was, if it is for the same network. was is nil if there is
// none.
func trafficOf(n config.Network, was *entry) *traffic {
	if was != nil && kindOf(was.cfg) == kindOf(n) && !changesServer(was.cfg, n) {
		return was.traffic
	}
	return newTraffic()
}

// resetTraffic makes the named network's traffic start from zero, because it
// was logged out: its devices can be others from now on.
func (c *Core) resetTraffic(name string) {
	e := c.find(name)
	if e == nil {
		return
	}
	c.trafficClock.mu.Lock()
	*e.traffic = *newTraffic()
	c.trafficClock.mu.Unlock()
	if c.fwd != nil {
		c.fwd.networksChanged() // the tables still have the old counters
	}
}
