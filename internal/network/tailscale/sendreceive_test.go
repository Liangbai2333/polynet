package tailscale

import (
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/net/packet"
	"tailscale.com/net/tsaddr"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// serveUDP runs a UDP server at addr, which is an address of p or of a subnet
// that it advertises. It answers with what reply returns, or not at all if
// that is nil. reply runs in several goroutines at once.
func serveUDP(t testing.TB, p *tailscaletest.Peer, addr netip.AddrPort, reply func([]byte) []byte) {
	t.Helper()
	l, err := p.Server.Listen("udp", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept() // one per source address and port
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				buf := make([]byte, 2000)
				for {
					n, err := conn.Read(buf)
					if err != nil {
						return
					}
					if b := reply(buf[:n]); b != nil {
						conn.Write(b)
					}
				}
			}()
		}
	}()
}

// echoUDP makes p answer UDP on port 7 of addr, one of its own addresses or
// one in a subnet that it advertises, with the same payload.
func echoUDP(t testing.TB, p *tailscaletest.Peer, addr netip.Addr) netip.AddrPort {
	t.Helper()
	at := netip.AddrPortFrom(addr, 7)
	serveUDP(t, p, at, func(b []byte) []byte { return b })
	return at
}

func TestSendReceive(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	if n.Send(make([]byte, 100)) {
		t.Error("Send before Start = true")
	}
	n.start(t)
	peer := c.StartPeer(t, "peer")
	echo := echoUDP(t, peer, peer.Addrs[0])
	self := n.addr4(t)

	n.ping(t, peer.Addrs[0])
	n.echo(t, echo)

	if err := n.Close(); err != nil {
		t.Fatal(err)
	}
	if n.Send(echoRequest(self, peer.Addrs[0], 2)) {
		t.Error("Send after Close = true")
	}
}

