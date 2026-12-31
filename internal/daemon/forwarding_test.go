package daemon

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// TestForwarding runs the whole daemon with two real tailnets and a local
// TUN in memory, and plays this device's programs: it puts packets into the
// TUN and reads what comes out. Each tailnet has a peer, and both peers have
// the same address.
func TestForwarding(t *testing.T) {
	home := startEchoPeer(t, "home")
	corp := startEchoPeer(t, "corp")
	peer := home.addr
	if corp.addr != peer {
		// The control server numbers nodes from 1 in each tailnet.
		t.Fatalf("the peers have different addresses, %v and %v", peer, corp.addr)
	}

	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(home.config(), corp.config()))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open})
	c := d.client()
	out := recordOutput(t, dev)
	s := waitFor(t, c, "both tailnets connected and mapped", func(s *pb.Status) bool {
		return hasPeer(s, "home", "home-peer") && hasPeer(s, "corp", "corp-peer") && len(find(s, "corp").Mappings) != 0
	})
	self := func(network string) netip.Addr { return netip.MustParseAddr(find(s, network).Self.Addrs[0]) }

	// The peer in the first network gets the address.
	corpIP := mappedPeer(t, s, peer, "corp")
	checkEcho(t, dev, out, home, self("home"), peer, 40001)
	if n := corp.count(); n != 0 {
		t.Errorf("corp's peer got %d packets", n)
	}
	out.exchange(t, dev, "a ping", echoRequest(localIP, peer, 1), func(p *packet.Parsed) bool {
		return p.IPProto == ipproto.ICMPv4 && p.IsEchoResponse() && p.Src.Addr() == peer && p.Dst.Addr() == localIP
	})
	s = status(t, c)
	if f := s.Forwarding; !f.Enabled || f.Interface != "utun-test" || f.Address != "198.19.0.1" {
		t.Errorf("forwarding %v", f)
	}
	if tr := find(s, "home").Packets; tr.GetSent() < 2 || tr.GetReceived() < 2 {
		t.Errorf("home's traffic %v", tr)
	}
	if tr := find(s, "corp").Packets; tr == nil || tr.Sent != 0 || tr.Received != 0 {
		t.Errorf("corp's traffic %v", tr)
	}

	checkEcho(t, dev, out, corp, self("corp"), corpIP, 40004)

	// Swap the networks in the file. The other peer gets the address.
	writeConfig(t, paths.Config, configOf(corp.config(), home.config()))
	if _, err := c.Reload(context.Background(), &pb.ReloadRequest{}); err != nil {
		t.Fatal(err)
	}
	s = waitFor(t, c, "home to get a fake IP", func(s *pb.Status) bool {
		return len(find(s, "home").Mappings) != 0
	})
	homeIP := mappedPeer(t, s, peer, "home")
	before := home.count()
	checkEcho(t, dev, out, corp, self("corp"), peer, 40002)
	if n := home.count(); n != before {
		t.Errorf("home's peer got %d packets after the swap", n-before)
	}

	checkEcho(t, dev, out, home, self("home"), homeIP, 40005)

	// Peers cannot connect to this device, whichever tailnet has the
	// address. A program answers nothing here, so what matters is that
	// nothing comes out of the TUN.
	seen := out.count()
	for _, p := range []*echoPeer{home, corp} {
		p.tryConnect(t, self(p.network))
	}
	// Packets still pass, so the silence means something.
	checkEcho(t, dev, out, corp, self("corp"), peer, 40003)
	for _, p := range out.packets()[seen:] {
		if p.IPProto != ipproto.UDP || p.Src != corp.echo || p.Dst.Port() < 40001 || p.Dst.Port() > 40003 {
			t.Errorf("a peer reached this device: %v", p)
		}
	}

	routes := dev.currentRoutes()
	if want := []netip.Prefix{netip.PrefixFrom(peer, 32), netip.MustParsePrefix("198.19.0.0/18")}; !slices.Equal(routes, want) {
		t.Errorf("routes %v, want %v", routes, want)
	}
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
	if !dev.isClosed() {
		t.Error("the TUN is still open")
	}
}

