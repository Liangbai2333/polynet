package daemon

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

func (d *fakeTUN) LAN() ([]netip.Prefix, error) { return d.lan, nil }

func (d *fakeTUN) Changed() <-chan struct{} { return d.changed }

func (d *fakeTUN) Slept() bool { return false }

func (d *fakeTUN) PhysicalInterface() int { return 0 }

func (d *fakeTUN) DefaultRoute() (bool, error) { return true, nil }

func (d *fakeTUN) SyncDNS(domains []string) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.domains = domains
	d.syncs++
	return nil, nil
}

func (d *fakeTUN) FlushDNS() error { return nil }

// signal tells the daemon that the system changed, and waits until it has
// checked everything. Then it has also dealt with whatever its status showed
// before.
func (d *fakeTUN) signal(t *testing.T) {
	t.Helper()
	// Without a signal, only the regular checks and other domains cause a
	// call of SyncDNS. It is almost the last step.
	calls := func() int {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.syncs
	}
	before := calls()
	d.changed <- struct{}{}
	for deadline := time.Now().Add(5 * time.Second); calls() == before; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the daemon did not check anything after a signal")
		}
	}
}

// ListenDNS listens at a free port instead of the usual one.
func (d *fakeTUN) ListenDNS() (net.PacketConn, net.Listener, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, nil, err
	}
	pc, err := net.ListenPacket("udp", l.Addr().String())
	if err != nil {
		l.Close()
		return nil, nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.dns = netip.MustParseAddrPort(l.Addr().String())
	return pc, l, nil
}

// lookup returns the IPv4 address of name for this device's programs. It
// checks that the system would ask Polynet, and that the answers over UDP and
// TCP are the same. It tries for up to 30 seconds, because the first packets
// to a peer can get lost.
func (d *fakeTUN) lookup(t *testing.T, name string) netip.Addr {
	t.Helper()
	d.mu.Lock()
	domains, server := d.domains, d.dns
	d.mu.Unlock()
	if !slices.ContainsFunc(domains, func(domain string) bool { return strings.HasSuffix(name, "."+domain) }) {
		t.Fatalf("the system does not ask Polynet about %s, only about %q", name, domains)
	}
	var addrs []netip.Addr
	for _, network := range []string{"udp", "tcp"} {
		r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, network, server.String())
		}}
		var got []netip.Addr
		var err error
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if got, err = r.LookupNetIP(t.Context(), "ip4", name+"."); err == nil {
				break
			}
		}
		if err != nil || len(got) != 1 {
			t.Fatalf("looking up %s over %s: %v, %v; want one address", name, network, got, err)
		}
		addrs = append(addrs, got[0].Unmap())
	}
	if addrs[0] != addrs[1] {
		t.Errorf("%s is %v over UDP and %v over TCP", name, addrs[0], addrs[1])
	}
	return addrs[0]
}

// checkNames checks that each name has the address, and that a packet to it
// reaches p.
func (d *fakeTUN) checkNames(t *testing.T, out *output, s *pb.Status, p *echoPeer, addr netip.Addr, port uint16, names ...string) {
	t.Helper()
	self := netip.MustParseAddr(find(s, p.network).Self.Addrs[0])
	for _, name := range names {
		got := d.lookup(t, name)
		if got != addr {
			t.Errorf("%s is %v, want %v", name, got, addr)
		}
		checkEcho(t, d, out, p, self, got, port)
		port++
	}
}

