//go:build systest

package osnet

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"github.com/tailscale/wf"
	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/windows"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
	"tailscale.com/net/netmon"
	"tailscale.com/net/packet"
	"tailscale.com/types/ipproto"

	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/winfirewall"
)

// Run only in a disposable Windows VM, as an administrator, with wintun.dll
// next to the test program. These tests change the routing table, the
// interfaces and the firewall.
func requireSystem(t *testing.T) {
	t.Helper()
	if os.Getenv("POLYNET_SYSTEST") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires POLYNET_SYSTEST=1 and an administrator in a disposable VM")
	}
}

// init makes Windows raise an exception when something uses a handle that is
// closed. Otherwise closing one twice can close another one that has got the same
// number since, one of the Go runtime for example.
func init() {
	const (
		strictHandleCheckPolicy = 3 // ProcessStrictHandleCheckPolicy
		raiseAlways             = 3 // RaiseExceptionOnInvalidHandleReference, HandleExceptionsPermanentlyEnabled
	)
	flags := uint32(raiseAlways)
	set := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetProcessMitigationPolicy")
	if ok, _, err := set.Call(strictHandleCheckPolicy, uintptr(unsafe.Pointer(&flags)), unsafe.Sizeof(flags)); ok == 0 {
		panic(err)
	}
}

// The addresses that these tests send something to are for documentation or
// benchmarks: some of it leaves over the real network.

// openSystemTUN opens a TUN that lets this program's own connections in, because
// most tests make some. The rule against them has tests of its own.
func openSystemTUN(t *testing.T) *TUN {
	t.Helper()
	dev := openGuardedTUN(t)
	if err := dev.own.close(); err != nil {
		t.Fatal(err)
	}
	return dev
}

// openGuardedTUN opens the TUN, and checks when the test ends that nothing is
// left of it.
func openGuardedTUN(t *testing.T) *TUN {
	t.Helper()
	requireSystem(t)
	if err := CheckRange(testRange, nil); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelDebug}))
	began := time.Now()
	dev, err := Open(localIP, 1280, testRange, testSearch, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("opened in %v", time.Since(began).Round(time.Millisecond))
	if dev.own == nil {
		t.Fatal("no rule for this program's own connections; see the log")
	}
	t.Cleanup(func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
		checkNothingLeft(t, dev.index)
	})
	return dev
}

// checkNothingLeft checks that the TUN that had this index is gone, with its
// address, its routes and its firewall rule.
func checkNothingLeft(t *testing.T, index int) {
	t.Helper()
	waitGone(t, "the TUN with its address and its routes", func() bool {
		s, err := readState()
		if err != nil {
			t.Fatal(err)
		}
		return s.local[localIP] == 0 && !s.uses(index)
	})
	if n := firewallRules(t); n != 0 {
		t.Errorf("%d firewall rules are left", n)
	}
	waitGone(t, "a rule for this program's connections", func() bool { return len(filterRules(t)) == 0 })
}

// filterRules returns the names of the rules for our own connections in the
// Windows Filtering Platform.
func filterRules(t *testing.T) []string {
	t.Helper()
	s, err := wf.New(&wf.Options{Name: "Polynet system tests", Dynamic: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rules, err := s.Rules()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rules {
		if strings.HasPrefix(r.Name, "Polynet itself: ") {
			names = append(names, r.Name)
		}
	}
	return names
}

func adapterRow() (*winipcfg.MibIfRow2, error) {
	luid, err := winipcfg.LUIDFromGUID(&adapterGUID)
	if err != nil {
		return nil, err
	}
	return luid.Interface()
}

// waitGone waits for Windows to remove something: it does that a moment after
// Close returns.
func waitGone(t *testing.T, what string, gone func() bool) {
	t.Helper()
	for until := time.Now().Add(3 * time.Second); !gone(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(until) {
			t.Fatalf("%s is still there", what)
		}
	}
}

// firewallRules returns how many rules there are for inbound connections.
func firewallRules(t *testing.T) int {
	t.Helper()
	out := powershell(t, fmt.Sprintf("@(Get-NetFirewallRule -DisplayName '%s' -ea 0).Count", inboundRule))
	var n int
	if _, err := fmt.Sscan(out, &n); err != nil {
		t.Fatalf("PowerShell printed %q", out)
	}
	return n
}

func powershell(t *testing.T, command string) string {
	t.Helper()
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "$ProgressPreference='SilentlyContinue'; "+command)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v: %s", cmd, err, out)
	}
	return strings.TrimSpace(string(out))
}

// adapter is another program's interface.
type adapter struct {
	tun.Device
	luid  winipcfg.LUID
	index int
	name  string
}

