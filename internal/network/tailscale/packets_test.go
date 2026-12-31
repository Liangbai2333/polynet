package tailscale

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	"github.com/liangbai2333/polynet/internal/network"
)

// echoPayload is the part of ping seq that the reply repeats: ID, sequence
// number and data.
func echoPayload(seq uint16) []byte {
	payload := []byte{0x70, 0x6e, 0, 0, 'p', 'o', 'l', 'y', 'n', 'e', 't', '!'}
	binary.BigEndian.PutUint16(payload[2:], seq)
	return payload
}

func echoRequest(src, dst netip.Addr, seq uint16) []byte {
	return packet.Generate(packet.ICMP4Header{
		IP4Header: packet.IP4Header{IPProto: ipproto.ICMPv4, Src: src, Dst: dst},
		Type:      packet.ICMP4EchoRequest,
		Code:      packet.ICMP4NoCode,
	}, echoPayload(seq))
}

func udpPacket(src, dst netip.AddrPort, payload []byte) []byte {
	return packet.Generate(packet.UDP4Header{
		IP4Header: packet.IP4Header{IPProto: ipproto.UDP, Src: src.Addr(), Dst: dst.Addr()},
		SrcPort:   src.Port(),
		DstPort:   dst.Port(),
	}, payload)
}

func udp6Packet(src, dst netip.AddrPort, payload []byte) []byte {
	return packet.Generate(packet.UDP6Header{
		IP6Header: packet.IP6Header{IPProto: ipproto.UDP, Src: src.Addr(), Dst: dst.Addr()},
		SrcPort:   src.Port(),
		DstPort:   dst.Port(),
	}, payload)
}

// tcpPacket has no data and no TCP checksum: good enough for the filter.
func tcpPacket(src, dst netip.AddrPort, flags packet.TCPFlag) []byte {
	tcp := make([]byte, 20)
	binary.BigEndian.PutUint16(tcp[0:], src.Port())
	binary.BigEndian.PutUint16(tcp[2:], dst.Port())
	tcp[12] = 5 << 4 // header length in words
	tcp[13] = byte(flags)
	return packet.Generate(packet.IP4Header{IPProto: ipproto.TCP, Src: src.Addr(), Dst: dst.Addr()}, tcp)
}

func isEchoReply(p *packet.Parsed) bool { return p.IPProto == ipproto.ICMPv4 && p.IsEchoResponse() }

// recorder is a network.Receiver that keeps a copy of every packet.
type recorder struct {
	mu   sync.Mutex
	pkts [][]byte
}

// receive uses every freedom a receiver has: it overwrites each buffer from
// the headroom on, and bufs itself.
func (r *recorder) receive(bufs [][]byte, offset int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, b := range bufs {
		r.pkts = append(r.pkts, slices.Clone(b[offset:]))
		clear(b[offset-network.ReceiveHeadroom:])
		bufs[i] = nil
	}
}

// packets returns the packets received so far.
func (r *recorder) packets() []*packet.Parsed {
	r.mu.Lock()
	defer r.mu.Unlock()
	var ps []*packet.Parsed
	for _, b := range r.pkts {
		p := new(packet.Parsed)
		p.Decode(b)
		ps = append(ps, p)
	}
	return ps
}

// find returns the first packet that satisfies match, or nil.
func (r *recorder) find(match func(*packet.Parsed) bool) *packet.Parsed {
	ps := r.packets()
	if i := slices.IndexFunc(ps, match); i >= 0 {
		return ps[i]
	}
	return nil
}

// mustNotReceive fails the test if n received anything that satisfies match.
func (n *testNetwork) mustNotReceive(t testing.TB, when string, match func(*packet.Parsed) bool) {
	t.Helper()
	if p := n.received.find(match); p != nil {
		t.Errorf("%s: received %v", when, p)
	}
}

// addr4 waits for n to have an IPv4 address and returns it.
func (n *testNetwork) addr4(t testing.TB) netip.Addr {
	t.Helper()
	return n.waitState(t, network.Connected).Self.Addrs[0]
}

// exchanges numbers the calls to ping and echo, so that each accepts only
// replies to what it sent itself.
var exchanges atomic.Uint32

// ping pings peer until it replies.
func (n *testNetwork) ping(t testing.TB, peer netip.Addr) {
	t.Helper()
	self, seq := n.addr4(t), uint16(exchanges.Add(1))
	n.exchange(t, "a ping", echoRequest(self, peer, seq), func(p *packet.Parsed) bool {
		return isEchoReply(p) && p.Src.Addr() == peer && p.Dst.Addr() == self &&
			bytes.Equal(p.Payload(), echoPayload(seq))
	})
}

// echo sends UDP from port 40000 to peer, an address from echoUDP, until it
// answers.
func (n *testNetwork) echo(t testing.TB, peer netip.AddrPort) {
	t.Helper()
	self := netip.AddrPortFrom(n.addr4(t), 40000)
	payload := fmt.Appendf(nil, "hello %d", exchanges.Add(1))
	n.exchange(t, "UDP", udpPacket(self, peer, payload), func(p *packet.Parsed) bool {
		return p.IPProto == ipproto.UDP && p.Src == peer && p.Dst == self && bytes.Equal(p.Payload(), payload)
	})
}

// exchange sends pkt until a packet that satisfies match comes in. It
// resends every second, because packets sent before the peers know each
// other are lost. Packets that came in earlier count too, so match must tell
// them apart.
func (n *testNetwork) exchange(t testing.TB, what string, pkt []byte, match func(*packet.Parsed) bool) {
	t.Helper()
	for range 30 {
		if !n.Send(pkt) {
			t.Fatalf("Send(%s) = false", what)
		}
		for range 100 {
			if n.received.find(match) != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatalf("no reply to %s", what)
}
