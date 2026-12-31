//go:build systest

package osnet

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"

	"github.com/liangbai2333/polynet/internal/dns"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/router"
)

// Run only in a disposable VM, as SYSTEM: Windows hears of policies much later
// from others. The tests change the DNS settings of the VM's own interface, and put
// them back.

const testLocal = "198.19.0.1"

// systemTUN makes an interface like Open does.
func systemTUN(t *testing.T) *TUN {
	t.Helper()
	// Ours, so that it is the same one every time.
	id := windows.GUID{Data1: 0x706f6c79, Data2: 0x6e65, Data3: 0x7400, Data4: [8]byte{0x80, 0, 0, 0, 0, 0, 0, 0xff}}
	dev, err := tun.CreateTUNWithRequestedGUID("Polynet test", &id, 1280)
	if err != nil {
		t.Fatal(err)
	}
	luid := winipcfg.LUID(dev.(*tun.NativeTun).LUID())
	if err := luid.SetIPAddresses([]netip.Prefix{netip.MustParsePrefix(testLocal + "/32")}); err != nil {
		t.Fatal(err)
	}
	go func() {
		packets := make([]tun.ReadPacket, dev.BatchSize())
		slab := make([]byte, 65535+(len(packets)+1)*tun.ReadPacketSpacing)
		for {
			if _, err := dev.Read(slab, packets); err != nil {
				return
			}
		}
	}()
	dev2 := &TUN{Device: dev, search: dns.ShortNames, logger: slog.New(slog.NewTextHandler(t.Output(), nil))}
	if err := dev2.openDNS(); err != nil {
		dev.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := dev2.Close(); err != nil {
			t.Error(err)
		}
		checkClean(t)
	})
	return dev2
}

// checkClean fails if anything of ours is in the system's settings.
func checkClean(t *testing.T) {
	t.Helper()
	r, err := readDNSRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if own := r.own(dns.ShortNames); !own.equal(ownDNS{}) {
		t.Errorf("left behind: %+v", own)
	}
}

// dnsLog has the names that a test's DNS server was asked for.
type dnsLog struct {
	mu    sync.Mutex
	names []string
}

func (l *dnsLog) add(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.names = append(l.names, name)
}

func (l *dnsLog) asked(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Contains(l.names, name)
}

func (l *dnsLog) clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.names = nil
}

// serveSimple answers A queries with addr if known says so. It passes other
// queries on to upstream, or answers that there is no such name, always for
// those below example.
func serveSimple(t *testing.T, pc net.PacketConn, addr string, known func(name string) bool, upstream string) *dnsLog {
	t.Helper()
	l := new(dnsLog)
	t.Cleanup(func() { pc.Close() })
	go func() {
		for {
			buf := make([]byte, 4096)
			n, peer, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			go func() {
				var m dnsmessage.Message
				if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 {
					return
				}
				q := m.Questions[0]
				name := strings.ToLower(strings.TrimSuffix(q.Name.String(), "."))
				l.add(name)
				if !known(name) && upstream != "" && !strings.HasSuffix(name, ".example") {
					c, err := net.Dial("udp4", net.JoinHostPort(upstream, "53"))
					if err != nil {
						return
					}
					defer c.Close()
					c.SetDeadline(time.Now().Add(5 * time.Second))
					c.Write(buf[:n])
					answer := make([]byte, 4096)
					if n, err := c.Read(answer); err == nil {
						pc.WriteTo(answer[:n], peer)
					}
					return
				}
				m = dnsmessage.Message{
					Header:    dnsmessage.Header{ID: m.ID, Response: true, RecursionDesired: m.RecursionDesired, RecursionAvailable: true},
					Questions: m.Questions,
				}
				switch {
				case !known(name):
					m.RCode = dnsmessage.RCodeNameError
					m.Authorities = []dnsmessage.Resource{{ // so that Windows keeps the answer
						Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("."), Class: dnsmessage.ClassINET, TTL: 600},
						Body:   &dnsmessage.SOAResource{NS: dnsmessage.MustNewName("a."), MBox: dnsmessage.MustNewName("b."), MinTTL: 600},
					}}
				case q.Type == dnsmessage.TypeA:
					m.Answers = []dnsmessage.Resource{{
						Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 600},
						Body:   &dnsmessage.AResource{A: netip.MustParseAddr(addr).As4()},
					}}
				}
				if answer, err := m.Pack(); err == nil {
					pc.WriteTo(answer, peer)
				}
			}()
		}
	}()
	return l
}

