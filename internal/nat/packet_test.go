package nat

import (
	"bytes"
	"encoding/binary"
	"testing"
)

var (
	local = [4]byte{198, 19, 0, 1}
	fake  = [4]byte{198, 19, 0, 2}
	peer  = [4]byte{100, 64, 0, 3}
	other = [4]byte{100, 64, 0, 4}
	selfA = [4]byte{100, 64, 0, 5}
	selfB = [4]byte{100, 64, 0, 6}
)

// checksum computes a whole Internet checksum independently of update.
func checksum(b []byte) uint16 {
	var sum uint32
	for i, v := range b {
		if i%2 == 0 {
			sum += uint32(v) << 8
		} else {
			sum += uint32(v)
		}
	}
	for sum > 0xffff {
		sum = (sum & 0xffff) + (sum >> 16)
	}
	return ^uint16(sum)
}

func ipv4(src, dst [4]byte, proto byte, options int, fragment uint16, body []byte) []byte {
	h := make([]byte, 20+options)
	h[0] = 0x40 | byte(len(h)/4)
	binary.BigEndian.PutUint16(h[2:], uint16(len(h)+len(body)))
	binary.BigEndian.PutUint16(h[6:], fragment)
	h[8], h[9] = 37, proto
	copy(h[12:16], src[:])
	copy(h[16:], dst[:])
	binary.BigEndian.PutUint16(h[10:], checksum(h))
	return append(h, body...)
}

func pseudo(src, dst [4]byte, proto byte, segment []byte) []byte {
	h := make([]byte, 12)
	copy(h, src[:])
	copy(h[4:], dst[:])
	h[9] = proto
	binary.BigEndian.PutUint16(h[10:], uint16(len(segment)))
	return append(h, segment...)
}

func datagram(src, dst [4]byte, proto byte, options int, payload []byte) []byte {
	var segment []byte
	switch proto {
	case tcp, udp:
		hlen, pos := 20, 16
		if proto == udp {
			hlen, pos = 8, 6
		}
		segment = append(make([]byte, hlen), payload...)
		binary.BigEndian.PutUint16(segment, 23456)
		binary.BigEndian.PutUint16(segment[2:], 1234)
		if proto == udp {
			binary.BigEndian.PutUint16(segment[4:], uint16(len(segment)))
		} else {
			segment[12], segment[13] = 0x50, 0x10
		}
		sum := checksum(pseudo(src, dst, proto, segment))
		if proto == udp && sum == 0 {
			sum = 0xffff
		}
		binary.BigEndian.PutUint16(segment[pos:], sum)
	case icmp:
		segment = append([]byte{8, 0, 0, 0, 0, 1, 0, 2}, payload...)
		binary.BigEndian.PutUint16(segment[2:], checksum(segment))
	default:
		segment = payload
	}
	return ipv4(src, dst, proto, options, 0, segment)
}

func icmpError(src, dst [4]byte, kind byte, quote []byte) []byte {
	body := append([]byte{kind, 0, 0, 0, 0, 0, 0, 0}, quote...)
	binary.BigEndian.PutUint16(body[2:], checksum(body))
	return ipv4(src, dst, icmp, 4, 0, body)
}

func checkPacket(t *testing.T, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("packet = %x\n  want   %x", got, want)
	}
}

func TestFragments(t *testing.T) {
	for _, proto := range []byte{tcp, udp, icmp, 99} {
		e, b := testEngine(true)
		r := e.Receiver(b)
		// A non-initial fragment starting with 5 is not an ICMP redirect.
		data := bytes.Repeat([]byte{5, 3, 11, 12}, 28)
		before := datagram(peer, selfB, proto, 0, data)[20:]
		after := datagram(fake, local, proto, 0, data)[20:]
		first := ipv4(peer, selfB, proto, 4, 0x2000, before[:80])
		last := ipv4(peer, selfB, proto, 0, 10, before[80:])
		bufs := [][]byte{append(make([]byte, 16), first...), append(make([]byte, 16), last...)}
		r(bufs, 16)
		if proto == 99 {
			counters(t, &b.Counters, 0, 0, map[string]uint64{"inbound": 2})
			continue
		}
		counters(t, &b.Counters, 0, 2, nil)
		checkPacket(t, bufs[0][16:], ipv4(fake, local, proto, 4, 0x2000, after[:80]))
		checkPacket(t, bufs[1][16:], ipv4(fake, local, proto, 0, 10, after[80:]))
	}
}

