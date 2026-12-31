package easytier

import (
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"syscall"
	"time"
)

// udpSocket starts bound to the physical interface. Only a Direct socket's
// first allowed destination can release it, and then only for that endpoint.
type udpSocket struct {
	net.PacketConn
	network *socketNetwork
	bind    func(bool) error

	mu        sync.Mutex // serialize changes of binding with writes
	canUnbind bool
	unbound   bool
	pinned    netip.AddrPort
	physical  physicalNetwork
	source    netip.Addr // when the socket was unbound

	last         netip.AddrPort
	path         socketPath
	until        time.Time
	routeVersion uint64
}

func (c *udpSocket) WriteTo(b []byte, addr net.Addr) (int, error) {
	// The reactor remembers a send error for the lifetime of the socket.
	// Drop rejected datagrams without breaking subsequent hole punches.
	peer, ok := addr.(*net.UDPAddr)
	if !ok || peer == nil || peer.Port < 1 || peer.Port > 65535 {
		return len(b), nil
	}
	dst := peer.AddrPort()
	dst = netip.AddrPortFrom(dst.Addr().Unmap(), dst.Port())

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.network.closed.Load() || c.pinned.IsValid() && dst != c.pinned {
		return len(b), nil
	}

	version := c.network.routeVersion.Load()
	if dst != c.last || version != c.routeVersion || !time.Now().Before(c.until) {
		c.path, c.until = c.network.route("udp", dst)
		c.last, c.routeVersion = dst, version
	}
	if c.path == deny {
		return len(b), nil
	}

	if c.canUnbind {
		if c.path == viaSystem {
			if err := c.bind(false); err != nil {
				return 0, err
			}
			c.unbound, c.pinned = true, dst
			// Probe once at unbind, never on subsequent datagrams.
			if !dst.Addr().IsLoopback() {
				c.source = c.network.source(dst)
			}
		}
		c.canUnbind = false
	}
	if c.unbound && (c.path == viaPhysical || c.network.owns(dst.Addr().WithZone(""))) {
		// A newly advertised subnet may now route this very packet back
		// into the overlay. Keep the pin even after rebinding.
		if err := c.bind(true); err != nil {
			return 0, err
		}
		c.unbound = false
	}
	n, err := c.PacketConn.WriteTo(b, addr)
	if err != nil && dropUDPWriteError(err) {
		return len(b), nil
	}
	return n, err
}

// Even a Direct socket can contact multiple STUN servers and then a peer.
// Treat congestion and unreachable destinations as packet loss so one
// failed send cannot disable the socket. Binding errors never reach here.
func dropUDPWriteError(err error) bool {
	errno, ok := errors.AsType[syscall.Errno](err)
	if !ok {
		return false
	}
	return slices.Contains(temporaryUDPErrors, errno)
}