const (
	ourAnswer = testLocal
	lanAnswer = "203.0.113.9"
	otherAddr = "203.0.113.77"
)

// listenSimple answers all of our queries with ourAnswer.
func listenSimple(t *testing.T, dev *TUN) *dnsLog {
	t.Helper()
	pc, l, err := dev.ListenDNS()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return serveSimple(t, pc, ourAnswer, func(string) bool { return true }, "")
}

// fakeLAN makes the VM's interface use a DNS server of the test, which knows
// the hosts names in the domain suffix. Everything else goes to the server that
// the interface had.
func fakeLAN(t *testing.T, suffix string, names ...string) *dnsLog {
	t.Helper()
	addresses, err := winipcfg.GetAdaptersAddresses(windows.AF_UNSPEC, winipcfg.GAAFlagIncludeGateways)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(addresses, func(a *winipcfg.IPAdapterAddresses) bool { return a.FirstGatewayAddress != nil })
	if i < 0 {
		t.Fatal("no interface with a gateway")
	}
	servers, err := addresses[i].LUID.DNS()
	if err != nil || len(servers) == 0 {
		t.Fatal("no DNS server", err)
	}
	id, err := addresses[i].LUID.GUID()
	if err != nil {
		t.Fatal(err)
	}
	set := func(server, suffix string) {
		t.Helper()
		if err := winipcfg.SetInterfaceDnsSettings(*id, &winipcfg.DnsInterfaceSettings{
			Version:    winipcfg.DnsInterfaceSettingsVersion1,
			Flags:      winipcfg.DnsInterfaceSettingsFlagDomain | winipcfg.DnsInterfaceSettingsFlagNameserver,
			Domain:     windows.StringToUTF16Ptr(suffix),
			NameServer: windows.StringToUTF16Ptr(server),
		}); err != nil {
			t.Fatal(err)
		}
	}
	const addr = "127.53.0.3"
	pc, err := net.ListenPacket("udp4", addr+":53")
	if err != nil {
		t.Fatal(err)
	}
	l := serveSimple(t, pc, lanAnswer, func(name string) bool {
		host, ok := strings.CutSuffix(name, "."+suffix)
		return ok && slices.Contains(names, host)
	}, servers[0].String())
	set(addr, suffix)
	t.Cleanup(func() { set("", "") })
	return l
}

// lookup asks like most programs do. It returns one address, or "none".
func lookup(t *testing.T, name string) (addr string, took time.Duration) {
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	began := time.Now()
	addrs, err := net.DefaultResolver.LookupIPAddr(ctx, name)
	took = time.Since(began).Round(100 * time.Microsecond)
	if err != nil {
		return "none", took
	}
	return addrs[len(addrs)-1].String(), took
}

func expect(t *testing.T, name, want string) {
	t.Helper()
	addr, took := lookup(t, name)
	if addr != want {
		t.Errorf("%s is %s, want %s", name, addr, want)
	}
	t.Logf("%s: %s in %v", name, addr, took)
}

func mustSync(t *testing.T, dev *TUN, domains ...string) {
	t.Helper()
	if taken, err := dev.SyncDNS(domains); err != nil || len(taken) != 0 {
		t.Fatalf("SyncDNS: taken %q, %v", taken, err)
	}
}

