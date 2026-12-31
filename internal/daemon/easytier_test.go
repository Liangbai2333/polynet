package daemon

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
)

// The tests in this file run the whole daemon with real EasyTier networks and
// a local TUN in memory, like TestForwarding. The networks all have the same
// addresses. Each has one node on the loopback interface, a device like any
// other, which the others are behind.

const (
	etPrefix = "10.144.144.0/24"
	etSecret = "easytier-test-secret-7c2d"

	atSelf = "10.144.144.1/24"
	atNAS  = "10.144.144.2/24"
)

var (
	etSelf  = netip.MustParsePrefix(atSelf).Addr() // this device in every network
	nasAddr = netip.MustParsePrefix(atNAS).Addr()  // the node in every network
)

// etDevice is a device in the EasyTier network called network.
type etDevice struct {
	*easytiertest.Node
	network, name string
}

// startDevice starts a device that has the address at, with the length of the
// network's prefix. url is the URL that it listens at if it is the network's
// node, and otherwise the node's.
func startDevice(t *testing.T, network, hostname, at, url string, subnets ...string) *etDevice {
	t.Helper()
	cfg := easytiertest.Config{
		NetworkName: network, NetworkSecret: etSecret, Hostname: hostname,
		IPv4: netip.MustParsePrefix(at),
	}
	cfg.Echo = fmt.Sprintf("%s/%s/%v", network, hostname, cfg.IPv4.Addr())
	for _, s := range subnets {
		cfg.ProxyCIDRs = append(cfg.ProxyCIDRs, netip.MustParsePrefix(s))
	}
	if cfg.IPv4.Addr() == nasAddr {
		cfg.Listen = url
	} else {
		cfg.Peers = []string{url}
	}
	return &etDevice{easytiertest.Start(t, cfg), network, cfg.Echo}
}

// etConfig is the part of the configuration file for the EasyTier network name
// with the node at url, in which this device has the address at.
func etConfig(name, url, at string) string {
	return fmt.Sprintf(`{"name": %q, "easytier": {"networkName": %q, "networkSecret": %q, "peers": [%q], "ipv4": %q, "hostname": "polynet"}}`,
		name, name, etSecret, url, at)
}

// localTo waits until the peer of the network with the address remote is
// online and can be looked up, and returns its address on this device.
func localTo(t *testing.T, r *running, network string, remote netip.Addr) netip.Addr {
	t.Helper()
	var local netip.Addr
	waitFor(t, r.client(), fmt.Sprintf("%v in %s", remote, network), func(s *pb.Status) bool {
		if !slices.Contains(s.Forwarding.DnsDomains, network) {
			return false
		}
		for _, p := range find(s, network).GetPeers() {
			if p.Online && slices.Equal(p.Addrs, []string{remote.String()}) && len(p.LocalAddrs) == 1 {
				local = netip.MustParseAddr(p.LocalAddrs[0])
				return true
			}
		}
		return false
	})
	return local
}

// localSubnet returns what stands for the subnet on this device.
func localSubnet(t *testing.T, r *running, network, subnet string) netip.Prefix {
	t.Helper()
	local := subnet
	waitFor(t, r.client(), fmt.Sprintf("%s in %s", subnet, network), func(s *pb.Status) bool {
		n := find(s, network)
		for _, m := range n.GetMappings() {
			if m.Remote == subnet {
				local = m.Local
			}
		}
		return slices.ContainsFunc(n.GetPeers(), func(p *pb.Peer) bool { return slices.Contains(p.Routes, subnet) })
	})
	return netip.MustParsePrefix(local)
}

// tcpSegment returns a TCP segment with sequence number seq.
func tcpSegment(src, dst netip.AddrPort, seq, ack uint32, flags packet.TCPFlag, payload string) []byte {
	b := binary.BigEndian.AppendUint16(nil, src.Port())
	b = binary.BigEndian.AppendUint16(b, dst.Port())
	b = binary.BigEndian.AppendUint32(b, seq)
	b = binary.BigEndian.AppendUint32(b, ack)
	b = append(b, 5<<4, byte(flags), 0xff, 0xff, 0, 0, 0, 0)
	return packet.Generate(packet.IP4Header{IPProto: ipproto.TCP, Src: src.Addr(), Dst: dst.Addr()}, append(b, payload...))
}