// openOther makes an interface that has nothing to do with Polynet, except that
// it uses Wintun too. metric is the interface's.
func openOther(t *testing.T, name string, metric uint32, addrs ...string) *adapter {
	t.Helper()
	requireSystem(t)
	tun.WintunTunnelType = "Other"
	dev, err := tun.CreateTUN(name, 1280)
	if err != nil {
		t.Fatal(err)
	}
	a := &adapter{Device: dev, luid: winipcfg.LUID(dev.(*tun.NativeTun).LUID()), name: name}
	t.Cleanup(func() {
		a.Close()
		waitGone(t, name, func() bool {
			row, err := a.luid.Interface()
			return err != nil || row.OperStatus != winipcfg.IfOperStatusUp
		})
	})
	row, err := a.luid.IPInterface(windows.AF_INET)
	if err != nil {
		t.Fatal(err)
	}
	a.index = int(row.InterfaceIndex)
	row.UseAutomaticMetric, row.Metric, row.DadTransmits = false, metric, 0
	if err := row.Set(); err != nil {
		t.Fatal(err)
	}
	for _, s := range addrs {
		if err := a.luid.AddIPAddress(prefix(s)); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

// route adds a route to the interface, and returns what removes it.
func (a *adapter) route(t *testing.T, dst netip.Prefix) (remove func()) {
	t.Helper()
	if err := a.luid.AddRoute(dst, netip.IPv4Unspecified(), 0); err != nil {
		t.Fatalf("add %v to %s: %v", dst, a.name, err)
	}
	var once sync.Once
	remove = func() {
		t.Helper()
		once.Do(func() {
			if err := a.luid.DeleteRoute(dst, netip.IPv4Unspecified()); err != nil {
				t.Errorf("remove %v from %s: %v", dst, a.name, err)
			}
		})
	}
	t.Cleanup(remove)
	return remove
}

// tunPackets are the IPv4 packets that come out of a TUN.
type tunPackets struct {
	ch chan []byte
}

// readPackets reads from the TUN until it is closed.
func readPackets(dev tun.Device) *tunPackets { return handlePackets(dev, func([]byte) {}) }

// reflectPackets does too, and sends each packet back with its addresses
// exchanged. So whoever connects to an address behind the TUN gets to the same
// port of the TUN's own address.
func reflectPackets(dev tun.Device) *tunPackets {
	return handlePackets(dev, func(p []byte) {
		if len(p) < 20 || p[0]>>4 != 4 {
			return
		}
		var src [4]byte
		copy(src[:], p[12:16])
		copy(p[12:16], p[16:20])
		copy(p[16:20], src[:])
		dev.Write([][]byte{p}, 0)
	})
}

func handlePackets(dev tun.Device, handle func(p []byte)) *tunPackets {
	p := &tunPackets{make(chan []byte, 10000)}
	go func() {
		defer close(p.ch)
		slab := make([]byte, 65536+2*tun.ReadPacketSpacing)
		packets := make([]tun.ReadPacket, dev.BatchSize())
		for {
			n, err := dev.Read(slab, packets)
			if err != nil {
				return
			}
			for _, x := range packets[:n] {
				b := slab[x.Offset : x.Offset+x.Size]
				select {
				case p.ch <- slices.Clone(b):
				default:
				}
				handle(b)
			}
		}
	}()
	return p
}

// next returns the first packet for which ok is true, or nil after limit.
func (p *tunPackets) next(limit time.Duration, ok func(*packet.Parsed) bool) *packet.Parsed {
	timeout := time.After(limit)
	for {
		select {
		case b, open := <-p.ch:
			if !open {
				return nil
			}
			q := new(packet.Parsed)
			if q.Decode(b); q.IPVersion == 4 && ok(q) {
				return q
			}
		case <-timeout:
			return nil
		}
	}
}

// checkEnters sends something to dst and checks whether it enters the TUN.
func (p *tunPackets) checkEnters(t *testing.T, dst netip.AddrPort, want bool) {
	t.Helper()
	conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(dst))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("probe")); err != nil {
		t.Fatal(err)
	}
	limit := 300 * time.Millisecond
	if want {
		limit = 3 * time.Second
	}
	if got := p.next(limit, func(q *packet.Parsed) bool { return q.Dst == dst }) != nil; got != want {
		t.Fatalf("UDP packet to %v entered the TUN = %t, want %t", dst, got, want)
	}
}

