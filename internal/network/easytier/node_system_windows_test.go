//go:build systest

package easytier_test

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/windows"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/network/easytier"
	"github.com/liangbai2333/polynet/internal/network/easytier/easytiertest"
	"github.com/liangbai2333/polynet/internal/osnet"
	"github.com/liangbai2333/polynet/internal/winfirewall"
)

// TestSystemNodeBehindTUN connects to a configured node that is behind the TUN,
// as one in another of the user's networks is. It runs the real EasyTier core at
// both ends. Run it only in a disposable Windows VM, with wintun.dll next to the
// test program.
func TestSystemNodeBehindTUN(t *testing.T) {
	if os.Getenv("POLYNET_SYSTEST") != "1" || !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("requires POLYNET_SYSTEST=1 and an administrator in a disposable VM")
	}
	allowTests(t)
	local, peer := netip.MustParseAddr("198.18.9.1"), netip.MustParseAddr("198.18.9.30")
	log := slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelError}))
	dev, err := osnet.Open(local, 1280, netip.MustParsePrefix("198.18.9.0/24"), "", log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	})
	if conflicts, err := dev.Sync([]netip.Prefix{netip.PrefixFrom(peer, 32)}); err != nil || len(conflicts) != 0 {
		t.Fatal(conflicts, err)
	}
	if err := dev.SetInbound(true); err != nil {
		t.Fatal(err)
	}
	go reflect(dev)

	for _, scheme := range []string{"tcp", "udp"} {
		t.Run(scheme, func(t *testing.T) {
			// Not at all addresses: over UDP, the node's answers then often do not
			// come back through the TUN, with and without rules.
			hub := node(t, "hub", "10.9.0.1/24", easytiertest.Config{Listen: fmt.Sprintf("%s://%v:0", scheme, local)})
			_, port, err := net.SplitHostPort(strings.TrimPrefix(hub.URL(), scheme+"://"))
			if err != nil {
				t.Fatalf("%q: %v", hub.URL(), err)
			}
			host := easytier.NewHost(log, dev)
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				host.Close(ctx)
			})
			url := fmt.Sprintf("%s://%v:%s", scheme, peer, port)
			n, err := easytier.New(config(t, "10.9.0.2/24", "device", url), easytier.Options{Host: host, Logger: log, NoSTUN: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { n.Close() })
			start(t, n)
			began := time.Now()
			waitFor(t, n, "the node", func(s network.Status) bool { return s.State == network.Connected && len(s.Peers) == 1 })
			t.Logf("connected to %s after %v", url, time.Since(began).Round(time.Millisecond))
		})
	}
}

// reflect sends what enters the TUN back with its addresses exchanged, so that
// this computer's own programs are behind every address there.
func reflect(dev *osnet.TUN) {
	slab := make([]byte, 65536+2*tun.ReadPacketSpacing)
	packets := make([]tun.ReadPacket, dev.BatchSize())
	for {
		n, err := dev.Read(slab, packets)
		if err != nil {
			return
		}
		for _, x := range packets[:n] {
			p := slab[x.Offset : x.Offset+x.Size]
			if len(p) < 20 || p[0]>>4 != 4 {
				continue
			}
			var src [4]byte
			copy(src[:], p[12:16])
			copy(p[12:16], p[16:20])
			copy(p[16:20], src[:])
			dev.Write([][]byte{p}, 0)
		}
	}
}

// allowTests lets this program listen. Windows has added rules to block it if it
// did so before.
func allowTests(t *testing.T) {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
		fmt.Sprintf("Get-NetFirewallApplicationFilter -Program '%s' -ea 0 | Get-NetFirewallRule | Remove-NetFirewallRule; exit 0", program)).CombinedOutput()
	if err != nil {
		t.Fatalf("PowerShell: %v: %s", err, out)
	}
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
