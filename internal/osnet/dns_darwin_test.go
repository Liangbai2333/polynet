package osnet

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// freePort returns a port of 127.0.0.1 that is free for UDP and TCP.
func freePort(t *testing.T) int {
	t.Helper()
	for range 10 {
		udp, tcp, err := listenLoopback(0)
		if err != nil {
			continue
		}
		udp.Close()
		tcp.Close()
		return udp.LocalAddr().(*net.UDPAddr).Port
	}
	t.Fatal("no free port")
	return 0
}

// occupy takes a port like another program, until release. It binds without
// listening, so that no firewall asks about it.
func occupy(t *testing.T, network, addr string, port int) (release func()) {
	t.Helper()
	typ := unix.SOCK_DGRAM
	if network == "tcp" {
		typ = unix.SOCK_STREAM
	}
	family, sa := unix.AF_INET6, unix.Sockaddr(&unix.SockaddrInet6{Port: port})
	if addr != "" { // otherwise all addresses of both families, like net.Listen
		family, sa = unix.AF_INET, &unix.SockaddrInet4{Port: port, Addr: netip.MustParseAddr(addr).As4()}
	}
	fd, err := unix.Socket(family, typ, 0)
	if err != nil {
		t.Fatal(err)
	}
	released := false
	release = func() {
		if !released {
			unix.Close(fd)
			released = true
		}
	}
	t.Cleanup(release)
	if network == "tcp" { // as Go does
		if err := unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_REUSEADDR, 1); err != nil {
			t.Fatal(err)
		}
	}
	if family == unix.AF_INET6 {
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IPV6, unix.IPV6_V6ONLY, 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := unix.Bind(fd, sa); err != nil {
		t.Fatal(err)
	}
	return release
}

func TestListenDNSPort(t *testing.T) {
	dev := &TUN{logger: slog.New(slog.DiscardHandler)}
	port := freePort(t)
	// listen returns the port. It closes the listeners again.
	listen := func(t *testing.T) int {
		t.Helper()
		pc, l, err := dev.listenDNS(port, listenLoopback)
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		defer l.Close()
		udp, tcp := pc.LocalAddr().(*net.UDPAddr).AddrPort(), l.Addr().(*net.TCPAddr).AddrPort()
		if udp != tcp || udp.Addr() != netip.MustParseAddr("127.0.0.1") {
			t.Fatalf("listening at %v and %v", udp, tcp)
		}
		if dev.dnsServer != udp || !dev.dnsServers.has(udp) {
			t.Fatalf("remembered %v of %v, want %v", dev.dnsServer, dev.dnsServers.servers, udp)
		}
		return int(udp.Port())
	}
	if got := listen(t); got != port {
		t.Fatalf("port %d, want %d", got, port)
	}
	type socket struct{ network, addr string }
	for _, tc := range []struct {
		name  string
		other []socket
		moves bool
	}{
		{"UDP", []socket{{"udp", "127.0.0.1"}}, true},
		{"TCP", []socket{{"tcp", "127.0.0.1"}}, true},
		{"both", []socket{{"udp", "127.0.0.1"}, {"tcp", "127.0.0.1"}}, true},
		{"UDP at all IPv4 addresses", []socket{{"udp", "0.0.0.0"}}, true},
		{"TCP at all IPv4 addresses", []socket{{"tcp", "0.0.0.0"}}, true},
		{"UDP at all addresses", []socket{{"udp", ""}}, true},
		{"TCP at all addresses", []socket{{"tcp", ""}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var release []func()
			for _, s := range tc.other {
				release = append(release, occupy(t, s.network, s.addr, port))
			}
			if got := listen(t); (got != port) != tc.moves {
				t.Errorf("port %d with %d in use", got, port)
			}
			for _, f := range release {
				f()
			}
			if got := listen(t); got != port {
				t.Errorf("port %d after the other program has exited, want %d", got, port)
			}
		})
	}
}