func TestSystemOpen(t *testing.T) {
	dev := openSystemTUN(t)
	iface, err := net.InterfaceByName(dev.Interface())
	if err != nil {
		t.Fatal(err)
	}
	if iface.Name != "Polynet" || iface.Index != dev.index || iface.Flags&net.FlagUp == 0 || iface.MTU != 1280 {
		t.Fatalf("unexpected interface %+v", iface)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		t.Fatal(err)
	}
	if len(addrs) != 1 || addrs[0].String() != netip.PrefixFrom(localIP, 32).String() {
		t.Errorf("addresses %v, want only %v", addrs, localIP)
	}
	for _, family := range []winipcfg.AddressFamily{windows.AF_INET, windows.AF_INET6} {
		row, err := dev.luid.IPInterface(family)
		if err != nil {
			t.Fatal(err)
		}
		if row.NLMTU != 1280 || row.UseAutomaticMetric || row.Metric != interfaceMetric || row.DadTransmits != 0 || row.RouterDiscoveryBehavior != winipcfg.RouterDiscoveryDisabled {
			t.Errorf("family %d: unexpected parameters %+v", family, row)
		}
	}
	// It can be used at once.
	l, err := net.Listen("tcp4", localIP.String()+":0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	// Leave a route installed so that the cleanup checks its removal too.
	peer := prefix("198.51.100.2/32")
	syncRoutes(t, dev, []netip.Prefix{peer})
	checkRoute(t, peer, dev.Interface())
}

func TestSystemSync(t *testing.T) {
	dev := openSystemTUN(t)
	packets := readPackets(dev)
	host, block := prefix("198.51.100.2/32"), prefix("198.51.100.4/30")
	want := []netip.Prefix{host, block}
	for range 2 {
		syncRoutes(t, dev, want)
		checkRoute(t, host, dev.Interface())
		checkRoute(t, block, dev.Interface())
	}
	packets.checkEnters(t, netip.AddrPortFrom(host.Addr(), 9), true)
	// Another program removes one.
	if err := dev.luid.DeleteRoute(host, netip.IPv4Unspecified()); err != nil {
		t.Fatal(err)
	}
	packets.checkEnters(t, netip.AddrPortFrom(host.Addr(), 9), false)
	syncRoutes(t, dev, want)
	checkRoute(t, host, dev.Interface())
	syncRoutes(t, dev, []netip.Prefix{block})
	checkRoute(t, host, "")
	checkRoute(t, block, dev.Interface())
	// Another program adds the same one, with another next hop.
	if err := dev.luid.DeleteRoute(block, forwardTable{dev}.nextHop(block)); err != nil {
		t.Fatal(err)
	}
	if err := dev.luid.AddRoute(block, netip.IPv4Unspecified(), 7); err != nil {
		t.Fatal(err)
	}
	syncRoutes(t, dev, []netip.Prefix{block})
	checkRoute(t, block, dev.Interface())
	syncRoutes(t, dev, nil)
	checkRoute(t, block, "")
	// Those of Windows itself stay: without the one to its address, nothing can
	// connect to the TUN.
	rows, err := readForwardRows()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rows, func(r forwardRow) bool { return r.index == dev.index && r.dst == netip.PrefixFrom(localIP, 32) }) {
		t.Error("the route to the TUN's own address is gone")
	}
}

// Every address of a block can be a device, the last one too.
func TestSystemLastAddress(t *testing.T) {
	dev := openSystemTUN(t)
	packets := readPackets(dev)
	block := prefix("198.51.100.4/30")
	syncRoutes(t, dev, []netip.Prefix{block})
	for a := block.Addr(); block.Contains(a); a = a.Next() {
		dst := netip.AddrPortFrom(a, 80)
		done := make(chan error, 1)
		go func() {
			c, err := net.DialTimeout("tcp4", dst.String(), 200*time.Millisecond)
			if err == nil {
				c.Close()
			}
			done <- err
		}()
		if packets.next(time.Second, func(q *packet.Parsed) bool { return q.Dst == dst && q.IPProto == ipproto.TCP }) == nil {
			t.Errorf("a connection to %v does not enter the TUN: %v", dst, <-done)
			continue
		}
		<-done
	}
}

func TestSystemMerge(t *testing.T) {
	dev := openSystemTUN(t)
	host := []netip.Prefix{prefix("198.51.100.2/32")}
	block := []netip.Prefix{prefix("198.51.100.2/31")}
	syncRoutes(t, dev, host)

	// Connecting a UDP socket makes Windows choose an address without sending
	// a packet.
	ctx := t.Context()
	var wg sync.WaitGroup
	wg.Go(func() {
		var good, wrong int
		for ctx.Err() == nil {
			conn, err := net.Dial("udp4", "198.51.100.2:9")
			if err != nil {
				t.Errorf("UDP route lookup: %v", err)
				return
			}
			src := conn.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
			conn.Close()
			if src == localIP {
				good++
			} else {
				wrong++
			}
		}
		t.Logf("UDP lookups using the TUN: %d, other interfaces: %d", good, wrong)
		if wrong != 0 || good < 100 {
			t.Error("expected at least 100 lookups and all of them to use the TUN")
		}
	})
	t.Cleanup(wg.Wait)

	for range 300 {
		syncRoutes(t, dev, block)
		syncRoutes(t, dev, host)
	}
}

