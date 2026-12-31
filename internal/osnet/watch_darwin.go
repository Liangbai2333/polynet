package osnet

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/route"
	"golang.org/x/sys/unix"
)

// watchSystem watches everything but the interface with the index own, the DNS
// servers that ours reports, and the search domain ourSearch.
func watchSystem(own int, ours func(netip.AddrPort) bool, ourSearch string, logger *slog.Logger) *watcher {
	routes := &routeWatch{own: own, pid: os.Getpid()}
	store := &storeWatch{ours: ours, ourSearch: ourSearch}
	return startWatcher(logger, asleep, source{"routes", routes.run}, source{"DNS settings", store.run})
}

// asleep returns how long the machine has slept since it started. The two
// clocks run at the same rate, but the first one stops during sleep. Neither
// follows the time of day.
func asleep() (time.Duration, error) {
	var awake, total unix.Timespec
	err := errors.Join(
		unix.ClockGettime(unix.CLOCK_UPTIME_RAW, &awake),
		unix.ClockGettime(unix.CLOCK_MONOTONIC_RAW, &total),
	)
	return time.Duration(total.Nano() - awake.Nano()), err
}

// routeWatch reads the kernel's routing messages.
type routeWatch struct {
	own int // index of our utun
	pid int // ours
	up  map[int]int
}

func (r *routeWatch) run(ctx context.Context, started func(), changed func(what string)) error {
	fd, err := routingSocket()
	if err != nil {
		return err
	}
	// The kernel drops messages silently when the buffer is full, and the
	// default only holds about 50. A smaller buffer still works.
	unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 1<<20)
	if err := unix.SetNonblock(fd, true); err != nil {
		unix.Close(fd)
		return fmt.Errorf("routing socket: %w", err)
	}
	f := os.NewFile(uintptr(fd), "routing socket")
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wg.Go(func() {
		<-ctx.Done()
		f.Close()
	})

	ifaces, err := net.Interfaces()
	if err != nil {
		return err
	}
	r.up = make(map[int]int)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp != 0 {
			r.up[iface.Index] |= unix.IFF_UP
		}
		if iface.Flags&net.FlagRunning != 0 {
			r.up[iface.Index] |= unix.IFF_RUNNING
		}
	}
	started()
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		if err != nil {
			changed("lost routing messages")
			if errors.Is(err, unix.ENOBUFS) {
				continue
			}
			return err
		}
		if what := r.relevant(buf[:n]); what != "" {
			changed(what)
		}
	}
}

// relevant returns what changed according to a routing message, "" if core
// does not have to look at it. A message that it cannot read may be a change.
//
// The headers are struct if_msghdr, ifa_msghdr and rt_msghdr. It reads them
// itself because golang.org/x/net/route skips RTM_IFINFO messages without an
// address, which the kernel's never have, and takes rtm_use for the error.
func (r *routeWatch) relevant(b []byte) string {
	const unknown = "unknown routing message"
	u16 := func(i int) int { return int(binary.NativeEndian.Uint16(b[i:])) }
	u32 := func(i int) int { return int(binary.NativeEndian.Uint32(b[i:])) }
	if len(b) < 4 || len(b) != u16(0) || b[2] != unix.RTM_VERSION {
		return unknown
	}
	switch typ := int(b[3]); typ {
	case unix.RTM_IFINFO:
		if len(b) < unix.SizeofIfMsghdr {
			return unknown
		}
		if index, flags := u16(12), u32(8); r.switched(index, flags) {
			return fmt.Sprintf("flags %#x of interface %d", flags, index)
		}
	case unix.RTM_NEWADDR, unix.RTM_DELADDR:
		if len(b) < unix.SizeofIfaMsghdr {
			return unknown
		}
		if index := u16(12); index != r.own {
			return fmt.Sprintf("address of interface %d", index)
		}
	case unix.RTM_ADD, unix.RTM_DELETE, unix.RTM_CHANGE:
		if len(b) < unix.SizeofRtMsghdr {
			return unknown
		}
		pid, errno := u32(16), u32(24)
		if pid == r.pid || errno != 0 {
			return ""
		}
		msgs, err := route.ParseRIB(route.RIBTypeRoute, pad(b))
		if err != nil {
			return unknown
		}
		for _, m := range msgs { // one, in fact
			if m, ok := m.(*route.RouteMessage); ok && r.routeChanged(m) {
				return fmt.Sprintf("route, message type %d from process %d", typ, pid)
			}
		}
	}
	return "" // e.g. RTM_MISS, for each packet without a route
}

// pad returns a copy of a routing message with padding after the last
// address too, which the kernel leaves out of its own messages, and which
// golang.org/x/net/route requires.
func pad(b []byte) []byte {
	padded := make([]byte, (len(b)+3)&^3)
	copy(padded, b)
	binary.NativeEndian.PutUint16(padded, uint16(len(padded)))
	return padded
}