// TestSystemNames checks full and short names with the real DNS server, in
// several programs.
func TestSystemNames(t *testing.T) {
	lan := fakeLAN(t, "lan.example", "printer", "both", "nas")
	dev := systemTUN(t)

	port := &router.Port{Name: "home"}
	addrs := func(s string) []netip.Addr { return []netip.Addr{netip.MustParseAddr(s)} }
	same := func(s string) router.Range {
		p := netip.MustParsePrefix(s + "/32")
		return router.Range{Remote: p, Local: p}
	}
	snapshot := router.NewSnapshot(router.Tables{
		Local: netip.MustParseAddr(testLocal), Fakeips: netip.MustParsePrefix("198.19.0.0/18"),
		Members: []router.Member{{Port: port, Self: netip.MustParseAddr("100.64.0.1"), Ranges: []router.Range{same("100.64.0.2"), same("100.64.0.3"), same("100.64.0.4")}}},
	})
	table := dns.NewTable(snapshot, []dns.Net{{Name: "home", Port: port, Status: network.Status{
		State: network.Connected,
		Self:  network.Self{Name: "laptop", Addrs: addrs("100.64.0.1")},
		Peers: []network.Peer{
			{ID: "1", Name: "nas", Addrs: addrs("100.64.0.2")},
			{ID: "2", Name: "both", Addrs: addrs("100.64.0.3")},
			{ID: "3", Name: "wpad", Addrs: addrs("100.64.0.4")},
		},
	}}})
	server := dns.NewServer(dev.logger)
	server.SetTable(table)
	pc, l, err := dev.ListenDNS()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(pc, l) }()
	t.Cleanup(func() {
		server.Close()
		<-done
	})

	expect(t, "nas", lanAnswer)
	expect(t, "nas.home", "none")
	mustSync(t, dev, table.Domains()...)
	// Windows had just been told that there is no such name.
	expect(t, "nas.home", "100.64.0.2")
	expect(t, "wpad.home", "100.64.0.4")
	waitUntil(t, "the search list to be in effect", func() bool {
		addr, _ := lookup(t, "nas")
		return addr == "100.64.0.2"
	})
	lan.clear()
	for _, name := range []string{"both", "NAS", "laptop"} {
		addr, took := lookup(t, name)
		if want := map[string]string{"both": "100.64.0.3", "NAS": "100.64.0.2", "laptop": testLocal}[name]; addr != want {
			t.Errorf("%s is %s, want %s", name, addr, want)
		}
		if took > time.Second {
			t.Errorf("%s took %v", name, took)
		}
		t.Logf("%s: %s in %v", name, addr, took)
		if full := strings.ToLower(name) + ".lan.example"; lan.asked(full) {
			t.Errorf("the LAN was asked for %s", full)
		}
	}
	expect(t, "printer", lanAnswer)
	expect(t, "both.lan.example", lanAnswer)
	expect(t, "nobody.home", "none")
	expect(t, "wpad", "none")
	expect(t, "nobody", "none")
	if other, _ := lookup(t, "www.example.com"); other == "none" {
		t.Error("www.example.com is not found any more")
	}
	for name, want := range map[string]string{"nas": "100.64.0.2", "nas.home": "100.64.0.2", "both": "100.64.0.3"} {
		out, _ := exec.Command("ping", "-n", "1", "-w", "1", name).CombinedOutput()
		if !strings.Contains(string(out), "["+want+"]") {
			t.Errorf("ping %s: %s", name, out)
		}
	}
	for _, name := range []string{"polynet.internal", "home"} {
		lan.mu.Lock()
		if i := slices.IndexFunc(lan.names, func(n string) bool { return n == name || strings.HasSuffix(n, "."+name) }); i >= 0 {
			t.Errorf("the LAN was asked for %s", lan.names[i])
		}
		lan.mu.Unlock()
	}

	mustSync(t, dev)
	checkClean(t)
	waitUntil(t, "the search list to go", func() bool {
		addr, _ := lookup(t, "both")
		return addr == lanAnswer
	})
	expect(t, "nas.home", "none")
}

