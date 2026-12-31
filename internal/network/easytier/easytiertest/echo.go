package easytiertest

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"time"
)

// EchoPort is the TCP and UDP port on which nodes with Config.Echo answer.
const EchoPort = 7

// Reply is what a node with the Config.Echo name answers to payload, sent from
// from to at. Over TCP, it answers what the first segment has, and closes the
// connection.
func Reply(name string, at, from netip.AddrPort, payload string) string {
	return fmt.Sprintf("%s at %v got %q from %v", name, at, payload, from)
}

// Pings returns how many pings the node has answered.
func (n *Node) Pings() uint64 { return n.pings.Load() }

// Knock tries to reach the device at to: it sends a TCP SYN and a UDP datagram
// to the port, and a ping. What comes back is in Packets.
func (n *Node) Knock(ctx context.Context, to netip.AddrPort) error {
	const from = 2000
	syn := segment(from, to.Port(), 100, 0, flagSYN, nil, "")
	for _, pkt := range [][]byte{
		ipv4(protoTCP, n.addr, to.Addr(), syn),
		ipv4(protoUDP, n.addr, to.Addr(), datagram(from, to.Port(), "let me in")),
		ipv4(protoICMP, n.addr, to.Addr(), []byte{8, 0, 0, 0, 0, 1, 0, 1}),
	} {
		if err := n.Send(ctx, pkt); err != nil {
			return err
		}
	}
	return nil
}

// pingID is the identifier of the pings from Ping.
const pingID = 0x7069

// Ping pings the device at to every 200 ms until it answers or ctx is done.
// Only one goroutine may use it at a time.
func (n *Node) Ping(ctx context.Context, to netip.Addr) error {
	n.sequence += 1000 // so that late answers do not count
	for seq := n.sequence; ; seq++ {
		msg := binary.BigEndian.AppendUint16([]byte{8, 0, 0, 0}, pingID)
		if err := n.Send(ctx, ipv4(protoICMP, n.addr, to, binary.BigEndian.AppendUint16(msg, seq))); err != nil {
			return err
		}
		for again := time.After(200 * time.Millisecond); again != nil; {
			select {
			case got := <-n.pongs:
				if got-n.sequence <= seq-n.sequence {
					return nil
				}
			case <-again:
				again = nil
			case <-ctx.Done():
				return fmt.Errorf("%v does not answer a ping: %w", to, ctx.Err())
			}
		}
	}
}

// pong reports whether pkt is an answer to Ping, and tells Ping.
func (n *Node) pong(pkt []byte) bool {
	if len(pkt) < 28 || pkt[0] != 0x45 || pkt[9] != protoICMP || pkt[20] != 0 || binary.BigEndian.Uint16(pkt[24:]) != pingID {
		return false
	}
	select {
	case n.pongs <- binary.BigEndian.Uint16(pkt[26:]):
	default:
	}
	return true
}

const (
	protoICMP = 1
	protoTCP  = 6
	protoUDP  = 17

	flagFIN = 0x01
	flagSYN = 0x02
	flagPSH = 0x08
	flagACK = 0x10
)

