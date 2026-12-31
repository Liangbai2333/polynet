//go:build systest

package daemon_test

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/daemon"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

const etSecret = "system-test-secret-41c8"

// etNetwork is an EasyTier network in TestSystemEasyTier. This device has the
// first address in it, and the network's node, called nas, the second.
type etNetwork struct {
	name   string
	prefix netip.Prefix
	url    string // the node's, in the configuration
	listen string // where the node really listens, if not there
	proxy  []netip.Prefix
	node   *easytiertest.Node // nil while it is away
}

func (n *etNetwork) addr(host byte) netip.Addr {
	a := n.prefix.Addr().As4()
	a[3] = host
	return netip.AddrFrom4(a)
}

func (n *etNetwork) self() netip.Addr { return n.addr(1) }

func (n *etNetwork) config() string {
	return fmt.Sprintf(`{"name": %q, "easytier": {"networkName": %q, "networkSecret": %q, "peers": [%q], "ipv4": "%v/%d", "hostname": "polynet"}}`,
		n.name, n.name, etSecret, n.url, n.self(), n.prefix.Bits())
}

// echoName is what a device in the network calls itself in its answers.
func (n *etNetwork) echoName(host byte) string { return fmt.Sprintf("%s/%d", n.name, host) }

func (n *etNetwork) device(host byte, hostname string) easytiertest.Config {
	return easytiertest.Config{
		NetworkName: n.name, NetworkSecret: etSecret, Hostname: hostname, Echo: n.echoName(host),
		IPv4: netip.PrefixFrom(n.addr(host), n.prefix.Bits()),
	}
}

func (n *etNetwork) start(t *testing.T) {
	t.Helper()
	cfg := n.device(2, "nas")
	cfg.ProxyCIDRs, cfg.Listen = n.proxy, n.url
	if n.listen != "" {
		cfg.Listen = n.listen
	}
	n.node = easytiertest.Start(t, cfg)
}

// join starts another device, behind the node.
func (n *etNetwork) join(t *testing.T, host byte, hostname string) *easytiertest.Node {
	t.Helper()
	cfg := n.device(host, hostname)
	cfg.Peers = []string{n.node.URL()}
	return easytiertest.Start(t, cfg)
}

// ask sends a word to the echo port of host, a name or an address, over
// network, "udp4" or "tcp4", and returns the answer and where the question
// came from.
func ask(network, host string) (answer string, from netip.AddrPort, err error) {
	for range 10 { // the first packets to a peer can get lost
		var conn net.Conn
		if conn, err = net.DialTimeout(network, fmt.Sprintf("%s:%d", host, easytiertest.EchoPort), 3*time.Second); err != nil {
			continue
		}
		from = netip.MustParseAddrPort(conn.LocalAddr().String())
		conn.SetDeadline(time.Now().Add(time.Second))
		if _, err = conn.Write([]byte("hello")); err == nil {
			buf := make([]byte, 1000)
			var n int
			if n, err = conn.Read(buf); err == nil {
				conn.Close()
				return string(buf[:n]), from, nil
			}
		}
		conn.Close()
	}
	return "", from, err
}

// checkDevice checks that programs on this device reach the device of n that
// has the address remote, or a subnet with it, over UDP, TCP and with ping.
// host is a name or an address for it, which stands for local here.
func checkDevice(t *testing.T, n *etNetwork, host string, device *easytiertest.Node, echoName string, remote, local netip.Addr) {
	t.Helper()
	if _, err := netip.ParseAddr(host); err != nil {
		if got, err := lookup(t, host); err != nil || got != local {
			t.Errorf("%s is at %v, %v; want %v", host, got, err, local)
			return
		}
	}
	for _, network := range []string{"udp4", "tcp4"} {
		got, from, err := ask(network, host)
		want := easytiertest.Reply(echoName, netip.AddrPortFrom(remote, easytiertest.EchoPort), netip.AddrPortFrom(n.self(), from.Port()), "hello")
		if err != nil || got != want {
			t.Errorf("%s over %s: %q, %v; want %q", host, network, got, err, want)
		}
	}
	pings := device.Pings()
	if out := ping(t, host); !strings.Contains(out, "from "+local.String()+":") {
		t.Errorf("ping %s, want an answer from %v:\n%s", host, local, out)
	}
	if device.Pings() == pings {
		t.Errorf("another device than %s answered the ping to %s", echoName, host)
	}
}

