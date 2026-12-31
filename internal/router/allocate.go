package router

import (
	"net/netip"
	"slices"
	"time"

	"github.com/gaissmai/bart"
	"go4.org/netipx"
)

type key struct {
	network string
	remote  netip.Prefix
}

// allocate reserves all existing assignments before giving out new ones.
// The order of needs is configuration order, then address order.
func allocate(req Request, lan []netip.Prefix, configured map[string]bool, saved []Mapping, needs []key) (map[key]netip.Prefix, []Mapping) {
	pool := pool{prefix: req.Fakeips}
	if req.Fakeips.IsValid() {
		reserved := netip.PrefixFrom(req.Fakeips.Addr(), min(req.Fakeips.Bits()+6, 32))
		pool.used.Insert(reserved, true)
	}
	assigned := make(map[key]netip.Prefix, len(needs))
	for _, k := range needs {
		assigned[k] = netip.Prefix{}
	}
	var idle []int
	out := make([]Mapping, 0, max(len(saved), len(needs)))
	for _, m := range saved {
		k := key{m.Network, m.Remote}
		block, needed := assigned[k]
		if !configured[m.Network] || block.IsValid() || !pool.accepts(m) {
			continue
		}
		switch {
		case !m.UnusedSince.IsZero() && req.Now.Sub(m.UnusedSince) >= 30*24*time.Hour:
			continue
		case needed:
			m.UnusedSince = time.Time{}
		case m.UnusedSince.IsZero() || m.UnusedSince.After(req.Now):
			m.UnusedSince = req.Now
		case req.Now.Sub(m.UnusedSince) >= time.Hour && !slices.ContainsFunc(lan, m.Local.Overlaps):
			idle = append(idle, len(out))
		}
		pool.used.Insert(m.Local, true)
		assigned[k] = m.Local
		out = append(out, m)
	}
	// A LAN can temporarily hide an assignment, but must not erase it.
	// Reserve the LAN only after validating the saved assignments.
	for _, p := range lan {
		if p.Overlaps(req.Fakeips) {
			pool.used.Insert(p, true)
		}
	}
	slices.SortStableFunc(idle, func(i, j int) int {
		return out[i].UnusedSince.Compare(out[j].UnusedSince)
	})
	// Even with all idle blocks released, space can only shrink as we go.
	// Do not retry a failed reclamation for the same size or larger.
	tooLarge := req.Fakeips.Bits()
	for _, k := range needs {
		if local := assigned[k]; local.IsValid() {
			// Even a partial overlap hides the whole block. Keep it in
			// Memory and the pool, but not in the map used to publish.
			if slices.ContainsFunc(lan, local.Overlaps) {
				delete(assigned, k)
			}
			continue
		}
		bits := k.remote.Bits()
		if bits <= tooLarge {
			continue
		}
		block := pool.take(bits)
		// Try the oldest idle blocks first. Keep the assignments intact
		// until we know that releasing them will satisfy this request.
		n := 0
		for !block.IsValid() && n < len(idle) {
			pool.used.Delete(out[idle[n]].Local)
			n++
			pool.next = [33]netip.Addr{}
			block = pool.take(bits)
		}
		if !block.IsValid() {
			tooLarge = bits
			for _, i := range idle {
				pool.used.Insert(out[i].Local, true)
			}
			continue
		}
		for _, i := range idle[:n] {
			out[i].Local = netip.Prefix{}
		}
		idle = idle[n:]
		assigned[k] = block
		out = append(out, Mapping{Network: k.network, Remote: k.remote, Local: block})
	}
	out = slices.DeleteFunc(out, func(m Mapping) bool { return !m.Local.IsValid() })
	return assigned, out
}

type pool struct {
	prefix netip.Prefix
	used   bart.Table[bool]
	// Search once per block size, resuming at the first address not yet
	// checked. Only reclaiming a block can open a gap behind a cursor.
	next [33]netip.Addr
}

// accepts validates a saved mapping against the current pool. The first
// valid record wins if a damaged file assigns the same space twice.
func (p *pool) accepts(m Mapping) bool {
	return validClaim(m.Remote, p.prefix) && m.Local.Bits() == m.Remote.Bits() &&
		m.Local == m.Local.Masked() && m.Local.Bits() > p.prefix.Bits() &&
		p.prefix.Contains(m.Local.Addr()) && !p.used.OverlapsPrefix(m.Local)
}

func (p *pool) take(bits int) netip.Prefix {
	if !p.prefix.IsValid() {
		return netip.Prefix{}
	}
	a := p.next[bits]
	if !a.IsValid() {
		a = netipx.PrefixLastIP(p.prefix)
		if bits == 32 {
			a = p.prefix.Addr()
		}
	}
	for p.prefix.Contains(a) {
		block := netip.PrefixFrom(a, bits).Masked()
		skip, _, taken := p.used.LookupPrefixLPM(block)
		if !taken {
			skip = block
			taken = p.used.OverlapsPrefix(block)
		}
		if bits == 32 {
			a = netipx.PrefixLastIP(skip).Next()
		} else {
			a = skip.Addr().Prev()
		}
		p.next[bits] = a
		if !taken {
			p.used.Insert(block, true)
			return block
		}
	}
	return netip.Prefix{}
}