// answer returns the answer to a packet. It reports false if the packet is not
// one to answer. The answer is nil if there is nothing to say.
//
// It keeps no connections: everything it needs is in the packet. That is
// enough for a client that sends one segment, on a path that does not split
// packets.
func (n *Node) answer(pkt []byte) (answer []byte, ok bool) {
	if len(pkt) < 20 || pkt[0]>>4 != 4 {
		return nil, false
	}
	header, total := int(pkt[0]&0xf)*4, int(binary.BigEndian.Uint16(pkt[2:]))
	if header < 20 || total < header || total > len(pkt) || binary.BigEndian.Uint16(pkt[6:])&0x3fff != 0 { // a fragment
		return nil, false
	}
	src, dst := netip.AddrFrom4([4]byte(pkt[12:16])), netip.AddrFrom4([4]byte(pkt[16:20]))
	b := pkt[header:total]
	switch {
	case pkt[9] == protoICMP && len(b) >= 8 && b[0] == 8:
		n.pings.Add(1)
		reply := append([]byte(nil), b...)
		reply[0] = 0
		return ipv4(protoICMP, dst, src, reply), true

	case pkt[9] == protoUDP && len(b) >= 8 && binary.BigEndian.Uint16(b[2:]) == EchoPort:
		from := binary.BigEndian.Uint16(b)
		text := Reply(n.echo, netip.AddrPortFrom(dst, EchoPort), netip.AddrPortFrom(src, from), string(b[8:]))
		return ipv4(protoUDP, dst, src, datagram(EchoPort, from, text)), true

	case pkt[9] == protoTCP && len(b) >= 20 && len(b) >= int(b[12]>>4)*4 && binary.BigEndian.Uint16(b[2:]) == EchoPort:
		from, seq, ack, flags := binary.BigEndian.Uint16(b), binary.BigEndian.Uint32(b[4:]), binary.BigEndian.Uint32(b[8:]), b[13]
		payload := b[int(b[12]>>4)*4:]
		reply := func(seq, ack uint32, flags byte, options []byte, text string) []byte {
			return ipv4(protoTCP, dst, src, segment(EchoPort, from, seq, ack, flags, options, text))
		}
		switch {
		case flags&(flagSYN|flagACK) == flagSYN:
			// A maximum segment size of 1200.
			return reply(1000, seq+1, flagSYN|flagACK, []byte{2, 4, 1200 >> 8, 1200 & 0xff}, ""), true
		case flags&flagACK != 0 && len(payload) > 0:
			text := Reply(n.echo, netip.AddrPortFrom(dst, EchoPort), netip.AddrPortFrom(src, from), string(payload))
			return reply(ack, seq+uint32(len(payload)), flagACK|flagPSH|flagFIN, nil, text), true
		case flags&flagFIN != 0:
			return reply(ack, seq+1, flagACK, nil, ""), true
		}
		return nil, true
	}
	return nil, false
}

// segment returns a TCP segment without a checksum, for ipv4.
func segment(from, to uint16, seq, ack uint32, flags byte, options []byte, payload string) []byte {
	b := binary.BigEndian.AppendUint16(nil, from)
	b = binary.BigEndian.AppendUint16(b, to)
	b = binary.BigEndian.AppendUint32(b, seq)
	b = binary.BigEndian.AppendUint32(b, ack)
	b = append(b, byte(20+len(options))/4<<4, flags, 0xff, 0xff, 0, 0, 0, 0)
	return append(append(b, options...), payload...)
}

// datagram returns a UDP datagram without a checksum, for ipv4.
func datagram(from, to uint16, payload string) []byte {
	b := binary.BigEndian.AppendUint16(nil, from)
	b = binary.BigEndian.AppendUint16(b, to)
	b = binary.BigEndian.AppendUint16(b, uint16(8+len(payload)))
	return append(append(b, 0, 0), payload...)
}

// ipv4 returns a packet with the checksums filled in.
func ipv4(proto byte, src, dst netip.Addr, body []byte) []byte {
	b := []byte{0x45, 0, 0, 0, 0, 0, 0, 0, 64, proto, 0, 0}
	binary.BigEndian.PutUint16(b[2:], uint16(20+len(body)))
	b = append(append(b, src.AsSlice()...), dst.AsSlice()...)
	binary.BigEndian.PutUint16(b[10:], ^sum(0, b))

	field, pseudo := 2, uint16(0)
	if proto != protoICMP {
		field = map[byte]int{protoTCP: 16, protoUDP: 6}[proto]
		pseudo = sum(uint32(proto)+uint32(len(body)), b[12:20])
	}
	b = append(b, body...)
	binary.BigEndian.PutUint16(b[20+field:], 0)
	check := ^sum(uint32(pseudo), b[20:])
	if check == 0 && proto == protoUDP {
		check = 0xffff // 0 means that there is none
	}
	binary.BigEndian.PutUint16(b[20+field:], check)
	return b
}

// sum is the ones' complement sum of start and b in 16-bit words.
func sum(start uint32, b []byte) uint16 {
	for ; len(b) > 1; b = b[2:] {
		start += uint32(binary.BigEndian.Uint16(b))
	}
	if len(b) == 1 {
		start += uint32(b[0]) << 8
	}
	for start > 0xffff {
		start = start>>16 + start&0xffff
	}
	return uint16(start)
}
