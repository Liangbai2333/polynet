//go:build systest && darwin

package nat

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/osnet"
	"github.com/liangbai2333/polynet/internal/router"
)

// Run only in a disposable macOS VM. Both listeners bind to the utun,
// and the only peer route is the fake address in the same test range.
func TestSystemFilter(t *testing.T) {
	if os.Getenv("POLYNET_SYSTEST") != "1" || os.Geteuid() != 0 {
		t.Skip("requires POLYNET_SYSTEST=1 and root in a disposable VM")
	}
	testRange := netip.MustParsePrefix("198.19.0.0/30")
	if err := osnet.CheckRange(testRange, nil); err != nil {
		t.Fatal(err)
	}
	dev, err := osnet.Open(netip.AddrFrom4(local), 1280, testRange, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	e := New(dev, nil)
	done := make(chan error, 1)
	go func() { done <- e.Run() }()
	defer func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
		if err := <-done; err != nil {
			t.Error(err)
		}
		// Closing a utun also removes its routes, asynchronously.
		deadline := time.Now().Add(3 * time.Second)
		for {
			_, ifaceErr := net.InterfaceByName(dev.Interface())
			rangeErr := osnet.CheckRange(testRange, nil)
			if ifaceErr != nil && rangeErr == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("utun or routes survived Close: interface error %v, range error %v", ifaceErr, rangeErr)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()

	// Observe SYN-ACKs, data on the established control connection,
	// pongs and UDP after outbound translation. Ignore resets and errors.
	const established = 20001
	replies := make(chan packet, 16)
	send := sender(func(b []byte) bool {
		p := packet(b)
		if !p.first() {
			return true
		}
		want := p.icmpType() == 0 || p[9] == udp
		if p[9] == tcp {
			seg := p[p.headerLen():]
			want = seg[13]&0x12 == 0x12 || binary.BigEndian.Uint16(seg[2:]) == established && len(seg) > int(seg[12]>>4)*4
		}
		if want {
			select {
			case replies <- bytes.Clone(b):
			default:
				t.Error("too many unexpected responses")
			}
		}
		return true
	})
	next := func(proto byte) packet {
		t.Helper()
		select {
		case p := <-replies:
			if p[9] != proto || p.src() != selfB || p.dst() != peer {
				t.Fatalf("unexpected response to protocol %d: %x", proto, p)
			}
			return p[p.headerLen():]
		case <-time.After(3 * time.Second):
			t.Fatalf("no response for protocol %d", proto)
			return nil
		}
	}
	port := openPort("test", send)
	r := e.Receiver(port)
	s := router.NewSnapshot(router.Tables{Local: netip.AddrFrom4(local), Members: []router.Member{
		{Port: port, Self: netip.AddrFrom4(selfB), Ranges: []router.Range{host(peer, fake)}},
	}})
	e.SetSnapshot(s)
	if conflicts, err := dev.Sync(s.Routes()); err != nil || len(conflicts) != 0 {
		t.Fatal(conflicts, err)
	}
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: local[:]})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: local[:]})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	tport := l.Addr().(*net.TCPAddr).AddrPort().Port()
	uport := u.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	readUDP := func(sport uint16) {
		t.Helper()
		if err := u.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var b [2]byte
		n, from, err := u.ReadFromUDPAddrPort(b[:])
		if err != nil || n != 1 || from != netip.AddrPortFrom(netip.AddrFrom4(fake), sport) {
			t.Fatalf("UDP control: got %d bytes from %v, error %v", n, from, err)
		}
	}

	// Positive controls on the same sockets, before and after the test.
	// Complete the handshake so that Accept itself is tested too.
	checkControl := func(sport uint16, fragmented bool) {
		t.Helper()
		port.SetInbound(true)
		syn := tcpSegment(sport, tport, 1000, 0, 2, 0, 0)
		if fragmented {
			syn = tcpSegment(sport, tport, 1000, 0, 2, 40, 80)
			inbound(r, fragment(tcp, 7777, 0, true, syn[:80]), fragment(tcp, 7777, 80, false, syn[80:]))
		} else {
			inbound(r, ipv4(peer, selfB, tcp, 0, 0, syn))
		}
		synAck := next(tcp)
		if binary.BigEndian.Uint16(synAck[2:]) != sport {
			t.Fatal("SYN-ACK to a non-control port")
		}
		seq := binary.BigEndian.Uint32(synAck[8:])
		ack := binary.BigEndian.Uint32(synAck[4:]) + 1
		inbound(r, ipv4(peer, selfB, tcp, 0, 0, tcpSegment(sport, tport, seq, ack, 16, 0, 0)))
		if err := l.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		c, err := l.AcceptTCP()
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if c.RemoteAddr().(*net.TCPAddr).AddrPort().Port() != sport {
			t.Fatal("accepted a non-control connection")
		}
		if err := c.SetLinger(0); err != nil {
			t.Fatal(err)
		}
		inbound(r, udpPacket(peer, selfB, sport, uport, 0, 1))
		readUDP(sport)
		inbound(r, datagram(peer, selfB, icmp, 0, []byte("ping")))
		next(icmp)
		if sport != established {
			return
		}

		// Close on a live connection. A different source port must not
		// get a SYN-ACK (also checked by next and the reply drain below).
		port.SetInbound(false)
		before := port.Counters.Dropped()["inbound"]
		inbound(r, ipv4(peer, selfB, tcp, 0, 0, tcpSegment(20004, tport, 1, 0, 2, 0, 0)))
		if port.Counters.Dropped()["inbound"] != before+1 {
			t.Fatal("new SYN was not refused after closing inbound")
		}
		if err := c.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			t.Fatal(err)
		}
		inbound(r, ipv4(peer, selfB, tcp, 0, 0, tcpSegment(sport, tport, seq, ack, 0x18, 0, 1)))
		var buf [1]byte
		if n, err := c.Read(buf[:]); n != 1 || buf[0] != 0 || err != nil {
			t.Fatalf("established read: %d bytes, %x, error %v", n, buf, err)
		}
		if _, err := c.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		data := next(tcp)
		if binary.BigEndian.Uint16(data[2:]) != sport || binary.BigEndian.Uint32(data[4:]) != ack ||
			binary.BigEndian.Uint32(data[8:]) != seq+1 || string(data[int(data[12]>>4)*4:]) != "x" {
			t.Fatalf("unexpected TCP segment after closing inbound: %x", data)
		}
		inbound(r, ipv4(peer, selfB, tcp, 0, 0, tcpSegment(sport, tport, seq+1, ack+1, 16, 0, 0)))
	}
	checkControl(established, false)
	checkFilterPackets(t, e, port, tport, uport)
	if err := l.SetDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if c, err := l.AcceptTCP(); err == nil {
		c.Close()
		t.Fatal("accepted a connection with filtering enabled")
	} else if !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
	if err := u.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := u.ReadFromUDPAddrPort(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("expected no unsolicited UDP, got error %v", err)
	}
	select {
	case p := <-replies:
		t.Fatalf("unexpected SYN-ACK, ping reply or UDP packet: %x", p)
	default:
	}

	// The same UDP socket must now receive a reply to its own request.
	const remote = 20002
	if _, err := u.WriteToUDPAddrPort([]byte{1}, netip.AddrPortFrom(netip.AddrFrom4(fake), remote)); err != nil {
		t.Fatal(err)
	}
	next(udp)
	inbound(r, udpPacket(peer, selfB, remote, uport, 0, 1))
	readUDP(remote)
	checkControl(20003, true)
	t.Logf("port: %d delivered, drops %v", port.Counters.Received.Load(), port.Counters.Dropped())
}
