//go:build systest

package daemon_test

// System tests: the real `polynet daemon`, a real utun and real routes. Run
// them only in a disposable macOS VM, as root and with POLYNET_SYSTEST=1:
//
//	go test -c -tags systest -o daemon.systest ./internal/daemon
//	sudo POLYNET_SYSTEST=1 ./daemon.systest -test.v -test.run TestSystem
//
// The daemon is this test binary, started again to run cli.Main. The peers
// are tsnet nodes in the test process; they and the daemon talk over the
// loopback interface.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"tailscale.com/ipn/store/mem"
	"tailscale.com/net/netmon"
	"tailscale.com/net/netns"
	"tailscale.com/net/packet"
	"tailscale.com/tsnet"
	"tailscale.com/types/ipproto"
	"tailscale.com/types/logger"

	"github.com/liangbai2333/polynet/internal/cli"
	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/nat"
	"github.com/liangbai2333/polynet/internal/nat/nattest"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
	"github.com/liangbai2333/polynet/internal/osnet"
	"github.com/liangbai2333/polynet/internal/router"
)

// runCLI makes this binary run cli.Main instead of tests.
const runCLI = "POLYNET_SYSTEST_CLI"

func TestMain(m *testing.M) {
	if os.Getenv(runCLI) != "" {
		// The control server is on the loopback interface; see
		// tailscaletest.
		netns.SetEnabled(false)
		cli.Main()
	}
	if os.Getenv("POLYNET_SYSTEST") == "1" {
		hideTUNs()
	}
	os.Exit(m.Run())
}

// hideTUNs makes the peers in this process stand for other devices, which do
// not have this device's utun. The daemon hides it from its own tailnets.
func hideTUNs() {
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
		ifaces, err := net.Interfaces()
		var out []netmon.Interface
		for i := range ifaces {
			if !strings.HasPrefix(ifaces[i].Name, "utun") {
				out = append(out, netmon.Interface{Interface: &ifaces[i]})
			}
		}
		return out, err
	})
}

func requireSystem(t *testing.T) {
	t.Helper()
	if os.Getenv("POLYNET_SYSTEST") != "1" || os.Geteuid() != 0 {
		t.Skip("requires POLYNET_SYSTEST=1 and root in a disposable VM")
	}
}

var (
	localIP     = netip.MustParseAddr("198.19.0.1")
	fakeipRange = netip.MustParsePrefix("198.19.0.0/18")
	dnsServer   = netip.MustParseAddrPort("127.0.0.1:15353") // unless the port is in use
)