func TestSystemConflict(t *testing.T) {
	host, block := prefix("198.51.100.5/32"), prefix("198.51.100.4/30")
	other := openOther(t, "pnother", 5, "10.77.0.1/24")
	dev := openSystemTUN(t)
	packets := readPackets(dev)
	dst := netip.AddrPortFrom(host.Addr(), 9)
	for _, tc := range []struct {
		name         string
		theirs, want netip.Prefix
		conflicts    []problem.Problem
	}{
		{"same host", host, host, []problem.Problem{conflict(host, "pnother")}},
		{"same subnet", block, block, []problem.Problem{conflict(block, "pnother")}},
		{"more specific", host, block, []problem.Problem{conflict(host, "pnother")}},
		{"broader", block, host, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := []netip.Prefix{tc.want}
			owner := func(ours bool) {
				t.Helper()
				if tc.theirs != tc.want {
					checkRoute(t, tc.want, dev.Interface())
				} else if ours {
					checkRoute(t, tc.want, dev.Interface())
				} else {
					checkRoute(t, tc.want, "pnother")
				}
			}
			// They have it first, and give it up later.
			remove := other.route(t, tc.theirs)
			syncRoutes(t, dev, want, tc.conflicts...)
			checkRoute(t, tc.theirs, "pnother")
			owner(false)
			packets.checkEnters(t, dst, tc.conflicts == nil)
			syncRoutes(t, dev, nil)
			checkRoute(t, tc.theirs, "pnother")
			syncRoutes(t, dev, want, tc.conflicts...)
			remove()
			syncRoutes(t, dev, want)
			owner(true)
			packets.checkEnters(t, dst, true)

			// They come later. Windows lets both have it.
			remove = other.route(t, tc.theirs)
			syncRoutes(t, dev, want, tc.conflicts...)
			owner(false)
			packets.checkEnters(t, dst, tc.conflicts == nil)
			remove()
			syncRoutes(t, dev, want)
			owner(true)
			syncRoutes(t, dev, nil)
		})
	}
	t.Run("a LAN", func(t *testing.T) {
		lan := prefix("10.77.0.0/24")
		syncRoutes(t, dev, []netip.Prefix{lan}, conflict(lan, "pnother"))
		checkRoute(t, lan, "pnother")
		// Not the broadcast address, which has a route of its own.
		wide := prefix("10.77.0.0/16")
		syncRoutes(t, dev, []netip.Prefix{wide}, conflict(lan, "pnother"))
		// The address of this device in the LAN is no conflict.
		own := prefix("10.77.0.1/32")
		syncRoutes(t, dev, []netip.Prefix{own})
		checkRoute(t, own, "")
		syncRoutes(t, dev, nil)
	})
}

func TestSystemCheckRange(t *testing.T) {
	requireSystem(t)
	checkRangeError(t, CheckRange(testRange, nil), testRange, "")
	other := openOther(t, "pnother", 5)
	remove := other.route(t, prefix("198.19.0.3/32"))
	checkRangeError(t, CheckRange(testRange, nil), testRange, "pnother")
	remove()

	// Another program has the TUN's address.
	if err := other.luid.AddIPAddress(netip.PrefixFrom(localIP, 32)); err != nil {
		t.Fatal(err)
	}
	checkRangeError(t, CheckRange(testRange, nil), testRange, "pnother")
	if dev, err := Open(localIP, 1280, testRange, "", nil); err == nil {
		dev.Close()
		t.Error("opened a TUN with another interface's address")
	} else {
		t.Log(err)
	}
	if row, err := adapterRow(); err == nil && row.OperStatus == winipcfg.IfOperStatusUp {
		t.Error("the interface is still there after Open failed")
	}
	if err := other.luid.DeleteIPAddress(netip.PrefixFrom(localIP, 32)); err != nil {
		t.Fatal(err)
	}

	// Another daemon runs.
	dev := openSystemTUN(t)
	checkRangeError(t, CheckRange(testRange, nil), testRange, dev.Interface())
}

// Another program's interface with our name keeps it, even though Wintun would
// rename it.
func TestSystemNameTaken(t *testing.T) {
	other := openOther(t, "polynet", 5)
	dev := openSystemTUN(t)
	row, err := other.luid.Interface()
	if err != nil {
		t.Fatal(err)
	}
	if row.Alias() != "polynet" || dev.Interface() != "Polynet 2" {
		t.Errorf("the other interface is called %q now, and ours %q", row.Alias(), dev.Interface())
	}
}

func TestSystemRenamed(t *testing.T) {
	dev := openSystemTUN(t)
	if out, err := exec.Command("netsh.exe", "interface", "set", "interface", "name="+dev.Interface(), "newname=pn renamed").CombinedOutput(); err != nil {
		t.Fatalf("netsh: %v: %s, for %q", err, out, dev.Interface())
	}
	if got := dev.Interface(); got != "pn renamed" {
		t.Errorf("Interface = %q", got)
	}
	peer := prefix("198.51.100.2/32")
	syncRoutes(t, dev, []netip.Prefix{peer})
	checkRoute(t, peer, "pn renamed")
}

// turnOff does what the user can do in Windows's settings.
func turnOff(t *testing.T) {
	t.Helper()
	if out, err := exec.Command("netsh.exe", "interface", "set", "interface", "name=Polynet", "admin=disabled").CombinedOutput(); err != nil {
		t.Fatalf("netsh: %v: %s", err, out)
	}
}

// The user turns the interface off while another process has the TUN. Whether
// that one notices and closes the TUN, or is killed, the next one works.
func TestSystemTurnedOff(t *testing.T) {
	for _, mode := range []string{"close", "kill"} {
		t.Run(mode, func(t *testing.T) {
			h := startHelper(t, mode)
			turnOff(t)
			if mode == "kill" {
				h.kill(t)
			} else if err := h.wait(); err != nil {
				t.Errorf("the other process: %v", err)
			}
			dev := openSystemTUN(t)
			peer := prefix("198.51.100.2/32")
			syncRoutes(t, dev, []netip.Prefix{peer})
			readPackets(dev).checkEnters(t, netip.AddrPortFrom(peer.Addr(), 9), true)
		})
	}
}