// localIP is this device's address on the TUN with the default fakeipRange.
var localIP = netip.MustParseAddr("198.19.0.1")

// echoPeer is a peer in a tailnet of its own, called <network>-peer. It
// answers UDP on port 7 with "<network>: " and what it got. The tailnet's
// MagicDNS suffix is <network>.test.
type echoPeer struct {
	*tailscaletest.Peer
	control *tailscaletest.Control
	network string
	addr    netip.Addr
	echo    netip.AddrPort

	mu   sync.Mutex
	from []netip.AddrPort // where packets came from
}

func startEchoPeer(t *testing.T, network string) *echoPeer {
	t.Helper()
	return startEchoPeerWith(t, network, tailscaletest.LoginAuto)
}

// startEchoPeerWith is startEchoPeer for a tailnet with another way to log in.
func startEchoPeerWith(t *testing.T, network string, login tailscaletest.LoginMode) *echoPeer {
	t.Helper()
	c := tailscaletest.Start(t, tailscaletest.Options{Login: login, MagicDNSSuffix: network + ".test"})
	p := &echoPeer{Peer: c.StartPeer(t, network+"-peer"), control: c, network: network}
	p.addr = p.Addrs[0]
	p.echo = netip.AddrPortFrom(p.addr, 7)
	p.serveUDP(t, p.echo, p.answer)
	return p
}

func (p *echoPeer) answer(from netip.AddrPort, payload []byte) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.from = append(p.from, from)
	return fmt.Appendf(nil, "%s: %s", p.network, payload)
}

// serveUDP answers packets to at, which is an address of p or in a subnet
// that it advertises.
func (p *echoPeer) serveUDP(t *testing.T, at netip.AddrPort, answer func(from netip.AddrPort, payload []byte) []byte) {
	t.Helper()
	l, err := p.Server.Listen("udp", at.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			conn, err := l.Accept() // one for each source
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				from := netip.MustParseAddrPort(conn.RemoteAddr().String())
				buf := make([]byte, 2000)
				for {
					n, err := conn.Read(buf)
					if err != nil {
						return
					}
					conn.Write(answer(from, buf[:n]))
				}
			}()
		}
	}()
}

// config is the network's part of the configuration file.
func (p *echoPeer) config() string { return networkConfig(p.network, p.control.URL) }

func networkConfig(name, controlURL string) string {
	return fmt.Sprintf(`{"name": %q, "tailscale": {"controlUrl": %q, "hostname": "polynet"}}`, name, controlURL)
}

func configOf(networks ...string) string {
	return `{"networks": [` + strings.Join(networks, ", ") + `]}`
}

func (p *echoPeer) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.from)
}

// lastFrom returns where the last packet came from.
func (p *echoPeer) lastFrom() netip.AddrPort {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.from[len(p.from)-1]
}

