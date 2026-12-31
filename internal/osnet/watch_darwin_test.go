package osnet

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Interfaces in the constructed messages.
const (
	ownIndex   = 5
	otherIndex = 6
)

// The messages below have the layout that rt_msg1 in XNU gives them.

// header returns one of the system's structs.
func header[T any](h T) []byte {
	return bytes.Clone(unsafe.Slice((*byte)(unsafe.Pointer(&h)), unsafe.Sizeof(h)))
}

// message adds the addresses to a header, nil for those that it does not
// have. There is padding between them, but not after the last one.
func message(b []byte, addrs ...[]byte) []byte {
	end := len(b)
	for _, a := range addrs {
		if a == nil {
			continue
		}
		b = append(b, a...)
		end = len(b)
		b = append(b, make([]byte, max(4, (len(a)+3)&^3)-len(a))...)
	}
	b = b[:end]
	binary.NativeEndian.PutUint16(b, uint16(end))
	return b
}

func inetAddr(addr netip.Addr) []byte {
	if addr.Is4() {
		return append(append([]byte{16, unix.AF_INET, 0, 0}, addr.AsSlice()...), make([]byte, 8)...)
	}
	return append(append([]byte{28, unix.AF_INET6, 0, 0, 0, 0, 0, 0}, addr.AsSlice()...), make([]byte, 4)...)
}

func linkAddr(index int) []byte {
	b := make([]byte, 20)
	b[0], b[1] = 20, unix.AF_LINK
	binary.NativeEndian.PutUint16(b[2:], uint16(index))
	return b
}

// maskAddr is a mask as the kernel keeps it: without a family, and an IPv4
// one without the zeros at its end. That of a default route is empty.
func maskAddr(p netip.Prefix) []byte {
	b := []byte{0, 0xff, 0xff, 0xff}
	if !p.Addr().Is4() {
		b = append(b, b[1:]...)
		b = append(b, 0xff)
	}
	start := len(b)
	b = append(b, make([]byte, p.Addr().BitLen()/8)...)
	for i := range p.Bits() {
		b[start+i/8] |= 0x80 >> (i % 8)
	}
	switch {
	case p.Bits() == 0:
		return []byte{}
	case p.Addr().Is4():
		b = bytes.TrimRight(b, "\x00")
	default:
		b = append(b, make([]byte, 4)...)
	}
	b[0] = byte(len(b))
	return b
}

func interfaceMessage(index, flags int) []byte {
	return message(header(unix.IfMsghdr{Version: unix.RTM_VERSION, Type: unix.RTM_IFINFO, Index: uint16(index), Flags: int32(flags)}))
}

func addressMessage(typ, index int, addr netip.Addr) []byte {
	h := header(unix.IfaMsghdr{Version: unix.RTM_VERSION, Type: uint8(typ), Index: uint16(index), Addrs: unix.RTA_IFP | unix.RTA_IFA})
	if typ == unix.RTM_NEWMADDR || typ == unix.RTM_DELMADDR {
		h = header(unix.IfmaMsghdr{Version: unix.RTM_VERSION, Type: uint8(typ), Index: uint16(index), Addrs: unix.RTA_IFP | unix.RTA_IFA})
	}
	return message(h, linkAddr(index), inetAddr(addr))
}

type testRoute struct {
	unix.RtMsghdr
	addrs [unix.RTAX_MAX][]byte
}

func (r testRoute) bytes() []byte {
	for i, a := range r.addrs {
		if a != nil {
			r.Addrs |= 1 << i
		}
	}
	return message(header(r.RtMsghdr), r.addrs[:]...)
}

