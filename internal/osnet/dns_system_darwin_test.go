//go:build systest

package osnet

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/sys/unix"
)

// Run only in a disposable VM. All query targets, including the unrelated
// resolver, are local to the VM.
func systemDNS(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, scutilPath, "--dns").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// checkDNS expects the search domain too if there are any domains.
func checkDNS(t *testing.T, server netip.AddrPort, want ...string) {
	t.Helper()
	if len(want) > 0 {
		want = slices.Sorted(slices.Values(append(want, testSearch)))
	}
	var got []string
	c := parseDNS(systemDNS(t))
	for d := range c {
		if c.has(d, server) {
			got = append(got, d)
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("domains pointing to %v = %v, want %v", server, got, want)
	}
}

func syncDNS(t *testing.T, dev *TUN, want ...string) {
	t.Helper()
	if taken, err := dev.SyncDNS(want); err != nil || len(taken) != 0 {
		t.Fatalf("SyncDNS: taken = %v, err = %v", taken, err)
	}
	checkDNS(t, dev.dnsServer, want...)
}

func waitForDNS(t *testing.T, what string, ready func(dnsConfig) bool) {
	t.Helper()
	until := time.Now().Add(4 * time.Second)
	for !ready(parseDNS(systemDNS(t))) {
		if time.Now().After(until) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

type testServer struct {
	answer  atomic.Uint32
	queries atomic.Uint32
}

// Serve A records for 192.0.2.<last>, with an intentionally long TTL.
func serveDNS(t *testing.T, pc net.PacketConn, last uint32) *testServer {
	t.Helper()
	var s testServer
	s.answer.Store(last)
	t.Cleanup(func() { pc.Close() })
	go func() {
		buf := make([]byte, 4096)
		for {
			n, peer, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			s.queries.Add(1)
			var m dnsmessage.Message
			if m.Unpack(buf[:n]) != nil || len(m.Questions) != 1 || m.Response {
				continue
			}
			q := m.Questions[0]
			m = dnsmessage.Message{
				Header:    dnsmessage.Header{ID: m.ID, Response: true, Authoritative: true, RecursionDesired: m.RecursionDesired, RecursionAvailable: true},
				Questions: m.Questions,
			}
			if q.Type == dnsmessage.TypeA {
				m.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Class: dnsmessage.ClassINET, TTL: 120},
					Body:   &dnsmessage.AResource{A: [4]byte{192, 0, 2, byte(s.answer.Load())}},
				}}
			}
			if reply, err := m.Pack(); err == nil {
				pc.WriteTo(reply, peer)
			}
		}
	}()
	return &s
}

// listenDNS expects the usual port to be free.
func listenDNS(t *testing.T, dev *TUN) *testServer {
	t.Helper()
	pc, ln, err := dev.ListenDNS()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	s := serveDNS(t, pc, 1)
	if want := dnsServer.String(); pc.LocalAddr().String() != want || ln.Addr().String() != want {
		t.Fatalf("listeners on %s, %s", pc.LocalAddr(), ln.Addr())
	}
	return s
}

// Darwin's default resolver uses getaddrinfo.
func checkAnswer(t *testing.T, name, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	got, err := net.DefaultResolver.LookupIP(ctx, "ip4", name)
	if err != nil || len(got) != 1 || got[0].String() != want {
		t.Fatalf("getaddrinfo(%q) = %v, %v, want %s", name, got, err, want)
	}
}