// checkReaches checks that UDP, TCP and pings to local, an address on this
// device, reach the device d at remote and that its answers come back. port
// and the next one must be new for each call.
func checkReaches(t *testing.T, dev *fakeTUN, out *output, d *etDevice, local, remote netip.Addr, port uint16) {
	t.Helper()
	what := fmt.Sprintf("%s at %v", d.name, local)
	at, from := netip.AddrPortFrom(local, easytiertest.EchoPort), netip.AddrPortFrom(localIP, port)
	want := func(from netip.AddrPort) string {
		return easytiertest.Reply(d.name, netip.AddrPortFrom(remote, easytiertest.EchoPort), netip.AddrPortFrom(etSelf, from.Port()), "hello")
	}
	answer := func(proto ipproto.Proto, from netip.AddrPort) func(*packet.Parsed) bool {
		return func(p *packet.Parsed) bool { return p.IPProto == proto && p.Src == at && p.Dst == from }
	}
	reply := out.exchange(t, dev, "UDP to "+what, udpPacket(from, at, "hello"), answer(ipproto.UDP, from))
	if got := string(reply.Payload()); got != want(from) {
		t.Errorf("UDP to %s: %q, want %q", what, got, want(from))
	}

	from = netip.AddrPortFrom(localIP, port+1)
	syn := out.exchange(t, dev, "TCP to "+what, tcpSegment(from, at, 100, 0, packet.TCPSyn, ""), func(p *packet.Parsed) bool {
		return answer(ipproto.TCP, from)(p) && p.TCPFlags&packet.TCPSynAck == packet.TCPSynAck
	})
	ack := binary.BigEndian.Uint32(syn.Transport()[4:]) + 1
	reply = out.exchange(t, dev, "data over TCP to "+what, tcpSegment(from, at, 101, ack, packet.TCPAck|packet.TCPPsh, "hello"), func(p *packet.Parsed) bool {
		return answer(ipproto.TCP, from)(p) && len(p.Payload()) > 0
	})
	if got := string(reply.Payload()); got != want(from) {
		t.Errorf("TCP to %s: %q, want %q", what, got, want(from))
	}

	pings := d.Pings()
	out.exchange(t, dev, "a ping to "+what, echoRequest(localIP, local, port), func(p *packet.Parsed) bool {
		return p.IPProto == ipproto.ICMPv4 && p.IsEchoResponse() && p.Src.Addr() == local && p.Dst.Addr() == localIP &&
			binary.BigEndian.Uint16(p.Buffer()[26:]) == port // the sequence number
	})
	if d.Pings() == pings {
		t.Errorf("another device than %s answered the ping", what)
	}
}

// rcode returns the DNS server's response code for name.
func (d *fakeTUN) rcode(t *testing.T, name string) dnsmessage.RCode {
	t.Helper()
	return rcode(t, d.dnsServer(), name)
}

func (d *fakeTUN) dnsServer() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.dns.String()
}

// rcode returns the response code of a DNS server for name.
func rcode(t *testing.T, server, name string) dnsmessage.RCode {
	t.Helper()
	query := dnsmessage.Message{
		Header:    dnsmessage.Header{ID: 1, RecursionDesired: true},
		Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(name + "."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
	}
	b, err := query.Pack()
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.Dial("udp", server)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := conn.Write(b); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 1500)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("looking up %s: %v", name, err)
	}
	var m dnsmessage.Message
	if err := m.Unpack(buf[:n]); err != nil {
		t.Fatal(err)
	}
	return m.RCode
}