// TestSystem runs the daemon with one tailnet and uses it with ordinary
// sockets and ping, then stops it in both ways.
func TestSystem(t *testing.T) {
	requireSystem(t)
	control := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto})
	// Nodes get consecutive addresses in this order. The middle two share a
	// /31 route; the others have one of their own, which another program
	// has already.
	released := control.StartPeer(t, "released").Addrs[0]
	peer := startPeer(t, control)
	raw := startRawPeer(t, control)
	taken := control.StartPeer(t, "taken").Addrs[0]
	release := addLoopbackRoute(t, released)
	addLoopbackRoute(t, taken)

	home := newHome(t, fmt.Sprintf(`{"networks": [{"name": "home", "tailscale": {"controlUrl": %q, "hostname": "polynet"}}]}`, control.URL))
	d := home.start(t)
	s := d.waitRouted(t, peer.addr)
	t.Logf("forwarding %v", s.Forwarding)

	t.Run("status", func(t *testing.T) {
		f := s.Forwarding
		if !strings.HasPrefix(f.Interface, "utun") || f.Address != localIP.String() {
			t.Errorf("forwarding %v", f)
		}
		var got []string
		for _, p := range f.Problems {
			got = append(got, p.Code+" "+p.Params["route"]+" "+p.Params["interface"])
		}
		want := []string{"route_conflict " + released.String() + "/32 lo0", "route_conflict " + taken.String() + "/32 lo0"}
		if !slices.Equal(got, want) {
			t.Errorf("problems %q, want %q", got, want)
		}
		checkRoute(t, raw, d.iface)
		checkRoute(t, released, "lo0")
		checkRoute(t, taken, "lo0")
	})

	t.Run("hidden", func(t *testing.T) { checkEndpoints(t, control) })

	// Before the first packet: traffic changes the peers' state for a while,
	// and every change makes the daemon update the routes.
	t.Run("released", func(t *testing.T) {
		watch := d.watchQuiet(t)
		release()
		began := time.Now()
		select {
		case s := <-watch:
			// If something in the tailnet changes, the daemon says so
			// before it updates the routes.
			if ps := s.Forwarding.Problems; len(ps) != 1 || ps[0].Params["route"] != taken.String()+"/32" {
				t.Fatalf("something else changed after %v, so this does not show that the routes are checked regularly: %v", time.Since(began), s)
			}
		case <-time.After(35 * time.Second):
			t.Fatalf("nothing happened for %v; %v is routed to %q", time.Since(began), released, routeInterface(t, released))
		}
		t.Logf("route added after %v", time.Since(began))
		checkRoute(t, released, d.iface)
		waitPing(t, released)
	})

	t.Run("ping", func(t *testing.T) {
		waitPing(t, peer.addr)
		if out, err := exec.Command("/sbin/ping", "-c", "10", "-i", "0.1", "-t", "10", peer.addr.String()).CombinedOutput(); err != nil || !bytes.Contains(out, []byte(" 0.0% packet loss")) {
			t.Errorf("ping: %v\n%s", err, out)
		}
	})

	t.Run("tcp", func(t *testing.T) {
		waitPing(t, peer.addr)
		peer.checkDownload(t)
		peer.checkUpload(t)
	})

	t.Run("udp", func(t *testing.T) {
		waitPing(t, peer.addr)
		checkUDPEcho(t, netip.AddrPortFrom(peer.addr, echoPort), 0, 1, 100, 1252, 1253, 4000)
	})

	t.Run("refused", func(t *testing.T) {
		waitPing(t, peer.addr)
		began := time.Now()
		_, err := net.DialTimeout("tcp4", netip.AddrPortFrom(peer.addr, 81).String(), 5*time.Second)
		if !errors.Is(err, syscall.ECONNREFUSED) {
			t.Errorf("TCP to a closed port: %v after %v", err, time.Since(began))
		} else {
			t.Logf("TCP refused after %v", time.Since(began))
		}
		checkUDPRefused(t, raw)
	})

	t.Run("self", checkSelf)

	t.Run("terminate", func(t *testing.T) {
		if err := d.cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		if err := d.wait(t); err != nil {
			t.Errorf("exit: %v", err)
		}
		checkGone(t, d.iface)
		checkRoute(t, taken, "lo0")
	})

	t.Run("kill", func(t *testing.T) {
		// It runs still if only this subtest was asked for.
		d.cmd.Process.Signal(syscall.SIGTERM)
		d.wait(t)
		checkGone(t, d.iface)

		d := home.start(t) // logged in already
		d.waitRouted(t, peer.addr)
		waitPing(t, peer.addr)
		if err := d.cmd.Process.Kill(); err != nil {
			t.Fatal(err)
		}
		d.wait(t)
		if ws := d.cmd.ProcessState.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != syscall.SIGKILL {
			t.Errorf("the daemon ended by itself: %v", d.cmd.ProcessState)
		}
		checkGone(t, d.iface)
		checkRoute(t, taken, "lo0")
	})
}

// TestSystemRangeInUse checks what the user sees if the fake IP range is
// taken, and that no utun is left.
func TestSystemRangeInUse(t *testing.T) {
	requireSystem(t)
	addLoopbackRoute(t, netip.MustParseAddr("198.19.5.5"))
	before := interfaces(t)
	d := newHome(t, `{}`).launch(t)
	err := d.wait(t)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("exit: %v, want code 1", err)
	}
	const want = "The daemon did not start because the address range 198.19.0.0/18 is already in use on lo0; stop what uses it, or set another fakeipRange in the configuration file."
	lines := strings.Split(strings.TrimSpace(d.stderr.String()), "\n")
	if got := lines[len(lines)-1]; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	if after := interfaces(t); !slices.Equal(after, before) {
		t.Errorf("interfaces before %v, after %v", before, after)
	}
}