// localAddr returns the address on this device of the peer of n with the
// address remote, or false if the peer is not online.
func (n *etNetwork) localAddr(s *pb.Status, remote netip.Addr) (netip.Addr, bool) {
	p := n.peer(s, remote)
	if p == nil || !p.Online || len(p.LocalAddrs) != 1 {
		return netip.Addr{}, false
	}
	return netip.MustParseAddr(p.LocalAddrs[0]), true
}

func (n *etNetwork) peer(s *pb.Status, remote netip.Addr) *pb.Peer {
	for _, p := range n.status(s).GetPeers() {
		if slices.Contains(p.Addrs, remote.String()) {
			return p
		}
	}
	return nil
}

func (n *etNetwork) status(s *pb.Status) *pb.NetworkStatus {
	for _, ns := range s.Networks {
		if ns.Name == n.name {
			return ns
		}
	}
	return nil
}

// status returns the daemon's status.
func (d *systemDaemon) status(t *testing.T) *pb.Status {
	t.Helper()
	return daemon.WaitFor(t, d.client, "the status", func(*pb.Status) bool { return true })
}

// capture is a running tcpdump.
type capture struct {
	iface, filter string
	cmd           *exec.Cmd

	mu      sync.Mutex
	packets []string
}

// startCapture records the packets at iface that match filter, until the test
// ends.
func startCapture(t *testing.T, iface, filter string) *capture {
	t.Helper()
	c := &capture{iface: iface, filter: filter}
	c.cmd = exec.Command("/usr/sbin/tcpdump", "-i", iface, "-n", "-l", "--immediate-mode", filter)
	stdout, err := c.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := c.cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var read sync.WaitGroup
	t.Cleanup(func() {
		c.cmd.Process.Kill()
		read.Wait()
		c.cmd.Wait()
	})
	started := make(chan string, 1)
	read.Go(func() {
		var text strings.Builder
		for r := bufio.NewScanner(stderr); r.Scan(); {
			text.WriteString(r.Text() + "\n")
			if strings.HasPrefix(r.Text(), "listening on "+iface) {
				started <- ""
			}
		}
		select {
		case started <- text.String():
		default:
		}
	})
	read.Go(func() {
		for r := bufio.NewScanner(stdout); r.Scan(); {
			c.mu.Lock()
			c.packets = append(c.packets, r.Text())
			c.mu.Unlock()
		}
	})
	select {
	case problem := <-started:
		if problem != "" {
			t.Fatalf("tcpdump -i %s %s: %s", iface, filter, problem)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("tcpdump -i %s does not start", iface)
	}
	return c
}

func (c *capture) seen() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.packets)
}

// wait waits until there are more than n packets.
func (c *capture) wait(t *testing.T, n int) {
	t.Helper()
	for began := time.Now(); len(c.seen()) <= n; time.Sleep(20 * time.Millisecond) {
		if time.Since(began) > 3*time.Second {
			t.Errorf("%s: no packets for %q", c.iface, c.filter)
			return
		}
	}
}

