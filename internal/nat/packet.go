package nat

import (
	"encoding/binary"

	"github.com/liangbai2333/polynet/internal/router"
)

const (
	icmp = 1
	tcp  = 6
	udp  = 17

	unreachable      = 3
	redirect         = 5
	timeExceeded     = 11
	parameterProblem = 12
)

// A packet is an IPv4 datagram or fragment, possibly truncated if quoted
// by ICMP. The fixed part of the IP header is always present.
type packet []byte

func (p packet) src() [4]byte   { return [4]byte(p[12:16]) }
func (p packet) dst() [4]byte   { return [4]byte(p[16:20]) }
func (p packet) headerLen() int { return int(p[0]&15) * 4 }
func (p packet) length() int    { return int(binary.BigEndian.Uint16(p[2:])) }
func (p packet) offset() int    { return int(binary.BigEndian.Uint16(p[6:])&0x1fff) * 8 }
func (p packet) first() bool    { return p.offset() == 0 }

func (p packet) validHeader() bool {
	return len(p) >= 20 && p[0]>>4 == 4 && p.headerLen() >= 20 && p.headerLen() <= p.length()
}

func parse(p packet, c *router.Counters) packet {
	if len(p) > 0 && p[0]>>4 == 6 {
		c.Drop(router.DropIPv6)
		return nil
	}
	if !p.validHeader() || p.length() != len(p) || !p.hasTransportHeader() {
		c.Drop(router.DropMalformed)
		return nil
	}
	return p
}

// Only the first fragment can carry the checksum we need to update.
func (p packet) hasTransportHeader() bool {
	if !p.first() {
		return true
	}
	n := len(p) - p.headerLen()
	switch p[9] {
	case tcp:
		return n >= 20
	case udp, icmp:
		return n >= 8
	}
	return true
}

func (p packet) icmpType() int {
	if p[9] == icmp && p.first() {
		return int(p[p.headerLen()])
	}
	return -1
}

func (p packet) isError() bool {
	switch p.icmpType() {
	case unreachable, timeExceeded, parameterProblem:
		return true
	}
	return false
}

// quote returns nil if the quoted addresses cannot be checked. There may
// be fewer bytes than the original length, or padding after the datagram.
func (p packet) quote() packet {
	q := p[p.headerLen()+8:]
	if !q.validHeader() {
		return nil
	}
	return q[:min(len(q), q.length())]
}

func (p packet) rewriteQuote(q packet, src, dst [4]byte) {
	// The address changes and the IP checksum change cancel each other
	// in the ICMP checksum. Only the transport checksum contributes.
	if delta := q.rewrite(src, dst); delta != 0 {
		field := p[p.headerLen()+2:]
		binary.BigEndian.PutUint16(field, update(binary.BigEndian.Uint16(field), delta))
	}
}

// rewrite changes the addresses in place and returns the change to the
// transport checksum word, if present, for an enclosing ICMP message.
func (p packet) rewrite(src, dst [4]byte) uint32 {
	delta := addressDelta(p.src(), src) + addressDelta(p.dst(), dst)
	copy(p[12:16], src[:])
	copy(p[16:20], dst[:])
	binary.BigEndian.PutUint16(p[10:], update(binary.BigEndian.Uint16(p[10:]), delta))

	if !p.first() {
		return 0
	}
	pos := p.headerLen()
	switch p[9] {
	case tcp:
		pos += 16
	case udp:
		pos += 6
	default:
		return 0
	}
	if len(p) < pos+2 {
		return 0 // truncated ICMP quote
	}
	old := binary.BigEndian.Uint16(p[pos:])
	if p[9] == udp && old == 0 {
		return 0 // checksum disabled
	}
	next := update(old, delta)
	if p[9] == udp && next == 0 {
		next = 0xffff
	}
	binary.BigEndian.PutUint16(p[pos:], next)
	return uint32(^old) + uint32(next)
}

// RFC 1624 equation 3: HC' = ~(~HC + ~m + m') in one's complement.
func addressDelta(old, next [4]byte) uint32 {
	return uint32(^binary.BigEndian.Uint16(old[:2])) + uint32(binary.BigEndian.Uint16(next[:2])) +
		uint32(^binary.BigEndian.Uint16(old[2:])) + uint32(binary.BigEndian.Uint16(next[2:]))
}

func update(old uint16, delta uint32) uint16 {
	sum := uint32(^old) + delta
	sum = sum>>16 + sum&0xffff
	sum = sum>>16 + sum&0xffff
	return ^uint16(sum)
}