// TestSystemChecksums checks that the kernel gives the utun packets with
// complete checksums. nat updates them incrementally and relies on that.
func TestSystemChecksums(t *testing.T) {
	requireSystem(t)
	if err := osnet.CheckRange(fakeipRange, nil); err != nil {
		t.Fatal(err)
	}
	dev, err := osnet.Open(localIP, 1280, fakeipRange, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &checkedTUN{TUN: dev, seen: make(map[string]int)}
	engine := nat.New(c, nil)
	// No networks: packets to this device's own address come back, and
	// those to the peer end here.
	engine.SetSnapshot(router.NewSnapshot(router.Tables{Local: localIP}))
	done := make(chan error, 1)
	go func() { done <- engine.Run() }()
	defer func() {
		dev.Close()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	}()
	go func() {
		for range dev.Events() {
		}
	}()
	peer := netip.MustParseAddr("100.64.0.1")
	if _, err := dev.Sync([]netip.Prefix{netip.PrefixFrom(peer, 32)}); err != nil {
		t.Fatal(err)
	}

	checkSelf(t)
	exec.Command("/sbin/ping", "-c", "2", "-i", "0.1", "-t", "1", "-s", "1000", localIP.String()).Run()
	exec.Command("/sbin/ping", "-c", "2", "-i", "0.1", "-t", "1", peer.String()).Run()
	// A closed port of this device makes the kernel send an ICMP error.
	checkUDPRefused(t, localIP)
	conn, err := net.Dial("udp4", netip.AddrPortFrom(peer, 9).String())
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{0, 1, 1252, 4000} {
		if _, err := conn.Write(make([]byte, size)); err != nil {
			t.Error(err)
		}
	}
	conn.Close()
	if conn, err := net.DialTimeout("tcp4", netip.AddrPortFrom(peer, 9).String(), 500*time.Millisecond); err == nil {
		conn.Close()
		t.Error("connected to nobody")
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	t.Logf("packets checked: %v", c.seen)
	for _, want := range []string{"icmp to self", "udp to self", "tcp to self", "fragment to self", "icmp to a peer", "udp to a peer", "tcp to a peer", "fragment to a peer"} {
		if c.seen[want] == 0 {
			t.Errorf("no packets: %s", want)
		}
	}
	for _, bad := range c.bad {
		t.Error(bad)
	}
}

// checkedTUN checks every packet that the kernel gives the TUN.
type checkedTUN struct {
	*osnet.TUN

	mu    sync.Mutex
	seen  map[string]int // by kind and direction
	bad   []string       // the first few
	parts []byte         // a datagram's fragments so far, with its first header
}

func (c *checkedTUN) Read(slab []byte, packets []tun.ReadPacket) (int, error) {
	n, err := c.TUN.Read(slab, packets)
	for _, p := range packets[:n] {
		c.check(slab[p.Offset : p.Offset+p.Size])
	}
	return n, err
}

func (c *checkedTUN) check(ip []byte) {
	if len(ip) < 20 || ip[0]>>4 != 4 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	to := " to a peer"
	if [4]byte(ip[16:20]) == localIP.As4() {
		to = " to self"
	}
	header := int(ip[0]&0xf) * 4
	c.expect(checksum(0, ip[:header]) == 0xffff, "IP", ip)

	payload := ip[header:]
	if flags := binary.BigEndian.Uint16(ip[6:]); flags&0x3fff != 0 {
		c.seen["fragment"+to]++
		// One program sends at a time, and the kernel sends fragments in
		// order.
		if flags&0x1fff == 0 {
			c.parts = slices.Clone(ip[:header])
		}
		c.parts = append(c.parts, payload...)
		if flags&0x2000 != 0 {
			return
		}
		payload = c.parts[header:]
	}
	pseudo := checksum(uint32(ip[9])+uint32(len(payload)), ip[12:20])
	switch ip[9] {
	case 1:
		c.seen["icmp"+to]++
		c.expect(checksum(0, payload) == 0xffff, "ICMP", ip)
	case 6:
		c.seen["tcp"+to]++
		c.expect(checksum(pseudo, payload) == 0xffff, "TCP", ip)
	case 17:
		c.seen["udp"+to]++
		zero := binary.BigEndian.Uint16(payload[6:]) == 0 // no checksum: allowed, but not expected
		c.expect(!zero && checksum(pseudo, payload) == 0xffff, "UDP", ip)
	}
}

func (c *checkedTUN) expect(ok bool, what string, ip []byte) {
	if !ok && len(c.bad) < 10 {
		c.bad = append(c.bad, fmt.Sprintf("bad %s checksum: %x", what, ip[:min(len(ip), 60)]))
	}
}

// checksum adds b to a one's-complement sum and folds it. It is 0xffff over
// data that includes a correct checksum.
func checksum(sum uint32, b []byte) uint32 {
	for ; len(b) >= 2; b = b[2:] {
		sum += uint32(binary.BigEndian.Uint16(b))
	}
	if len(b) == 1 {
		sum += uint32(b[0]) << 8
	}
	for sum > 0xffff {
		sum = sum&0xffff + sum>>16
	}
	return sum
}

// checkSelf checks that programs on this device reach services on the TUN's
// own address, which macOS sends through the TUN.
func checkSelf(t *testing.T) {
	pc, err := net.ListenPacket("udp4", netip.AddrPortFrom(localIP, 0).String())
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	go echoUDP(pc)
	checkUDPEcho(t, netip.MustParseAddrPort(pc.LocalAddr().String()), 1, 1252, 4000)

	l, err := net.Listen("tcp4", netip.AddrPortFrom(localIP, 0).String())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go serveBulk(l)
	(&systemPeer{addr: localIP, bulk: uint16(l.Addr().(*net.TCPAddr).Port)}).download(t, 10<<20)
}

// home is a private directory with the daemon's files.
type home struct {
	paths config.Paths
}

func newHome(t *testing.T, cfg string) *home {
	t.Helper()
	// The socket's path must be short.
	dir, err := os.MkdirTemp("/tmp", "pn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("HOME", dir)
	paths, err := config.DefaultPaths(true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(paths.Config, dir) {
		t.Fatalf("the daemon would use %s", paths.Config)
	}
	if err := os.MkdirAll(filepath.Dir(paths.Config), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Config, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return &home{paths}
}

// systemDaemon is a running `polynet daemon`.
type systemDaemon struct {
	cmd    *exec.Cmd
	stderr *bytes.Buffer // read it after wait
	done   chan struct{} // closed when the process has ended with err
	err    error
	client rpc.PolynetServiceClient
	iface  string // its utun, set by waitRouted
}

// launch runs `polynet daemon --dev`.
func (h *home) launch(t *testing.T) *systemDaemon {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d := &systemDaemon{
		cmd:    exec.Command(exe, "daemon", "--dev"),
		stderr: new(bytes.Buffer),
		done:   make(chan struct{}),
		client: ipc.NewClient(h.paths.Socket),
	}
	d.cmd.Env = append(os.Environ(), runCLI+"=1")
	d.cmd.Stderr = d.stderr
	d.cmd.WaitDelay = time.Second // do not wait for whoever inherits stderr
	if err := d.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		d.err = d.cmd.Wait()
		close(d.done)
	}()
	t.Cleanup(func() {
		d.cmd.Process.Kill()
		<-d.done
		if t.Failed() {
			t.Logf("the daemon wrote:\n%s", d.stderr)
		}
	})
	return d
}

// start is launch, waiting until the daemon answers.
func (h *home) start(t *testing.T) *systemDaemon {
	t.Helper()
	d := h.launch(t)
	deadline := time.Now().Add(20 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_, err := d.client.GetStatus(ctx, &pb.GetStatusRequest{})
		cancel()
		if err == nil {
			return d
		}
		select {
		case <-d.done:
			t.Fatalf("the daemon stopped: %v", d.err)
		case <-time.After(50 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			t.Fatalf("the daemon does not answer: %v", err)
		}
	}
}

// waitRouted waits until the daemon forwards packets and addr is routed to
// its utun.
func (d *systemDaemon) waitRouted(t *testing.T, addr netip.Addr) *pb.Status {
	t.Helper()
	s := daemon.WaitFor(t, d.client, "the tailnet to connect", func(s *pb.Status) bool {
		if !s.GetForwarding().GetEnabled() {
			t.Fatalf("the daemon does not forward packets: %v", s.GetForwarding())
		}
		return daemon.HasPeer(s, "home", "peer")
	})
	d.iface = s.Forwarding.Interface
	for began := time.Now(); routeInterface(t, addr) != d.iface; time.Sleep(20 * time.Millisecond) {
		if time.Since(began) > 5*time.Second {
			t.Fatalf("%v is routed to %q, want %s", addr, routeInterface(t, addr), d.iface)
		}
	}
	// The problems are published just after the routes change.
	time.Sleep(100 * time.Millisecond)
	return daemon.WaitFor(t, d.client, "the status", func(*pb.Status) bool { return true })
}

// watchQuiet waits until the tailnet is connected and nothing has changed
// for three seconds, and returns what the daemon says from then on.
func (d *systemDaemon) watchQuiet(t *testing.T) <-chan *pb.Status {
	t.Helper()
	daemon.WaitFor(t, d.client, "the tailnet to connect", func(s *pb.Status) bool {
		return s.Networks[0].State == pb.NetworkState_NETWORK_STATE_CONNECTED
	})
	stream, err := d.client.WatchStatus(t.Context(), &pb.WatchStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	watch := make(chan *pb.Status)
	go func() {
		for {
			m, err := stream.Receive()
			if err != nil {
				return
			}
			select {
			case watch <- m.Status:
			case <-t.Context().Done():
				return
			}
		}
	}()
	for began := time.Now(); time.Since(began) < 30*time.Second; {
		select {
		case <-watch:
		case <-time.After(3 * time.Second):
			return watch
		}
	}
	t.Fatal("the daemon's status keeps changing")
	return nil
}

// wait waits for the daemon to end and returns how it did.
func (d *systemDaemon) wait(t *testing.T) error {
	t.Helper()
	select {
	case <-d.done:
		return d.err
	case <-time.After(20 * time.Second):
		t.Fatal("the daemon did not end")
		return nil
	}
}

// checkEndpoints checks that the daemon does not tell other devices the TUN's
// address.
func checkEndpoints(t *testing.T, control *tailscaletest.Control) {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	others := make(map[netip.Addr]bool) // this device's addresses apart from the TUN's
	for _, a := range addrs {
		if ip := netip.MustParsePrefix(a.String()).Addr(); ip.Is4() && ip.IsGlobalUnicast() && ip != localIP {
			others[ip] = true
		}
	}
	// A node reports its endpoints only after it has registered. Once an
	// address of another interface is there, the TUN's would be too: tsnet
	// reads all interfaces at once.
	var endpoints []netip.AddrPort
	for began := time.Now(); time.Since(began) < 10*time.Second; time.Sleep(20 * time.Millisecond) {
		endpoints = control.WaitNode(t, "polynet").Endpoints
		complete := false
		for _, e := range endpoints {
			if e.Addr() == localIP {
				t.Fatalf("endpoints %v include the TUN", endpoints)
			}
			complete = complete || others[e.Addr()]
		}
		if complete {
			t.Logf("endpoints %v", endpoints)
			return
		}
	}
	t.Fatalf("endpoints %v include none of this device's addresses %v", endpoints, others)
}

// checkGone checks that the utun called name and its routes disappear. The
// kernel may take a moment.
func checkGone(t *testing.T, name string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		out, err := exec.Command("/usr/sbin/netstat", "-rn", "-f", "inet").CombinedOutput()
		if err != nil {
			t.Fatalf("netstat: %v\n%s", err, out)
		}
		routed := slices.Contains(strings.Fields(string(out)), name)
		exists := slices.Contains(interfaces(t), name)
		if !routed && !exists {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("%s is left (interface %v, routes %v):\n%s", name, exists, routed, out)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func interfaces(t *testing.T) []string {
	t.Helper()
	ifaces, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, i := range ifaces {
		names = append(names, i.Name)
	}
	return names
}

// routeInterface returns the interface that packets to addr leave through,
// or "" if there is no route.
func routeInterface(t *testing.T, addr netip.Addr) string {
	t.Helper()
	// Without -host, route takes an address that ends in .0 for a network.
	out, _ := exec.Command("/sbin/route", "-n", "get", "-host", addr.String()).CombinedOutput()
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "interface: "); ok {
			return name
		}
	}
	return ""
}

func checkRoute(t *testing.T, addr netip.Addr, want string) {
	t.Helper()
	if got := routeInterface(t, addr); got != want {
		t.Errorf("%v is routed to %q, want %q", addr, got, want)
	}
}

// addLoopbackRoute adds a host route to lo0, as another program would, until
// the returned function is called or the test ends.
func addLoopbackRoute(t *testing.T, addr netip.Addr) (remove func()) {
	t.Helper()
	route := func(op string) {
		t.Helper()
		if out, err := exec.Command("/sbin/route", "-n", op, "-host", addr.String(), "-interface", "lo0").CombinedOutput(); err != nil {
			t.Fatalf("route %s: %v\n%s", op, err, out)
		}
	}
	if got := routeInterface(t, addr); got == "lo0" {
		t.Fatalf("%v is routed to lo0 already", addr)
	}
	route("add")
	remove = sync.OnceFunc(func() {
		t.Helper()
		if got := routeInterface(t, addr); got != "lo0" {
			t.Errorf("the other program's route to %v is gone; packets go to %q", addr, got)
			return
		}
		route("delete")
	})
	t.Cleanup(remove)
	return remove
}

// waitPing waits until addr answers a ping: the first packets to a peer can
// get lost.
func waitPing(t *testing.T, addr netip.Addr) {
	t.Helper()
	for range 15 {
		if exec.Command("/sbin/ping", "-c", "1", "-t", "1", addr.String()).Run() == nil {
			return
		}
	}
	t.Fatalf("%v does not answer a ping", addr)
}

// checkUDPEcho sends datagrams of these sizes and checks the answers. Those
// over 1252 bytes do not fit into one packet.
func checkUDPEcho(t *testing.T, addr netip.AddrPort, sizes ...int) {
	t.Helper()
	conn, err := net.Dial("udp4", addr.String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if src := netip.MustParseAddrPort(conn.LocalAddr().String()).Addr(); src != localIP {
		t.Errorf("the connection to %v comes from %v, want %v", addr, src, localIP)
	}
	buf := make([]byte, 10000)
	for i := range 100 {
		want := make([]byte, sizes[i%len(sizes)])
		rand.NewChaCha8([32]byte{byte(i)}).Read(want)
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := conn.Write(want); err != nil {
			t.Fatal(err)
		}
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatalf("%d bytes to %v: %v", len(want), addr, err)
		}
		if !bytes.Equal(buf[:n], want) {
			t.Fatalf("%d bytes to %v came back changed, as %d bytes", len(want), addr, n)
		}
	}
}

// checkUDPRefused checks that UDP to a closed port of the device at addr
// fails at once.
func checkUDPRefused(t *testing.T, addr netip.Addr) {
	t.Helper()
	try := func() (time.Duration, error) {
		conn, err := net.Dial("udp4", netip.AddrPortFrom(addr, 9).String())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		began := time.Now()
		conn.SetDeadline(began.Add(time.Second))
		if _, err := conn.Write([]byte("anyone?")); err != nil {
			return time.Since(began), err
		}
		_, err = conn.Read(make([]byte, 10))
		return time.Since(began), err
	}
	// The first packets can get lost while the peers find each other.
	for range 10 {
		if _, err := try(); errors.Is(err, syscall.ECONNREFUSED) {
			break
		}
	}
	var longest time.Duration
	for range 10 {
		d, err := try()
		if !errors.Is(err, syscall.ECONNREFUSED) {
			t.Fatalf("UDP to a closed port of %v: %v after %v", addr, err, d)
		}
		longest = max(longest, d)
	}
	t.Logf("UDP to %v refused within %v", addr, longest)
}

const echoPort = 7

func echoUDP(pc net.PacketConn) {
	buf := make([]byte, 10000)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			return
		}
		pc.WriteTo(buf[:n], from)
	}
}

// serveBulk accepts connections. The client sends one byte and a length:
// 'D' to get that many bytes, or 'U' followed by that many bytes to get their
// SHA-256.
func serveBulk(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer conn.Close()
			var head [9]byte
			if _, err := io.ReadFull(conn, head[:]); err != nil {
				return
			}
			n := int64(binary.BigEndian.Uint64(head[1:]))
			switch head[0] {
			case 'D':
				io.CopyN(conn, bulkData(), n)
			case 'U':
				h := sha256.New()
				if _, err := io.CopyN(h, conn, n); err == nil {
					conn.Write(h.Sum(nil))
				}
			}
		}()
	}
}

// bulkData is an endless stream, the same every time.
func bulkData() io.Reader { return rand.NewChaCha8([32]byte{'p', 'n'}) }

func bulkSum(t *testing.T, n int64) []byte {
	t.Helper()
	h := sha256.New()
	if _, err := io.CopyN(h, bulkData(), n); err != nil {
		t.Fatal(err)
	}
	return h.Sum(nil)
}

// systemPeer is a device that serves UDP echo and serveBulk.
type systemPeer struct {
	addr netip.Addr
	bulk uint16 // port
}

func startPeer(t *testing.T, control *tailscaletest.Control) *systemPeer {
	t.Helper()
	p := control.StartPeer(t, "peer")
	s := &systemPeer{addr: p.Addrs[0], bulk: 5001}
	pc, err := p.Server.ListenPacket("udp", netip.AddrPortFrom(s.addr, echoPort).String())
	if err != nil {
		t.Fatal(err)
	}
	go echoUDP(pc)
	l, err := p.Server.Listen("tcp", fmt.Sprintf(":%d", s.bulk))
	if err != nil {
		t.Fatal(err)
	}
	go serveBulk(l)
	t.Cleanup(func() {
		pc.Close()
		l.Close()
	})
	return s
}

// bulkSize is how much each direction transfers.
const bulkSize = 128 << 20

func (p *systemPeer) dial(t *testing.T, op byte, n int64) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp4", netip.AddrPortFrom(p.addr, p.bulk).String(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	if _, err := conn.Write(binary.BigEndian.AppendUint64([]byte{op}, uint64(n))); err != nil {
		t.Fatal(err)
	}
	return conn
}