func waitUntil(t *testing.T, what string, f func() bool) {
	t.Helper()
	began := time.Now()
	for !f() {
		if time.Since(began) > 5*time.Second {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Logf("waited %v for %s", time.Since(began).Round(time.Millisecond), what)
}

// TestSystemPrograms checks what .NET and PowerShell find.
func TestSystemPrograms(t *testing.T) {
	dev := systemTUN(t)
	listenSimple(t, dev)
	mustSync(t, dev, "home", "tail0000.example")
	waitUntil(t, "the search list to be in effect", func() bool {
		addr, _ := lookup(t, "nas")
		return addr == ourAnswer
	})
	out, err := exec.CommandContext(t.Context(), "powershell", "-NoProfile", "-Command", `
foreach ($n in 'a.home', 'b.x.tail0000.example', 'nas') {
  "net $n " + [Net.Dns]::GetHostAddresses($n)[0]
  "dns $n " + (Resolve-DnsName $n -Type A | select -Last 1).IPAddress
}
"other " + ([Net.Dns]::GetHostAddresses('www.example.com').Count -gt 0)`).CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	for _, name := range []string{"a.home", "b.x.tail0000.example", "nas"} {
		for _, kind := range []string{"net", "dns"} {
			if line := kind + " " + name + " " + ourAnswer; !strings.Contains(string(out), line) {
				t.Errorf("%q is not in %s", line, out)
			}
		}
	}
	if !strings.Contains(string(out), "other True") {
		t.Error("another website is not found")
	}
}

// TestSystemPortInUse checks our port while another program uses it.
func TestSystemPortInUse(t *testing.T) {
	dev := systemTUN(t)
	hold := func(option int) (stop func()) {
		t.Helper()
		lc := listenWith(option)
		pc, err := lc.ListenPacket(t.Context(), "udp4", ":53")
		if err != nil {
			t.Fatal(err)
		}
		l, err := lc.Listen(t.Context(), "tcp4", ":53")
		if err != nil {
			t.Fatal(err)
		}
		serveSimple(t, pc, otherAddr, func(string) bool { return true }, "")
		return func() { pc.Close(); l.Close() }
	}
	stop := hold(^windows.SO_REUSEADDR)
	pc, l, err := dev.ListenDNS()
	if err == nil {
		pc.Close()
		l.Close()
		t.Error("listening at a port that belongs to another program")
	} else if !strings.HasPrefix(err.Error(), filepath.Base(os.Args[0])+" uses this port") {
		t.Errorf("ListenDNS = %v", err)
	}
	t.Log(err)
	if _, err := dev.SyncDNS([]string{"home"}); err == nil {
		t.Error("SyncDNS works although nobody answers")
	}
	checkClean(t)
	stop()

	stop = hold(windows.SO_REUSEADDR)
	defer stop()
	listenSimple(t, dev)
	mustSync(t, dev, "home")
	expect(t, "a.home", ourAnswer)
	expect(t, "b.home", ourAnswer)
}

// TestSystemDNSChanges checks that Windows notices every change at once.
func TestSystemDNSChanges(t *testing.T) {
	fakeLAN(t, "lan.example")
	dev := systemTUN(t)
	listenSimple(t, dev)
	const rounds = 150
	var slowest [2]time.Duration
	late := 0
	for i := range rounds {
		for j, domains := range [][]string{{"home", "lab.example"}, {"home"}} {
			mustSync(t, dev, domains...)
			began, name, asks := time.Now(), "", 0
			for {
				name = fmt.Sprintf("h%d-%d-%d.lab.example", i, j, asks) // Windows keeps answers
				if addr, _ := lookup(t, name); (addr == ourAnswer) == (j == 0) {
					break
				}
				asks++
				late++
				if time.Since(began) > 2*time.Second {
					t.Fatalf("round %d: %q not in effect", i, domains)
				}
			}
			slowest[j] = max(slowest[j], time.Since(began))
		}
	}
	t.Logf("%d times: in effect after %v at most, out of effect after %v at most; %d queries went the old way", rounds, slowest[0], slowest[1], late)
}

func TestSystemManyDomains(t *testing.T) {
	dev := systemTUN(t)
	listenSimple(t, dev)
	for _, n := range []int{50, 51, 120, 500} {
		domains := slices.Sorted(maps.Keys(numbered(0, n)))
		began := time.Now()
		mustSync(t, dev, domains...)
		took := time.Since(began)
		bad := 0
		for _, d := range domains {
			if addr, _ := lookup(t, "nas."+d); addr != ourAnswer {
				bad++
			}
		}
		if bad > 0 {
			t.Errorf("%d of %d domains do not work", bad, n)
		}
		t.Logf("%d domains written in %v", n, took.Round(time.Millisecond))
	}
	began := time.Now()
	mustSync(t, dev)
	t.Logf("removed in %v", time.Since(began).Round(time.Millisecond))
}

// addSystemRule adds a rule of another program, which is gone after a restart.
func addSystemRule(t *testing.T, table string, names ...string) {
	t.Helper()
	if err := writeRule(table, theirRule2, rule{version: 1, names: names, servers: "127.53.0.4", options: 8}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removeRule(table, theirRule2) })
}

func serveOther(t *testing.T) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.53.0.4:53")
	if err != nil {
		t.Fatal(err)
	}
	serveSimple(t, pc, otherAddr, func(string) bool { return true }, "")
}

