//go:build systest

package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"github.com/liangbai2333/polynet/internal/daemon"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network/tailscale/tailscaletest"
)

// TestSystemDNS runs the daemon with two tailnets, home and corp, whose
// devices called db have the same address, and uses them by name, as ordinary
// programs do. corp also advertises this device's own LAN, and another
// program has home's MagicDNS domain at first.
func TestSystemDNS(t *testing.T) {
	requireSystem(t)
	lan := findLAN(t)
	lanRoutes := linkRoutes(t, lan.iface)
	ping(t, lan.gateway.String())

	homeControl := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, MagicDNSSuffix: "home.test"})
	corpControl := tailscaletest.Start(t, tailscaletest.Options{Login: tailscaletest.LoginAuto, MagicDNSSuffix: "corp.test"})
	homeDB, corpDB := homeControl.StartPeer(t, "db"), corpControl.StartPeer(t, "db")
	addr := homeDB.Addrs[0]
	if corpDB.Addrs[0] != addr {
		t.Fatalf("the peers have different addresses, %v and %v", addr, corpDB.Addrs[0])
	}
	answerAs(t, homeDB, addr, "home's db")
	answerAs(t, corpDB, addr, "corp's db")
	// The printer has the address of this device's gateway.
	corpDB.AdvertiseRoutes(t, lan.prefix)
	answerAs(t, corpDB, lan.gateway, "corp's printer")
	corpControl.SetDNS(tailscaletest.DNS{MagicDNS: true, Records: map[string]netip.Addr{"printer.corp.test": lan.gateway}})

	otherResolver(t, "pnother")
	giveBack := otherResolver(t, "home.test")
	checkOther := func(when string) {
		t.Helper()
		if got, err := lookup(t, strings.ReplaceAll(when, " ", "-")+".pnother"); err != nil || got != otherAddr {
			t.Errorf("%s: another domain is at %v, %v; want %v", when, got, err, otherAddr)
		}
	}

	config := func(homeURL string) string {
		network := func(name, url string) string {
			return fmt.Sprintf(`{"name": %q, "tailscale": {"controlUrl": %q, "hostname": "polynet"}}`, name, url)
		}
		return `{"networks": [` + network("home", homeURL) + ", " + network("corp", corpControl.URL) + `]}`
	}
	files := newHome(t, config(homeControl.URL))
	d := files.start(t)
	// The system does not ask Polynet about home.test yet.
	domains := []string{"corp", "corp.test", "home"}
	daemon.WaitFor(t, d.client, "both tailnets", func(s *pb.Status) bool {
		return daemon.HasPeer(s, "home", "db") && daemon.HasPeer(s, "corp", "db") &&
			len(s.Networks[1].Peers[0].Routes) == 1 && len(mappings(s, "corp")) != 0 &&
			slices.Equal(s.Forwarding.DnsDomains, domains)
	})
	// The system's resolver may take a moment longer than its settings.
	time.Sleep(500 * time.Millisecond)
	s := daemon.WaitFor(t, d.client, "the status", func(*pb.Status) bool { return true })
	d.iface = s.Forwarding.Interface
	t.Logf("forwarding %v; corp's mappings %v", s.Forwarding, mappings(s, "corp"))
	corpIP := netip.MustParsePrefix(mappings(s, "corp")[addr.String()+"/32"]).Addr()
	if s.Forwarding.DnsServer != dnsServer.String() {
		t.Errorf("the DNS server in the status is %q, want %v", s.Forwarding.DnsServer, dnsServer)
	}
	if out := systemDNS(t); !asksPolynet(out) {
		// checkLeft would find nothing either.
		t.Errorf("the system does not ask %v:\n%s", dnsServer, out)
	}

	t.Run("running", func(t *testing.T) {
		t.Run("names", func(t *testing.T) {
			t.Parallel()
			for _, tt := range []struct {
				name string
				addr netip.Addr
				who  string
			}{
				{"db.home", addr, "home's db"},
				{"db.corp", corpIP, "corp's db"},
				{"db.corp.test", corpIP, "corp's db"},
				{"db", addr, "home's db"}, // home comes first
			} {
				if got, err := lookup(t, tt.name); err != nil || got != tt.addr {
					t.Errorf("%s is at %v, %v; want %v", tt.name, got, err, tt.addr)
				}
				if got := whoIs(t, tt.name); got != tt.who {
					t.Errorf("%s is %q, want %q", tt.name, got, tt.who)
				}
				if out := ping(t, tt.name); !strings.Contains(out, "("+tt.addr.String()+")") {
					t.Errorf("ping %s:\n%s", tt.name, out)
				}
			}
			checkOther("running")
		})

		// The system keeps the failure for longer than this test takes,
		// unless the daemon empties its cache.
		t.Run("new device", func(t *testing.T) {
			t.Parallel()
			var notFound *net.DNSError
			if got, err := lookup(t, "nas.corp"); !errors.As(err, &notFound) || !notFound.IsNotFound {
				t.Fatalf("nas.corp is at %v, %v; want no such host", got, err)
			}
			nas := corpControl.StartPeer(t, "nas")
			answerAs(t, nas, nas.Addrs[0], "corp's nas")
			joined := time.Now()
			for {
				got, err := lookup(t, "nas.corp")
				if err == nil {
					t.Logf("nas.corp is at %v, %v after it joined", got, time.Since(joined))
					break
				}
				if time.Since(joined) > 10*time.Second {
					t.Fatalf("nas.corp: %v, %v after it joined", err, time.Since(joined))
				}
				time.Sleep(50 * time.Millisecond)
			}
			if got := whoIs(t, "nas.corp"); got != "corp's nas" {
				t.Errorf("nas.corp is %q", got)
			}
		})

		t.Run("LAN", func(t *testing.T) {
			t.Parallel()
			if got := linkRoutes(t, lan.iface); !slices.Equal(got, lanRoutes) {
				t.Errorf("routes of %s\n%q\nwant as before\n%q", lan.iface, got, lanRoutes)
			}
			checkRoute(t, lan.gateway, lan.iface)
			ping(t, lan.gateway.String())
			local, err := netip.ParsePrefix(mappings(s, "corp")[lan.prefix.String()])
			if err != nil || !fakeipRange.Contains(local.Addr()) {
				t.Fatalf("corp's %v is at %v, want it in %v", lan.prefix, local, fakeipRange)
			}
			got, err := lookup(t, "printer.corp.test")
			if err != nil || !local.Contains(got) {
				t.Errorf("printer.corp.test is at %v, %v; want it in %v", got, err, local)
			}
			checkRoute(t, got, d.iface)
			if got := whoIs(t, "printer.corp.test"); got != "corp's printer" {
				t.Errorf("printer.corp.test is %q", got)
			}
		})

		t.Run("another program's domain", func(t *testing.T) {
			t.Parallel()
			if got, err := lookup(t, "before.home.test"); err != nil || got != otherAddr {
				t.Errorf("before.home.test is at %v, %v; want the other program's %v", got, err, otherAddr)
			}
			if ps := s.Forwarding.Problems; len(ps) != 1 || ps[0].Code != "dns_conflict" ||
				ps[0].Params["domain"] != "home.test" || ps[0].Params["network"] != "home" || ps[0].Params["winner"] != "" {
				t.Errorf("problems %v, want a dns_conflict for home.test", ps)
			}
			giveBack() // checks that the file is as before
			began := time.Now()
			for {
				got, err := lookup(t, "db.home.test")
				if err == nil && got == addr {
					break
				}
				if time.Since(began) > 35*time.Second {
					t.Fatalf("db.home.test is at %v, %v, %v after the other program left; want %v", got, err, time.Since(began), addr)
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Logf("resolved after %v", time.Since(began))
			if got := whoIs(t, "db.home.test"); got != "home's db" {
				t.Errorf("db.home.test is %q", got)
			}
			for {
				s := daemon.WaitFor(t, d.client, "the status", func(*pb.Status) bool { return true })
				if len(s.Forwarding.Problems) == 0 && slices.Contains(s.Forwarding.DnsDomains, "home.test") {
					break
				}
				if time.Since(began) > 35*time.Second {
					t.Fatalf("%v after the other program left: %v", time.Since(began), s.Forwarding)
				}
				time.Sleep(50 * time.Millisecond)
			}
			t.Logf("in the status after %v", time.Since(began))
		})
	})

	// restart starts the daemon again. home is away, so corp could have the
	// address if the daemon did not remember.
	restart := func(t *testing.T) {
		t.Helper()
		if err := os.WriteFile(files.paths.Config, []byte(config("http://127.0.0.1:1")), 0o600); err != nil {
			t.Fatal(err)
		}
		d = files.start(t)
		s := daemon.WaitFor(t, d.client, "corp", func(s *pb.Status) bool {
			return daemon.HasPeer(s, "corp", "db") && slices.Contains(s.Forwarding.DnsDomains, "corp.test")
		})
		d.iface = s.Forwarding.Interface
		time.Sleep(500 * time.Millisecond)
		if got, err := lookup(t, "db.corp"); err != nil || got != corpIP {
			t.Errorf("after a restart, db.corp is at %v, %v; want %v as before", got, err, corpIP)
		}
		if got := whoIs(t, "db.corp"); got != "corp's db" {
			t.Errorf("after a restart, db.corp is %q", got)
		}
		if got, err := lookup(t, "db"); err != nil || got != netip.MustParseAddr("198.19.0.2") {
			t.Errorf("db is at %v, %v while home, which it belongs to, is away; want an address that nothing has", got, err)
		}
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
		checkOther("after terminating")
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
		checkOther("after killing")
		restart(t)
	})
}

