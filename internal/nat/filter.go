package nat

import (
	"net/netip"

	"go4.org/netipx"
	tspacket "tailscale.com/net/packet"
	"tailscale.com/types/ipproto"
	"tailscale.com/types/logger"
	"tailscale.com/wgengine/filter"

	"github.com/liangbai2333/polynet/internal/router"
)

// NewFilter returns a per-network filter. The engine checks the destination
// against the current routing snapshot, so the rules can cover all IPv4.
func NewFilter() router.Filter {
	var local netipx.IPSetBuilder
	local.AddPrefix(netip.PrefixFrom(netip.IPv4Unspecified(), 0))
	set, _ := local.IPSet()
	return &inboundFilter{filter.NewShieldsUpFilter(set, nil, nil, logger.Discard)}
}

// minFragmentOffset is where a fragment after the first may start: behind all
// that is checked in the first, also in the longest quote in an ICMP error.
// One that overlaps that could put something else there. Real fragments start
// much further in. While connections are kept out, Tailscale's packet decoder
// has the same limit.
const minFragmentOffset = 80

type inboundFilter struct {
	rules *filter.Filter
}

func (f *inboundFilter) Sent(pkt []byte) {
	// Only UDP needs state. Decode skips the ports in later fragments.
	if len(pkt) < 20 || pkt[0]>>4 != 4 || pkt[9] != udp {
		return
	}
	var q tspacket.Parsed
	q.Decode(pkt)
	if q.IPProto == ipproto.UDP {
		f.rules.UpdateOutboundFlowState(&q)
	}
}

func (f *inboundFilter) Admit(pkt []byte, open bool) bool {
	p := packet(pkt)
	// Check the wire protocol before Decode replaces it with Fragment.
	if !p.validHeader() || p.length() != len(p) || !p.hasTransportHeader() {
		return false
	}
	if p[9] != tcp && p[9] != udp && p[9] != icmp {
		return false
	}
	if open {
		if !p.first() {
			return p.offset() >= minFragmentOffset
		}
		if p[9] != icmp {
			return true
		}
		// Echo requests and replies must have code zero. The engine
		// checks the quoted packet in an error before delivering it.
		typ := p.icmpType()
		return p.isError() || (typ == 8 || typ == 0) && p[p.headerLen()+1] == 0
	}
	var q tspacket.Parsed
	q.Decode(pkt)
	// Require agreement on ICMP errors: v1.106.7 uses 0x12 for
	// Parameter Problem, while NAT rewrites the quote in type 12.
	if q.IPProto == ipproto.ICMPv4 && q.IsError() != p.isError() {
		return false
	}
	return f.rules.RunIn(&q, 0) == filter.Accept
}