// tryConnect tries to open TCP and UDP connections to the device at addr.
func (p *echoPeer) tryConnect(t *testing.T, addr netip.Addr) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if conn, err := p.Server.Dial(ctx, "tcp", netip.AddrPortFrom(addr, 22).String()); err == nil {
		conn.Close()
		t.Errorf("%s: a TCP connection to this device succeeded", p.network)
	}
	conn, err := p.Server.Dial(context.Background(), "udp", netip.AddrPortFrom(addr, 53).String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for range 5 {
		if _, err := conn.Write([]byte("let me in")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func mappedPeer(t *testing.T, s *pb.Status, remote netip.Addr, name string) netip.Addr {
	t.Helper()
	if ps := s.Forwarding.Problems; len(ps) != 0 {
		t.Fatalf("forwarding problems %v", ps)
	}
	n := find(s, name)
	if len(n.Mappings) != 1 || n.Mappings[0].Remote != remote.String()+"/32" || n.Mappings[0].Local == "" {
		t.Fatalf("%s mappings %v", name, n.Mappings)
	}
	ip := netip.MustParsePrefix(n.Mappings[0].Local).Addr()
	if len(n.Peers) != 1 || !slices.Equal(n.Peers[0].LocalAddrs, []string{ip.String()}) {
		t.Fatalf("%s peer does not have the mapped address %s", name, ip)
	}
	return ip
}

// checkEcho checks both endpoints of a UDP exchange using the peer's
// local representation, which can differ from its address in the tailnet.
func checkEcho(t *testing.T, dev *fakeTUN, out *output, p *echoPeer, self, local netip.Addr, port uint16) {
	t.Helper()
	src := netip.AddrPortFrom(localIP, port)
	dst := netip.AddrPortFrom(local, p.echo.Port())
	reply := out.exchange(t, dev, "UDP to "+p.network, udpPacket(src, dst, "hello"), func(p *packet.Parsed) bool {
		return p.IPProto == ipproto.UDP && p.Dst.Port() == port
	})
	if want := p.network + ": hello"; reply.Src != dst || reply.Dst != src || string(reply.Payload()) != want {
		t.Errorf("reply %v with %q, want %q from %v to %v", reply, reply.Payload(), want, dst, src)
	}
	if from := p.lastFrom(); from != netip.AddrPortFrom(self, port) {
		t.Errorf("%s's peer got a packet from %v, want %v", p.network, from, netip.AddrPortFrom(self, port))
	}
}

func udpPacket(src, dst netip.AddrPort, payload string) []byte {
	return packet.Generate(packet.UDP4Header{
		IP4Header: packet.IP4Header{IPProto: ipproto.UDP, Src: src.Addr(), Dst: dst.Addr()},
		SrcPort:   src.Port(), DstPort: dst.Port(),
	}, []byte(payload))
}

func echoRequest(src, dst netip.Addr, seq uint16) []byte {
	payload := []byte("id##polynet")
	binary.BigEndian.PutUint16(payload[2:], seq)
	return packet.Generate(packet.ICMP4Header{
		IP4Header: packet.IP4Header{IPProto: ipproto.ICMPv4, Src: src, Dst: dst},
		Type:      packet.ICMP4EchoRequest,
	}, payload)
}

// output collects what is written to the TUN: what this device's programs
// would get. Someone must always read it, or the tailnets stop.
type output struct {
	mu   sync.Mutex
	pkts [][]byte
}

func recordOutput(t *testing.T, dev *fakeTUN) *output {
	return deliverOutput(t, dev, func([]byte) {})
}

// deliverOutput is like recordOutput, and calls deliver with every packet.
func deliverOutput(t *testing.T, dev *fakeTUN, deliver func(pkt []byte)) *output {
	o := new(output)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			pkt, err := dev.Receive(context.Background())
			if err != nil {
				return
			}
			o.mu.Lock()
			o.pkts = append(o.pkts, bytes.Clone(pkt))
			o.mu.Unlock()
			deliver(pkt)
		}
	}()
	t.Cleanup(func() {
		dev.Device.Close()
		<-done
	})
	return o
}

func (o *output) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.pkts)
}

func (o *output) packets() []*packet.Parsed {
	o.mu.Lock()
	defer o.mu.Unlock()
	var ps []*packet.Parsed
	for _, b := range o.pkts {
		p := new(packet.Parsed)
		p.Decode(b)
		ps = append(ps, p)
	}
	return ps
}

// exchange sends pkt until a packet that satisfies match comes out, and
// returns it. It sends again every second, because the first packets can get
// lost while the peers find each other.
func (o *output) exchange(t *testing.T, dev *fakeTUN, what string, pkt []byte, match func(*packet.Parsed) bool) *packet.Parsed {
	t.Helper()
	for range 30 {
		if err := dev.Inject(t.Context(), pkt); err != nil {
			t.Fatal(err)
		}
		for range 100 {
			ps := o.packets()
			if i := slices.IndexFunc(ps, match); i >= 0 {
				return ps[i]
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	t.Fatalf("no answer to %s", what)
	return nil
}