// mappings returns the mappings of a network in s, by their addresses there.
func mappings(s *pb.Status, network string) map[string]string {
	out := make(map[string]string)
	for _, n := range s.Networks {
		if n.Name != network {
			continue
		}
		for _, m := range n.Mappings {
			out[m.Remote] = m.Local
		}
	}
	return out
}

// systemLAN is the network that this device is connected to.
type systemLAN struct {
	iface   string
	prefix  netip.Prefix
	gateway netip.Addr
}

func findLAN(t *testing.T) systemLAN {
	t.Helper()
	out, err := exec.Command("/sbin/route", "-n", "get", "default").CombinedOutput()
	if err != nil {
		t.Fatalf("no default route: %v\n%s", err, out)
	}
	var lan systemLAN
	for line := range strings.Lines(string(out)) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch key {
		case "interface":
			lan.iface = value
		case "gateway":
			lan.gateway, _ = netip.ParseAddr(value)
		}
	}
	iface, err := net.InterfaceByName(lan.iface)
	if err != nil {
		t.Fatal(err)
	}
	addrs, err := iface.Addrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if p := netip.MustParsePrefix(a.String()); p.Contains(lan.gateway) {
			lan.prefix = p.Masked()
		}
	}
	if !lan.prefix.IsValid() {
		t.Fatalf("no LAN with the gateway %v at %s: %v", lan.gateway, lan.iface, addrs)
	}
	return lan
}