// routeMessage is about a route to dst through a gateway on otherIndex, from
// the kernel. edit changes that.
func routeMessage(typ int, dst string, edit func(*testRoute)) []byte {
	p := netip.MustParsePrefix(dst)
	r := testRoute{RtMsghdr: unix.RtMsghdr{
		Version: unix.RTM_VERSION, Type: uint8(typ), Index: otherIndex, Flags: unix.RTF_UP | unix.RTF_GATEWAY | unix.RTF_DONE,
		Use: 1, // not an error
	}}
	r.addrs[unix.RTAX_DST] = inetAddr(p.Addr())
	r.addrs[unix.RTAX_GATEWAY] = inetAddr(netip.MustParseAddr("192.0.2.1"))
	if p.Addr().Is6() {
		r.addrs[unix.RTAX_GATEWAY] = inetAddr(netip.MustParseAddr("fe80::1"))
	}
	if p.IsSingleIP() {
		r.Flags |= unix.RTF_HOST
	} else {
		r.addrs[unix.RTAX_NETMASK] = maskAddr(p)
	}
	if edit != nil {
		edit(&r)
	}
	return r.bytes()
}

// Messages from macOS 26.5.2, about feth70, which is interface 15.
const (
	// ifconfig feth70 down
	realDown = `
		70 00 05 0e 00 00 00 00 42 88 00 00 0f 00 00 00 06 00 00 06 0e 00 00 00 dc 05 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 64 fd 2a 6b 00 00 00 00
		00 00 00 00 00 00 01 00 00 00 00 00 00 00 00 00
	`
	// ifconfig feth70 up
	realUp = `
		70 00 05 0e 00 00 00 00 03 88 00 00 0f 00 00 00 06 00 00 06 0e 00 00 00 dc 05 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 65 fd 2a 6b 00 00 00 00
		00 00 00 00 00 00 01 00 00 00 00 00 00 00 00 00
	`
	// ifconfig feth70 inet 192.0.2.1/24 alias
	realAdd = `
		87 00 05 01 0f 00 00 00 01 01 00 00 07 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 10 02 00 00
		c0 00 02 00 00 00 00 00 00 00 00 00 14 12 0f 00 06 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		07 ff ff ff ff ff ff
	`
	// route -n add -net 192.0.2.0/24 192.0.2.2, which exists
	realFailure = `
		84 00 05 01 00 00 00 00 03 08 00 00 07 00 00 00 84 2a 00 00 01 00 00 00 11 00 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 10 02 00 00
		c0 00 02 00 00 00 00 00 00 00 00 00 10 02 00 00 c0 00 02 02 00 00 00 00 00 00 00 00 07 02 00 00
		ff ff ff 00
	`
)

func TestRealRoutingMessages(t *testing.T) {
	r := &routeWatch{own: ownIndex, pid: 4242, up: map[int]int{15: unix.IFF_UP | unix.IFF_RUNNING}}
	for _, step := range []struct{ name, msg, want string }{
		{"down", realDown, "flags 0x8842 of interface 15"},
		{"still down", realDown, ""},
		{"up", realUp, "flags 0x8803 of interface 15"},
		{"route added", realAdd, "route, message type 1 from process 0"},
		{"failure", realFailure, ""},
	} {
		msg, err := hex.DecodeString(strings.Join(strings.Fields(step.msg), ""))
		if err != nil {
			t.Fatal(err)
		}
		if got := r.relevant(msg); got != step.want {
			t.Errorf("%s: %q, want %q", step.name, got, step.want)
		}
	}
	// The constructed messages are like them.
	link := linkAddr(15)
	link[4] = 6 // type of the interface
	made := routeMessage(unix.RTM_ADD, "192.0.2.0/24", func(r *testRoute) {
		r.Index, r.Flags, r.Use = 15, unix.RTF_UP|unix.RTF_CLONING, 0
		r.addrs[unix.RTAX_GATEWAY] = link
	})
	if want := strings.Join(strings.Fields(realAdd), " "); fmt.Sprintf("% x", made) != want {
		t.Errorf("constructed\n% x, want\n%s", made, want)
	}
}