// getaddrinfo can lag scutil --dns for both files and temporary entries.
// Wait for the actual answer from the local test server.
func waitForAnswer(t *testing.T, name, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	for {
		got, err := net.DefaultResolver.LookupIP(ctx, "ip4", name)
		if err == nil && len(got) == 1 && got[0].String() == want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for getaddrinfo(%q) = %s: last got %v, %v", name, want, got, err)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// Model another program using /etc/resolver. Never replace a file, and
// only remove a directory that this test created and that is still empty.
func otherResolver(t *testing.T, domain string) func() {
	t.Helper()
	requireSystem(t)
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	serveDNS(t, pc, 9)
	const dir = "/etc/resolver"
	if err := os.Mkdir(dir, 0755); err == nil {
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
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		t.Fatal(err)
	}
	removed := false
	remove := func() {
		t.Helper()
		if removed {
			return
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != content {
			t.Fatalf("resolver file changed: %q, %v", got, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		removed = true
	}
	t.Cleanup(remove)
	_, werr := f.WriteString(content)
	if err := errors.Join(werr, f.Close()); err != nil {
		t.Fatal(err)
	}
	waitForDNS(t, "other resolver", func(c dnsConfig) bool { return len(c[domain]) > 0 })
	waitForAnswer(t, "before."+domain+".", "192.0.2.9")
	return remove
}

func TestSystemDNSResolver(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	otherResolver(t, "pnother")
	search := func() []string {
		var lines []string
		for line := range strings.Lines(systemDNS(t)) {
			if strings.HasPrefix(strings.TrimSpace(line), "search domain[") {
				lines = append(lines, line)
			}
		}
		return lines
	}
	before := search()
	syncDNS(t, dev, "pnhome", "pnteam.example")
	// The first one is ours, and the others are as before.
	if after := search(); len(after) != len(before)+1 || !strings.HasSuffix(after[0], ": "+testSearch+"\n") {
		t.Fatalf("search domains changed from %q to %q", before, after)
	}
	waitForAnswer(t, "pnshort", "192.0.2.1")
	waitForAnswer(t, "db.pnhome", "192.0.2.1")
	waitForAnswer(t, "db.a.pnteam.example", "192.0.2.1")
	checkAnswer(t, "after.pnother", "192.0.2.9")
	syncDNS(t, dev)
	if after := search(); !slices.Equal(before, after) {
		t.Errorf("search domains are %q at the end, want %q as before", after, before)
	}
}

func TestSystemDNSFlush(t *testing.T) {
	dev := openSystemTUN(t)
	s := listenDNS(t, dev)
	syncDNS(t, dev, "pnflush")
	const name = "db.pnflush"
	waitForAnswer(t, name, "192.0.2.1")
	s.answer.Store(2)
	checkAnswer(t, name, "192.0.2.1")
	if err := dev.FlushDNS(); err != nil {
		t.Fatal(err)
	}
	checkAnswer(t, name, "192.0.2.2")
}

func TestSystemDNSSync(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	if _, err := dev.SyncDNS([]string{"pna", "invalid name"}); err == nil {
		t.Fatal("expected rejection")
	}
	checkDNS(t, dnsServer, "pna")
	s := dev.dns
	syncDNS(t, dev, "pna", "pnb")
	syncDNS(t, dev, "pnb")
	syncDNS(t, dev, "pnb")
	// Remove just our own entry from a second session. The live writer
	// and the desired domain set are both unchanged on the next sync.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	cmd := scutilCommand(ctx)
	cmd.Stdin = strings.NewReader("remove State:/Network/Service/" + s.service + "-pnb/DNS\n")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	waitForDNS(t, "external removal", func(c dnsConfig) bool { return !c.has("pnb", dnsServer) })
	syncDNS(t, dev, "pnb")
	if dev.dns != s {
		t.Fatal("replaced live scutil")
	}
	if err := s.process.Kill(); err != nil {
		t.Fatal(err)
	}
	syncDNS(t, dev, "pnb")
	if dev.dns == s {
		t.Fatal("failed to restart scutil")
	}
	s = dev.dns
	syncDNS(t, dev)
	if !s.exited() || dev.dns != nil {
		t.Fatal("scutil survived empty domain set")
	}
}

func TestSystemDNSMany(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	var ds []string
	for i := range 200 {
		ds = append(ds, fmt.Sprintf("d%03d.pnmany.example", i))
	}
	syncDNS(t, dev, ds...)
}

func TestSystemDNSConflict(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	const domain = "pntaken"
	remove := otherResolver(t, domain)
	taken, err := dev.SyncDNS([]string{domain})
	if err != nil || !slices.Equal(taken, []string{domain}) {
		t.Fatalf("taken = %v, err = %v", taken, err)
	}
	checkDNS(t, dnsServer, domain)
	checkAnswer(t, "during.pntaken", "192.0.2.9")
	remove()
	waitForDNS(t, "file withdrawal", func(c dnsConfig) bool { return len(c[domain]) == 1 && c.has(domain, dnsServer) })
	waitForAnswer(t, "after.pntaken.", "192.0.2.1")
	syncDNS(t, dev, domain)
}

// Another DNS server has port 53, at 127.0.0.1 or at all addresses.
func TestSystemDNSPort53(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	for i, addr := range []string{"127.0.0.1", "0.0.0.0"} {
		t.Run(addr, func(t *testing.T) {
			pc, err := net.ListenPacket("udp4", addr+":53")
			if err != nil {
				t.Fatal(err)
			}
			other := serveDNS(t, pc, 9)
			ln, err := net.Listen("tcp4", addr+":53")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			domain := fmt.Sprintf("pnlocal%d", i)
			syncDNS(t, dev, domain)
			waitForAnswer(t, "db."+domain, "192.0.2.1")
			if n := other.queries.Load(); n != 0 {
				t.Errorf("the other server got %d queries", n)
			}
		})
	}
}

// The entries follow when Polynet has to listen at another port.
func TestSystemDNSPort(t *testing.T) {
	dev := openSystemTUN(t)
	listen := func(last uint32) (stop func()) {
		t.Helper()
		pc, ln, err := dev.ListenDNS()
		if err != nil {
			t.Fatal(err)
		}
		serveDNS(t, pc, last)
		stop = func() { pc.Close(); ln.Close() }
		t.Cleanup(stop)
		return stop
	}
	domains := []string{"pnporta", "pnportb"}
	check := func(last uint32) {
		t.Helper()
		syncDNS(t, dev, domains...)
		if err := dev.FlushDNS(); err != nil {
			t.Fatal(err)
		}
		for _, d := range domains {
			waitForAnswer(t, "db."+d, fmt.Sprintf("192.0.2.%d", last))
		}
	}
	stop := listen(1)
	if dev.dnsServer != dnsServer {
		t.Fatalf("listening at %v, want %v", dev.dnsServer, dnsServer)
	}
	check(1)
	stop()

	other, err := net.ListenPacket("udp4", dnsServer.String())
	if err != nil {
		t.Fatal(err)
	}
	theirs := serveDNS(t, other, 9)
	stop = listen(2)
	if dev.dnsServer == dnsServer {
		t.Fatal("listening at a port in use")
	}
	theirs.queries.Store(0)
	check(2)
	checkDNS(t, dnsServer)
	if n := theirs.queries.Load(); n != 0 {
		// Only until the entries have moved, in core.
		t.Logf("the other server got %d queries", n)
	}
	stop()

	other.Close()
	moved := dev.dnsServer
	listen(3)
	if dev.dnsServer != dnsServer {
		t.Fatalf("listening at %v, want %v again", dev.dnsServer, dnsServer)
	}
	check(3)
	checkDNS(t, moved)
}

// The firewall does not filter the loopback interface.
func TestSystemDNSFirewall(t *testing.T) {
	requireSystem(t)
	firewall := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("/usr/libexec/ApplicationFirewall/socketfilterfw", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("socketfilterfw %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	state := func() string { return firewall("--getglobalstate") + firewall("--getblockall") }
	before := state()
	on := func(getter string) string {
		if out := firewall(getter); strings.Contains(out, "disabled") || strings.Contains(out, "DISABLED") {
			return "off"
		}
		return "on"
	}
	global, blockAll := on("--getglobalstate"), on("--getblockall")
	t.Cleanup(func() {
		firewall("--setblockall", blockAll)
		firewall("--setglobalstate", global)
		if after := state(); after != before {
			t.Errorf("the firewall was\n%s\nand is now\n%s", before, after)
		}
	})
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	syncDNS(t, dev, "pnfire")
	firewall("--setglobalstate", "on")
	if on("--getglobalstate") != "on" {
		t.Fatal("the firewall is off")
	}
	waitForAnswer(t, "on.pnfire", "192.0.2.1")
	firewall("--setblockall", "on")
	if on("--getblockall") != "on" {
		t.Fatal("the firewall does not block all")
	}
	waitForAnswer(t, "all.pnfire", "192.0.2.1")
}

func TestSystemDNSClose(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	syncDNS(t, dev, "pnclose")
	defer dev.closeDNS()
	s := dev.dns
	if err := s.process.Signal(unix.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := dev.Close(); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 3*time.Second || !s.exited() {
		t.Fatal("Close did not reap stopped scutil promptly")
	}
	checkDNS(t, dnsServer)
}

func TestSystemDNSCrash(t *testing.T) {
	requireSystem(t)
	ds := []string{"pncrasha", "pncrashb", "pncrashc"}
	if os.Getenv("POLYNET_DNS_CHILD") == "1" {
		dev := openSystemTUN(t)
		listenDNS(t, dev)
		syncDNS(t, dev, ds...)
		fmt.Println(dev.dns.process.Pid)
		time.Sleep(15 * time.Second)
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestSystemDNSCrash$")
	cmd.Env = append(os.Environ(), "POLYNET_DNS_CHILD=1")
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			cmd.Process.Kill()
			cmd.Wait()
		}
	}()
	var pid int
	if _, err := fmt.Fscanln(out, &pid); err != nil || pid <= 0 {
		t.Fatalf("missing scutil PID: %d, %v", pid, err)
	}
	checkDNS(t, dnsServer, ds...)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil || cmd.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("daemon was not killed: %v", err)
	}
	waitForDNS(t, "scutil and temporary DNS to disappear", func(c dnsConfig) bool {
		return errors.Is(unix.Kill(pid, 0), unix.ESRCH) && len(c[ds[0]])+len(c[ds[1]])+len(c[ds[2]])+len(c[testSearch]) == 0
	})
}

// Nothing but the kernel keeps other users from Polynet's port, where they
// could answer the system's queries (ADR-033). For the same user, it lets a
// socket at 0.0.0.0 share the port.
func TestSystemDNSPortOwner(t *testing.T) {
	const env = "POLYNET_PORT_CHILD"
	if port, err := strconv.Atoi(os.Getenv(env)); err == nil {
		fmt.Printf("uid %d:%s\n", os.Getuid(), sharePort(t, port))
		return
	}
	dev := openSystemTUN(t)
	listenDNS(t, dev)

	// The other user has to be able to read the program.
	dir, err := os.MkdirTemp("/tmp", "polynet-systest")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other")
	if err := errors.Join(os.Chmod(dir, 0o755), os.WriteFile(other, program, 0o755)); err != nil {
		t.Fatal(err)
	}
	const all = " udp4 127.0.0.1 udp4 0.0.0.0 udp6 :: tcp4 127.0.0.1 tcp4 0.0.0.0 tcp6 ::"
	for _, tt := range []struct {
		port uint16
		want string
	}{
		{dev.dnsServer.Port(), ""},
		{uint16(freePort(t)), all}, // so that it does try
	} {
		cmd := exec.Command(other, "-test.run=^TestSystemDNSPortOwner$")
		cmd.Dir = dir
		cmd.Env = []string{fmt.Sprintf("%s=%d", env, tt.port)}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 12345, Gid: 12345}}
		out, err := cmd.CombinedOutput()
		if want := "uid 12345:" + tt.want + "\n"; err != nil || !strings.HasPrefix(string(out), want) {
			t.Errorf("another user shares port %d: %q, %v, want %q", tt.port, out, err, want)
		}
	}
}

// sharePort returns the ways to bind a socket to port that the kernel allows.
func sharePort(t *testing.T, port int) (allowed string) {
	loopback := &unix.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}
	for _, typ := range []int{unix.SOCK_DGRAM, unix.SOCK_STREAM} {
		for _, a := range []struct {
			name   string
			family int
			addr   unix.Sockaddr
		}{
			{"4 127.0.0.1", unix.AF_INET, loopback},
			{"4 0.0.0.0", unix.AF_INET, &unix.SockaddrInet4{Port: port}},
			{"6 ::", unix.AF_INET6, &unix.SockaddrInet6{Port: port}},
		} {
			fd, err := unix.Socket(a.family, typ, 0)
			if err != nil {
				t.Fatal(err)
			}
			err = errors.Join(
				unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1),
				unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEPORT, 1),
			)
			if a.family == unix.AF_INET6 {
				err = errors.Join(err, unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 0))
			}
			if err != nil {
				t.Fatal(err)
			}
			if unix.Bind(fd, a.addr) == nil {
				allowed += map[int]string{unix.SOCK_DGRAM: " udp", unix.SOCK_STREAM: " tcp"}[typ] + a.name
			}
			unix.Close(fd)
		}
	}
	return allowed
}