// TestForwardingByName checks that the devices of two tailnets are reached by
// name although they have the same address, and that after a restart each
// name still has the address it had, even while the other tailnet is away.
func TestForwardingByName(t *testing.T) {
	home := startEchoPeer(t, "home")
	corp := startEchoPeer(t, "corp")
	if home.addr != corp.addr {
		t.Fatalf("the peers have different addresses, %v and %v", home.addr, corp.addr)
	}
	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(home.config(), corp.config()))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open})
	out := recordOutput(t, dev)
	domains := []string{"corp", "corp.test", "home", "home.test"}
	s := waitFor(t, d.client(), "both tailnets connected and mapped", func(s *pb.Status) bool {
		return hasPeer(s, "home", "home-peer") && hasPeer(s, "corp", "corp-peer") &&
			len(find(s, "corp").Mappings) != 0 && slices.Equal(s.Forwarding.DnsDomains, domains)
	})
	if got := s.Forwarding.DnsServer; got != dev.dnsServer() {
		t.Errorf("the DNS server in the status is %q, want %q", got, dev.dnsServer())
	}
	corpIP := mappedPeer(t, s, corp.addr, "corp")
	dev.checkNames(t, out, s, home, home.addr, 41001, "home-peer.home", "home-peer.home.test")
	dev.checkNames(t, out, s, corp, corpIP, 41011, "corp-peer.corp", "corp-peer.corp.test")
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}

	// home's control server cannot be reached.
	writeConfig(t, paths.Config, configOf(networkConfig("home", "http://127.0.0.1:1"), corp.config()))
	dev = newFakeTUN()
	d = start(t, paths, Options{root: asRoot, OpenTUN: dev.open})
	out = recordOutput(t, dev)
	s = waitFor(t, d.client(), "corp after a restart", func(s *pb.Status) bool {
		return hasPeer(s, "corp", "corp-peer") && len(find(s, "corp").Peers[0].LocalAddrs) != 0
	})
	dev.checkNames(t, out, s, corp, corpIP, 41021, "corp-peer.corp")
}

// TestSameSubnet checks two tailnets that advertise the same subnet, each
// with a DNS server of its own in it, for a domain of its own.
func TestSameSubnet(t *testing.T) {
	subnet := netip.MustParsePrefix("192.0.2.0/24")
	server, web := netip.MustParseAddr("192.0.2.53"), netip.MustParseAddr("192.0.2.80")
	peers := []*echoPeer{startEchoPeer(t, "home"), startEchoPeer(t, "corp")}
	for _, p := range peers {
		p.AdvertiseRoutes(t, subnet)
		p.serveUDP(t, netip.AddrPortFrom(web, 7), p.answer)
		p.serveUDP(t, netip.AddrPortFrom(server, 53), func(_ netip.AddrPort, query []byte) []byte {
			return answerDNS(query, "www."+p.network+".example.", web)
		})
		p.control.SetDNS(tailscaletest.DNS{MagicDNS: true, Split: map[string][]string{p.network + ".example": {server.String()}}})
	}
	home, corp := peers[0], peers[1]

	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(home.config(), corp.config()))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open})
	out := recordOutput(t, dev)
	domains := []string{"corp", "corp.example", "corp.test", "home", "home.example", "home.test"}
	routed := func(s *pb.Status, network string) bool {
		n := find(s, network)
		return len(n.Peers) == 1 && slices.Equal(n.Peers[0].Routes, []string{subnet.String()})
	}
	s := waitFor(t, d.client(), "both tailnets connected and mapped", func(s *pb.Status) bool {
		return routed(s, "home") && routed(s, "corp") && len(find(s, "corp").Mappings) == 2 && slices.Equal(s.Forwarding.DnsDomains, domains)
	})
	var fake netip.Prefix
	for _, m := range find(s, "corp").Mappings {
		if m.Remote == subnet.String() {
			fake = netip.MustParsePrefix(m.Local)
		}
	}
	if !fake.IsValid() || fake == subnet {
		t.Fatalf("corp's mappings: %v", find(s, "corp").Mappings)
	}
	a := fake.Addr().As4()
	a[3] = web.As4()[3]
	dev.checkNames(t, out, s, home, web, 42001, "www.home.example")
	dev.checkNames(t, out, s, corp, netip.AddrFrom4(a), 42011, "www.corp.example")
}

// answerDNS answers a query for the IPv4 address of name with addr, and
// others with an error.
func answerDNS(query []byte, name string, addr netip.Addr) []byte {
	var m dnsmessage.Message
	if err := m.Unpack(query); err != nil || len(m.Questions) != 1 {
		return nil
	}
	m.Response, m.Additionals = true, nil
	if q := m.Questions[0]; q.Name.String() != name {
		m.RCode = dnsmessage.RCodeNameError
	} else if q.Type == dnsmessage.TypeA {
		m.Answers = []dnsmessage.Resource{{
			Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 60},
			Body:   &dnsmessage.AResource{A: addr.As4()},
		}}
	}
	b, err := m.Pack()
	if err != nil {
		return nil
	}
	return b
}