func TestBadChecksums(t *testing.T) {
	for _, proto := range []byte{tcp, udp} {
		b := datagram(local, fake, proto, 0, []byte("odd"))
		b[10] ^= 0x40
		b[len(b)-1] ^= 1
		ipSum, transportSum := checksum(b[:20]), checksum(pseudo(local, fake, proto, b[20:]))
		packet(b).rewrite(selfB, peer)
		if checksum(b[:20]) != ipSum || ipSum == 0 ||
			checksum(pseudo(selfB, peer, proto, b[20:])) != transportSum || transportSum == 0 {
			t.Errorf("protocol %d: checksum error changed", proto)
		}

		outer := packet(icmpError(peer, selfB, unreachable, b))
		outer[26] ^= 1
		icmpSum := checksum(outer[24:])
		outer.rewriteQuote(outer.quote(), local, fake)
		if checksum(outer[24:]) != icmpSum || icmpSum == 0 {
			t.Errorf("protocol %d: ICMP checksum error changed", proto)
		}
	}
}

func TestUDPZero(t *testing.T) {
	disabled := datagram(local, fake, udp, 0, nil)
	clear(disabled[26:28])
	packet(disabled).rewrite(selfB, peer)
	if sum := binary.BigEndian.Uint16(disabled[26:]); sum != 0 {
		t.Errorf("disabled checksum became %04x", sum)
	}
	// Put the destination checksum into the payload to force a zero sum
	// after translation. UDP must represent it as all ones.
	payload := datagram(selfB, peer, udp, 0, []byte{0, 0})[26:28]
	b := datagram(local, fake, udp, 0, payload)
	packet(b).rewrite(selfB, peer)
	if sum := binary.BigEndian.Uint16(b[26:]); sum != 0xffff {
		t.Errorf("zero checksum encoded as %04x", sum)
	}
}

// A quote may end partway through a checksum. In that case its one
// available byte cannot be translated without the missing low byte.
func translatedQuote(before, after []byte, quoted int) []byte {
	header := int(before[0]&15) * 4
	want := bytes.Clone(after[:min(len(after), header+quoted)])
	if before[9] == tcp && quoted == 17 || before[9] == udp && quoted == 7 {
		want[len(want)-1] = before[len(want)-1]
	}
	return want
}

func FuzzRewrite(f *testing.F) {
	for _, proto := range []byte{tcp, udp, icmp, 99} {
		f.Add(proto, byte(0), uint16(8), []byte("0123456789abcdefood"))
		f.Add(proto, byte(10), uint16(65535), bytes.Repeat([]byte{0xff}, 16))
	}
	f.Fuzz(func(t *testing.T, proto, words byte, quoted uint16, data []byte) {
		if len(data) < 16 || len(data) > 65000 {
			return
		}
		src, dst := [4]byte(data[:4]), [4]byte(data[4:8])
		newSrc, newDst := [4]byte(data[8:12]), [4]byte(data[12:16])
		options := int(words%11) * 4
		before := datagram(src, dst, proto, options, data[16:])
		after := datagram(newSrc, newDst, proto, options, data[16:])
		n := min(len(before), 20+options+int(quoted))
		outer := packet(icmpError(dst, src, timeExceeded, before[:n]))
		outer.rewriteQuote(outer.quote(), newSrc, newDst)
		outer.rewrite(newDst, newSrc)
		wantQuote := translatedQuote(before, after, int(quoted))
		checkPacket(t, outer, icmpError(newDst, newSrc, timeExceeded, wantQuote))
		packet(before).rewrite(newSrc, newDst)
		checkPacket(t, before, after)
	})
}
