package osnet

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tailscale/wireguard-go/tun"
	"golang.org/x/sys/unix"

	"github.com/liangbai2333/polynet/internal/problem"
)

// CheckRange reports a fakeip_range_in_use problem if rng is already
// routed or assigned on this machine.
func CheckRange(rng netip.Prefix, logger *slog.Logger) error {
	if logger == nil {
		logger = slog.Default()
	}
	s, err := readState()
	if err != nil {
		return err
	}
	warnings, err := s.checkRange(rng)
	for _, r := range warnings {
		logger.Warn("Polynet will override part of an existing route", "range", rng, "route", r.dst, "interface", s.names[r.index])
	}
	return err
}

// TUN is the local TUN. Closing it removes its routes.
type TUN struct {
	tun.Device
	closed atomic.Bool
	name   string
	index  int
	addr   netip.Addr
	logger *slog.Logger

	gate    routeGate
	watcher *watcher
	lan     lanServers

	search     string         // where the system looks for names without a dot; "" for nowhere
	dnsServer  netip.AddrPort // of the last ListenDNS
	dnsServers serverSet      // of all of them
	dns        *dnsSession
}

// Interface returns the name of the TUN, like "utun7".
func (t *TUN) Interface() string { return t.name }

// Open creates the local TUN with the address addr and brings it up. LAN
// leaves out DNS servers in the range fakeips. search is for SyncDNS, "" for
// none.
func Open(addr netip.Addr, mtu int, fakeips netip.Prefix, search string, logger *slog.Logger) (*TUN, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if !addr.Is4() || mtu <= 0 || mtu > 65535 {
		return nil, fmt.Errorf("invalid TUN address %v or MTU %d", addr, mtu)
	}
	if search != "" && !validDomain(search) {
		return nil, errors.New("invalid search domain")
	}
	// CreateTUN would write the interface name to this path as root.
	if os.Getenv("WG_TUN_NAME_FILE") != "" {
		return nil, errors.New("cannot create utun with WG_TUN_NAME_FILE set")
	}
	dev, err := tun.CreateTUN("utun", mtu)
	if err != nil {
		return nil, fmt.Errorf("create utun: %w", err)
	}
	name, err := dev.Name()
	if err != nil {
		dev.Close()
		return nil, fmt.Errorf("get utun name: %w", err)
	}
	iface, err := net.InterfaceByName(name)
	if err != nil {
		dev.Close()
		return nil, err
	}
	ip := addr.String()
	out, err := exec.Command("/sbin/ifconfig", name, "inet", ip, ip, "netmask", "255.255.255.255", "up").CombinedOutput()
	if err != nil {
		dev.Close()
		return nil, fmt.Errorf("configure %s: %w: %s", name, err, strings.TrimSpace(string(out)))
	}
	t := &TUN{
		Device: dev, name: name, index: iface.Index, addr: addr, logger: logger, search: search,
		lan: lanServers{read: dhcpServers, exclude: fakeips, logger: logger},
	}
	t.watcher = watchSystem(t.index, t.dnsServers.has, search, logger)
	return t, nil
}

// PhysicalInterface returns the index of the physical interface that leads to
// the internet, or 0 if there is none. That a VPN has the default route makes
// no difference.
func (t *TUN) PhysicalInterface() int {
	routes, err := readRoutes()
	for try := 1; errors.Is(err, unix.ENOMEM) && try < 5; try++ { // see routeGate
		time.Sleep(time.Millisecond)
		routes, err = readRoutes()
	}
	if err != nil {
		t.logger.Warn("cannot look for the physical interface", "err", err)
		return 0
	}
	return physicalDefault(routes, isPhysical)
}

// isPhysical reports whether the interface is up and not a tunnel.
func isPhysical(index int) bool {
	i, err := net.InterfaceByIndex(index)
	// Unlike tunnels, they have a hardware address.
	return err == nil && i.Flags&net.FlagUp != 0 && len(i.HardwareAddr) != 0
}

// DefaultRoute reports whether a physical interface has a default route, for
// IPv4 or for IPv6. That of a VPN does not count.
func (t *TUN) DefaultRoute() (bool, error) {
	found, err := readDefaults()
	return slices.ContainsFunc(found, isPhysical), err
}

// SetInbound does nothing: macOS lets connections in unless the user asks it not
// to, and then it asks them about each program.
func (t *TUN) SetInbound(bool) error { return nil }

func (t *TUN) closeInbound() error { return nil }

// PermitOwn does nothing: macOS binds all of tsnet's sockets, even without a
// default route.
func (t *TUN) PermitOwn(tcp, udp []netip.AddrPort) error { return nil }

// Sync makes the routes to the TUN match want. Call it serially, before Close.
func (t *TUN) Sync(want []netip.Prefix) ([]problem.Problem, error) {
	for _, dst := range want {
		if !dst.IsValid() || !dst.Addr().Is4() {
			return nil, fmt.Errorf("invalid IPv4 route %v", dst)
		}
	}
	s, err := readState()
	if err != nil {
		return nil, err
	}
	if s.names[t.index] != t.name {
		return nil, fmt.Errorf("interface %s disappeared", t.name)
	}
	p := s.planRoutes(t.index, t.addr, want)
	for _, addr := range p.skipped {
		t.logger.Debug("skipping local address", "address", addr, "interface", s.names[s.local[addr]])
	}
	if len(p.add)+len(p.remove) == 0 {
		return p.problems(s.names), nil
	}
	sock, err := openRouteSocket(t.index)
	if err != nil {
		return p.problems(s.names), err
	}
	defer unix.Close(sock.fd)
	err = t.gate.change(func() error { return p.apply(sock) })
	// An interface winning an add race may itself be new.
	for _, r := range p.conflicts {
		if r.index > 0 && s.names[r.index] == "" {
			if iface, e := net.InterfaceByIndex(r.index); e == nil {
				s.names[r.index] = iface.Name
			}
		}
	}
	return p.problems(s.names), err
}