// switched reports whether an interface went up or down. There are messages
// about its other flags too.
func (r *routeWatch) switched(index, flags int) bool {
	if index == r.own {
		return false
	}
	before, known := r.up[index]
	now := flags & (unix.IFF_UP | unix.IFF_RUNNING)
	r.up[index] = now
	return !known || now != before
}

// routeChanged reports whether core has to look at the routes after someone
// else has added, removed or changed this one.
func (r *routeWatch) routeChanged(m *route.RouteMessage) bool {
	// The kernel makes these on its own, for each neighbor.
	if m.Flags&(unix.RTF_LLINFO|unix.RTF_WASCLONED) != 0 {
		return false
	}
	// The system adds routes to our utun. But one that goes or changes may
	// be ours, and then Sync has to put it back.
	if m.Type == unix.RTM_ADD && r.toOwn(m) {
		return false
	}
	switch dst := address(m, unix.RTAX_DST).(type) {
	case *route.Inet4Addr:
		return m.Flags&unix.RTF_IFSCOPE == 0 || isDefault(m, dst.IP[:])
	case *route.Inet6Addr:
		return isDefault(m, dst.IP[:])
	}
	return false
}

// toOwn reports whether the route is one to our utun. Requests from other
// programs may only say so in an address.
func (r *routeWatch) toOwn(m *route.RouteMessage) bool {
	if m.Index == r.own {
		return true
	}
	for _, i := range []int{unix.RTAX_GATEWAY, unix.RTAX_IFP} {
		if a, ok := address(m, i).(*route.LinkAddr); ok && a.Index == r.own {
			return true
		}
	}
	return false
}

func address(m *route.RouteMessage, i int) route.Addr {
	if i < len(m.Addrs) {
		return m.Addrs[i]
	}
	return nil
}

func isDefault(m *route.RouteMessage, dst []byte) bool {
	zero := func(b []byte) bool {
		for _, c := range b {
			if c != 0 {
				return false
			}
		}
		return true
	}
	if m.Flags&unix.RTF_HOST != 0 || !zero(dst) {
		return false
	}
	switch mask := address(m, unix.RTAX_NETMASK).(type) {
	case *route.Inet4Addr:
		return zero(mask.IP[:])
	case *route.Inet6Addr:
		return zero(mask.IP[:])
	}
	return true
}

// storeWatch watches the system's dynamic store with a scutil that keeps
// running. The system also reports the Global keys when our own entries come
// and go, so it compares what they stand for with the last time.
type storeWatch struct {
	ours      func(netip.AddrPort) bool
	ourSearch string

	dns  lastRead // see othersDNS
	ipv4 lastRead // globalIPv4
}

func (s *storeWatch) run(ctx context.Context, started func(), changed func(what string)) error {
	r, w, err := os.Pipe()
	if err != nil {
		return err
	}
	session, err := startScutil(w)
	w.Close()
	if err != nil {
		r.Close()
		return err
	}
	ready, dns, ipv4 := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		readLines(r, func(line string) {
			switch parseEvent(line) {
			case storeReady:
				notify(ready)
			case storeDNS:
				notify(dns)
			case storeIPv4:
				notify(ipv4)
			case storeChanged:
				changed(strings.TrimSpace(line))
			}
		})
	}()
	err = session.write(watchCommands, time.Now().Add(scutilTimeout))
	for err == nil {
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-ended:
			err = errors.New("scutil exited")
		case <-ready:
			s.lookDNS(ctx)
			s.lookIPv4(ctx)
			started()
		case <-dns:
			if s.lookDNS(ctx) {
				changed("DNS configuration")
			}
		case <-ipv4:
			if s.lookIPv4(ctx) {
				changed("primary service")
			}
		}
	}
	stopping, cancel := context.WithTimeout(context.Background(), scutilTimeout)
	defer cancel()
	err = errors.Join(err, session.stop(stopping))
	r.Close()
	<-ended
	return err
}

// lookDNS reads the DNS configuration again, and reports whether anything but
// our part of it may have changed since the last time.
func (s *storeWatch) lookDNS(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, scutilTimeout)
	defer cancel()
	out, err := scutilCommand(ctx, "--dns").Output()
	return s.dns.changed(othersDNS(string(out), s.ours, s.ourSearch), err)
}

// lookIPv4 does the same with the primary service and its router.
func (s *storeWatch) lookIPv4(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, scutilTimeout)
	defer cancel()
	return s.ipv4.changed(scutilShow(ctx, "show "+globalIPv4+"\n"))
}

type lastRead struct {
	known bool // text is set
	text  string
}

// changed keeps text, and reports whether it may differ from the last one.
func (l *lastRead) changed(text string, err error) bool {
	if err != nil {
		return true
	}
	same := l.known && text == l.text
	l.known, l.text = true, text
	return !same
}