// TestEasyTier checks two EasyTier networks next to a tailnet. Their nodes have
// the same address, and the later network has two devices with the same
// hostname, and a subnet that is also the LAN.
func TestEasyTier(t *testing.T) {
	t.Parallel()
	const subnet, lan = "10.20.30.0/24", "10.20.40.0/24"
	home := startEchoPeer(t, "home")
	labNAS := startDevice(t, "lab", "nas", atNAS, easytiertest.AnyPort)
	atticNAS := startDevice(t, "attic", "nas", atNAS, easytiertest.AnyPort, subnet, lan)
	atticBox3 := startDevice(t, "attic", "box", "10.144.144.3/24", atticNAS.URL())
	atticBox4 := startDevice(t, "attic", "box", "10.144.144.4/24", atticNAS.URL())

	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(etConfig("lab", labNAS.URL(), atSelf), home.config(), etConfig("attic", atticNAS.URL(), atSelf)))
	dev := newFakeTUN()
	dev.lan = []netip.Prefix{netip.MustParsePrefix(lan)}
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	out := recordOutput(t, dev)
	c := d.client()

	// The devices, by name.
	box3, box4 := netip.MustParseAddr("10.144.144.3"), netip.MustParseAddr("10.144.144.4")
	port := uint16(41000)
	for _, tt := range []struct {
		d      *etDevice
		remote netip.Addr
		name   string
	}{
		{labNAS, nasAddr, "nas.lab"},
		{atticNAS, nasAddr, "nas.attic"},
		{atticBox3, box3, "box-10-144-144-3.attic"},
		{atticBox4, box4, "box-10-144-144-4.attic"},
	} {
		local := localTo(t, d, tt.d.network, tt.remote)
		if real := local == tt.remote; real != (tt.d == labNAS) {
			t.Errorf("%s is at %v on this device, and at %v in its network", tt.name, local, tt.remote)
		}
		if got := dev.lookup(t, tt.name); got != local {
			t.Errorf("%s is %v, want %v", tt.name, got, local)
		}
		checkReaches(t, dev, out, tt.d, local, tt.remote, port)
		port += 10

		// The other way round.
		res, err := c.Resolve(t.Context(), &pb.ResolveRequest{Query: local.String()})
		if err != nil || len(res.Destinations) == 0 {
			t.Fatalf("resolving %v: %v, %v", local, res, err)
		}
		if got := res.Destinations[0]; got.Peer+"."+got.Network != tt.name || got.Address != tt.remote.String() {
			t.Errorf("%v leads to %v, want %s", local, got, tt.name)
		}
	}
	if rcode := dev.rcode(t, "box.attic"); rcode != dnsmessage.RCodeNameError {
		t.Errorf("box.attic: %v, want no such name", rcode)
	}

	// The subnets.
	for _, s := range []string{subnet, lan} {
		local := localSubnet(t, d, "attic", s)
		if same := local.String() == s; same != (s == subnet) {
			t.Errorf("%s is %v on this device", s, local)
		}
		checkReaches(t, dev, out, atticNAS, local.Addr().Next(), netip.MustParsePrefix(s).Addr().Next(), port)
		port += 10
	}
	// The tailnet.
	s := waitFor(t, c, "home connected", func(s *pb.Status) bool { return hasPeer(s, "home", "home-peer") })
	checkEcho(t, dev, out, home, netip.MustParseAddr(find(s, "home").Self.Addrs[0]), home.addr, port)
	dev.waitRoutes(t, subnet, etPrefix, home.addr.String()+"/32")

	// Nobody can connect to this device.
	seen := out.count()
	for _, n := range []*etDevice{labNAS, atticNAS} {
		dropped := find(status(t, c), n.network).Packets.Dropped["inbound"]
		waitFor(t, c, n.network+" to drop what its device starts", func(s *pb.Status) bool {
			if err := n.Knock(t.Context(), netip.AddrPortFrom(etSelf, 22)); err != nil {
				t.Fatal(err)
			}
			return find(s, n.network).Packets.Dropped["inbound"] >= dropped+6
		})
	}
	// Answers still come, so the silence means something.
	checkReaches(t, dev, out, atticNAS, localTo(t, d, "attic", nasAddr), nasAddr, port+10)
	for _, p := range out.packets()[seen:] {
		if p.Dst.Port() < port+10 && !p.IsEchoResponse() {
			t.Errorf("a peer reached this device: %v", p)
		}
	}
	if n := labNAS.unexpected(t) + atticNAS.unexpected(t); n != 0 {
		t.Errorf("this device sent %d packets that nobody asked for", n)
	}

	for _, name := range []string{"lab", "attic"} {
		n := find(status(t, c), name)
		if n.Packets.GetSent() < 4 || n.Packets.GetReceived() < 4 || !slices.Equal(n.Self.Addrs, []string{etSelf.String()}) {
			t.Errorf("%s: this device is %v, traffic %v", name, n.Self, n.Packets)
		}
	}
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
}

// waitRoutes waits until there are these routes besides the fake IP range. The
// status can show an address a moment before the system has the route.
func (d *fakeTUN) waitRoutes(t *testing.T, want ...string) {
	t.Helper()
	var wanted []netip.Prefix
	for _, s := range append(want, "198.19.0.0/18") {
		wanted = append(wanted, netip.MustParsePrefix(s))
	}
	slices.SortFunc(wanted, func(a, b netip.Prefix) int { return a.Addr().Compare(b.Addr()) })
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got := d.currentRoutes()
		if slices.Equal(got, wanted) {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("routes %v, want %v", got, wanted)
			return
		}
	}
}

