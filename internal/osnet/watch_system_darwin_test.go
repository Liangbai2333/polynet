//go:build systest

package osnet

import (
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// Run only in a disposable VM. Nothing here touches its real interfaces: the
// tests may be running over them.

func command(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v: %s", name, strings.Join(args, " "), err, out)
	}
}

// fakeEthernet makes an interface that is up, connected to another one.
func fakeEthernet(t *testing.T) *net.Interface {
	t.Helper()
	const name, peer = "feth70", "feth71"
	for _, n := range []string{name, peer} {
		if _, err := net.InterfaceByName(n); err == nil {
			t.Fatalf("%s exists already", n)
		}
	}
	for _, n := range []string{name, peer} {
		command(t, "/sbin/ifconfig", n, "create")
		iface, err := net.InterfaceByName(n)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			command(t, "/sbin/ifconfig", n, "destroy")
			waitUntil(t, n+" and its routes to go", 3*time.Second, func() bool {
				s, err := readState()
				if err != nil {
					t.Fatal(err)
				}
				return s.names[iface.Index] == "" && !slices.ContainsFunc(s.routes, func(r entry) bool { return r.index == iface.Index })
			})
		})
	}
	command(t, "/sbin/ifconfig", name, "peer", peer)
	command(t, "/sbin/ifconfig", peer, "up")
	command(t, "/sbin/ifconfig", name, "up")
	iface, err := net.InterfaceByName(name)
	if err != nil {
		t.Fatal(err)
	}
	return iface
}

func TestSystemWatchInterfaces(t *testing.T) {
	dev := openSystemTUN(t)
	iface := fakeEthernet(t).Name
	ifconfig := func(args ...string) func() {
		return func() { t.Helper(); command(t, "/sbin/ifconfig", append([]string{iface}, args...)...) }
	}
	lan := func(want bool) {
		t.Helper()
		got, err := dev.LAN()
		if err != nil || slices.Contains(got, prefix("192.0.2.0/24")) != want {
			t.Errorf("LAN = %v, %v, want 192.0.2.0/24 in it: %t", got, err, want)
		}
	}
	checkSignal(t, dev, "IPv4 address added", ifconfig("inet", "192.0.2.1/24", "alias"))
	lan(true)
	checkSignal(t, dev, "IPv4 address removed", ifconfig("inet", "192.0.2.1", "-alias"))
	lan(false)
	checkSignal(t, dev, "IPv6 address added", ifconfig("inet6", "2001:db8::1/64", "alias"))
	checkSignal(t, dev, "IPv6 address removed", ifconfig("inet6", "2001:db8::1", "-alias"))
	checkSignal(t, dev, "interface down", ifconfig("down"))
	checkSignal(t, dev, "interface up", ifconfig("up"))
	if dev.Slept() {
		t.Error("it did not sleep")
	}
}

func TestSystemWatchRoutes(t *testing.T) {
	dev := openSystemTUN(t)
	iface := fakeEthernet(t)
	command(t, "/sbin/ifconfig", iface.Name, "inet", "192.0.2.1/24", "alias")
	route := func(args ...string) func() {
		return func() { t.Helper(); command(t, "/sbin/route", append([]string{"-n"}, args...)...) }
	}
	const dst = "203.0.113.0/24"
	checkSignal(t, dev, "route added", route("add", "-net", dst, "192.0.2.2"))
	checkSignal(t, dev, "gateway changed", route("change", "-net", dst, "192.0.2.3"))
	checkSignal(t, dev, "route removed", route("delete", "-net", dst, "192.0.2.3"))
	checkSignal(t, dev, "host route added", route("add", "-host", "203.0.113.5", "192.0.2.2"))
	checkSignal(t, dev, "host route removed", route("delete", "-host", "203.0.113.5", "192.0.2.2"))
	checkQuiet(t, dev, "scoped route", func() {
		route("add", "-net", dst, "192.0.2.2", "-ifscope", iface.Name)()
		route("delete", "-net", dst, "192.0.2.2", "-ifscope", iface.Name)()
	})
	checkQuiet(t, dev, "failure to add a route", func() {
		// The route to the interface's own prefix exists.
		if out, err := exec.Command("/sbin/route", "-n", "add", "-net", "192.0.2.0/24", "192.0.2.2").CombinedOutput(); err == nil && !strings.Contains(string(out), "exists") {
			t.Fatalf("added the route: %s", out)
		}
	})
	checkQuiet(t, dev, "ARP", func() {
		// Nobody answers. The entry comes and stays incomplete.
		conn, err := net.Dial("udp4", "192.0.2.77:9")
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.Write([]byte("probe"))
	})
}