func TestRoutingMessages(t *testing.T) {
	const pid = 4242
	flags := func(f int32) func(*testRoute) {
		return func(r *testRoute) { r.Flags |= f }
	}
	from := func(pid int32) func(*testRoute) {
		return func(r *testRoute) { r.Pid = pid }
	}
	index := func(i uint16) func(*testRoute) {
		return func(r *testRoute) { r.Index = i }
	}
	// Requests often name the interface like this.
	link := func(addr, index int) func(*testRoute) {
		return func(r *testRoute) {
			r.Index, r.Pid = 0, pid+1
			r.addrs[addr] = linkAddr(index)
		}
	}
	all := func(edits ...func(*testRoute)) func(*testRoute) {
		return func(r *testRoute) {
			for _, edit := range edits {
				edit(r)
			}
		}
	}
	noMask := func(r *testRoute) { r.addrs[unix.RTAX_NETMASK] = nil }
	failed := func(r *testRoute) { r.Errno, r.Use = int32(unix.EEXIST), 0 }
	rt := routeMessage
	const up, running = unix.IFF_UP, unix.IFF_RUNNING
	for _, tc := range []struct {
		name string
		msg  []byte
		want string // a part of it
	}{
		// Interfaces. otherIndex is up and running at first.
		{"interface down", interfaceMessage(otherIndex, running), "flags 0x40 of interface 6"},
		{"interface not running", interfaceMessage(otherIndex, up), "flags 0x1 of interface 6"},
		{"interface has other flags", interfaceMessage(otherIndex, up|running|unix.IFF_PROMISC), ""},
		{"new interface", interfaceMessage(otherIndex+1, 0), "flags 0x0 of interface 7"},
		{"our utun down", interfaceMessage(ownIndex, 0), ""},

		{"IPv4 address added", addressMessage(unix.RTM_NEWADDR, otherIndex, netip.MustParseAddr("192.0.2.7")), "address of interface 6"},
		{"IPv4 address removed", addressMessage(unix.RTM_DELADDR, otherIndex, netip.MustParseAddr("192.0.2.7")), "address of interface 6"},
		{"IPv6 address added", addressMessage(unix.RTM_NEWADDR, otherIndex, netip.MustParseAddr("2001:db8::7")), "address of interface 6"},
		{"IPv6 address removed", addressMessage(unix.RTM_DELADDR, otherIndex, netip.MustParseAddr("2001:db8::7")), "address of interface 6"},
		{"address of our utun added", addressMessage(unix.RTM_NEWADDR, ownIndex, localIP), ""},
		{"address of our utun removed", addressMessage(unix.RTM_DELADDR, ownIndex, localIP), ""},
		{"multicast group joined", addressMessage(unix.RTM_NEWMADDR, otherIndex, netip.MustParseAddr("224.0.0.251")), ""},
		{"multicast group left", addressMessage(unix.RTM_DELMADDR, otherIndex, netip.MustParseAddr("224.0.0.251")), ""},

		// IPv4 routes
		{"route added", rt(unix.RTM_ADD, "10.0.0.0/8", nil), "route, message type 1 from process 0"},
		{"route removed", rt(unix.RTM_DELETE, "10.0.0.0/8", nil), "route, message type 2"},
		{"route changed", rt(unix.RTM_CHANGE, "10.0.0.0/8", nil), "route, message type 3"},
		{"host route added", rt(unix.RTM_ADD, "100.64.0.5/32", nil), "route"},
		{"half of all addresses", rt(unix.RTM_ADD, "0.0.0.0/1", nil), "route"},
		{"route of another program", rt(unix.RTM_ADD, "10.0.0.0/8", from(pid+1)), "route, message type 1 from process 4243"},
		{"route to another interface", rt(unix.RTM_ADD, "10.0.0.0/8", link(unix.RTAX_GATEWAY, otherIndex)), "route"},
		{"scoped route added", rt(unix.RTM_ADD, "10.0.0.0/8", flags(unix.RTF_IFSCOPE)), ""},
		{"scoped route removed", rt(unix.RTM_DELETE, "10.0.0.0/8", flags(unix.RTF_IFSCOPE)), ""},
		{"scoped half of all addresses", rt(unix.RTM_ADD, "0.0.0.0/1", flags(unix.RTF_IFSCOPE)), ""},

		// Default routes
		{"default route added", rt(unix.RTM_ADD, "0.0.0.0/0", nil), "route"},
		{"default route removed", rt(unix.RTM_DELETE, "0.0.0.0/0", nil), "route"},
		{"default route changed", rt(unix.RTM_CHANGE, "0.0.0.0/0", nil), "route"},
		{"scoped default route", rt(unix.RTM_ADD, "0.0.0.0/0", flags(unix.RTF_IFSCOPE)), "route"},
		{"scoped default route, the mask not last", rt(unix.RTM_ADD, "0.0.0.0/0", all(flags(unix.RTF_IFSCOPE), link(unix.RTAX_IFP, otherIndex))), "route"},
		{"scoped default route without a mask", rt(unix.RTM_ADD, "0.0.0.0/0", all(flags(unix.RTF_IFSCOPE), noMask)), "route"},
		{"IPv6 default route added", rt(unix.RTM_ADD, "::/0", nil), "route"},
		{"IPv6 default route removed", rt(unix.RTM_DELETE, "::/0", nil), "route"},

		// Other IPv6 routes
		{"IPv6 route", rt(unix.RTM_ADD, "2001:db8::/32", nil), ""},
		{"IPv6 host route", rt(unix.RTM_DELETE, "2001:db8::1/128", nil), ""},
		{"half of all IPv6 addresses", rt(unix.RTM_ADD, "::/1", nil), ""},

		// What Polynet did
		{"our route added", rt(unix.RTM_ADD, "100.64.0.5/32", all(index(ownIndex), from(pid))), ""},
		{"our route removed", rt(unix.RTM_DELETE, "100.64.0.5/32", all(index(ownIndex), from(pid))), ""},
		{"our route changed", rt(unix.RTM_CHANGE, "100.64.0.5/32", all(index(ownIndex), from(pid))), ""},
		{"we removed another route", rt(unix.RTM_DELETE, "100.64.0.5/32", from(pid)), ""},

		// What others did to our utun. A route that goes may be ours.
		{"the kernel's route to our utun", rt(unix.RTM_ADD, "100.64.0.0/30", index(ownIndex)), ""},
		{"another program's route to our utun", rt(unix.RTM_ADD, "100.64.0.0/30", link(unix.RTAX_GATEWAY, ownIndex)), ""},
		{"another program's route through our utun", rt(unix.RTM_ADD, "100.64.0.0/30", link(unix.RTAX_IFP, ownIndex)), ""},
		{"the kernel removed our route", rt(unix.RTM_DELETE, "100.64.0.5/32", index(ownIndex)), "route, message type 2 from process 0"},
		{"another program removed our route", rt(unix.RTM_DELETE, "100.64.0.0/30", all(link(unix.RTAX_GATEWAY, ownIndex), index(ownIndex))), "route, message type 2 from process 4243"},
		{"another program changed our route", rt(unix.RTM_CHANGE, "100.64.0.5/32", link(unix.RTAX_GATEWAY, ownIndex)), "route, message type 3 from process 4243"},
		{"another program failed to remove our route", rt(unix.RTM_DELETE, "100.64.0.5/32", all(link(unix.RTAX_GATEWAY, ownIndex), failed)), ""},
		{"scoped route of our utun removed", rt(unix.RTM_DELETE, "224.0.0.0/4", all(index(ownIndex), flags(unix.RTF_IFSCOPE))), ""},
		{"cloned route of our utun removed", rt(unix.RTM_DELETE, "100.64.0.1/32", all(index(ownIndex), flags(unix.RTF_WASCLONED))), ""},

		// Made by the system all the time
		{"ARP entry added", rt(unix.RTM_ADD, "192.0.2.9/32", flags(unix.RTF_LLINFO|unix.RTF_WASCLONED)), ""},
		{"ARP entry removed", rt(unix.RTM_DELETE, "192.0.2.9/32", flags(unix.RTF_LLINFO|unix.RTF_WASCLONED)), ""},
		{"static ARP entry", rt(unix.RTM_ADD, "192.0.2.9/32", flags(unix.RTF_LLINFO)), ""},
		{"cloned route", rt(unix.RTM_ADD, "198.51.100.1/32", flags(unix.RTF_WASCLONED)), ""},

		// No change
		{"no route found", rt(unix.RTM_MISS, "203.0.113.1/32", nil), ""},
		{"someone reads a route", rt(unix.RTM_GET, "0.0.0.0/0", nil), ""},
		{"redirect", rt(unix.RTM_REDIRECT, "203.0.113.1/32", flags(unix.RTF_DYNAMIC)), ""},
		{"failed to add", rt(unix.RTM_ADD, "10.0.0.0/8", failed), ""},
		{"unknown type", []byte{8, 0, unix.RTM_VERSION, 0x70, 0, 0, 0, 0}, ""},

		// Unknown messages may be anything.
		{"empty", nil, "unknown"},
		{"no length", make([]byte, 64), "unknown"},
		{"cut off after an address", rt(unix.RTM_ADD, "10.0.0.0/8", nil)[:92+16], "unknown"},
		{"another version", []byte{8, 0, unix.RTM_VERSION + 1, unix.RTM_MISS, 0, 0, 0, 0}, "unknown"},
		{"short interface message", message(interfaceMessage(otherIndex, up|running)[:111]), "unknown"},
		{"short address message", message(addressMessage(unix.RTM_NEWADDR, ownIndex, localIP)[:19]), "unknown"},
		{"short route message", message(rt(unix.RTM_ADD, "10.0.0.0/8", from(pid))[:91]), "unknown"},
		{"short address in a route message", message(rt(unix.RTM_ADD, "10.0.0.0/8", nil)[:92+8]), "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &routeWatch{own: ownIndex, pid: pid, up: map[int]int{otherIndex: up | running, ownIndex: up | running}}
			if got := r.relevant(tc.msg); (got != "") != (tc.want != "") || !strings.Contains(got, tc.want) {
				t.Errorf("relevant = %q, want %q", got, tc.want)
			}
		})
	}
}

