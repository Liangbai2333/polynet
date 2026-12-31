package nat

import (
	"bytes"
	"encoding/binary"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/nat/nattest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

func udpPacket(src, dst [4]byte, sport, dport uint16, options, payload int) []byte {
	b := make([]byte, 8+payload)
	binary.BigEndian.PutUint16(b, sport)
	binary.BigEndian.PutUint16(b[2:], dport)
	binary.BigEndian.PutUint16(b[4:], uint16(len(b)))
	binary.BigEndian.PutUint16(b[6:], checksum(pseudo(src, dst, udp, b)))
	return ipv4(src, dst, udp, options, 0, b)
}

func tcpSegment(sport, dport uint16, seq, ack uint32, flags byte, options, payload int) []byte {
	b := make([]byte, 20+options+payload)
	binary.BigEndian.PutUint16(b, sport)
	binary.BigEndian.PutUint16(b[2:], dport)
	binary.BigEndian.PutUint32(b[4:], seq)
	binary.BigEndian.PutUint32(b[8:], ack)
	b[12], b[13] = byte((20+options)/4)<<4, flags
	binary.BigEndian.PutUint16(b[14:], 65535)
	for i := range options {
		b[20+i] = 1 // NOP
	}
	binary.BigEndian.PutUint16(b[16:], checksum(pseudo(peer, selfB, tcp, b)))
	return b
}

func fragment(proto byte, id, offset int, more bool, body []byte) []byte {
	flags := uint16(offset / 8)
	if more {
		flags |= 0x2000
	}
	p := ipv4(peer, selfB, proto, 0, flags, body)
	binary.BigEndian.PutUint16(p[4:], uint16(id))
	clear(p[10:12])
	binary.BigEndian.PutUint16(p[10:], checksum(p[:20]))
	return p
}

// Use the same datagrams in memory and on the disposable VM's utun.
// want is the verdict after parsing and filtering, with no UDP flows.
func filterPackets(tport, uport uint16, visit func(pkt []byte, want bool)) {
	sport := uint16(21000)
	for flags := range 256 {
		for _, options := range []int{0, 40} {
			for _, size := range []int{0, 5} {
				for _, ack := range []uint32{0, 12345} {
					sport++
					seg := tcpSegment(sport, tport, 1000, ack, byte(flags), options, size)
					visit(ipv4(peer, selfB, tcp, 0, 0, seg), flags&2 == 0 || flags&16 != 0)
				}
			}
		}
	}
	// Exercise every IHL. Make the bytes at a fixed offset different
	// from the real flags following the IP options.
	for options := 4; options <= 40; options += 4 {
		for _, flags := range []byte{2, 16} {
			sport++
			seg := tcpSegment(sport, tport, 1, 0, flags, 0, 0)
			p := ipv4(peer, selfB, tcp, options, 0, seg)
			for i := range options {
				p[20+i] = 1 // NOP
			}
			clear(p[10:12])
			binary.BigEndian.PutUint16(p[10:], checksum(p[:20+options]))
			visit(p, flags == 16)
		}
		visit(udpPacket(peer, selfB, sport, uport, options, 1), false)
		visit(datagram(peer, selfB, icmp, options, nil), false)
	}
	visit(fragment(udp, 1, 0, true, make([]byte, 7)), false)
	visit(fragment(icmp, 2, 0, true, make([]byte, 7)), false)
	id := 2
	for cut := 8; cut <= 160; cut += 8 {
		for _, reverse := range []bool{false, true} {
			for _, options := range []int{0, 40} {
				sport++
				syn := tcpSegment(sport, tport, 1, 0, 2, options, 200)
				ack := tcpSegment(sport, tport, 1, 0, 16, options, 200)
				id++
				first := fragment(tcp, id, 0, true, ack[:cut])
				overlap := fragment(tcp, id, 8, false, syn[8:])
				repeat := fragment(tcp, id, 0, true, syn[:cut])
				if reverse {
					visit(repeat, false)
					visit(overlap, false)
					visit(first, cut >= 20)
				} else {
					visit(first, cut >= 20)
					visit(overlap, false)
					visit(repeat, false)
				}
				id++
				visitPair(visit, tcp, id, syn, cut, reverse)
				if cut > 80 {
					// Both fragments may pass when the overlap is payload only.
					id++
					head := fragment(tcp, id, 0, true, ack[:cut])
					tail := fragment(tcp, id, 80, false, ack[80:])
					if reverse {
						head, tail = tail, head
					}
					visit(head, true)
					visit(tail, true)
				}
			}
			id++
			visitPair(visit, udp, id, udpPacket(peer, selfB, sport, uport, 0, 200)[20:], cut, reverse)
			id++
			visitPair(visit, icmp, id, datagram(peer, selfB, icmp, 0, make([]byte, 200))[20:], cut, reverse)
		}
	}
	for proto := range 256 {
		if proto == tcp || proto == icmp {
			continue
		}
		body := udpPacket(peer, selfB, sport, uport, 0, 56)[20:]
		visit(ipv4(peer, selfB, byte(proto), 0, 0, body), false)
		visit(fragment(byte(proto), id+proto+1, 80, false, body), proto == udp)
	}
	quote := udpPacket(selfB, peer, 1, 2, 0, 8)
	for typ := range 256 {
		for code := range 256 {
			msg := append([]byte{byte(typ), byte(code), 0, 0, 0, 0, 0, 0}, quote...)
			binary.BigEndian.PutUint16(msg[2:], checksum(msg))
			visit(ipv4(peer, selfB, icmp, 0, 0, msg), typ == 0 && code == 0 || typ == 3 || typ == 11)
		}
	}
}

// The first fragment carries a SYN, unsolicited UDP or an echo request.
// The decoder admits later fragments only from offset 80 onwards.
func visitPair(visit func([]byte, bool), proto byte, id int, body []byte, cut int, reverse bool) {
	first := fragment(proto, id, 0, true, body[:cut])
	last := fragment(proto, id, cut, false, body[cut:])
	if reverse {
		visit(last, cut >= 80)
		visit(first, false)
	} else {
		visit(first, false)
		visit(last, cut >= 80)
	}
}

func TestFilterPackets(t *testing.T) {
	f := NewFilter()
	var c router.Counters
	filterPackets(1234, 5678, func(b []byte, want bool) {
		p := parse(b, &c)
		if got := p != nil && f.Admit(p, false); got != want {
			t.Fatalf("Admit = %v, want %v for %x", got, want, b)
		}
	})
}

func TestOpenFilterPackets(t *testing.T) {
	e, port := testEngine(true)
	r := e.Receiver(port)
	var refused uint64
	filterPackets(1234, 5678, func(b []byte, _ bool) {
		p := parse(b, &router.Counters{})
		if p == nil {
			return
		}
		want := allowOpen(b)
		if got := port.Filter.Admit(p, true); got != want {
			t.Fatalf("open Admit = %v, want %v for %x", got, want, b)
		}
		before := port.Counters.Received.Load()
		inbound(r, b)
		if got := port.Counters.Received.Load() != before; got != want {
			t.Fatalf("delivered = %v, want %v for %x", got, want, b)
		}
		if !want && p.icmpType() != redirect {
			refused++ // redirects are counted as bad sources
		}
	})
	if got := port.Counters.Dropped()["inbound"]; got != refused {
		t.Errorf("inbound drops = %d, want %d", got, refused)
	}
}

// Independent verdict for a parsed IPv4 packet, before checking ICMP quotes.
func allowOpen(b []byte) bool {
	offset := int(binary.BigEndian.Uint16(b[6:8])&0x1fff) * 8
	switch b[9] {
	case 6, 17:
		return offset == 0 || offset >= 80
	case 1:
		if offset != 0 {
			return offset >= 80
		}
		body := b[4*int(b[0]&15):]
		switch body[0] {
		case 0, 8:
			return body[1] == 0
		case 3, 11, 12:
			return true
		}
	}
	return false
}

// Exercise the same engine checks as the utun test without a real TUN.
func TestEngineFilterPackets(t *testing.T) {
	e, p := testEngine(false)
	checkFilterPackets(t, e, p, 1234, 5678)
}

func checkFilterPackets(t *testing.T, e *Engine, p *router.Port, tcpPort, udpPort uint16) {
	t.Helper()
	r := e.Receiver(p)
	filterPackets(tcpPort, udpPort, func(b []byte, want bool) {
		before := p.Counters.Received.Load()
		inbound(r, b)
		if got := p.Counters.Received.Load() != before; got != want {
			t.Fatalf("delivered = %v, want %v for %x, drops %v", got, want, b, p.Counters.Dropped())
		}
	})
	if p.Counters.Dropped()["write_failed"] != 0 {
		t.Fatal("TUN writes failed")
	}
}

func TestFilterUDP(t *testing.T) {
	f := NewFilter()
	reply := udpPacket(peer, selfB, 8, 9, 40, 8)
	if f.Admit(reply, false) {
		t.Fatal("accepted unsolicited UDP")
	}
	f.Sent(udpPacket(selfB, peer, 9, 8, 4, 0))
	if !f.Admit(reply, false) || NewFilter().Admit(reply, false) {
		t.Fatal("flow missing or shared between networks")
	}
	for _, p := range [][]byte{
		udpPacket(other, selfB, 8, 9, 0, 0),
		udpPacket(peer, selfA, 8, 9, 0, 0),
		udpPacket(peer, selfB, 7, 9, 0, 0),
		udpPacket(peer, selfB, 8, 7, 0, 0),
	} {
		if f.Admit(p, false) {
			t.Errorf("accepted unrelated packet %x", p)
		}
	}
	// Neither a different wire protocol nor a non-first fragment
	// with the same leading bytes should create UDP state.
	for _, pkt := range [][]byte{
		ipv4(selfB, other, 132, 0, 0, udpPacket(selfB, other, 9, 8, 0, 8)[20:]),
		ipv4(selfB, other, udp, 0, 10, udpPacket(selfB, other, 9, 8, 0, 8)[20:]),
	} {
		f.Sent(pkt)
		if f.Admit(udpPacket(other, selfB, 8, 9, 0, 0), false) {
			t.Error("created an unrelated UDP flow")
		}
	}
	for i := range 511 {
		f.Sent(udpPacket(selfB, other, uint16(i+1), 8, 0, 0))
	}
	if !f.Admit(reply, false) {
		t.Fatal("flow evicted before capacity")
	}
	f.Sent(udpPacket(selfB, other, 512, 8, 0, 0))
	if !f.Admit(reply, false) || f.Admit(udpPacket(other, selfB, 8, 1, 0, 0), false) {
		t.Error("expected only the least recently used flow to be evicted")
	}
}

func TestFilterConcurrent(t *testing.T) {
	f := NewFilter()
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Go(func() {
			port := uint16(i + 1)
			out := udpPacket(selfB, peer, port, 1234, 0, 0)
			in := udpPacket(peer, selfB, 1234, port, 0, 0)
			unrelated := udpPacket(other, selfB, 1234, port, 0, 0)
			for range 100 {
				f.Sent(out)
				if !f.Admit(in, false) || f.Admit(unrelated, false) {
					t.Errorf("wrong flow for port %d", port)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestFilterAllocations(t *testing.T) {
	f := NewFilter()
	for _, tc := range []struct {
		name       string
		out, reply []byte
	}{
		{"TCP", datagram(selfB, peer, tcp, 0, nil), datagram(peer, selfB, tcp, 0, nil)},
		{"UDP", udpPacket(selfB, peer, 9, 8, 0, 0), udpPacket(peer, selfB, 8, 9, 0, 0)},
		{"ICMP", datagram(selfB, peer, icmp, 0, nil), icmpError(peer, selfB, 0, nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.Sent(tc.out)
			if n := testing.AllocsPerRun(1000, func() {
				f.Sent(tc.out)
				if !f.Admit(tc.reply, false) || !f.Admit(tc.reply, true) {
					t.Fatal("reply refused")
				}
			}); n != 0 {
				t.Fatalf("steady state: %v allocations per round trip", n)
			}
		})
	}
}

type slowTUN struct {
	discardTUN
	entered                      chan struct{}
	closed                       atomic.Bool
	late, tcpReplies, udpReplies atomic.Uint64
	syns, messages, pings        atomic.Uint64
}

func (d *slowTUN) Write(bufs [][]byte, offset int) (int, error) {
	for _, buf := range bufs {
		p := buf[offset:]
		switch {
		case p[9] == tcp && p[33] == 0x12:
			d.tcpReplies.Add(1)
			continue
		case p[9] == udp && binary.BigEndian.Uint16(p[22:]) == 9:
			d.udpReplies.Add(1)
			continue
		case p[9] == tcp:
			d.syns.Add(1)
		case p[9] == udp:
			d.messages.Add(1)
		case p[9] == icmp:
			d.pings.Add(1)
		}
		select {
		case d.entered <- struct{}{}:
		default:
		}
		time.Sleep(time.Millisecond)
		if d.closed.Load() {
			d.late.Add(1)
		}
	}
	return len(bufs), nil
}

func TestSetInbound(t *testing.T) {
	d := &slowTUN{entered: make(chan struct{})}
	e := New(d, nil)
	p := openPort("b", sender(func([]byte) bool { return true }))
	e.SetSnapshot(tables(&router.Port{}, p))
	r := e.Receiver(p)
	// Both flows start while open. The UDP state must outlive the switch.
	syn := datagram(local, fake, tcp, 0, nil)
	syn[33] = 2
	outbound(e, syn)
	outbound(e, udpPacket(local, fake, 9, 8, 0, 0))
	tcpReply := ipv4(peer, selfB, tcp, 0, 0, tcpSegment(1234, 23456, 1, 1, 0x12, 0, 0))
	udpReply := udpPacket(peer, selfB, 8, 9, 0, 0)
	connect := ipv4(peer, selfB, tcp, 0, 0, tcpSegment(10, 11, 1, 0, 2, 0, 0))
	message := udpPacket(peer, selfB, 10, 11, 0, 0)
	ping := datagram(peer, selfB, icmp, 0, nil)

	var wg sync.WaitGroup
	var batches atomic.Uint64
	stop := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				inbound(r, connect, message, ping, tcpReply, udpReply)
				batches.Add(1)
			}
		})
	}
switches:
	for range 30 {
		select {
		case <-d.entered: // close during a slow write of a new connection
		case <-time.After(2 * time.Second):
			t.Error("no new connection reached the TUN while open")
			break switches
		}
		p.SetInbound(false)
		d.closed.Store(true)
		inbound(r, connect, message, ping, tcpReply, udpReply)
		batches.Add(1)
		time.Sleep(2 * time.Millisecond)
		d.closed.Store(false)
		p.SetInbound(true)
	}
	close(stop)
	wg.Wait()
	// All three attempts in each batch must see the same setting.
	if d.syns.Load() != d.messages.Load() || d.syns.Load() != d.pings.Load() {
		t.Errorf("split batches: %d SYN, %d UDP, %d ping", d.syns.Load(), d.messages.Load(), d.pings.Load())
	}
	if got := d.late.Load(); got != 0 {
		t.Errorf("%d new connection packets written after SetInbound(false)", got)
	}
	if want := batches.Load(); d.tcpReplies.Load() != want || d.udpReplies.Load() != want {
		t.Errorf("got %d TCP and %d UDP replies, want %d of each", d.tcpReplies.Load(), d.udpReplies.Load(), want)
	}
}

func TestEngineFilter(t *testing.T) {
	d := nattest.New()
	defer d.Close()
	e := New(d, nil)
	a := &router.Port{Name: "a"}
	b := &router.Port{Name: "b", Filter: NewFilter(), Sender: sender(func(p []byte) bool {
		checkPacket(t, p, udpPacket(selfB, peer, 9, 8, 0, 0))
		return true
	})}
	status := func(self [4]byte) network.Status {
		return network.Status{
			Self:   network.Self{Addrs: []netip.Addr{netip.AddrFrom4(self)}},
			Prefix: netip.MustParsePrefix("100.64.0.0/24"),
			Peers:  []network.Peer{{Addrs: []netip.Addr{netip.AddrFrom4(peer)}}},
		}
	}
	s := router.Compute(router.Request{
		Local: netip.AddrFrom4(local), Fakeips: netip.MustParsePrefix("198.19.0.0/18"),
		Nets: []router.Input{{Port: a, Status: status(selfA)}, {Port: b, Status: status(selfB)}},
	}).Snapshot
	e.SetSnapshot(s)
	mapped, ok := s.Net(b).Local(peer)
	if !ok || mapped == peer || !s.Routed(netip.AddrFrom4(other)) {
		t.Fatal("missing mapping or prefix")
	}
	a.SetInbound(true) // even an open port needs a filter
	inbound(e.Receiver(a), datagram(peer, selfA, tcp, 0, nil))
	r := e.Receiver(b)
	reply := udpPacket(peer, selfB, 8, 9, 0, 0)
	inbound(r, reply, datagram(other, selfB, tcp, 0, nil))
	outbound(e, datagram(local, other, udp, 0, nil))
	outbound(e, udpPacket(local, mapped, 9, 8, 0, 0))
	inbound(r, reply)
	counters(t, e.Counters(), 0, 0, map[string]uint64{"no_route": 1})
	counters(t, &a.Counters, 0, 0, map[string]uint64{"inbound": 1})
	counters(t, &b.Counters, 1, 1, map[string]uint64{"inbound": 1, "bad_source": 1})
	checkPacket(t, receive(t, d), udpPacket(mapped, local, 8, 9, 0, 0))
}

func FuzzFilter(f *testing.F) {
	filter := NewFilter()
	filter.Sent(udpPacket(selfB, peer, 9, 8, 0, 0))
	f.Add([]byte{})
	f.Add(datagram(peer, selfB, tcp, 0, nil))
	f.Add(ipv4(peer, selfB, tcp, 40, 0, tcpSegment(9, 8, 0, 0, 2, 0, 0)))
	f.Add(udpPacket(peer, selfB, 8, 9, 4, 0))
	f.Add(udpPacket(peer, selfB, 9, 8, 0, 0))
	f.Add(icmpError(peer, selfB, unreachable, datagram(selfB, peer, udp, 0, nil)))
	f.Add(datagram(peer, selfB, icmp, 0, nil))
	f.Add(icmpError(peer, selfB, 13, nil))
	f.Add(ipv4(peer, selfB, tcp, 0, 1, make([]byte, 16)))
	f.Add(ipv4(peer, selfB, tcp, 0, 10, make([]byte, 16)))
	f.Add(ipv4(peer, selfB, 99, 0, 10, make([]byte, 16)))
	f.Fuzz(func(t *testing.T, b []byte) {
		p := parse(b, &router.Counters{})
		if p == nil {
			return
		}
		original := bytes.Clone(b)
		if got, want := filter.Admit(p, true), allowOpen(original); !bytes.Equal(b, original) || got != want {
			t.Fatalf("open Admit = %v, want %v for %x", got, want, original)
		}
		got := filter.Admit(p, false)
		if !bytes.Equal(b, original) || got && !isReply(original) {
			t.Fatalf("Admit = %v for %x", got, original)
		}
	})
}

// Check the wire bytes independently of both decoders. Later fragments
// can contribute payload only, never the fields checked here.
func isReply(b []byte) bool {
	if len(b) < 20 || b[0]>>4 != 4 {
		return false
	}
	offset := int(binary.BigEndian.Uint16(b[6:8])&0x1fff) * 8
	if offset != 0 {
		return offset >= 80 && (b[9] == 6 || b[9] == 17 || b[9] == 1)
	}
	h := int(b[0]&15) * 4
	if h < 20 || h+8 > len(b) {
		return false
	}
	body := b[h:]
	switch b[9] {
	case 6:
		return len(body) >= 20 && (body[13]&2 == 0 || body[13]&16 != 0)
	case 17:
		// Only UDP has state tied to a particular local address.
		return [4]byte(b[12:16]) == peer && [4]byte(b[16:20]) == selfB && [4]byte(body[:4]) == [4]byte{0, 8, 0, 9}
	case 1:
		return body[0] == 0 && body[1] == 0 || body[0] == 3 || body[0] == 11
	}
	return false
}