// Another program removes routes of ours. The next Sync puts them back, and
// that is no change.
func TestSystemWatchRemovedRoutes(t *testing.T) {
	dev := openSystemTUN(t)
	peers := []netip.Prefix{prefix("100.64.0.2/32"), prefix("100.64.0.4/30")}
	syncRoutes(t, dev, peers)
	for _, p := range peers {
		checkSignal(t, dev, p.String()+" removed", func() { changeRoute(t, "delete", on(p, dev.index)) })
		checkRoute(t, p, "")
		checkQuiet(t, dev, p.String()+" put back", func() { syncRoutes(t, dev, peers) })
		checkRoute(t, p, dev.Interface())
	}
}

func TestSystemWatchDNS(t *testing.T) {
	dev := openSystemTUN(t)
	// Another program with keys of its own, like a VPN.
	var other *scutilSession
	send := func(commands string) func() {
		return func() {
			t.Helper()
			if err := other.write(commands, time.Now().Add(time.Second)); err != nil {
				t.Fatal(err)
			}
		}
	}
	other, err := startScutil(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		other.input.Close()
		<-other.done
	})
	dns := func(server string) string {
		return "d.init\nd.add ServerAddresses * " + server + "\nd.add SupplementalMatchDomains * pnvpn.example\n"
	}
	for _, key := range []string{"State:/Network/Service/pntest/DNS", "Setup:/Network/Service/pntest/DNS"} {
		checkSignal(t, dev, key+" added", send(dns("192.0.2.53")+"add "+key+" temporary\n"))
		checkSignal(t, dev, key+" changed", send(dns("192.0.2.54")+"set "+key+"\n"))
		checkSignal(t, dev, key+" removed", send("remove "+key+"\n"))
	}
	var remove func()
	checkSignal(t, dev, "file in /etc/resolver added", func() { remove = otherResolver(t, "pnfile") })
	checkSignal(t, dev, "file in /etc/resolver removed", func() { remove() })
}

// Polynet's own changes cause no signals, whether or not another program has
// DNS entries too.
func TestSystemWatchOwn(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	routes := []netip.Prefix{prefix("100.64.0.2/32"), prefix("100.64.0.4/30")}
	own := func(when string) {
		t.Helper()
		checkQuiet(t, dev, when+": routes added", func() { syncRoutes(t, dev, routes) })
		checkQuiet(t, dev, when+": routes changed", func() { syncRoutes(t, dev, routes[1:]) })
		checkQuiet(t, dev, when+": routes removed", func() { syncRoutes(t, dev, nil) })
		checkQuiet(t, dev, when+": domains added", func() { syncDNS(t, dev, "pnowna", "pnownb") })
		checkQuiet(t, dev, when+": domains changed", func() { syncDNS(t, dev, "pnownb", "pnownc") })
		checkQuiet(t, dev, when+": cache flushed", func() {
			if err := dev.FlushDNS(); err != nil {
				t.Fatal(err)
			}
		})
		checkQuiet(t, dev, when+": domains removed", func() { syncDNS(t, dev) })
	}
	own("alone")

	other, err := startScutil(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		other.input.Close()
		<-other.done
	})
	const key = "State:/Network/Service/pntest/DNS"
	checkSignal(t, dev, "another program's entry", func() {
		if err := other.write("d.init\nd.add ServerAddresses * 192.0.2.53\nd.add SupplementalMatchDomains * pnvpn.example\nadd "+key+" temporary\n",
			time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
	})
	own("next to another program")
}

// This only logs what the system reports when our entries come and go. On
// macOS 26.5.2 that is the key of the entry, State:/Network/Global/IPv4 and
// State:/Network/Global/DNS, which is why storeWatch compares.
func TestSystemWatchGlobalDNS(t *testing.T) {
	dev := openSystemTUN(t)
	listenDNS(t, dev)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	s, err := startScutil(w)
	w.Close()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		readLines(r, func(line string) { t.Log(strings.TrimSpace(line)) })
	}()
	if err := s.write(watchCommands, time.Now().Add(time.Second)); err != nil {
		t.Error(err)
	}
	for _, domains := range [][]string{{"pnglobal"}, nil} {
		time.Sleep(500 * time.Millisecond)
		t.Logf("now SyncDNS(%v)", domains)
		syncDNS(t, dev, domains...)
	}
	time.Sleep(500 * time.Millisecond)
	s.input.Close()
	<-done
	<-s.done
}