func TestSystemOthersRules(t *testing.T) {
	serveOther(t)
	addSystemRule(t, localRules, ".tail0000.example", ".")
	dev := systemTUN(t)
	listenSimple(t, dev)
	taken, err := dev.SyncDNS([]string{"home", "tail0000.example"})
	if err != nil || !slices.Equal(taken, []string{"tail0000.example"}) {
		t.Fatalf("taken %q, %v", taken, err)
	}
	expect(t, "a.home", ourAnswer)
	expect(t, "a.tail0000.example", otherAddr)
	expect(t, "a.example.net", otherAddr) // because of its rule for everything
	r, err := readDNSRegistry()
	if err != nil || !r.local[theirRule2].equal(rule{version: 1, names: []string{".tail0000.example", "."}, servers: "127.53.0.4", options: 8}) {
		t.Errorf("the other rule is %+v, %v", r.local[theirRule2], err)
	}
	if err := removeRule(localRules, theirRule2); err != nil {
		t.Fatal(err)
	}
	mustSync(t, dev, "home", "tail0000.example")
	expect(t, "b.tail0000.example", ourAnswer)
}

// TestSystemPolicy checks our rules beside those of a group policy.
func TestSystemPolicy(t *testing.T) {
	serveOther(t)
	dev := systemTUN(t)
	listenSimple(t, dev)
	mustSync(t, dev, "home")
	expect(t, "a.home", ourAnswer)

	addSystemRule(t, policyRules, ".corp.example")
	t.Cleanup(func() { removeEmptyKey(policyRules) })
	if err := reloadPolicies(); err != nil {
		t.Fatal(err)
	}
	n := 0
	leads := func(domain, addr string) func() bool {
		return func() bool {
			n++
			got, _ := lookup(t, fmt.Sprintf("n%d.%s", n, domain))
			return got == addr
		}
	}
	waitUntil(t, "the policy to be in effect", leads("corp.example", otherAddr))
	if leads("home", ourAnswer)() {
		t.Error("the local rules work beside a policy")
	}
	mustSync(t, dev, "home", "lab")
	waitUntil(t, "our rules beside the policy", leads("home", ourAnswer))
	expect(t, "a.lab", ourAnswer)
	expect(t, "b.corp.example", otherAddr)
	mustSync(t, dev, "home", "a.example")
	waitUntil(t, "another domain beside the policy", leads("a.example", ourAnswer))
	mustSync(t, dev, "home")
	waitUntil(t, "a domain to go beside the policy", func() bool { return !leads("a.example", ourAnswer)() })

	if err := removeRule(policyRules, theirRule2); err != nil {
		t.Fatal(err)
	}
	mustSync(t, dev, "home")
	if r, _ := readDNSRegistry(); r.policyKey {
		t.Error("there is still a table in the policies")
	}
	waitUntil(t, "the local rules without the policy", leads("home", ourAnswer))
	mustSync(t, dev, "home", "b.example")
	waitUntil(t, "another domain without the policy", leads("b.example", ourAnswer))
}

// TestSystemWatchDNS checks that the watch reports what other programs change,
// and a new search list then has what it should.
func TestSystemWatchDNS(t *testing.T) {
	dev := systemTUN(t)
	listenSimple(t, dev)
	ctx, cancel := context.WithCancel(t.Context())
	c := make(changes, 100)
	started, ended := make(chan struct{}), make(chan error, 1)
	go func() { ended <- dev.watchDNS(ctx, func() { close(started) }, func(what string) { c <- what }) }()
	t.Cleanup(func() {
		cancel()
		if err := <-ended; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	})
	<-started
	list := func(when, want string) {
		t.Helper()
		if r, err := readDNSRegistry(); err != nil || r.policyList != want {
			t.Errorf("%s: search list %q, %v, want %q", when, r.policyList, err, want)
		}
	}
	mustSync(t, dev, "home")
	c.expect(t, "our own change", false)
	list("alone", dns.ShortNames)

	id := windows.GUID{Data1: 0x706f6c79, Data2: 0x6e65, Data3: 0x7400, Data4: [8]byte{0x80, 0, 0, 0, 0, 0, 0, 0xfe}}
	vpn, err := tun.CreateTUNWithRequestedGUID("Other VPN", &id, 1280)
	if err != nil {
		t.Fatal(err)
	}
	luid := winipcfg.LUID(vpn.(*tun.NativeTun).LUID())
	if err := luid.SetIPAddresses([]netip.Prefix{netip.MustParsePrefix("198.18.0.1/32")}); err != nil {
		t.Fatal(err)
	}
	if err := luid.SetDNS(windows.AF_INET, nil, []string{"vpn.example", "b.vpn.example"}); err != nil {
		t.Fatal(err)
	}
	c.expect(t, "a VPN with search domains", true)
	mustSync(t, dev, "home")
	c.expect(t, "our own change", false)
	list("with a VPN", dns.ShortNames+",vpn.example,b.vpn.example")
	if err := luid.FlushDNS(windows.AF_INET); err != nil {
		t.Fatal(err)
	}
	c.expect(t, "the VPN's domains go", true)
	mustSync(t, dev, "home")
	list("without the VPN", dns.ShortNames)
	vpn.Close()
	c.expect(t, "the VPN is gone", false)
}