func (p *systemPeer) download(t *testing.T, n int64) time.Duration {
	t.Helper()
	conn := p.dial(t, 'D', n)
	h := sha256.New()
	began := time.Now()
	if got, err := io.Copy(h, conn); err != nil || got != n {
		t.Fatalf("download from %v: %d of %d bytes, %v", p.addr, got, n, err)
	}
	took := time.Since(began)
	if !bytes.Equal(h.Sum(nil), bulkSum(t, n)) {
		t.Errorf("the download from %v is damaged", p.addr)
	}
	return took
}

func (p *systemPeer) checkDownload(t *testing.T) {
	t.Helper()
	logRate(t, "download", p.download(t, bulkSize))
}

func (p *systemPeer) checkUpload(t *testing.T) {
	t.Helper()
	conn := p.dial(t, 'U', bulkSize)
	began := time.Now()
	if _, err := io.CopyN(conn, bulkData(), bulkSize); err != nil {
		t.Fatalf("upload: %v", err)
	}
	sum := make([]byte, sha256.Size)
	if _, err := io.ReadFull(conn, sum); err != nil {
		t.Fatalf("upload: %v", err)
	}
	logRate(t, "upload", time.Since(began))
	if !bytes.Equal(sum, bulkSum(t, bulkSize)) {
		t.Error("the upload is damaged")
	}
}