// divert makes this device's packets for these addresses, which are no
// interface's, leave through iface and then come back to the same port at
// 127.0.0.1: like devices on the other side of the router, that are reached
// only through iface. The addresses are like tcp://10.0.0.1:2000. It lasts
// until the test ends.
func divert(t *testing.T, iface string, urls ...string) {
	t.Helper()
	// Rules for redirections must come first. This anchor is one that the
	// system's own rules include.
	const anchor = "com.apple/polynet-systest"
	var in, out bytes.Buffer
	for _, u := range urls {
		scheme, at, _ := strings.Cut(u, "://")
		a := netip.MustParseAddrPort(at)
		fmt.Fprintf(&in, "rdr pass on lo0 inet proto %s from any to %v port %d -> 127.0.0.1 port %d\n", scheme, a.Addr(), a.Port(), a.Port())
		fmt.Fprintf(&out, "pass out quick on %s route-to (lo0 127.0.0.1) inet proto %s from any to %v port %d keep state\n", iface, scheme, a.Addr(), a.Port())
	}
	pfctl := func(stdin io.Reader, args ...string) string {
		cmd := exec.Command("/sbin/pfctl", args...)
		cmd.Stdin = stdin
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Errorf("pfctl %q: %v\n%s", args, err, out)
		}
		return string(out)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("diverted:\n%s%s", pfctl(nil, "-a", anchor, "-v", "-s", "nat"), pfctl(nil, "-a", anchor, "-v", "-s", "rules"))
			t.Logf("states:\n%s", pfctl(nil, "-s", "states"))
		}
		pfctl(nil, "-a", anchor, "-F", "all")
	})
	pfctl(io.MultiReader(&in, &out), "-a", anchor, "-f", "-")
	token := regexp.MustCompile(`Token : (\d+)`).FindStringSubmatch(pfctl(nil, "-E"))
	if token == nil {
		t.Fatal("pfctl -E gave no token")
	}
	t.Cleanup(func() { pfctl(nil, "-X", token[1]) })
}

// TestSystemEasyTierVPN starts the daemon while a VPN for all traffic has the
// default route. It must reach the nodes past the VPN.
func TestSystemEasyTierVPN(t *testing.T) {
	requireSystem(t)
	lan := findLAN(t)
	node := netip.MustParseAddr("192.0.2.50") // like one on the internet
	var nets []*etNetwork
	var urls, configs []string
	for i, scheme := range []string{"udp", "tcp"} {
		listen := strings.Replace(easytiertest.FreeURL(t), "tcp", scheme, 1)
		n := &etNetwork{
			name:   scheme + "net",
			prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 145, byte(i), 0}), 24),
			listen: listen,
			url:    fmt.Sprintf("%s://%v:%s", scheme, node, listen[strings.LastIndex(listen, ":")+1:]),
		}
		n.start(t)
		nets, urls, configs = append(nets, n), append(urls, n.url), append(configs, n.config())
	}
	divert(t, lan.iface, urls...)
	intoVPN := countPackets(startVPN(t, lan), node)

	d := newHome(t, `{"networks": [`+strings.Join(configs, ", ")+`]}`).start(t)
	daemon.WaitFor(t, d.client, "the nodes", func(s *pb.Status) bool {
		return !slices.ContainsFunc(nets, func(n *etNetwork) bool {
			_, online := n.localAddr(s, n.addr(2))
			return !online
		})
	})
	for _, n := range nets {
		checkDevice(t, n, n.addr(2).String(), n.node, n.echoName(2), n.addr(2), n.addr(2))
	}
	if n := intoVPN.Load(); n != 0 {
		t.Errorf("%d packets to the nodes got into the VPN", n)
	}
}