func TestToService(t *testing.T) {
	self, peer, service := netip.MustParseAddr("100.64.0.1"), netip.MustParseAddr("100.64.0.2"), tsaddr.TailscaleServiceIP()
	ping := echoRequest(self, service, 1)
	options := slices.Concat([]byte{4<<4 | 6}, ping[1:20], make([]byte, 4), ping[20:])
	ipv6 := slices.Concat([]byte{6 << 4}, ping[1:], make([]byte, 20))
	self6, peer6, service6 := netip.MustParseAddr("fd7a:115c:a1e0::1"), netip.MustParseAddr("fd7a:115c:a1e0::2"), tsaddr.TailscaleServiceIPv6()
	udp6 := func(src, dst netip.Addr) []byte {
		return udp6Packet(netip.AddrPortFrom(src, 5555), netip.AddrPortFrom(dst, 53), nil)
	}
	query6 := udp6(self6, service6)
	ipv4 := slices.Concat([]byte{4<<4 | 5}, query6[1:])
	for _, tt := range []struct {
		name string
		pkt  []byte
		want bool
	}{
		{"ping", ping, true},
		{"UDP", udpPacket(netip.AddrPortFrom(self, 5555), netip.AddrPortFrom(service, 53), nil), true},
		{"TCP", tcpPacket(netip.AddrPortFrom(self, 5555), netip.AddrPortFrom(service, 80), packet.TCPSyn), true},
		{"with IP options", options, true},
		{"only an IP header", ping[:20], true},

		{"to a peer", echoRequest(self, peer, 1), false},
		{"to the next address", echoRequest(self, service.Next(), 1), false},
		{"to the address before", echoRequest(self, service.Prev(), 1), false},
		{"from it", echoRequest(service, peer, 1), false},
		{"IPv6 with the same bytes", ipv6, false},
		{"cut off in the address", ping[:19], false},
		{"one byte", ping[:1], false},
		{"nothing", nil, false},

		{"IPv6", query6, true},
		{"only an IPv6 header", query6[:40], true},
		{"IPv6 to a peer", udp6(self6, peer6), false},
		{"IPv6 to the next address", udp6(self6, service6.Next()), false},
		{"IPv6 to the address before", udp6(self6, service6.Prev()), false},
		{"IPv6 from it", udp6(service6, peer6), false},
		{"IPv6 to it as IPv4", udp6(self6, netip.AddrFrom16(service.As16())), false},
		{"IPv4 with the same bytes", ipv4, false},
		{"IPv6 cut off in the address", query6[:39], false},
		{"IPv6 to a similar address", udp6(self6, netip.MustParseAddr("fd7a:115c:a1e0:1::53")), false},
		{"neither IPv4 nor IPv6", slices.Concat([]byte{5 << 4}, query6[1:]), false},
	} {
		if got := toService(slices.Clip(tt.pkt)); got != tt.want {
			t.Errorf("%s: toService = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// tsnet answers DNS queries to its service addresses itself, and asks whatever
// DNS server the admin chose, which QueryDNS would refuse to do here. Send
// takes no such packets.
func TestSendToService(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var connected atomic.Int64
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			connected.Add(1)
			conn.Close()
		}
	}()

	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	peer := c.StartPeer(t, "peer")
	echo := echoUDP(t, peer, peer.Addrs[0])
	c.SetDNS(tailscaletest.DNS{Split: map[string][]string{"corp.example": {"https://" + l.Addr().String() + "/"}}})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	n.wait(t, "the DNS domain", func(st network.Status) bool {
		return st.State == network.Connected && slices.Contains(st.DNSDomains, "corp.example")
	}, nil)
	n.ping(t, peer.Addrs[0])

	own := n.Status().Self.Addrs
	self, self6 := own[0], own[1]
	service, service6 := tsaddr.TailscaleServiceIP(), tsaddr.TailscaleServiceIPv6()
	query := dnsQuery(t, 1, "db.corp.example.", dnsmessage.TypeA)
	for name, pkt := range map[string][]byte{
		"a DNS query":           udpPacket(netip.AddrPortFrom(self, 5555), netip.AddrPortFrom(service, 53), query),
		"TCP":                   tcpPacket(netip.AddrPortFrom(self, 5555), netip.AddrPortFrom(service, 53), packet.TCPSyn),
		"a ping":                echoRequest(self, service, 1),
		"a DNS query over IPv6": udp6Packet(netip.AddrPortFrom(self6, 5555), netip.AddrPortFrom(service6, 53), query),
	} {
		if n.Send(pkt) {
			t.Errorf("Send = true for %s to tsnet itself", name)
		}
	}
	n.ping(t, peer.Addrs[0]) // packets to peers still arrive
	n.echo(t, echo)
	time.Sleep(200 * time.Millisecond)
	if got := connected.Load(); got != 0 {
		t.Errorf("the DNS server got %d connections", got)
	}
	n.mustNotReceive(t, "after Send", func(p *packet.Parsed) bool { return p.Src.Addr() == service || p.Src.Addr() == service6 })
}

// Close while packets go both ways.
func TestCloseUnderTraffic(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	n.start(t)
	peer := c.StartPeer(t, "peer")
	echo := echoUDP(t, peer, peer.Addrs[0])
	self := n.addr4(t)
	pkt := udpPacket(netip.AddrPortFrom(self, 40000), echo, make([]byte, 1000))
	n.echo(t, echo)

	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	for range 4 {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
					n.Send(pkt)
				}
			}
		}()
	}
	count := func() int { return len(n.received.packets()) }
	for before := count(); count() < before+100; {
		time.Sleep(time.Millisecond)
	}

	closed := make(chan struct{})
	go func() {
		n.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close did not return")
	}
	after := count()
	time.Sleep(200 * time.Millisecond)
	if got := count(); got != after {
		t.Errorf("%d packets received after Close", got-after)
	}
}

// A Close that comes while another one waits for the receiver must wait too.
func TestConcurrentClose(t *testing.T) {
	c := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	n := newTestNetwork(t, c, "mac", "")
	inside, proceed := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(proceed) })
	t.Cleanup(release) // before the network's own Close
	var done atomic.Bool
	block := sync.OnceFunc(func() {
		close(inside)
		<-proceed
		done.Store(true)
	})
	n.opts.Receive = func([][]byte, int) { block() }
	n.start(t)
	peer := c.StartPeer(t, "peer")
	request := echoRequest(n.addr4(t), peer.Addrs[0], 1)
	waitFor(t, "the receiver is running", func() bool {
		n.Send(request)
		select {
		case <-inside:
			return true
		default:
			return false
		}
	})

	returned := make(chan string, 2)
	closeIt := func(which string) {
		n.Close()
		if !done.Load() {
			t.Errorf("the %s Close returned while the receiver was running", which)
		}
		returned <- which
	}
	go closeIt("first")
	n.waitState(t, network.Stopped)
	go closeIt("second")
	select {
	case which := <-returned:
		t.Fatalf("the %s Close did not wait", which)
	case <-time.After(300 * time.Millisecond):
	}
	release()
	for range 2 {
		select {
		case <-returned:
		case <-time.After(10 * time.Second):
			t.Fatal("Close did not return")
		}
	}
}
