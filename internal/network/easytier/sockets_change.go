package easytier

import (
	"io"
	"maps"
	"net"
	"net/netip"
	"runtime"
	"slices"

	"tailscale.com/net/netmon"
)

// The default interface can stay the same across a change of Wi-Fi. Ignore
// temporary IPv6 addresses, and even their prefixes if we have IPv4.
type physicalNetwork struct {
	index    int
	prefixes []netip.Prefix // IPv4 /32s or IPv6 networks, sorted and unique
}

func (p physicalNetwork) available() bool {
	return p.index != 0 && len(p.prefixes) != 0
}

func (p physicalNetwork) equal(other physicalNetwork) bool {
	return p.index == other.index && slices.Equal(p.prefixes, other.prefixes)
}

// currentPhysical returns the network of the default route. While a VPN has
// that route, read may find none: then it is the network of the interface that
// physicalInterface returns, which may be nil. On Windows, read returns the
// VPN's interface, so physicalInterface comes first.
func currentPhysical(read func() (netmon.DefaultRouteDetails, error), physicalInterface func() int) physicalNetwork {
	var route netmon.DefaultRouteDetails
	var err error
	if runtime.GOOS == "windows" && physicalInterface != nil {
		route.InterfaceIndex = physicalInterface()
	} else if route, err = retryRead(read); err != nil {
		if physicalInterface == nil {
			return physicalNetwork{}
		}
		route = netmon.DefaultRouteDetails{InterfaceIndex: physicalInterface()}
	}
	var iface *net.Interface
	if route.InterfaceIndex > 0 {
		iface, err = net.InterfaceByIndex(route.InterfaceIndex)
	} else {
		// Linux can report just the name.
		iface, err = net.InterfaceByName(route.InterfaceName)
	}
	if err != nil {
		return physicalNetwork{}
	}
	p := physicalNetwork{index: iface.Index}
	if iface.Flags&net.FlagUp != 0 {
		if addrs, err := iface.Addrs(); err == nil {
			p.prefixes = physicalPrefixes(addrs)
		}
	}
	return p
}

func physicalPrefixes(addrs []net.Addr) []netip.Prefix {
	var v4, v6 []netip.Prefix
	for _, addr := range addrs {
		subnet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(subnet.IP)
		if !ok || !ip.IsGlobalUnicast() {
			continue
		}
		if ip = ip.Unmap(); ip.Is4() {
			v4 = append(v4, netip.PrefixFrom(ip, 32))
		} else if bits, size := subnet.Mask.Size(); size == 128 {
			v6 = append(v6, netip.PrefixFrom(ip, bits).Masked())
		}
	}
	prefixes := v4
	if len(prefixes) == 0 {
		prefixes = v6
	}
	slices.SortFunc(prefixes, netip.Prefix.Compare)
	return slices.Compact(prefixes)
}

// Connecting a UDP socket asks the OS to select a source without sending a packet.
func udpSource(dst netip.AddrPort) netip.Addr {
	c, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(dst))
	if err != nil {
		return netip.Addr{}
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap()
}

type trackedSocket interface {
	io.Closer
	stale(physicalNetwork, map[netip.Addr]localKind) bool
}

// A check that starts while a socket is opening needs to cover it, and
// a sleep must retire it even if the next few checks find no network.
type opening struct {
	checks, sleeps uint64
}

func (n *socketNetwork) opening() opening {
	return opening{n.checks.Load(), n.sleeps.Load()}
}

func (n *socketNetwork) track(c trackedSocket, when opening) error {
	n.mu.Lock()
	if n.closed.Load() {
		n.mu.Unlock()
		c.Close()
		return net.ErrClosed
	}
	n.open[c] = when.sleeps
	missed := when.checks != n.checks.Load()
	n.mu.Unlock()

	// A dial, bind or accept that started before the snapshot but finished
	// too late to be in it needs another check. Never wait for a slow dial.
	if missed {
		n.notify()
	}
	return nil
}

func (n *socketNetwork) forget(c trackedSocket) {
	n.mu.Lock()
	delete(n.open, c)
	n.mu.Unlock()
}

