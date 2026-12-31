package dns

import (
	"container/list"
	"net/netip"
	"slices"
	"time"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// The system may keep an answer much longer than its TTL: macOS was seen to
// keep an address with a TTL of 5 seconds for 15, and failures for more than
// 25 (ADR-029).
const (
	rememberFor   = 2 * time.Minute
	maxRemembered = 1000 // of each network
)

// memory has what was said recently about the names of each network, and about
// short names under "", to find out whether the system may have something in its
// cache that is wrong by now.
type memory map[string]*sayings

// sayings is what was said about the names of one network.
type sayings struct {
	said  map[saying]*list.Element
	order list.List // of said, the oldest first

	// dropped is when the newest one was said that had to make room for
	// others. The zero Time means that there is none since the last change.
	dropped time.Time
}

// saying is a name and one thing said about it.
type saying struct {
	name string

	// addr is an address of the name in the network, if that is what was
	// said.
	addr netip.Addr

	// none means that the name had no address, or no other record that was
	// asked for. Without an addr, false means that it had such a record.
	none bool
}

// said has the rest of a saying.
type said struct {
	saying
	held  bool         // a failure, because the name was in a zone that is held
	from  *router.Port // whose resolver answered; nil if none was needed
	local netip.Addr   // what was given for addr; the zero Addr if it was left out
	at    time.Time
}

// add remembers a, the answer of t about name.
func (m memory) add(t *Table, name string, a answer, now time.Time) {
	var network string // none for short names, which may go from one to another
	var held bool
	if _, short := shortName(name); !short {
		z, _, ok := t.zone(name)
		if !ok {
			return // there was no answer
		}
		network, held = z.Name, z.held
	}
	if a.none || a.from != nil && len(a.addrs) == 0 {
		m.put(network, said{saying: saying{name: name, none: a.none}, held: held, from: a.from, at: now})
	}
	for _, addr := range a.addrs {
		// An answer did not have a host's address that is not usable, and
		// does not get wrong if it is one day.
		if a.from != nil || addr.usable() {
			m.put(network, said{saying: saying{name: name, addr: addr.Remote}, from: a.from, local: addr.Local, at: now})
		}
	}
}

func (m memory) put(network string, v said) {
	s := m[network]
	if s == nil {
		s = &sayings{said: make(map[saying]*list.Element)}
		m[network] = s
	}
	if e := s.said[v.saying]; e != nil {
		e.Value = v
		s.order.MoveToBack(e)
		return
	}
	if len(s.said) >= maxRemembered {
		oldest := s.order.Front()
		s.dropped = oldest.Value.(said).at
		s.forget(oldest)
	}
	s.said[v.saying] = s.order.PushBack(v)
}

func (s *sayings) forget(e *list.Element) {
	delete(s.said, s.order.Remove(e).(said).saying)
}

// replace checks everything against the new table t. It reports whether t
// might say something else about any of it, and forgets those. What had to
// make room for others is not known, so it counts as well.
func (m memory) replace(old, t *Table, now time.Time) (stale bool) {
	changes := make(map[*router.Port]change, len(t.members))
	for p, n := range t.members {
		if o := old.members[p]; o != nil {
			changes[p] = compare(o.Status, n.Status)
		}
	}
	for network, s := range m {
		if now.Sub(s.dropped) <= rememberFor {
			stale = true
		}
		s.dropped = time.Time{}
		for e, next := s.order.Front(), (*list.Element)(nil); e != nil; e = next {
			next = e.Next()
			if v := e.Value.(said); now.Sub(v.at) > rememberFor {
				s.forget(e)
			} else if t.disagrees(v, changes) {
				s.forget(e)
				stale = true
			}
		}
		if len(s.said) == 0 {
			delete(m, network)
		}
	}
	return stale
}

// disagrees reports whether t might say something else than v. changes has
// what changed in the networks since.
func (t *Table) disagrees(v said, changes map[*router.Port]change) bool {
	z, sub, ok := t.zone(v.name)
	if v.held {
		return !z.held
	}
	if v.from == nil {
		var addrs []Address
		if host, short := shortName(v.name); short {
			if m := t.shortOwner(host); m != nil {
				addrs, _ = m.lookup(host)
			}
		} else if ok && z.alias {
			addrs, _ = z.lookup(sub)
		}
		if v.addr.IsValid() {
			return !slices.ContainsFunc(addrs, func(a Address) bool { return a.Local == v.local })
		}
		return slices.ContainsFunc(addrs, Address.usable)
	}
	if !ok || z.alias || z.held || z.Port != v.from {
		return true
	}
	if v.addr.IsValid() && t.local(v.from, v.addr) != v.local {
		return true
	}
	return changes[v.from].outdates(v.none)
}

// change is what changed in a network, as far as the answers of its resolver
// may depend on it.
type change struct {
	names bool // the devices' names and addresses, or what else has a name
	other bool // which devices are online, and their subnets
}

// outdates reports whether the resolver may give another answer after c than
// the one before. none means that this one had no record of the type that was
// asked for.
//
// Devices come online and go all the time. That may help a resolver that did
// not know an answer, for example because its DNS server is one of them. But
// an answer that it had stays right.
func (c change) outdates(none bool) bool { return c.names || none && c.other }

// compare returns what changed between two statuses of a network whose
// resolver could be asked at both times. Paths to peers make no difference.
func compare(a, b network.Status) change {
	return change{
		names: a.DNSVersion != b.DNSVersion || !slices.Equal(a.DNSDomains, b.DNSDomains) ||
			a.Self.Name != b.Self.Name || !slices.Equal(a.Self.Addrs, b.Self.Addrs) ||
			!slices.EqualFunc(a.Peers, b.Peers, func(p, q network.Peer) bool {
				return p.ID == q.ID && p.Name == q.Name && slices.Equal(p.Addrs, q.Addrs)
			}),
		other: !slices.EqualFunc(a.Peers, b.Peers, func(p, q network.Peer) bool {
			return p.Online == q.Online && slices.Equal(p.Routes, q.Routes)
		}),
	}
}
