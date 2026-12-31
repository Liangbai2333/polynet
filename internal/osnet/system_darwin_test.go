//go:build systest

package osnet

import (
	"errors"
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

	"github.com/tailscale/wireguard-go/tun"

	"github.com/liangbai2333/polynet/internal/problem"
)

// Run only in a disposable macOS VM. These tests change the routing table.
func requireSystem(t *testing.T) {
	t.Helper()
	if os.Getenv("POLYNET_SYSTEST") != "1" || os.Geteuid() != 0 {
		t.Skip("requires POLYNET_SYSTEST=1 and root in a disposable VM")
	}
}

func openSystemTUN(t *testing.T) *TUN {
	t.Helper()
	requireSystem(t)
	if err := CheckRange(testRange, nil); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelDebug}))
	dev, err := Open(localIP, 1280, testRange, testSearch, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
		// The kernel may detach the interface asynchronously.
		deadline := time.Now().Add(3 * time.Second)
		for {
			s, err := readState()
			if err == nil && s.names[dev.index] == "" && !slices.ContainsFunc(s.routes, func(r entry) bool {
				return r.index == dev.index
			}) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("interface %s or its routes survived Close (read error: %v)", dev.Interface(), err)
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	return dev
}

// Use the system tool to simulate changes made by another program.
// An explicit /32 netmask and a host route are different keys on Darwin.
func changeRoute(t *testing.T, op string, r entry) {
	t.Helper()
	iface, err := net.InterfaceByIndex(r.index)
	if err != nil {
		t.Fatal(err)
	}
	kind, target := "-inet", r.dst.String()
	if r.host {
		kind, target = "-host", r.dst.Addr().String()
	}
	args := []string{"-n", op, kind, target, "-interface", iface.Name}
	if r.scoped {
		args = append(args, "-ifscope", iface.Name)
	}
	cmd := exec.Command("/sbin/route", args...)
	check := func(want bool) {
		t.Helper()
		rows, err := readRoutes()
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(rows, r) != want {
			t.Fatalf("%s: expected route present = %t", cmd, want)
		}
	}
	check(op == "delete")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v: %s", cmd, err, out)
	}
	check(op == "add")
}

func loopback(t *testing.T, dst netip.Prefix) entry {
	t.Helper()
	lo, err := net.InterfaceByName("lo0")
	if err != nil {
		t.Fatal(err)
	}
	return on(dst, lo.Index)
}

func installRoute(t *testing.T, r entry) func() {
	t.Helper()
	changeRoute(t, "add", r)
	removed := false
	remove := func() {
		t.Helper()
		if !removed {
			changeRoute(t, "delete", r)
			removed = true
		}
	}
	t.Cleanup(remove)
	return remove
}

func TestSystemOpen(t *testing.T) {
	dev := openSystemTUN(t)
	iface, err := net.InterfaceByName(dev.Interface())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(iface.Name, "utun") || iface.Flags&net.FlagUp == 0 || iface.MTU != 1280 {
		t.Fatalf("unexpected interface %s, flags %v, MTU %d", iface.Name, iface.Flags, iface.MTU)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		t.Fatal(err)
	}
	self := netip.PrefixFrom(localIP, 32)
	if !slices.ContainsFunc(addrs, func(a net.Addr) bool { return a.String() == self.String() }) {
		t.Fatalf("missing address %v on %s", self, iface.Name)
	}
	checkRoute(t, self, iface.Name)
	// Leave a route installed so the cleanup checks both removals.
	peer := prefix("100.64.0.2/32")
	syncRoutes(t, dev, []netip.Prefix{peer})
	checkRoute(t, peer, iface.Name)
}

func TestSystemLANPointToPoint(t *testing.T) {
	dev := openSystemTUN(t)
	for _, tc := range []struct {
		name, addr, peer, option string
		network                  netip.Prefix
	}{
		{"alias", "10.66.0.2/24", "10.66.0.2", "alias", prefix("10.66.0.0/24")},
		{"implicit mask", "10.67.0.1", "10.67.0.2", "up", prefix("10.0.0.0/8")},
		{"covers fakeip", "198.18.0.1/15", "198.18.0.1", "up", prefix("198.18.0.0/15")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other, err := tun.CreateTUN("utun", 1280)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := other.Close(); err != nil {
					t.Error(err)
				}
			})
			name, err := other.Name()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("/sbin/ifconfig", name, "inet", tc.addr, tc.peer, tc.option)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s: %v: %s", cmd, err, out)
			}
			iface, err := net.InterfaceByName(name)
			if err != nil {
				t.Fatal(err)
			}
			check := func(want bool) {
				t.Helper()
				got, err := dev.LAN()
				if err != nil || slices.Contains(got, tc.network) != want {
					t.Fatalf("LAN = %v, %v, want %v present = %t", got, err, tc.network, want)
				}
			}
			checkRoute(t, prefix(tc.peer+"/32"), name)
			checkRoute(t, tc.network, "")
			check(false)
			remove := installRoute(t, on(tc.network, iface.Index))
			check(true)
			remove()
			check(false)
		})
	}
}