func (n *socketNetwork) closeSockets() {
	n.mu.Lock()
	open := n.open
	n.open = nil
	n.mu.Unlock()
	for c := range open {
		c.Close()
	}
}

func (n *socketNetwork) notify() {
	select {
	case n.changes <- struct{}{}:
	default:
	}
}

func (n *socketNetwork) watchChanges() {
	for !n.closed.Load() {
		select {
		case <-n.stop:
			return
		case <-n.changes:
			n.checkSockets()
		}
	}
}

func (n *socketNetwork) checkSockets() {
	// Invalidate both route caches before the core gets a chance to retry.
	n.local.invalidate()
	n.routeVersion.Add(1)

	n.mu.Lock()
	n.checks.Add(1)
	sleeps := n.sleeps.Load()
	open := maps.Clone(n.open)
	n.mu.Unlock()

	p := n.physical()
	up := p.available()
	if up != n.previous.available() || up && (!p.equal(n.previous) || sleeps != n.previousSleeps) {
		// Only this goroutine sends. Keep the latest transition: losing
		// the link again cancels a pending retry.
		select {
		case <-n.linkChanged:
		default:
		}
		n.linkChanged <- up
	}
	n.previous, n.previousSleeps = p, sleeps
	if !up {
		// The same network may come back. The sleep count stays on each
		// socket until we can check it, even if the next signal is not a wake.
		return
	}
	local, _ := n.local.get()
	if local == nil {
		return
	}

	var tcp, udp int
	reason := "network change"
	for c, since := range open {
		slept := since != sleeps
		if !slept && !c.stale(p, local) {
			continue
		}
		if c.Close() != nil {
			continue
		}
		if slept {
			reason = "sleep"
		}
		if _, ok := c.(*udpSocket); ok {
			udp++
		} else {
			tcp++
		}
	}
	if tcp+udp != 0 && n.log != nil {
		n.log.Info("closed EasyTier sockets", "tcp", tcp, "udp", udp, "reason", reason)
	}
}

type tcpBinding struct {
	network *socketNetwork
	index   int // zero for viaSystem
	local   netip.Addr
}

func (n *socketNetwork) tcpBinding(addr net.Addr, index int) tcpBinding {
	return tcpBinding{n, index, addr.(*net.TCPAddr).AddrPort().Addr().Unmap().WithZone("")}
}

func (b tcpBinding) stale(p physicalNetwork, local map[netip.Addr]localKind) bool {
	if b.local.IsLoopback() {
		return false
	}
	if b.index != 0 && p.index != b.index {
		return true
	}
	return !b.local.IsUnspecified() && local[b.local] != ourAddress
}

type tcpConn struct {
	net.Conn
	tcpBinding
}

func (n *socketNetwork) trackTCP(conn net.Conn, index int, when opening) (net.Conn, error) {
	c := &tcpConn{conn, n.tcpBinding(conn.LocalAddr(), index)}
	if err := n.track(c, when); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *tcpConn) Close() error {
	c.network.forget(c)
	return c.Conn.Close()
}

type tcpListener struct {
	net.Listener
	tcpBinding
}

func (l *tcpListener) Accept() (net.Conn, error) {
	when := l.network.opening()
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return l.network.trackTCP(c, l.index, when)
}

func (l *tcpListener) Close() error {
	l.network.forget(l)
	return l.Listener.Close()
}

func (c *udpSocket) stale(p physicalNetwork, _ map[netip.Addr]localKind) bool {
	c.mu.Lock()
	if !c.unbound {
		bound := c.physical
		c.mu.Unlock()
		return !bound.equal(p)
	}
	dst, source := c.pinned, c.source
	c.mu.Unlock()
	if dst.Addr().IsLoopback() {
		return false
	}
	// Don't hold up writes while asking the OS. If the socket rebound
	// meanwhile it no longer uses this source.
	src := c.network.source(dst)
	if !src.IsValid() || src == source {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unbound
}

func (c *udpSocket) Close() error {
	c.network.forget(c)
	return c.PacketConn.Close()
}