// Requests have padding after the last address too, unlike the messages of
// the kernel. Both must be read, whatever the lengths of the masks.
func TestRouteMessagePadding(t *testing.T) {
	r := &routeWatch{own: ownIndex, pid: 4242}
	for bits := range 32 {
		dst := netip.PrefixFrom(netip.IPv4Unspecified(), bits)
		b := routeMessage(unix.RTM_ADD, dst.String(), func(r *testRoute) { r.Flags |= unix.RTF_IFSCOPE })
		padded := slices.Clone(b)
		if n := len(maskAddr(dst)); n == 0 || n%4 != 0 {
			padded = message(append(padded, make([]byte, 4-n%4)...))
		}
		for _, msg := range [][]byte{b, padded} {
			before := slices.Clone(msg)
			got := r.relevant(msg)
			// Among the scoped routes, only the default one matters.
			if (got != "") != (bits == 0) || strings.HasPrefix(got, "unknown") {
				t.Errorf("%v, message of %d bytes: %q", dst, len(msg), got)
			}
			if !bytes.Equal(msg, before) {
				t.Errorf("%v: relevant changed the message", dst)
			}
		}
	}
}

// An interface that goes up and down is a change each time.
func TestInterfaceSwitches(t *testing.T) {
	r := &routeWatch{own: ownIndex, up: make(map[int]int)}
	const on = unix.IFF_UP | unix.IFF_RUNNING
	for i, step := range []struct {
		flags int
		want  bool
	}{{on, true}, {on, false}, {0, true}, {0, false}, {on, true}, {on | unix.IFF_ALLMULTI, false}, {unix.IFF_UP, true}} {
		if got := r.relevant(interfaceMessage(otherIndex, step.flags)); (got != "") != step.want {
			t.Errorf("step %d: %q, want one: %t", i, got, step.want)
		}
	}
}