// closeAfterRemoval waits until Windows has removed the TUN, closes it, and
// checks that this did not close anything else: a handle that is opened now can
// get the number of the one that Wintun's driver has closed.
func closeAfterRemoval(t *testing.T, dev *TUN) {
	for range readPackets(dev).ch {
	}
	var events []windows.Handle
	for range 300 {
		h, err := windows.CreateEvent(nil, 0, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, h)
	}
	if err := dev.Close(); err != nil {
		t.Error(err)
	}
	for _, h := range events {
		if err := windows.SetEvent(h); err != nil {
			t.Errorf("closing the TUN closed another handle: %v", err)
		}
	}
}

// openDisconnected makes an interface that is not connected: Wintun connects one
// when a program starts to read from it.
func openDisconnected(t *testing.T, name string) winipcfg.LUID {
	t.Helper()
	dll := windows.NewLazyDLL("wintun.dll")
	name16, type16 := windows.StringToUTF16Ptr(name), windows.StringToUTF16Ptr("Other")
	handle, _, err := dll.NewProc("WintunCreateAdapter").Call(uintptr(unsafe.Pointer(name16)), uintptr(unsafe.Pointer(type16)), 0)
	if handle == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() { dll.NewProc("WintunCloseAdapter").Call(handle) })
	var luid winipcfg.LUID
	dll.NewProc("WintunGetAdapterLUID").Call(handle, uintptr(unsafe.Pointer(&luid)))
	return luid
}

// Windows keeps the routes of an interface that is not connected, and does not
// use them.
func TestSystemNotConnected(t *testing.T) {
	requireSystem(t)
	luid, dst := openDisconnected(t, "pndown"), prefix("198.51.100.4/30")
	if err := luid.AddRoute(dst, netip.IPv4Unspecified(), 0); err != nil {
		t.Fatal(err)
	}
	if err := luid.AddRoute(prefix("198.19.0.4/32"), netip.IPv4Unspecified(), 0); err != nil {
		t.Fatal(err)
	}
	dev := openSystemTUN(t)
	syncRoutes(t, dev, []netip.Prefix{dst})
	checkRoute(t, dst, dev.Interface())
	readPackets(dev).checkEnters(t, netip.AddrPortFrom(dst.Addr(), 9), true)
}