// unexpected returns how many packets reached the device that it does not
// answer.
func (d *etDevice) unexpected(t *testing.T) (n int) {
	t.Helper()
	for {
		select {
		case _, ok := <-d.Packets():
			if !ok {
				t.Fatalf("%s in %s has stopped", d.name, d.network)
			}
			n++
		default:
			return n
		}
	}
}

// TestEasyTierNodeReturns checks what happens while a network's only node is
// away: its devices and subnets keep their routes, and other networks go on.
// Afterwards everything is as before.
func TestEasyTierNodeReturns(t *testing.T) {
	t.Parallel()
	const subnet = "10.20.30.0/24"
	url := easytiertest.FreeURL(t)
	lab := startDevice(t, "lab", "nas", atNAS, url, subnet)
	// Its prefix is only a part of lab's, so the routes show which one there is.
	attic := startDevice(t, "attic", "nas", "10.144.144.2/25", easytiertest.AnyPort, "10.20.30.0/25")

	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(etConfig("lab", url, atSelf), etConfig("attic", attic.URL(), "10.144.144.1/25")))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	out := recordOutput(t, dev)
	c := d.client()

	inSubnet := netip.MustParseAddr("10.20.30.5")
	checkAll := func(port uint16) (local []netip.Addr) {
		t.Helper()
		labIP, atticIP := localTo(t, d, "lab", nasAddr), localTo(t, d, "attic", nasAddr)
		if labIP != nasAddr || atticIP == nasAddr {
			t.Errorf("the devices are at %v and %v", labIP, atticIP)
		}
		checkReaches(t, dev, out, lab, labIP, nasAddr, port)
		checkReaches(t, dev, out, lab, inSubnet, inSubnet, port+10)
		checkReaches(t, dev, out, attic, atticIP, nasAddr, port+20)
		return []netip.Addr{labIP, atticIP, dev.lookup(t, "nas.lab"), dev.lookup(t, "nas.attic")}
	}
	before := checkAll(41000)
	dev.waitRoutes(t, subnet, etPrefix)

	lab.Close()
	waitFor(t, c, "lab to notice", func(s *pb.Status) bool {
		n := find(s, "lab")
		return n.State != pb.NetworkState_NETWORK_STATE_CONNECTED && len(n.Peers) == 1 && !n.Peers[0].Online
	})
	dev.signal(t)
	// Names stay for a while.
	if rcode := dev.rcode(t, "nas.lab"); rcode != dnsmessage.RCodeSuccess {
		t.Errorf("nas.lab just after its node left: %v", rcode)
	} else if got := dev.lookup(t, "nas.lab"); got != before[2] {
		t.Errorf("nas.lab is %v just after its node left, was %v", got, before[2])
	}
	s := status(t, c)
	noRoute, reached := s.Forwarding.Dropped["no_route"], out.count()
	for i, a := range []netip.Addr{nasAddr, inSubnet} {
		if err := dev.Inject(t.Context(), udpPacket(netip.AddrPortFrom(localIP, 42000+uint16(i)), netip.AddrPortFrom(a, easytiertest.EchoPort), "hello")); err != nil {
			t.Fatal(err)
		}
	}
	checkReaches(t, dev, out, attic, before[1], nasAddr, 42010)
	dev.waitRoutes(t, subnet, etPrefix)
	s = status(t, c)
	if n := s.Forwarding.Dropped["no_route"]; n != noRoute {
		t.Errorf("%d packets to the devices had no route", n-noRoute)
	}
	if n := find(s, "attic"); n.State != pb.NetworkState_NETWORK_STATE_CONNECTED {
		t.Errorf("attic: %v", n)
	}
	for _, p := range out.packets()[reached:] {
		if p.Dst.Port() == 42000 || p.Dst.Port() == 42001 {
			t.Errorf("someone answered for lab: %v", p)
		}
	}

	lab = startDevice(t, "lab", "nas", atNAS, url, subnet)
	if after := checkAll(43000); !slices.Equal(after, before) {
		t.Errorf("the addresses are now %v, were %v", after, before)
	}
	dev.waitRoutes(t, subnet, etPrefix)
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
}