func TestAsleep(t *testing.T) {
	boot, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		t.Fatal(err)
	}
	before, err := asleep()
	if err != nil {
		t.Fatal(err)
	}
	// Far less than the time of day would give.
	if up := time.Since(time.Unix(boot.Unix())); before < 0 || before > up+time.Minute {
		t.Errorf("asleep for %v in %v", before, up)
	}
	time.Sleep(50 * ms)
	after, err := asleep()
	if d := (after - before).Abs(); err != nil || d > time.Second {
		t.Errorf("asleep for %v while awake, %v", d, err)
	}
}

// The tests below run the sources on the real system, without changing it.

// startSource runs s until the test ends or stop is called. The channels get
// what it reports.
func startSource(t *testing.T, s source) (started chan struct{}, changes chan string, stop func() error) {
	t.Helper()
	started, changes = make(chan struct{}, 100), make(chan string, 100)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- s.run(ctx, func() { started <- struct{}{} }, func(what string) { changes <- what })
	}()
	var err error
	stopped := false
	stop = func() error {
		t.Helper()
		if stopped {
			return err
		}
		stopped = true
		cancel()
		select {
		case err = <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("the source did not stop")
		}
		return err
	}
	t.Cleanup(func() { stop() })
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the source did not start")
	}
	return started, changes, stop
}