// linkRoutes returns the routes to what is on link at iface, without those
// that ARP adds and removes.
func linkRoutes(t *testing.T, iface string) []string {
	t.Helper()
	out, err := exec.Command("/usr/sbin/netstat", "-rn", "-f", "inet").CombinedOutput()
	if err != nil {
		t.Fatalf("netstat: %v\n%s", err, out)
	}
	var routes []string
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) >= 4 && f[3] == iface && strings.HasPrefix(f[1], "link#") && !strings.Contains(f[2], "L") {
			routes = append(routes, strings.Join(f[:4], " "))
		}
	}
	if len(routes) == 0 {
		t.Fatalf("no routes at %s:\n%s", iface, out)
	}
	return routes
}

// ping waits until a name or an address answers a ping.
func ping(t *testing.T, host string) string {
	t.Helper()
	var out []byte
	var err error
	for range 15 {
		if out, err = exec.Command("/sbin/ping", "-c", "1", "-t", "1", host).CombinedOutput(); err == nil {
			return string(out)
		}
	}
	t.Errorf("ping %s: %v\n%s", host, err, out)
	return string(out)
}

// lookup asks the system for the IPv4 address of name.
func lookup(t *testing.T, name string) (netip.Addr, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", name) // getaddrinfo
	if err != nil {
		return netip.Addr{}, err
	}
	if len(got) != 1 {
		return netip.Addr{}, fmt.Errorf("addresses %v, want one", got)
	}
	return got[0].Unmap(), nil
}