func logRate(t *testing.T, what string, took time.Duration) {
	t.Helper()
	t.Logf("TCP %s: %d MiB in %v, %.0f Mbit/s", what, bulkSize>>20, took.Round(time.Millisecond), bulkSize*8/took.Seconds()/1e6)
}

// startRawPeer starts a peer that handles IP packets itself: it answers
// every UDP packet with an ICMP error, as a device with no program on that
// port does. A tsnet node with its own network stack drops them silently.
func startRawPeer(t *testing.T, control *tailscaletest.Control) netip.Addr {
	t.Helper()
	dev := nattest.New()
	s := &tsnet.Server{
		Dir: t.TempDir(), ControlURL: control.URL, Hostname: "raw", Store: new(mem.Store), Ephemeral: true,
		Tun: dev, Logf: logger.Discard, UserLogf: logger.Discard,
	}
	t.Cleanup(func() {
		s.Close()
		dev.Close()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := s.Up(ctx)
	if err != nil {
		t.Fatalf("raw peer: %v", err)
	}
	go func() {
		ctx := context.Background()
		for {
			pkt, err := dev.Receive(ctx)
			if err != nil {
				return
			}
			var p packet.Parsed
			p.Decode(pkt)
			if p.IPVersion != 4 || p.IPProto != ipproto.UDP {
				continue
			}
			quote := append(make([]byte, 4), pkt[:28]...) // unused field, IP header, 8 bytes
			dev.Inject(ctx, packet.Generate(packet.ICMP4Header{
				IP4Header: packet.IP4Header{IPProto: ipproto.ICMPv4, Src: p.Dst.Addr(), Dst: p.Src.Addr()},
				Type:      packet.ICMP4Unreachable,
				Code:      3, // port unreachable
			}, quote))
		}
	}()
	return st.TailscaleIPs[0]
}