// TestSystemEasyTier runs the daemon with a tailnet and six EasyTier networks
// and uses them as ordinary programs do. lab, attic and shed have the same
// prefix, and in each the device nas has the same address. attic also has two
// devices with the same hostname, and advertises this device's own LAN.
//
// The nodes of udpnode and tcpnode, and a device in shed, are at addresses
// that lie in a subnet which their own networks advertise.
func TestSystemEasyTier(t *testing.T) {
	requireSystem(t)
	lan := findLAN(t)
	lanRoutes := linkRoutes(t, lan.iface)
	ping(t, lan.gateway.String())

	control := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, MagicDNSSuffix: "home.test"})
	db := control.StartPeer(t, "db")
	answerAs(t, db, db.Addrs[0], "home's db")

	port := func(url string) string { return url[strings.LastIndex(url, ":")+1:] }
	prefix := netip.MustParsePrefix
	shared := prefix("10.144.144.0/24")
	lab := &etNetwork{name: "lab", prefix: shared, url: strings.Replace(easytiertest.FreeURL(t), "tcp", "udp", 1), proxy: []netip.Prefix{prefix("10.76.0.0/24")}}
	attic := &etNetwork{name: "attic", prefix: shared, url: easytiertest.FreeURL(t), proxy: []netip.Prefix{lan.prefix}}
	shed := &etNetwork{name: "shed", prefix: shared, url: easytiertest.FreeURL(t)}
	// Outside of tests, these addresses could be behind a router.
	udpNode := &etNetwork{name: "udpnode", prefix: prefix("10.145.0.0/24"), proxy: []netip.Prefix{prefix("10.77.0.0/24")}}
	udpNode.listen = strings.Replace(easytiertest.FreeURL(t), "tcp", "udp", 1)
	udpNode.url = "udp://10.77.0.10:" + port(udpNode.listen)
	tcpNode := &etNetwork{name: "tcpnode", prefix: prefix("10.146.0.0/24"), proxy: []netip.Prefix{prefix("10.78.0.0/24")}}
	tcpNode.listen = easytiertest.FreeURL(t)
	tcpNode.url = "tcp://10.78.0.10:" + port(tcpNode.listen)
	farListen := strings.Replace(easytiertest.FreeURL(t), "tcp", "udp", 1)
	farURL := "udp://10.79.0.10:" + port(farListen)
	divert(t, lan.iface, udpNode.url, tcpNode.url, farURL)

	for _, n := range []*etNetwork{lab, attic, shed} {
		n.start(t)
	}
	box3, box4 := attic.join(t, 3, "box"), attic.join(t, 4, "box")
	home := fmt.Sprintf(`{"name": "home", "tailscale": {"controlUrl": %q, "hostname": "polynet"}}`, control.URL)
	files := newHome(t, `{"networks": [`+strings.Join([]string{
		lab.config(), home, attic.config(), shed.config(), udpNode.config(), tcpNode.config(),
	}, ", ")+`]}`)
	d := files.start(t)
	d.iface = d.status(t).Forwarding.Interface
	if d.iface == "" {
		t.Fatalf("the daemon does not forward packets: %v", d.status(t))
	}

	// From before there is anything in the subnets. The filters have the
	// ports, because any program may send something else there.
	encrypted := func(url string) *capture {
		a := netip.MustParseAddrPort(url[strings.Index(url, "://")+3:])
		return startCapture(t, d.iface, fmt.Sprintf("host %v and port %d", a.Addr(), a.Port()))
	}
	toUDPNode, toTCPNode, toFar := encrypted(udpNode.url), encrypted(tcpNode.url), encrypted(farURL)
	udpNode.start(t)
	tcpNode.start(t)
	farConfig := shed.device(3, "far")
	farConfig.Listen, farConfig.Direct, farConfig.Peers = farListen, farURL, []string{shed.node.URL()}
	farConfig.ProxyCIDRs = []netip.Prefix{prefix("10.79.0.0/24")}
	far := easytiertest.Start(t, farConfig)

	local := make(map[string]netip.Addr) // the devices in the shared prefix, by name
	devices := []struct {
		network *etNetwork
		host    byte
		name    string
		node    *easytiertest.Node
	}{
		{lab, 2, "nas.lab", lab.node},
		{attic, 2, "nas.attic", attic.node},
		{attic, 3, "box-10-144-144-3.attic", box3},
		{attic, 4, "box-10-144-144-4.attic", box4},
		{shed, 2, "nas.shed", shed.node},
		{shed, 3, "far.shed", far},
	}
	s := daemon.WaitFor(t, d.client, "the networks with the shared prefix, and home", func(s *pb.Status) bool {
		for _, dev := range devices {
			a, ok := dev.network.localAddr(s, dev.network.addr(dev.host))
			if !ok || !slices.Contains(s.Forwarding.DnsDomains, dev.network.name) {
				return false
			}
			local[dev.name] = a
		}
		return daemon.HasPeer(s, "home", "db") && slices.Contains(s.Forwarding.DnsDomains, "home") && mappings(s, "attic")[lan.prefix.String()] != ""
	})
	// The system's resolver may take a moment longer than its settings.
	time.Sleep(500 * time.Millisecond)
	t.Logf("forwarding %v; the devices are at %v", s.Forwarding, local)

	t.Run("running", func(t *testing.T) {
		t.Run("names", func(t *testing.T) {
			t.Parallel()
			for _, dev := range devices {
				a := dev.network.addr(dev.host)
				if real := local[dev.name] == a; real != (dev.network == lab) {
					t.Errorf("%s is at %v on this device", dev.name, local[dev.name])
				}
				checkDevice(t, dev.network, dev.name, dev.node, dev.network.echoName(dev.host), a, local[dev.name])
			}
			// The real address leads to the first network.
			checkDevice(t, lab, lab.addr(2).String(), lab.node, lab.echoName(2), lab.addr(2), lab.addr(2))
			var notFound *net.DNSError
			if got, err := lookup(t, "box.attic"); !errors.As(err, &notFound) || !notFound.IsNotFound {
				t.Errorf("box.attic is at %v, %v; want no such host", got, err)
			}
			if got := whoIs(t, "db.home"); got != "home's db" {
				t.Errorf("db.home is %q", got)
			}
		})

		t.Run("LAN", func(t *testing.T) {
			t.Parallel()
			if got := linkRoutes(t, lan.iface); !slices.Equal(got, lanRoutes) {
				t.Errorf("routes of %s\n%q\nwant as before\n%q", lan.iface, got, lanRoutes)
			}
			checkRoute(t, lan.gateway, lan.iface)
			ping(t, lan.gateway.String())
			stands, err := netip.ParsePrefix(mappings(s, "attic")[lan.prefix.String()])
			if err != nil || !fakeipRange.Contains(stands.Addr()) {
				t.Fatalf("attic's %v is at %v, want it in %v", lan.prefix, stands, fakeipRange)
			}
			// The device in attic with the address of this device's gateway.
			b, gateway, base := stands.Addr().As4(), lan.gateway.As4(), lan.prefix.Addr().As4()
			for i := range b {
				b[i] |= gateway[i] &^ base[i]
			}
			a := netip.AddrFrom4(b)
			checkRoute(t, a, d.iface)
			checkDevice(t, attic, a.String(), attic.node, attic.echoName(2), lan.gateway, a)
		})

		t.Run("inbound", func(t *testing.T) {
			t.Parallel()
			checkInbound(t, d, attic)
		})

		// The packets to the node must not come back into the network that
		// they carry.
		t.Run("UDP node in its subnet", func(t *testing.T) {
			t.Parallel()
			checkNoLoop(t, d, udpNode, udpNode.node, udpNode.addr(2), toUDPNode, udpNode.url)
		})
		t.Run("TCP node in its subnet", func(t *testing.T) {
			t.Parallel()
			checkNoLoop(t, d, tcpNode, tcpNode.node, tcpNode.addr(2), toTCPNode, tcpNode.url)
		})
		t.Run("direct connection in its subnet", func(t *testing.T) {
			t.Parallel()
			began := time.Now()
			daemon.WaitFor(t, d.client, "a direct connection to far", func(s *pb.Status) bool {
				return shed.peer(s, shed.addr(3)).GetPath() == pb.PeerPath_PEER_PATH_DIRECT
			})
			t.Logf("connected directly after %v", time.Since(began))
			checkNoLoop(t, d, shed, far, shed.addr(3), toFar, farURL)
		})
	})

	t.Run("node away", func(t *testing.T) {
		// tcpnode's prefix is no other network's. Its subnet with the node
		// stays routed into the TUN, but the new connection to the node must
		// not go there either.
		before := len(toTCPNode.seen())
		defer func() {
			if ps := toTCPNode.seen()[before:]; len(ps) != 0 {
				t.Errorf("%d encrypted packets went into %s, such as\n%s", len(ps), d.iface, strings.Join(ps[:min(len(ps), 5)], "\n"))
			}
		}()
		checkNodesAway(t, d, lan, lab, tcpNode)
	})

	// restart starts the daemon again. attic's node is away, so shed could
	// have its addresses if the daemon did not remember.
	restart := func(t *testing.T) {
		t.Helper()
		attic.node.Close()
		d = files.start(t)
		var got netip.Addr
		s := daemon.WaitFor(t, d.client, "shed after a restart", func(s *pb.Status) bool {
			var ok bool
			got, ok = shed.localAddr(s, shed.addr(2))
			return ok && slices.Contains(s.Forwarding.DnsDomains, "shed")
		})
		d.iface = s.Forwarding.Interface
		time.Sleep(500 * time.Millisecond)
		if got != local["nas.shed"] {
			t.Errorf("after a restart, nas.shed is at %v, want %v as before", got, local["nas.shed"])
		}
		checkDevice(t, shed, "nas.shed", shed.node, shed.echoName(2), shed.addr(2), local["nas.shed"])
	}
	first := d
	t.Run("terminate", func(t *testing.T) {
		if err := first.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if err := first.wait(t); err != nil {
			t.Errorf("exit: %v", err)
		}
		checkLeft(t, "after terminating", d.iface, lan, lanRoutes)
	})
	t.Run("kill", func(t *testing.T) {
		// It runs still if only this subtest was asked for.
		first.cmd.Process.Signal(syscall.SIGTERM)
		first.wait(t)
		restart(t)
		if err := d.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		d.wait(t)
		if ws := d.cmd.ProcessState.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
			t.Errorf("the daemon ended by itself: %v", d.cmd.ProcessState)
		}
		checkLeft(t, "after killing", d.iface, lan, lanRoutes)
		restart(t)
	})
}

