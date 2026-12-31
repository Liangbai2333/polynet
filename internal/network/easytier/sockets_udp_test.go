package easytier

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/easytier/easytier/easytier-go/platform"
)

// Record writes and interface changes without sending packets off the host.
type udpRecorder struct {
	net.PacketConn
	writes   int
	bound    bool
	changes  []bool
	bindErr  error
	writeErr error
}

func (r *udpRecorder) WriteTo(b []byte, _ net.Addr) (int, error) {
	r.writes++
	if r.writeErr != nil {
		return 0, r.writeErr
	}
	return len(b), nil
}

func (r *udpRecorder) bind(bound bool) error {
	if r.bindErr != nil {
		return r.bindErr
	}
	r.bound = bound
	r.changes = append(r.changes, bound)
	return nil
}

func recordUDP(n *socketNetwork, direct bool) (*udpSocket, *udpRecorder) {
	r := &udpRecorder{bound: true}
	return &udpSocket{PacketConn: r, bind: r.bind, network: n, canUnbind: direct}, r
}

func TestSocketUDP(t *testing.T) {
	s := newSockets(nil)
	u := socketConfig(t, "udp://100.64.0.1:11010")
	owned := false
	u.owns = func(ip netip.Addr) bool { return owned }
	mark := s.add(u)
	network := s.network(&mark)
	const (
		node = "100.64.0.1:11010"
		peer = "192.0.2.1:11010"
		bad  = "[::ffff:127.0.0.1]:11010"
	)
	c, r := recordUDP(network, true)
	write := func(dst string, sent, bound bool) {
		t.Helper()
		before := r.writes
		b := []byte("test")
		n, err := c.WriteTo(b, net.UDPAddrFromAddrPort(netip.MustParseAddrPort(dst)))
		if n != len(b) || err != nil {
			t.Fatalf("write to %s: %d, %v", dst, n, err)
		}
		if (r.writes == before+1) != sent || r.bound != bound {
			t.Errorf("write to %s: sent=%t bound=%t, want %t %t", dst, r.writes != before, r.bound, sent, bound)
		}
	}
	write(bad, false, true)
	write(node, true, false)
	write(peer, false, false)
	write("100.64.0.1:11011", false, false)
	write("[::ffff:100.64.0.1]:11010", true, false)
	owned = true
	before := r.writes
	for _, bindErr := range []error{errors.New("no default interface"), syscall.ENOBUFS, syscall.EINVAL} {
		r.bindErr = bindErr
		if _, err := c.WriteTo([]byte("test"), net.UDPAddrFromAddrPort(netip.MustParseAddrPort(node))); !errors.Is(err, bindErr) || r.writes != before {
			t.Errorf("failed rebind: writes = %d, error = %v, want %d and %v", r.writes, err, before, bindErr)
		}
	}
	r.bindErr = nil
	write(node, true, true)
	owned = false
	write(node, true, true)
	write(peer, false, true)
	if !slices.Equal(r.changes, []bool{false, true}) {
		t.Errorf("binding changes = %v", r.changes)
	}

	c, r = recordUDP(network, true)
	write(peer, true, true)
	write(bad, false, true)
	write(node, true, true)
	write(peer, true, true)
	// Ownership can change while the OS releases the binding.
	c, r = recordUDP(network, true)
	c.bind = func(on bool) error {
		owned = true
		return r.bind(on)
	}
	write(node, true, true)
	owned = false

	c, r = recordUDP(network, false)
	write(node, true, true)
	write(peer, true, true)
	s.remove(mark)
	write(peer, false, true)
}

func TestSocketUDPWriteErrors(t *testing.T) {
	s := newSockets(nil)
	mark := s.add(socketConfig(t))
	network := s.network(&mark)
	peer := net.UDPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.1:11010"))
	b := []byte("datagram")
	for _, tc := range udpWriteErrors {
		for _, direct := range []bool{false, true} {
			c, r := recordUDP(network, direct)
			r.writeErr = &net.OpError{Op: "write", Net: "udp", Err: os.NewSyscallError("sendto", tc.err)}
			n, err := c.WriteTo(b, peer)
			if !tc.drop {
				if n != 0 || err != r.writeErr {
					t.Errorf("direct=%t: got (%d, %v), want (0, %v)", direct, n, err, r.writeErr)
				}
				continue
			}
			if n != len(b) || err != nil || r.writes != 1 {
				t.Errorf("direct=%t: %v returned (%d, %v), want a silent drop", direct, tc.err, n, err)
			}
			// The same socket must still pass the next datagram to the OS.
			r.writeErr = nil
			n, err = c.WriteTo(b, peer)
			if n != len(b) || err != nil || r.writes != 2 {
				t.Errorf("direct=%t after %v: got (%d, %v), writes = %d", direct, tc.err, n, err, r.writes)
			}
		}
	}
}

func TestSocketUDPCache(t *testing.T) {
	s := newSockets(nil)
	mark := s.add(socketConfig(t, "udp://node.example:11010"))
	c, r := recordUDP(s.network(&mark), true)
	addr := net.UDPAddrFromAddrPort(netip.MustParseAddrPort("127.0.0.1:11010"))
	writes := func(want int) {
		t.Helper()
		n, err := c.WriteTo([]byte{1}, addr)
		if n != 1 || err != nil || r.writes != want {
			t.Fatalf("write = %d, %v; writes = %d, want %d", n, err, r.writes, want)
		}
	}
	writes(0)
	for i, ip := range []string{"127.0.0.1", "127.0.0.2"} {
		s.lookupIP = func(context.Context, platform.DNSQuery) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(ip)}, nil
		}
		if _, err := s.LookupIP(t.Context(), platform.DNSQuery{Host: "node.example", SocketMark: &mark}); err != nil {
			t.Fatal(err)
		}
		writes(1)
		if i == 0 && r.bound {
			t.Error("first allowed destination did not release the binding")
		}
	}

	c, r = recordUDP(s.network(&mark), true)
	addr = net.UDPAddrFromAddrPort(netip.MustParseAddrPort("192.0.2.1:11010"))
	writes(1)
	s.local.ips = map[netip.Addr]localKind{addr.AddrPort().Addr(): ourAddress}
	c.until = time.Time{}
	writes(1)
}

func TestSocketUDPAllocs(t *testing.T) {
	s := newSockets(nil)
	mark := s.add(socketConfig(t, "udp://100.64.0.1:11010"))
	b := []byte("datagram")
	for _, dst := range []string{"192.0.2.1:1", "100.64.0.1:11010", "[2001:db8::2]:3", "127.0.0.1:4"} {
		c, _ := recordUDP(s.network(&mark), true)
		peer := net.UDPAddrFromAddrPort(netip.MustParseAddrPort(dst))
		allocs := testing.AllocsPerRun(1000, func() {
			n, err := c.WriteTo(b, peer)
			if err != nil || n != len(b) {
				t.Fatal(n, err)
			}
		})
		if allocs != 0 {
			t.Errorf("WriteTo(%s) allocated %v times", dst, allocs)
		}
	}
}