// TestTailnetBecomesEasyTier changes a tailnet in the file to an EasyTier
// network with the same name.
func TestTailnetBecomesEasyTier(t *testing.T) {
	t.Parallel()
	old := startEchoPeer(t, "lab")
	node := startDevice(t, "lab", "nas", atNAS, easytiertest.AnyPort)
	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(old.config()))
	dev := newFakeTUN()
	d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
	out := recordOutput(t, dev)
	c := d.client()
	s := waitFor(t, c, "the tailnet connected", func(s *pb.Status) bool {
		return hasPeer(s, "lab", "lab-peer") && slices.Equal(s.Forwarding.DnsDomains, []string{"lab", "lab.test"})
	})
	dev.checkNames(t, out, s, old, old.addr, 41000, "lab-peer.lab", "lab-peer.lab.test")

	writeConfig(t, paths.Config, configOf(etConfig("lab", node.URL(), atSelf)))
	if _, err := c.Reload(t.Context(), &pb.ReloadRequest{}); err != nil {
		t.Fatal(err)
	}
	checkReaches(t, dev, out, node, localTo(t, d, "lab", nasAddr), nasAddr, 42000)
	if got := dev.lookup(t, "nas.lab"); got != nasAddr {
		t.Errorf("nas.lab is %v, want %v", got, nasAddr)
	}
	if rcode := dev.rcode(t, "lab-peer.lab"); rcode != dnsmessage.RCodeNameError {
		t.Errorf("lab-peer.lab: %v, want no such name", rcode)
	}
	s = status(t, c)
	if got := s.Forwarding.DnsDomains; !slices.Equal(got, []string{"lab"}) {
		t.Errorf("the system asks about %q", got)
	}
	dev.waitRoutes(t, etPrefix)
	noRoute, before := s.Forwarding.Dropped["no_route"], old.count()
	if err := dev.Inject(t.Context(), udpPacket(netip.AddrPortFrom(localIP, 43000), old.echo, "hello")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, c, "a packet to the old network dropped", func(s *pb.Status) bool { return s.Forwarding.Dropped["no_route"] == noRoute+1 })
	if n := old.count(); n != before {
		t.Errorf("the old network got %d packets", n-before)
	}
	if err := d.stop(); err != nil {
		t.Fatal(err)
	}
}

// TestEasyTierAfterRestart checks that devices with the same address in three
// networks keep their addresses on this device when the daemon restarts,
// whichever network connects first.
func TestEasyTierAfterRestart(t *testing.T) {
	t.Parallel()
	all := []string{"lab", "attic", "shed"}
	urls := make(map[string]string)
	nodes := make(map[string]*etDevice)
	var configs []string
	for _, name := range all {
		urls[name] = easytiertest.FreeURL(t)
		nodes[name] = startDevice(t, name, "nas", atNAS, urls[name])
		configs = append(configs, etConfig(name, urls[name], atSelf))
	}
	paths := testPaths(t)
	writeFirstConfig(t, paths, configOf(configs...))
	want := make(map[string]netip.Addr)
	// run starts the daemon. The nodes of all networks but the first ones are
	// away until those are connected.
	run := func(first ...string) {
		t.Helper()
		var late []string
		for _, name := range all {
			if !slices.Contains(first, name) {
				late = append(late, name)
				nodes[name].Close()
			}
		}
		dev := newFakeTUN()
		d := start(t, paths, Options{root: asRoot, OpenTUN: dev.open, noSTUN: true})
		out := recordOutput(t, dev)
		port := uint16(41000)
		check := func(names []string) {
			t.Helper()
			for _, name := range names {
				local := localTo(t, d, name, nasAddr)
				if want[name] == (netip.Addr{}) {
					want[name] = local
				}
				if local != want[name] {
					t.Errorf("%v first: %s's device is at %v, was at %v", first, name, local, want[name])
				}
				if got := dev.lookup(t, "nas."+name); got != local {
					t.Errorf("%v first: nas.%s is %v, want %v", first, name, got, local)
				}
				checkReaches(t, dev, out, nodes[name], local, nasAddr, port)
				port += 10
			}
		}
		check(first)
		for _, name := range late {
			nodes[name] = startDevice(t, name, "nas", atNAS, urls[name])
		}
		check(late)
		if err := d.stop(); err != nil {
			t.Fatal(err)
		}
	}
	run(all...)
	run("shed")
	run("attic")
	if want["lab"] != nasAddr || want["attic"] == nasAddr || want["shed"] == nasAddr || want["attic"] == want["shed"] {
		t.Errorf("the devices are at %v", want)
	}
}