// TestSystemHelper is what startHelper runs in another process.
func TestSystemHelper(t *testing.T) {
	mode := os.Getenv("POLYNET_SYSTEST_HELPER")
	if mode == "" {
		t.Skip("only for startHelper")
	}
	dev, err := Open(localIP, 1280, testRange, testSearch, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dev.Sync([]netip.Prefix{testRange, prefix("198.51.100.2/32")}); err != nil {
		t.Fatal(err)
	}
	if err := dev.SetInbound(true); err != nil {
		t.Fatal(err)
	}
	if err := dev.PermitOwn([]netip.AddrPort{netip.MustParseAddrPort("198.51.100.2:80")}, nil); err != nil {
		t.Fatal(err)
	}
	fmt.Println("READY")
	if mode == "close" {
		closeAfterRemoval(t, dev)
		return
	}
	time.Sleep(time.Minute)
}

// helper is another process that has the TUN.
type helper struct {
	cmd  *exec.Cmd
	done chan error // gets what Wait returns
}

// startHelper starts one. In the mode "close" it closes the TUN and ends when
// Windows removes the interface. In the mode "kill" it only waits to be killed.
func startHelper(t *testing.T, mode string) *helper {
	t.Helper()
	requireSystem(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestSystemHelper$", "-test.v")
	cmd.Env = append(os.Environ(), "POLYNET_SYSTEST_HELPER="+mode)
	cmd.Stderr = t.Output()
	r, w := io.Pipe()
	cmd.Stdout = io.MultiWriter(t.Output(), w)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h := &helper{cmd, make(chan error, 1)}
	go func() {
		h.done <- cmd.Wait()
		w.Close()
	}()
	t.Cleanup(func() { cmd.Process.Kill() })
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		if lines.Text() == "READY" {
			go io.Copy(io.Discard, r)
			return h
		}
	}
	t.Fatal("the other process did not open the TUN")
	return nil
}

func (h *helper) kill(t *testing.T) {
	t.Helper()
	if err := h.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
}

func (h *helper) wait() error {
	select {
	case err := <-h.done:
		return err
	case <-time.After(10 * time.Second):
		return errors.New("still running")
	}
}

func TestSystemTUNKilled(t *testing.T) {
	h := startHelper(t, "kill")
	if n := firewallRules(t); n != 1 {
		t.Fatalf("%d firewall rules, want 1", n)
	}
	// It cannot be opened twice.
	if dev, err := Open(localIP, 1280, testRange, "", nil); err == nil {
		dev.Close()
		t.Error("two processes have the TUN")
	}
	if rules := filterRules(t); len(rules) != 2 {
		t.Errorf("rules for its own connections: %q, want one against them and one exception", rules)
	}
	h.kill(t)
	waitGone(t, "a rule of the killed process", func() bool { return len(filterRules(t)) == 0 })
	began := time.Now()
	dev := openSystemTUN(t)
	t.Logf("open again after %v", time.Since(began).Round(time.Millisecond))
	if dev.Interface() != "Polynet" {
		t.Errorf("the interface is called %q", dev.Interface())
	}
	checkRoute(t, prefix("198.51.100.2/32"), "")
	if n := firewallRules(t); n != 0 {
		t.Errorf("%d firewall rules are left", n)
	}
	peer := prefix("198.51.100.3/32")
	syncRoutes(t, dev, []netip.Prefix{peer})
	checkRoute(t, peer, "Polynet")
}

func TestSystemPhysicalInterface(t *testing.T) {
	dev := openSystemTUN(t)
	physical := dev.PhysicalInterface()
	if physical == 0 {
		t.Skip("this machine has no default route")
	}
	check := func(when string) {
		t.Helper()
		if got := dev.PhysicalInterface(); got != physical {
			t.Errorf("%s: physical interface %d, want %d", when, got, physical)
		}
		if ok, err := dev.DefaultRoute(); !ok || err != nil {
			t.Errorf("%s: DefaultRoute = %t, %v", when, ok, err)
		}
	}
	check("at first")
	// A VPN for all traffic.
	vpn := openOther(t, "pnvpn", 1, "10.78.0.1/32")
	vpn.route(t, prefix("0.0.0.0/0"))
	details, err := netmon.DefaultRoute()
	if err != nil || details.InterfaceIndex != vpn.index {
		t.Errorf("Windows prefers %+v, %v, want the VPN: this test is not about anything", details, err)
	}
	check("with a VPN")
	service, servers, err := dev.dhcpServers()
	if err != nil || service == "" {
		t.Errorf("DHCP servers of %q: %v, %v", service, servers, err)
	}
	t.Logf("DNS servers from DHCP: %v", servers)
}

// Without any default route there is no physical interface to use.
func TestSystemNoDefaultRoute(t *testing.T) {
	dev := openSystemTUN(t)
	restore := removeDefaultRoutes(t)
	defer restore()
	if i := dev.PhysicalInterface(); i != 0 {
		t.Errorf("physical interface %d", i)
	}
	if ok, err := dev.DefaultRoute(); ok || err != nil {
		t.Errorf("DefaultRoute = %t, %v", ok, err)
	}
	checkSignal(t, dev, "default route back", restore)
	if ok, err := dev.DefaultRoute(); !ok || err != nil {
		t.Errorf("then DefaultRoute = %t, %v", ok, err)
	}
}

// TestSystemManyRoutes has as many routes as a large network has devices. It
// logs how long a Sync takes.
func TestSystemManyRoutes(t *testing.T) {
	dev := openSystemTUN(t)
	var many []netip.Prefix
	for i := range 1000 {
		many = append(many, netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64, byte(i >> 8), byte(i)}), 32))
	}
	// Whoever waits for Sync never misses the default route.
	physical := dev.PhysicalInterface()
	ctx := t.Context()
	var wg sync.WaitGroup
	wg.Go(func() {
		reads := 0
		for ; ctx.Err() == nil; reads++ {
			dev.WaitRoutes()
			details, err := netmon.DefaultRoute()
			if err != nil || details.InterfaceIndex != physical {
				t.Errorf("default route %+v, %v, want interface %d", details, err, physical)
			}
			time.Sleep(3 * time.Millisecond)
		}
		t.Logf("%d reads of the default route", reads)
	})
	t.Cleanup(wg.Wait)
	for _, want := range [][]netip.Prefix{many, many[500:], nil} {
		began := time.Now()
		syncRoutes(t, dev, want)
		t.Logf("Sync with %d routes took %v", len(want), time.Since(began).Round(time.Millisecond))
		routes, err := readRoutes()
		if err != nil {
			t.Fatal(err)
		}
		if m := missing(want, routes, dev.index); len(m) != 0 {
			t.Errorf("%d routes are missing", len(m))
		}
		if n := len(slices.DeleteFunc(routes, func(r entry) bool { return r.index != dev.index })); n != len(want) {
			t.Errorf("%d routes to the TUN, want %d", n, len(want))
		}
	}
}

func TestSystemLAN(t *testing.T) {
	other := openOther(t, "pnother", 5, "10.77.0.1/24", "10.79.0.1/32")
	dev := openSystemTUN(t)
	syncRoutes(t, dev, []netip.Prefix{prefix("198.51.100.0/30")})
	lan, err := dev.LAN()
	if err != nil {
		t.Fatal(err)
	}
	t.Log(lan)
	if !slices.Contains(lan, prefix("10.77.0.0/24")) || slices.Contains(lan, prefix("10.79.0.1/32")) ||
		slices.Contains(lan, netip.PrefixFrom(localIP, 32)) || slices.Contains(lan, prefix("198.51.100.0/30")) {
		t.Errorf("LAN = %v", lan)
	}
	if err := other.luid.DeleteIPAddress(prefix("10.77.0.1/24")); err != nil {
		t.Fatal(err)
	}
	if lan, err := dev.LAN(); err != nil || slices.Contains(lan, prefix("10.77.0.0/24")) {
		t.Errorf("LAN = %v, %v after the address is gone", lan, err)
	}
}

