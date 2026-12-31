//go:build darwin || windows

package osnet

import (
	"net"
	"net/netip"
)

// LAN returns the IPv4 prefixes on link at this machine's other interfaces,
// and the DNS servers from DHCP that are not in them (ADR-032).
func (t *TUN) LAN() ([]netip.Prefix, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	prefixes, err := onLink(ifaces, t.index, (*net.Interface).Addrs, readRoutes)
	if err != nil {
		return nil, err
	}
	return t.lan.addTo(prefixes), nil
}

// Changed receives a value soon after anything but t's methods changed the
// system's interfaces, addresses, routes or DNS settings, and after the
// machine has slept.
func (t *TUN) Changed() <-chan struct{} { return t.watcher.signals }

// Slept reports whether the machine has slept since the last call.
func (t *TUN) Slept() bool { return t.watcher.slept() }

func (t *TUN) stopWatching() {
	if t.watcher != nil {
		t.watcher.stop()
	}
}

// WaitRoutes waits for a running Sync to finish. The next one does not begin
// right away, so that the caller can read the system's routing table: a read
// can fail or miss routes while the table changes; see routeGate. It must not
// be called from within Sync.
func (t *TUN) WaitRoutes() { t.gate.wait() }