// checkInbound checks that programs on this device that listen hear nothing
// from the devices in n, which get no answers either.
func checkInbound(t *testing.T, d *systemDaemon, n *etNetwork) {
	t.Helper()
	l, err := net.Listen("tcp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := netip.MustParseAddrPort(l.Addr().String()).Port()
	pc, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", port))
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()

	// They do hear this device itself.
	self := netip.AddrPortFrom(localIP, port).String()
	for _, network := range []string{"tcp4", "udp4"} {
		conn, err := net.DialTimeout(network, self, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		conn.Write([]byte("test"))
		conn.Close()
	}
	deadline := time.Now().Add(3 * time.Second)
	l.(*net.TCPListener).SetDeadline(deadline)
	pc.SetDeadline(deadline)
	buf := make([]byte, 100)
	if conn, err := l.Accept(); err != nil {
		t.Fatalf("the TCP port does not work: %v", err)
	} else {
		conn.Close()
	}
	if _, _, err := pc.ReadFrom(buf); err != nil {
		t.Fatalf("the UDP port does not work: %v", err)
	}

	for len(n.node.Packets()) > 0 {
		<-n.node.Packets()
	}
	dropped := func() uint64 { return n.status(d.status(t)).Packets.GetDropped()["inbound"] }
	before := dropped()
	for range 20 {
		if err := n.node.Knock(t.Context(), netip.AddrPortFrom(n.self(), port)); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	deadline = time.Now().Add(time.Second)
	l.(*net.TCPListener).SetDeadline(deadline)
	pc.SetDeadline(deadline)
	if conn, err := l.Accept(); err == nil {
		t.Errorf("a TCP connection from %v came in", conn.RemoteAddr())
		conn.Close()
	}
	if size, from, err := pc.ReadFrom(buf); err == nil {
		t.Errorf("%q from %v came in over UDP", buf[:size], from)
	}
	if answers := len(n.node.Packets()); answers != 0 {
		t.Errorf("this device sent %d answers, such as %x", answers, <-n.node.Packets())
	}
	if got := dropped() - before; got != 60 {
		t.Errorf("%d packets were dropped as inbound, want 60", got)
	}
}

// checkNoLoop checks that the encrypted packets to url, an address in a
// subnet that n advertises, do not go into the TUN while other packets to the
// subnet do, and that the connection stays. c captures the packets to url in
// the TUN. device, at addr in n, is behind url.
func checkNoLoop(t *testing.T, d *systemDaemon, n *etNetwork, device *easytiertest.Node, addr netip.Addr, c *capture, url string) {
	t.Helper()
	at := netip.MustParseAddrPort(url[strings.Index(url, "://")+3:])
	subnet := netip.PrefixFrom(at.Addr(), 24).Masked()
	began := time.Now()
	for routeInterface(t, at.Addr()) != d.iface {
		if time.Since(began) > 20*time.Second {
			t.Fatalf("%v is routed to %q, want %s; %v", at, routeInterface(t, at.Addr()), d.iface, n.status(d.status(t)))
		}
		time.Sleep(20 * time.Millisecond)
	}
	online := func(s *pb.Status) bool {
		p := n.peer(s, addr)
		return n.status(s).State == pb.NetworkState_NETWORK_STATE_CONNECTED && p != nil && p.Online && p.Path == pb.PeerPath_PEER_PATH_DIRECT
	}

	// 12 seconds are longer than EasyTier takes to give a connection up.
	var lost time.Duration
	inSubnet := subnet.Addr().Next()
	name := n.echoName(addr.As4()[3])
	watched := time.Now()
	for last := watched; time.Since(watched) < 12*time.Second; time.Sleep(50 * time.Millisecond) {
		if !online(d.status(t)) {
			lost += time.Since(last)
		}
		last = time.Now()
	}
	if lost > 0 {
		t.Errorf("%s was not connected directly for %v of %v", name, lost, time.Since(watched))
	}
	checkDevice(t, n, inSubnet.String(), device, name, inSubnet, inSubnet)
	if ps := c.seen(); len(ps) != 0 {
		t.Errorf("%d encrypted packets went into %s, such as\n%s", len(ps), d.iface, strings.Join(ps[:min(len(ps), 5)], "\n"))
	}

	// An ordinary program's packet to the same place does go there.
	before := len(c.seen())
	conn, err := net.Dial("udp4", at.String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("test")); err != nil {
		t.Fatal(err)
	}
	c.wait(t, before)
}

// checkNodesAway checks what happens while the only nodes of nets are away:
// packets for their devices and subnets still go into the TUN and do not leave
// through the LAN.
func checkNodesAway(t *testing.T, d *systemDaemon, lan systemLAN, nets ...*etNetwork) {
	t.Helper()
	for _, n := range nets {
		n.node.Close()
	}
	daemon.WaitFor(t, d.client, "the networks to notice", func(s *pb.Status) bool {
		return !slices.ContainsFunc(nets, func(n *etNetwork) bool { return n.status(s).State == pb.NetworkState_NETWORK_STATE_CONNECTED })
	})
	// The daemon collects changes for a moment before it acts on them.
	time.Sleep(time.Second)
	// The names stay for 30 seconds. Do not wait for that: the longer the
	// nodes are away, the longer EasyTier takes to connect again.
	for _, n := range nets {
		if got := daemon.RCode(t, dnsServer.String(), "nas."+n.name); got != dnsmessage.RCodeSuccess {
			t.Errorf("nas.%s just after its node left: %v", n.name, got)
		}
	}
	const filter = "udp port 9999"
	tun, outside := startCapture(t, d.iface, filter), startCapture(t, lan.iface, filter)
	send := func(to netip.Addr, through *capture) {
		t.Helper()
		before := len(through.seen())
		conn, err := net.Dial("udp4", netip.AddrPortFrom(to, 9999).String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err := conn.Write([]byte("test")); err != nil {
			t.Errorf("sending to %v: %v", to, err)
		}
		through.wait(t, before)
	}
	noRoute := func() uint64 { return d.status(t).Forwarding.Dropped["no_route"] }
	before := noRoute()
	for _, n := range nets {
		// No device has the last one.
		for _, a := range []netip.Addr{n.addr(2), n.proxy[0].Addr().Next(), n.addr(200)} {
			checkRoute(t, a, d.iface)
			send(a, tun)
		}
	}
	// The daemon may count the last packet a moment after the capture shows it.
	want := uint64(len(nets))
	for sent := time.Now(); noRoute()-before < want && time.Since(sent) < 3*time.Second; {
		time.Sleep(20 * time.Millisecond)
	}
	if got := noRoute() - before; got != want {
		t.Errorf("%d packets had no route, want %d, those to addresses that no device has", got, want)
	}
	if ps := outside.seen(); len(ps) != 0 {
		t.Errorf("packets left through %s:\n%s", lan.iface, strings.Join(ps, "\n"))
	}
	// The capture works: a packet that does leave shows.
	send(lan.gateway, outside)

	for _, n := range nets {
		n.start(t)
	}
	// They take about a second, but not all in the same way.
	began := time.Now()
	var missing []string
	s := daemon.WaitFor(t, d.client, "the networks connected again", func(s *pb.Status) bool {
		missing = nil
		for _, n := range nets {
			if _, ok := n.localAddr(s, n.addr(2)); !ok || n.status(s).State != pb.NetworkState_NETWORK_STATE_CONNECTED {
				missing = append(missing, n.name)
			}
		}
		return len(missing) == 0 || time.Since(began) > 30*time.Second
	})
	if len(missing) != 0 {
		t.Fatalf("%q did not connect again within %v: %v", missing, time.Since(began), s)
	}
	t.Logf("connected again after %v", time.Since(began))
	for _, n := range nets {
		d.waitName(t, "nas."+n.name)
	}
	// The system's resolver may take a moment longer.
	time.Sleep(500 * time.Millisecond)
	for _, n := range nets {
		inSubnet := n.proxy[0].Addr().Next()
		checkDevice(t, n, "nas."+n.name, n.node, n.echoName(2), n.addr(2), n.addr(2))
		checkDevice(t, n, inSubnet.String(), n.node, n.echoName(2), inSubnet, inSubnet)
	}
}

// waitName waits until the daemon has an address for name. That takes a moment
// longer than the status, because the daemon collects changes first.
func (d *systemDaemon) waitName(t *testing.T, name string) {
	t.Helper()
	for began := time.Now(); ; time.Sleep(20 * time.Millisecond) {
		res, err := d.client.Resolve(t.Context(), &pb.ResolveRequest{Query: name})
		if err == nil && len(res.Destinations) > 0 {
			return
		}
		if time.Since(began) > 5*time.Second {
			t.Fatalf("resolving %s: %v, %v", name, res, err)
		}
	}
}

// checkLeft checks that nothing is left of a daemon whose utun was iface.
func checkLeft(t *testing.T, when, iface string, lan systemLAN, lanRoutes []string) {
	t.Helper()
	for began := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		out := systemDNS(t)
		if !asksPolynet(out) {
			break
		}
		if time.Since(began) > 5*time.Second {
			t.Errorf("%s: the system still asks %v:\n%s", when, dnsServer, out)
			break
		}
	}
	checkGone(t, iface)
	if got := linkRoutes(t, lan.iface); !slices.Equal(got, lanRoutes) {
		t.Errorf("%s: routes of %s\n%q\nwant as before\n%q", when, lan.iface, got, lanRoutes)
	}
}