// Connections that Polynet closed before a restart do not take its port.
func TestListenDNSTimeWait(t *testing.T) {
	dev := &TUN{logger: slog.New(slog.DiscardHandler)}
	port := freePort(t)
	for range 2 {
		pc, l, err := dev.listenDNS(port, listenLoopback)
		if err != nil {
			t.Fatal(err)
		}
		if got := int(dev.dnsServer.Port()); got != port {
			t.Fatalf("port %d, want %d", got, port)
		}
		client, err := net.Dial("tcp4", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		server, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		server.Close() // the side that closes first waits
		client.Read(make([]byte, 1))
		client.Close()
		l.Close()
		pc.Close()
	}
}

func TestListenDNSFails(t *testing.T) {
	dev := &TUN{logger: slog.New(slog.DiscardHandler)}
	busy := errors.New("busy")
	var ports []int
	pc, l, err := dev.listenDNS(15353, func(port int) (net.PacketConn, net.Listener, error) {
		ports = append(ports, port)
		return nil, nil, busy
	})
	if pc != nil || l != nil || !errors.Is(err, busy) || dev.dnsServer.IsValid() {
		t.Errorf("listenDNS = %v, %v, %v, server %v", pc, l, err, dev.dnsServer)
	}
	if want := append([]int{15353}, make([]int, 10)...); !slices.Equal(ports, want) {
		t.Errorf("tried ports %v", ports)
	}
}

// fakeStore makes the package use a script that does what scutil and configd
// do with the DNS entries, in files. For each change of an entry, its watch
// reports the same keys as macOS 26.5.2.
type fakeStore struct {
	t   *testing.T
	dir string
}

const fakeScutil = `#!/bin/sh
PATH=/bin:/usr/bin
cd 'DIR' || exit 1
if [ "$1" = --dns ]; then
	[ -e fail ] && exit 1
	cat others
	for f in entries/*; do [ -e "$f" ] && cat "$f"; done
	exit 0
fi
changed() {
	printf '  changedKey [%s\n' "0] = $1" '1] = State:/Network/Global/IPv4' '2] = State:/Network/Global/DNS' >> events
}
while read -r command key kind value; do
	echo "$command $key $kind $value" >> commands
	case "$command $key" in
	"d.add ServerAddresses") addr=$value ;;
	"d.add ServerPort") port=$value ;;
	"d.add SupplementalMatchDomains") domain=$value ;;
	"add "*)
		printf 'resolver #9\n  domain   : %s\n  nameserver[0] : %s\n  port     : %s\n  order    : 1\n\n' \
			"$domain" "$addr" "$port" > "entries/$(echo "$key" | tr / _)"
		changed "$key" ;;
	"remove "*)
		rm "entries/$(echo "$key" | tr / _)"
		changed "$key" ;;
	"show State:/Network/Global/IPv4")
		[ -e fail ] && exit 1
		cat ipv4 ;;
	"n.watch "*) tail -n 0 -f events & watch=$! ;;
	"n.list "*) echo "  notifier key [0] = State:/Network/Global/DNS" ;;
	esac
done
[ -n "$watch" ] && kill "$watch"
exit 0
`

const othersSample = `DNS configuration

resolver #1
  nameserver[0] : 192.0.2.1

`

func newFakeStore(t *testing.T) *fakeStore {
	t.Helper()
	s := &fakeStore{t, t.TempDir()}
	if strings.Contains(s.dir, "'") {
		t.Fatalf("directory %q", s.dir)
	}
	if err := os.Mkdir(filepath.Join(s.dir, "entries"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.write("others", othersSample)
	s.write("ipv4", primarySample)
	s.write("events", "")
	s.write("commands", "")
	path := filepath.Join(s.dir, "scutil")
	if err := os.WriteFile(path, []byte(strings.Replace(fakeScutil, "DIR", s.dir, 1)), 0o700); err != nil {
		t.Fatal(err)
	}
	useScutil(t, path)
	return s
}

func (s *fakeStore) write(name, content string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.dir, name), []byte(content), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

func (s *fakeStore) read(name string) string {
	s.t.Helper()
	b, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(b)
}

// event makes the watch print a changed key.
func (s *fakeStore) event(key string) {
	s.t.Helper()
	f, err := os.OpenFile(filepath.Join(s.dir, "events"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		s.t.Fatal(err)
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "  14:17:03.676 (+0.000) changedKey [0] = %s \n", key); err != nil {
		s.t.Fatal(err)
	}
}

// entries returns the domains of the entries with their servers.
func (s *fakeStore) entries() []string {
	s.t.Helper()
	files, err := os.ReadDir(filepath.Join(s.dir, "entries"))
	if err != nil {
		s.t.Fatal(err)
	}
	var list []string
	for _, f := range files {
		domain, r := parseResolver(s.read("entries/" + f.Name()))
		list = append(list, fmt.Sprintf("%s %v", domain, r.server))
	}
	slices.Sort(list)
	return list
}

func TestSyncDNSBeforeListening(t *testing.T) {
	store := newFakeStore(t)
	dev := &TUN{logger: slog.New(slog.DiscardHandler)}
	if taken, err := dev.SyncDNS([]string{"home"}); err == nil || taken != nil {
		t.Errorf("SyncDNS = %v, %v", taken, err)
	}
	if got := store.read("commands"); got != "" || dev.dns != nil {
		t.Errorf("commands to the system:\n%s", got)
	}
	if taken, err := dev.SyncDNS(nil); err != nil || len(taken) != 0 {
		t.Errorf("SyncDNS of nothing = %v, %v", taken, err)
	}
}

// The search domain comes and goes with the other domains, and nobody else's
// entry for it is reported.
func TestSyncDNSSearch(t *testing.T) {
	store := newFakeStore(t)
	dev := &TUN{logger: slog.New(slog.DiscardHandler), search: testSearch}
	defer dev.closeDNS()
	pc, l, err := dev.listenDNS(freePort(t), listenLoopback)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	defer l.Close()
	server := " " + dev.dnsServer.String()
	for _, tt := range []struct{ domains, want []string }{
		{nil, nil},
		{[]string{"home"}, []string{"home" + server, testSearch + server}},
		{[]string{"corp", "home"}, []string{"corp" + server, "home" + server, testSearch + server}},
		{[]string{"corp"}, []string{"corp" + server, testSearch + server}},
		{nil, nil},
	} {
		if taken, err := dev.SyncDNS(tt.domains); err != nil || len(taken) != 0 {
			t.Fatalf("SyncDNS(%q) = %q, %v", tt.domains, taken, err)
		}
		if got := store.entries(); !slices.Equal(got, tt.want) {
			t.Errorf("SyncDNS(%q): entries %q, want %q", tt.domains, got, tt.want)
		}
	}
	commands := store.read("commands")
	for domain, want := range map[string]string{"home": "1", "corp": "1", testSearch: "0"} {
		if text := "SupplementalMatchDomains * " + domain + "\nd.add SupplementalMatchDomainsNoSearch # " + want; !strings.Contains(commands, text) {
			t.Errorf("the commands do not have %q:\n%s", text, commands)
		}
	}
	store.write("others", othersSample+"resolver #2\n  domain   : "+testSearch+"\n  nameserver[0] : 192.0.2.7\n\n")
	if taken, err := dev.SyncDNS([]string{"home"}); err != nil || len(taken) != 0 {
		t.Errorf("SyncDNS = %q, %v with another program's search domain", taken, err)
	}
}

func TestSyncDNSPort(t *testing.T) {
	store := newFakeStore(t)
	dev := &TUN{logger: slog.New(slog.DiscardHandler)}
	defer dev.closeDNS()
	listen := func(port int) (string, func()) {
		t.Helper()
		pc, l, err := dev.listenDNS(port, listenLoopback)
		if err != nil {
			t.Fatal(err)
		}
		stop := func() { pc.Close(); l.Close() }
		t.Cleanup(stop)
		return " " + pc.LocalAddr().String(), stop
	}
	sync := func(domains ...string) {
		t.Helper()
		if taken, err := dev.SyncDNS(domains); err != nil || len(taken) != 0 {
			t.Fatalf("SyncDNS(%v) = %v, %v", domains, taken, err)
		}
	}
	check := func(want ...string) {
		t.Helper()
		if got := store.entries(); !slices.Equal(got, want) {
			t.Fatalf("entries %q, want %q", got, want)
		}
	}
	first, stop := listen(freePort(t))
	sync("home", "corp")
	check("corp"+first, "home"+first)

	// Another program with an entry at our address is still another one.
	store.write("others", othersSample+"resolver #2\n  domain   : home\n  nameserver[0] : 127.0.0.1\n\n")
	if taken, err := dev.SyncDNS([]string{"home", "corp"}); err != nil || !slices.Equal(taken, []string{"home"}) {
		t.Fatalf("SyncDNS = %v, %v, want home taken", taken, err)
	}
	store.write("others", othersSample)

	// All entries move to the new port, even with the same domains.
	stop()
	second, stop := listen(freePort(t))
	if first == second {
		t.Fatal("the same port")
	}
	check("corp"+first, "home"+first)
	sync("home", "corp")
	check("corp"+second, "home"+second)

	// And with other ones.
	stop()
	third, stop := listen(freePort(t))
	sync("home", "lab")
	check("home"+third, "lab"+third)

	// Entries for the last port are withdrawn too.
	stop()
	listen(freePort(t))
	sync()
	check()
}

// Another program has taken our last port over, and has an entry for it. That
// must not keep our entries from moving.
func TestSyncDNSOtherEntry(t *testing.T) {
	store := newFakeStore(t)
	dev := &TUN{logger: slog.New(slog.DiscardHandler)}
	defer dev.closeDNS()
	sync := func(domains ...string) error {
		t.Helper()
		_, err := dev.SyncDNS(domains)
		return err
	}
	check := func(want ...string) {
		t.Helper()
		for i := range want {
			want[i] += " " + dev.dnsServer.String()
		}
		if got := store.entries(); !slices.Equal(got, want) {
			t.Fatalf("entries %q, want %q", got, want)
		}
	}
	listen := func() (stop func()) {
		t.Helper()
		pc, l, err := dev.listenDNS(freePort(t), listenLoopback)
		if err != nil {
			t.Fatal(err)
		}
		stop = func() { pc.Close(); l.Close() }
		t.Cleanup(stop)
		return stop
	}
	other := func(server netip.AddrPort) {
		store.write("others", othersSample+fmt.Sprintf(
			"resolver #2\n  domain   : home\n  nameserver[0] : %v\n  port     : %d\n\n", server.Addr(), server.Port()))
	}
	stop := listen()
	if err := sync("home", "corp"); err != nil {
		t.Fatal(err)
	}
	other(dev.dnsServer)
	stop()
	if err := sync(); err != nil {
		t.Errorf("withdrawing: %v", err)
	}
	check()
	listen()
	if err := sync("corp", "home"); err != nil {
		t.Errorf("at another port: %v", err)
	}
	check("corp", "home")

	// While we listen at the same port, one failure is enough to get over it.
	other(dev.dnsServer)
	if err := sync("corp"); err == nil {
		t.Error("the entry seems to be ours, but nobody noticed")
	}
	for range 2 {
		if err := sync("corp"); err != nil {
			t.Errorf("after the failure: %v", err)
		}
		check("corp")
	}
}

// A command that scutil has not run yet must not undo a later one.
func TestSyncDNSLateCommand(t *testing.T) {
	store := newFakeStore(t)
	dev := &TUN{logger: slog.New(slog.DiscardHandler)}
	defer dev.closeDNS()
	pc, l, err := dev.listenDNS(freePort(t), listenLoopback)
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	defer l.Close()
	if _, err := dev.SyncDNS([]string{"home", "corp"}); err != nil {
		t.Fatal(err)
	}
	stuck := dev.dns
	if err := stuck.process.Signal(unix.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	if _, err := dev.SyncDNS([]string{"home"}); err == nil {
		t.Fatal("no error from a scutil that hangs")
	}
	// configd removes the entries of a scutil that is killed. The script
	// cannot do that.
	for _, d := range []string{"home", "corp"} {
		key := fmt.Sprintf("State:/Network/Service/%s-%s/DNS", stuck.service, d)
		if err := os.Remove(filepath.Join(store.dir, "entries", strings.ReplaceAll(key, "/", "_"))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := dev.SyncDNS([]string{"home", "corp"}); err != nil {
		t.Fatal(err)
	}
	if !stuck.exited() {
		t.Error("the scutil that hangs is still there")
	}
	server := " " + dev.dnsServer.String()
	if got, want := store.entries(), []string{"corp" + server, "home" + server}; !slices.Equal(got, want) {
		t.Errorf("entries %q, want %q", got, want)
	}
}

// Polynet's own entries are no changes, and those of others are.
func TestOwnDNSChanges(t *testing.T) {
	store := newFakeStore(t)
	dev := &TUN{logger: slog.New(slog.DiscardHandler), search: testSearch}
	defer dev.closeDNS()
	_, changes, _ := startSource(t, source{"fake", (&storeWatch{ours: dev.dnsServers.has, ourSearch: testSearch}).run})
	time.Sleep(100 * ms) // it reads the DNS configuration

	check := func(name string, want ...string) {
		t.Helper()
		var got []string
		limit := 5 * time.Second
		for {
			if len(got) == len(want) {
				limit = 200 * ms // nothing more
			}
			select {
			case what := <-changes:
				got = append(got, what)
				continue
			case <-time.After(limit):
			}
			break
		}
		if len(got) != len(want) {
			t.Fatalf("%s: changes %q, want %q", name, got, want)
		}
		for i := range want {
			if !strings.Contains(got[i], want[i]) {
				t.Errorf("%s: changes %q, want %q", name, got, want)
			}
		}
	}
	listen := func() (stop func()) {
		t.Helper()
		pc, l, err := dev.listenDNS(freePort(t), listenLoopback)
		if err != nil {
			t.Fatal(err)
		}
		stop = func() { pc.Close(); l.Close() }
		t.Cleanup(stop)
		return stop
	}
	sync := func(domains ...string) {
		t.Helper()
		if _, err := dev.SyncDNS(domains); err != nil {
			t.Fatal(err)
		}
	}
	const config, primary = "DNS configuration", "primary service"
	stop := listen()
	sync("home", "corp")
	check("our entries")
	sync("home")
	check("one entry less")
	stop()
	listen()
	store.event(globalDNS)
	check("our entries for the last port")
	sync("home", "lab")
	check("another port")
	for _, key := range []string{globalDNS, globalIPv4} {
		if !strings.Contains(store.read("events"), key) {
			t.Fatalf("the fake store did not report %s", key)
		}
		store.event(key)
		check("nothing new")
	}
	store.write("others", strings.Replace(othersSample, "resolver #1\n", "resolver #1\n  search domain[0] : "+testSearch+"\n", 1))
	store.event(globalDNS)
	check("our search domain")
	store.write("others", strings.Replace(othersSample, "192.0.2.1", "192.0.2.2", 1))
	store.event(globalDNS)
	check("another server", config)
	store.event("Setup:/Network/Service/8D1C0483/DNS")
	check("the user's settings", "Setup:/Network/Service/8D1C0483/DNS")
	store.write("ipv4", strings.Replace(primarySample, "192.0.2.1", "192.0.2.2", 1))
	store.event(globalIPv4)
	check("another router", primary)
	store.event(globalIPv4)
	check("the same router")
	store.write("ipv4", noKey)
	store.event(globalIPv4)
	check("no primary service", primary)

	store.write("others", othersSample)
	sync("home", "corp")
	check("another server and our entries at once", config)
	store.write("ipv4", primarySample)
	sync("home")
	check("a primary service and our entries at once", primary)

	// It cannot tell what changed.
	store.write("fail", "")
	store.event(globalDNS)
	check("unreadable DNS configuration", config)
	store.event(globalIPv4)
	check("unreadable primary service", primary)
	if err := os.Remove(filepath.Join(store.dir, "fail")); err != nil {
		t.Fatal(err)
	}
	sync()
	check("the last of our entries")
}