func TestRouteWatch(t *testing.T) {
	r := &routeWatch{own: ownIndex, pid: os.Getpid()}
	_, _, stop := startSource(t, source{"routes", r.run})
	// Reading waits for messages, which stopping must interrupt.
	time.Sleep(20 * ms)
	began := time.Now()
	stop()
	if d := time.Since(began); d > time.Second {
		t.Errorf("stopping took %v", d)
	}
	if len(r.up) == 0 {
		t.Error("no interfaces")
	}
}

// scutils returns the scutil processes that the process pid has started.
func scutils(t *testing.T, pid int) []int {
	t.Helper()
	out, err := exec.Command("/usr/bin/pgrep", "-P", strconv.Itoa(pid), "-x", "scutil").Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil // none
	}
	if err != nil {
		t.Fatal(err)
	}
	var pids []int
	for f := range strings.FieldsSeq(string(out)) {
		pid, err := strconv.Atoi(f)
		if err != nil {
			t.Fatal(err)
		}
		pids = append(pids, pid)
	}
	return pids
}

func waitUntil(t *testing.T, what string, limit time.Duration, ok func() bool) {
	t.Helper()
	for until := time.Now().Add(limit); !ok(); time.Sleep(5 * ms) {
		if time.Now().After(until) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

func noServers(netip.AddrPort) bool { return false }

func TestStoreWatch(t *testing.T) {
	s := &storeWatch{ours: noServers}
	compares := false // from the start
	started, _, stop := startSource(t, source{"scutil", func(ctx context.Context, started func(), changed func(string)) error {
		return s.run(ctx, func() {
			compares = s.dns.known && s.ipv4.known
			started()
		}, changed)
	}})
	if pids := scutils(t, os.Getpid()); len(pids) != 1 {
		t.Errorf("scutil processes %v", pids)
	}
	time.Sleep(50 * ms)
	stop()
	if left := scutils(t, os.Getpid()); len(left) != 0 {
		t.Errorf("scutil still runs: %v", left)
	}
	if len(started) != 0 {
		t.Error("started twice")
	}
	if !compares {
		t.Error("it has nothing to compare the first change with")
	}
	if !strings.HasPrefix(s.dns.text, "DNS configuration\n") {
		t.Errorf("DNS configuration %q", s.dns.text)
	}
	if _, err := parsePrimary(s.ipv4.text); err != nil {
		t.Errorf("primary service: %v", err)
	}
}

// scutil exits on its own when its input ends, also while it is watching.
func TestScutilExits(t *testing.T) {
	s, err := startScutil(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.process.Kill()
	if err := s.write(watchCommands, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * ms)
	if s.exited() {
		t.Fatal("it did not wait for input")
	}
	s.input.Close()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("it still runs")
	}
}

// Even a scutil that hangs is gone after stopping.
func TestStoreWatchHangs(t *testing.T) {
	_, _, stop := startSource(t, source{"scutil", (&storeWatch{ours: noServers}).run})
	pids := scutils(t, os.Getpid())
	if len(pids) != 1 {
		t.Fatalf("scutil processes %v", pids)
	}
	if err := unix.Kill(pids[0], unix.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	stop()
	if left := scutils(t, os.Getpid()); len(left) != 0 {
		t.Errorf("scutil still runs: %v", left)
	}
}

// When scutil exits, another one takes over, and that counts as a change.
func TestStoreWatchRestarts(t *testing.T) {
	w := startWatcher(slog.New(slog.DiscardHandler), asleep, source{"scutil", (&storeWatch{ours: noServers}).run})
	defer w.stop()
	var first []int
	waitUntil(t, "scutil", 5*time.Second, func() bool { first = scutils(t, os.Getpid()); return len(first) == 1 })
	time.Sleep(100 * ms)
	if err := unix.Kill(first[0], unix.SIGKILL); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	select {
	case <-w.signals:
	case <-time.After(5 * time.Second):
		t.Fatal("no signal")
	}
	if d := time.Since(began); d < minRetry {
		t.Errorf("a signal after %v: before another scutil could run", d)
	}
	if now := scutils(t, os.Getpid()); len(now) != 1 || now[0] == first[0] {
		t.Errorf("scutil processes %v after %v", now, first)
	}
	w.stop()
	if left := scutils(t, os.Getpid()); len(left) != 0 {
		t.Errorf("scutil still runs: %v", left)
	}
}

// When Polynet is killed, scutil exits because its input ends.
func TestStoreWatchKilled(t *testing.T) {
	const env = "POLYNET_WATCH_CHILD"
	if os.Getenv(env) != "" {
		w := watchSystem(ownIndex, noServers, "", slog.New(slog.DiscardHandler))
		time.Sleep(20 * time.Second) // killed before
		w.stop()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestStoreWatchKilled$")
	cmd.Env = append(os.Environ(), env+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	var pids []int
	waitUntil(t, "scutil", 10*time.Second, func() bool { pids = scutils(t, cmd.Process.Pid); return len(pids) == 1 })
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "scutil to exit", 5*time.Second, func() bool { return errors.Is(unix.Kill(pids[0], 0), unix.ESRCH) })
}

// Without scutil, the other source still works, and the log says so once.
func TestNoScutil(t *testing.T) {
	useScutil(t, filepath.Join(t.TempDir(), "no-such-program"))
	var log lockedBuffer
	change := make(chan struct{})
	other := func(ctx context.Context, started func(), changed func(string)) error {
		started()
		<-change
		changed("test")
		<-ctx.Done()
		return ctx.Err()
	}
	w := startWatcher(slog.New(slog.NewTextHandler(&log, nil)), asleep,
		source{"other", other}, source{"scutil", (&storeWatch{ours: noServers}).run})
	defer w.stop()
	time.Sleep(1500 * ms) // it tries twice
	if len(w.signals) != 0 {
		t.Error("a signal without a change")
	}
	close(change)
	select {
	case <-w.signals:
	case <-time.After(5 * time.Second):
		t.Error("no signal")
	}
	if got := log.take(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "no such file") {
		t.Errorf("log:\n%s", got)
	}
}

func useScutil(t *testing.T, path string) {
	t.Helper()
	before := scutilPath
	scutilPath = path
	t.Cleanup(func() { scutilPath = before })
}

// The LAN of this machine, whatever it is.
func TestReadDHCP(t *testing.T) {
	if _, _, err := dhcpServers(); err != nil {
		t.Error(err)
	}
}

// A stuck scutil must not hold core up for long.
func TestReadDHCPStuck(t *testing.T) {
	path := filepath.Join(t.TempDir(), "scutil")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec /bin/sleep 20\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	useScutil(t, path)
	dev := &TUN{index: -1, lan: lanServers{read: dhcpServers, logger: slog.New(slog.DiscardHandler)}}
	began := time.Now()
	stuck, err := dev.LAN()
	if d := time.Since(began); err != nil || d < scutilTimeout || d > scutilTimeout+3*time.Second {
		t.Errorf("LAN took %v: %v", d, err)
	}
	if dev.lan.failure == "" {
		t.Error("no failure")
	}
	dev.lan.read = func() (string, []string, error) { return "", nil, nil }
	if lan, err := dev.LAN(); err != nil || !slices.Equal(stuck, lan) {
		t.Errorf("LAN = %v, then %v, %v", stuck, lan, err)
	}
}