func TestSystemSync(t *testing.T) {
	dev := openSystemTUN(t)
	host, block := prefix("100.64.0.2/32"), prefix("100.64.0.4/30")
	want := []netip.Prefix{host, block}
	for range 2 {
		syncRoutes(t, dev, want)
		checkRoute(t, host, dev.Interface())
		checkRoute(t, block, dev.Interface())
	}
	changeRoute(t, "delete", on(host, dev.index))
	syncRoutes(t, dev, want)
	checkRoute(t, host, dev.Interface())
	syncRoutes(t, dev, []netip.Prefix{block})
	checkRoute(t, host, "")
	checkRoute(t, block, dev.Interface())
	syncRoutes(t, dev, nil)
	checkRoute(t, block, "")
	checkRoute(t, netip.PrefixFrom(localIP, 32), dev.Interface())
}

func TestSystemMerge(t *testing.T) {
	dev := openSystemTUN(t)
	host := []netip.Prefix{prefix("100.64.0.2/32")}
	block := []netip.Prefix{prefix("100.64.0.2/31")}
	syncRoutes(t, dev, host)

	// UDP connect asks the kernel to select a source address without
	// sending a packet. Stop probing before the TUN cleanup closes it.
	ctx := t.Context()
	var wg sync.WaitGroup
	wg.Go(func() {
		var good, wrong int
		for ctx.Err() == nil {
			conn, err := net.Dial("udp4", "100.64.0.2:9")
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
	requireSystem(t)
	host, block := prefix("100.64.0.5/32"), prefix("100.64.0.4/30")
	for _, tc := range []struct {
		name        string
		other, want netip.Prefix
		conflicts   []problem.Problem
	}{
		{"same host", host, host, []problem.Problem{conflict(host, "lo0")}},
		{"same subnet", block, block, []problem.Problem{conflict(block, "lo0")}},
		{"more specific", host, block, []problem.Problem{conflict(host, "lo0")}},
		{"broader", block, host, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remove := installRoute(t, loopback(t, tc.other))
			dev := openSystemTUN(t)
			want := []netip.Prefix{tc.want}
			syncRoutes(t, dev, want, tc.conflicts...)
			checkRoute(t, tc.other, "lo0")
			if tc.other != tc.want {
				checkRoute(t, tc.want, dev.Interface())
			}
			syncRoutes(t, dev, nil)
			checkRoute(t, tc.other, "lo0")
			syncRoutes(t, dev, want, tc.conflicts...)
			remove()
			syncRoutes(t, dev, want)
			checkRoute(t, tc.want, dev.Interface())
		})
	}
}

func TestSystemCheckRange(t *testing.T) {
	requireSystem(t)
	checkRangeError(t, CheckRange(testRange, nil), testRange, "")
	remove := installRoute(t, loopback(t, prefix("198.19.0.3/32")))
	checkRangeError(t, CheckRange(testRange, nil), testRange, "lo0")
	remove()
	dev := openSystemTUN(t)
	checkRangeError(t, CheckRange(testRange, nil), testRange, dev.Interface())
}

// Check the packet path as well as the table. Only count IPv4 UDP to dst.
func checkTUNPacket(t *testing.T, dev *TUN, dst netip.Addr, want bool) {
	t.Helper()
	conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(dst, 9)))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("probe")); err != nil {
		t.Fatal(err)
	}
	if err := dev.File().SetReadDeadline(time.Now().Add(250 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	slab := make([]byte, 65536)
	packets := make([]tun.ReadPacket, dev.BatchSize())
	got := false
	for !got {
		n, err := dev.Read(slab, packets)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range packets[:n] {
			b := slab[p.Offset : p.Offset+p.Size]
			if len(b) >= 20 && b[0]>>4 == 4 && b[9] == 17 && [4]byte(b[16:20]) == dst.As4() {
				got = true
			}
		}
	}
	if got != want {
		t.Fatalf("UDP packet to %s entered the TUN = %t, want %t", dst, got, want)
	}
}

func TestSystemMaskRoute(t *testing.T) {
	requireSystem(t)
	host := prefix("100.64.0.5/32")
	want := []netip.Prefix{host}
	mask := loopback(t, host)
	mask.host = false
	for _, tc := range []struct {
		name      string
		want      []netip.Prefix
		conflicts []problem.Problem
	}{
		{"still wanted", want, []problem.Problem{conflict(host, "lo0")}},
		{"no longer wanted", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dev := openSystemTUN(t)
			syncRoutes(t, dev, want)
			checkRoute(t, host, dev.Interface())
			remove := installRoute(t, mask)
			checkTUNPacket(t, dev, host.Addr(), true)
			syncRoutes(t, dev, tc.want, tc.conflicts...)
			checkRoute(t, host, "lo0")
			checkTUNPacket(t, dev, host.Addr(), false)
			remove()
			syncRoutes(t, dev, want)
			checkRoute(t, host, dev.Interface())
			checkTUNPacket(t, dev, host.Addr(), true)
		})
	}
}

func TestSystemScopedRoute(t *testing.T) {
	dev := openSystemTUN(t)
	host := prefix("100.64.0.5/32")
	scoped := loopback(t, host)
	scoped.scoped = true
	installRoute(t, scoped)
	syncRoutes(t, dev, []netip.Prefix{host})
	checkTUNPacket(t, dev, host.Addr(), true)
	syncRoutes(t, dev, nil)
	checkRoute(t, host, "lo0")
}