// TestSystemInbound has a device in a network connect to another program on
// this computer.
func TestSystemInbound(t *testing.T) {
	dev := openSystemTUN(t)
	packets := readPackets(dev)
	peer := netip.MustParseAddr("198.51.100.2")
	syncRoutes(t, dev, []netip.Prefix{netip.PrefixFrom(peer, 32)})
	port := listenElsewhere(t)
	knock := func(from uint16) bool {
		t.Helper()
		src, dst := netip.AddrPortFrom(peer, from), netip.AddrPortFrom(localIP, port)
		if _, err := dev.Write([][]byte{syn(src, dst)}, 0); err != nil {
			t.Fatal(err)
		}
		q := packets.next(time.Second, func(q *packet.Parsed) bool { return q.Src == dst && q.Dst == src })
		return q != nil && q.IsTCPSyn() == false && q.TCPFlags&packet.TCPSynAck == packet.TCPSynAck
	}
	set := func(open bool) {
		t.Helper()
		began := time.Now()
		if err := dev.SetInbound(open); err != nil {
			t.Fatal(err)
		}
		t.Logf("SetInbound(%t) took %v", open, time.Since(began).Round(time.Millisecond))
	}
	if knock(1001) {
		t.Error("connected at first")
	}
	for i := range uint16(2) {
		set(true)
		set(true) // again changes nothing
		if n := firewallRules(t); n != 1 {
			t.Errorf("%d firewall rules, want 1", n)
		}
		if !knock(2001 + i) {
			t.Error("cannot connect while inbound is open")
		}
		set(false)
		set(false)
		if n := firewallRules(t); n != 0 {
			t.Errorf("%d firewall rules, want none", n)
		}
		if knock(3001 + i) {
			t.Error("connected after inbound was closed")
		}
	}
	set(true) // for the cleanup to remove
}

// listenElsewhere has another program listen, and returns the port.
func listenElsewhere(t *testing.T) uint16 {
	t.Helper()
	// Windows blocks each program that it sees listen for the first time and
	// that nobody allows, with a rule that wins over ours. It makes none for
	// its own services, and those listen already.
	l, err := net.Listen("tcp4", ":0")
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	const rpc = 135 // the RPC endpoint mapper
	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", rpc), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	return rpc
}

func syn(src, dst netip.AddrPort) []byte {
	const tcpHeader = 20
	b := make([]byte, tcpHeader)
	b[0], b[1] = byte(src.Port()>>8), byte(src.Port())
	b[2], b[3] = byte(dst.Port()>>8), byte(dst.Port())
	b[12], b[13] = tcpHeader/4<<4, byte(packet.TCPSyn)
	b[14] = 0x20 // window
	p := packet.Generate(packet.IP4Header{IPProto: ipproto.TCP, Src: src.Addr(), Dst: dst.Addr()}, b)
	sum := uint32(ipproto.TCP) + tcpHeader
	for i := 12; i < len(p); i += 2 { // the addresses and the header
		sum += uint32(p[i])<<8 | uint32(p[i+1])
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	p[20+16], p[20+17] = byte(^sum>>8), byte(^sum)
	return p
}

// TestSystemWatch: another program's changes cause a signal, our own do not.
func TestSystemWatch(t *testing.T) {
	dev := openSystemTUN(t)
	// It keeps an address: Windows takes a second or more to remove the last
	// one, and then gives the interface another.
	other := openOther(t, "pnother", 5, "10.77.0.1/24")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Run("routes", func(t *testing.T) {
		dst := prefix("203.0.113.0/24")
		var remove func()
		checkSignal(t, dev, "route added", func() { remove = other.route(t, dst) })
		checkSignal(t, dev, "route removed", func() { remove() })
	})
	t.Run("addresses", func(t *testing.T) {
		for _, a := range []string{"192.0.2.1/24", "2001:db8::1/64"} {
			checkSignal(t, dev, a+" added", func() { must(other.luid.AddIPAddress(prefix(a))) })
			checkSignal(t, dev, a+" removed", func() { must(other.luid.DeleteIPAddress(prefix(a))) })
		}
	})
	t.Run("interfaces", func(t *testing.T) {
		var third *adapter
		quiet(t, dev)
		third = openOther(t, "pnthird", 5)
		select {
		case <-dev.Changed():
		case <-time.After(3 * time.Second):
			t.Error("interface added: no signal")
		}
		quiet(t, dev)
		began := time.Now()
		must(third.Close()) // Wintun takes up to two seconds for this
		closed := time.Now()
		select {
		case <-dev.Changed():
			t.Logf("interface removed: closing it took %v, a signal %v later", closed.Sub(began).Round(time.Millisecond), time.Since(closed).Round(time.Millisecond))
		case <-time.After(time.Second):
			t.Error("interface removed: no signal")
		}
	})
	t.Run("own", func(t *testing.T) {
		var many []netip.Prefix
		for i := range 500 {
			many = append(many, netip.PrefixFrom(netip.AddrFrom4([4]byte{100, 64, byte(i >> 8), byte(i)}), 32))
		}
		checkQuiet(t, dev, "routes added", func() { syncRoutes(t, dev, many) })
		checkQuiet(t, dev, "routes changed", func() { syncRoutes(t, dev, many[250:]) })
		checkQuiet(t, dev, "routes removed", func() { syncRoutes(t, dev, nil) })
		checkQuiet(t, dev, "firewall", func() { must(dev.SetInbound(true)); must(dev.SetInbound(false)) })
	})
	// Another program removes routes of ours. The next Sync puts them back,
	// and that is no change.
	t.Run("removed routes", func(t *testing.T) {
		peers := []netip.Prefix{prefix("198.51.100.2/32"), prefix("198.51.100.4/30")}
		syncRoutes(t, dev, peers)
		for _, p := range peers {
			checkSignal(t, dev, p.String()+" removed", func() {
				must(dev.luid.DeleteRoute(p, forwardTable{dev}.nextHop(p)))
			})
			checkRoute(t, p, "")
			checkQuiet(t, dev, p.String()+" put back", func() { syncRoutes(t, dev, peers) })
			checkRoute(t, p, dev.Interface())
		}
	})
	if dev.Slept() {
		t.Error("it did not sleep")
	}
}

// The VM cannot sleep. This only checks that the clocks run together.
func TestSystemAsleep(t *testing.T) {
	requireSystem(t)
	first, err := asleep()
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		time.Sleep(50 * time.Millisecond)
		now, err := asleep()
		if err != nil {
			t.Fatal(err)
		}
		if d := now - first; d < -50*time.Millisecond || d > 50*time.Millisecond {
			t.Fatalf("%v of sleep in a second without any", d)
		}
	}
	t.Logf("asleep for %v since the start", first)
}

