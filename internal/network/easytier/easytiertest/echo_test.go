package easytiertest

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"testing"

	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"
)

// TestAnswer checks the packets that a node answers with, because the network
// passes on whatever it gets.
func TestAnswer(t *testing.T) {
	client, device := netip.MustParseAddrPort("10.0.0.1:2000"), netip.MustParseAddrPort("10.0.0.2:7")
	header := func(proto ipproto.Proto, src, dst netip.AddrPort) packet.IP4Header {
		return packet.IP4Header{IPProto: proto, Src: src.Addr(), Dst: dst.Addr()}
	}
	udp := func(src, dst netip.AddrPort, payload string) []byte {
		return packet.Generate(packet.UDP4Header{IP4Header: header(ipproto.UDP, src, dst), SrcPort: src.Port(), DstPort: dst.Port()}, []byte(payload))
	}
	ping := func(src, dst netip.AddrPort, kind packet.ICMP4Type) []byte {
		return packet.Generate(packet.ICMP4Header{IP4Header: header(ipproto.ICMPv4, src, dst), Type: kind}, []byte("id#1 odd!"))
	}
	tcp := func(src, dst netip.AddrPort, seq, ack uint32, flags byte, rest string) []byte {
		b := binary.BigEndian.AppendUint16(nil, src.Port())
		b = binary.BigEndian.AppendUint16(b, dst.Port())
		b = binary.BigEndian.AppendUint32(b, seq)
		b = binary.BigEndian.AppendUint32(b, ack)
		size := byte(5)
		if flags == flagSYN|flagACK {
			size = 6
		}
		b = append(b, size<<4, flags, 0xff, 0xff, 0, 0, 0, 0)
		return packet.Generate(header(ipproto.TCP, src, dst), append(b, rest...))
	}
	n := &Node{echo: "nas"}
	hello := Reply("nas", device, client, "hello")
	for name, tt := range map[string]struct {
		pkt, want []byte
		ok        bool
	}{
		"ping":          {ping(client, device, packet.ICMP4EchoRequest), ping(device, client, packet.ICMP4EchoReply), true},
		"ping answered": {pkt: ping(client, device, packet.ICMP4EchoReply)},
		"UDP":           {udp(client, device, "hello"), udp(device, client, hello), true},
		"UDP elsewhere": {pkt: udp(device, client, "hello")},
		"SYN":           {tcp(client, device, 5, 0, flagSYN, ""), tcp(device, client, 1000, 6, flagSYN|flagACK, "\x02\x04\x04\xb0"), true},
		"ACK":           {tcp(client, device, 6, 1001, flagACK, ""), nil, true},
		"segment":       {tcp(client, device, 6, 1001, flagACK|flagPSH, "hello"), tcp(device, client, 1001, 11, flagACK|flagPSH|flagFIN, hello), true},
		"FIN":           {tcp(client, device, 11, 1100, flagACK|flagFIN, ""), tcp(device, client, 1100, 12, flagACK, ""), true},
		"TCP elsewhere": {pkt: tcp(device, client, 5, 0, flagSYN, "")},
		"IPv6":          {pkt: append([]byte{0x60}, make([]byte, 60)...)},
		"cut off":       {pkt: udp(client, device, "hello")[:30]},
	} {
		got, ok := n.answer(tt.pkt)
		if tt.want != nil && tt.pkt[9] == protoTCP {
			// Generate does not fill in this one.
			sender := got[12:20]
			if sum(protoTCP+uint32(len(got)-20)+uint32(sum(0, sender)), got[20:]) != 0xffff {
				t.Errorf("%s: wrong checksum in %x", name, got)
			}
			got[36], got[37] = 0, 0
		}
		// The ID, the TTL and with them the checksum are up to the sender.
		if len(got) > 20 && len(tt.want) > 20 {
			copy(tt.want[4:9], got[4:9])
			copy(tt.want[10:12], got[10:12])
		}
		if ok != tt.ok || !bytes.Equal(got, tt.want) {
			t.Errorf("%s: %x, %v; want %x, %v", name, got, ok, tt.want, tt.ok)
		}
		if len(got) > 20 && sum(0, got[:20]) != 0xffff {
			t.Errorf("%s: wrong header checksum in %x", name, got)
		}
	}
	if got := n.Pings(); got != 1 {
		t.Errorf("answered %d pings, want 1", got)
	}
}