func TestSystemFlushDNS(t *testing.T) {
	dev := systemTUN(t)
	pc, l, err := dev.ListenDNS()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	var known atomic.Bool
	known.Store(true)
	serveSimple(t, pc, ourAnswer, func(string) bool { return known.Load() }, "")
	mustSync(t, dev, "home")
	expect(t, "nas.home", ourAnswer)
	known.Store(false)
	expect(t, "nas.home", ourAnswer) // Windows remembers it
	if err := dev.FlushDNS(); err != nil {
		t.Fatal(err)
	}
	expect(t, "nas.home", "none")
	known.Store(true)
	expect(t, "nas.home", "none")
	if err := dev.FlushDNS(); err != nil {
		t.Fatal(err)
	}
	expect(t, "nas.home", ourAnswer)
}

// TestSystemCleanDNS checks that an administrator can clean up too. Run it as
// one, and not only as SYSTEM.
func TestSystemCleanDNS(t *testing.T) {
	if err := errors.Join(
		writeRule(localRules, ownRuleID(0), rule{version: 1, names: []string{".home"}, servers: "127.53.0.1", options: 8}),
		writeSearchList(dns.ShortNames+",lan.example"),
	); err != nil {
		t.Fatal(err)
	}
	if err := CleanDNS(dns.ShortNames); err != nil {
		t.Error(err)
	}
	checkClean(t)
}

// TestSystemKilled checks what is left after a daemon was killed, and that the
// next one removes it.
func TestSystemKilled(t *testing.T) {
	if os.Getenv("POLYNET_TEST_KILLED") != "" {
		dev := systemTUN(t)
		listenSimple(t, dev)
		mustSync(t, dev, "home", "tail0000.example")
		fmt.Println("READY")
		time.Sleep(time.Minute)
		t.Fatal("still running")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, next := range []string{"daemon", "uninstaller"} {
		t.Run(next, func(t *testing.T) {
			cmd := exec.Command(self, "-test.run=^TestSystemKilled$", "-test.v")
			cmd.Env = append(os.Environ(), "POLYNET_TEST_KILLED=1")
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			ready := make([]byte, 0, 4096)
			for !strings.Contains(string(ready), "READY") {
				buf := make([]byte, 1024)
				n, err := out.Read(buf)
				if err != nil {
					t.Fatalf("%v: %s", err, ready)
				}
				ready = append(ready, buf[:n]...)
			}
			expect(t, "a.home", ourAnswer)
			cmd.Process.Kill()
			cmd.Wait()

			r, err := readDNSRegistry()
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("left behind: %+v", r.own(dns.ShortNames))
			if len(r.local.own()) == 0 {
				t.Error("there is nothing to remove") // the test would show nothing
			}
			expect(t, "b.home", "none")
			if addr, took := lookup(t, "www.example.com"); addr == "none" {
				t.Errorf("www.example.com is not found, after %v", took)
			}
			if next == "daemon" {
				dev := systemTUN(t)
				checkClean(t)
				listenSimple(t, dev)
				mustSync(t, dev, "home")
				expect(t, "c.home", ourAnswer)
			} else if err := CleanDNS(dns.ShortNames); err != nil {
				t.Error(err)
			}
		})
	}
	checkClean(t)
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, policyKey, registry.READ); err == nil {
		names, _ := k.ReadValueNames(0)
		t.Logf("values in the policies: %q", names)
		k.Close()
	}
}