// answerAs makes p answer UDP on the echo port of addr, which is its own or
// in a subnet that it advertises, with who.
func answerAs(t *testing.T, p *tailscaletest.Peer, addr netip.Addr, who string) {
	t.Helper()
	l, err := p.Server.Listen("udp", netip.AddrPortFrom(addr, echoPort).String())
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
				buf := make([]byte, 100)
				for {
					if _, err := conn.Read(buf); err != nil {
						return
					}
					conn.Write([]byte(who))
				}
			}()
		}
	}()
}

// whoIs sends packets to name until one is answered, and returns the answer.
func whoIs(t *testing.T, name string) string {
	t.Helper()
	conn, err := net.DialTimeout("udp4", fmt.Sprintf("%s:%d", name, echoPort), 5*time.Second)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return ""
	}
	defer conn.Close()
	buf := make([]byte, 100)
	for range 10 { // the first packets to a peer can get lost
		conn.SetDeadline(time.Now().Add(time.Second))
		if _, err = conn.Write([]byte("who are you?")); err != nil {
			continue
		}
		var n int
		if n, err = conn.Read(buf); err == nil {
			return string(buf[:n])
		}
	}
	t.Errorf("%s (%v) does not answer: %v", name, conn.RemoteAddr(), err)
	return ""
}

func systemDNS(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("/usr/sbin/scutil", "--dns").CombinedOutput()
	if err != nil {
		t.Fatalf("scutil: %v\n%s", err, out)
	}
	return string(out)
}

// asksPolynet reports whether any domain in the output of scutil --dns goes to
// dnsServer.
func asksPolynet(out string) bool {
	return regexp.MustCompile(fmt.Sprintf(`port *: %d\b`, dnsServer.Port())).MatchString(out)
}

// otherAddr is what other programs' DNS servers answer.
var otherAddr = netip.MustParseAddr("192.0.2.9")

// otherResolver plays another program that answers for domain and tells the
// system so with a file in /etc/resolver, until the returned function is
// called or the test ends. That function checks that the file is as it was.
// It never replaces a file, and leaves the directory as it found it.
func otherResolver(t *testing.T, domain string) (remove func()) {
	t.Helper()
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 {
				continue
			}
			m.Response, m.Additionals = true, nil
			if q := m.Questions[0]; q.Type == dnsmessage.TypeA {
				m.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 5},
					Body:   &dnsmessage.AResource{A: otherAddr.As4()},
				}}
			}
			if b, err := m.Pack(); err == nil {
				pc.WriteTo(b, from)
			}
		}
	}()

	const dir = "/etc/resolver"
	if err := os.Mkdir(dir, 0o755); err == nil {
		t.Cleanup(func() {
			if err := os.Remove(dir); err != nil {
				t.Error(err)
			}
		})
	} else if !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	path := dir + "/" + domain
	content := fmt.Sprintf("nameserver 127.0.0.1\nport %d\n", pc.LocalAddr().(*net.UDPAddr).Port)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	removed := false
	remove = func() {
		if removed {
			return
		}
		removed = true
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Errorf("%s has changed: %q, %v", path, got, err)
		}
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
	}
	t.Cleanup(remove)
	_, err = f.WriteString(content)
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	for began := time.Now(); ; time.Sleep(50 * time.Millisecond) {
		got, err := lookup(t, "first."+domain)
		if err == nil && got == otherAddr {
			return remove
		}
		if time.Since(began) > 5*time.Second {
			t.Fatalf("first.%s is at %v, %v; want %v", domain, got, err, otherAddr)
		}
	}
}