// allowTests lets this program listen. Windows has added rules to block it if it
// did so before.
func allowTests(t *testing.T) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Without exit 0, PowerShell fails if there are none.
	powershell(t, fmt.Sprintf("Get-NetFirewallApplicationFilter -Program '%s' -ea 0 | Get-NetFirewallRule | Remove-NetFirewallRule; exit 0", program))
	const name = "Polynet system tests"
	if err := winfirewall.Add(winfirewall.Rule{Name: name, Program: program}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := winfirewall.Remove(name); err != nil {
			t.Error(err)
		}
	})
}

// TestSystemThroughput sends data over one TCP connection through the TUN and
// back, as the trial recorded in ADR-042 did: this computer talks to itself. It
// does so with and without the rules for its own connections, in turn.
func TestSystemThroughput(t *testing.T) {
	dev := openGuardedTUN(t)
	allowTests(t)
	if err := dev.SetInbound(true); err != nil {
		t.Fatal(err)
	}
	peer := netip.MustParseAddr("198.51.100.2")
	syncRoutes(t, dev, []netip.Prefix{netip.PrefixFrom(peer, 32)})
	reflectPackets(dev)
	if err := dev.own.close(); err != nil { // the loop below makes new ones
		t.Fatal(err)
	}
	l, err := net.Listen("tcp4", localIP.String()+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	dst := netip.AddrPortFrom(peer, uint16(l.Addr().(*net.TCPAddr).Port))
	measure := func() float64 {
		t.Helper()
		received := make(chan int64, 1)
		go func() {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
			n, _ := io.Copy(io.Discard, c)
			received <- n
		}()
		c, err := net.DialTimeout("tcp4", dst.String(), 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		b, began := make([]byte, 1<<20), time.Now()
		for time.Since(began) < 2*time.Second {
			if _, err := c.Write(b); err != nil {
				t.Fatal(err)
			}
		}
		c.Close()
		n := <-received
		return float64(n) * 8 / time.Since(began).Seconds() / 1e9
	}
	var speeds [2][]float64 // without and with the rules
	for i := range 12 {
		with := []int{0, 1, 1, 0}[i%4] // neither always comes first
		own, err := blockOwn(dev.luid)
		if err != nil {
			t.Fatal(err)
		}
		dev.own = own
		if err := dev.PermitOwn([]netip.AddrPort{dst}, nil); err != nil {
			t.Fatal(err)
		}
		if with == 0 {
			own.close()
		}
		speeds[with] = append(speeds[with], measure())
		if err := own.close(); err != nil {
			t.Fatal(err)
		}
	}
	for i, what := range []string{"without", "with"} {
		slices.Sort(speeds[i])
		t.Logf("%s the rules for its own connections: median %.2f Gbit/s of %.2f", what, (speeds[i][2]+speeds[i][3])/2, speeds[i])
	}
}
