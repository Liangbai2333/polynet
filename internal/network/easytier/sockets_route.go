package easytier

import (
	"context"
	"log/slog"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/easytier/easytier/easytier-go/platform"
	"go4.org/netipx"
	"golang.org/x/net/idna"
)

type socketNode struct {
	scheme string
	port   uint16
	name   string // empty for a literal
	ips    []netip.Addr
}

func newSocketNode(node nodeURL) socketNode {
	port, _ := strconv.ParseUint(node.port, 10, 16) // checked by parseNodeURL
	n := socketNode{scheme: node.scheme, port: uint16(port)}
	if ip, err := netip.ParseAddr(node.host); err == nil {
		n.ips = []netip.Addr{ip.Unmap()}
	} else {
		// EasyTier converts internationalized node names before resolving.
		n.name = node.host
		if ascii, err := idna.Lookup.ToASCII(node.host); err == nil {
			n.name = ascii
		}
	}
	return n
}

func (s *sockets) LookupIP(ctx context.Context, q platform.DNSQuery) ([]netip.Addr, error) {
	n := s.network(q.SocketMark)
	if n == nil || q.NetNS != nil {
		return nil, errSocketDenied
	}
	ips, err := s.lookupIP(ctx, q)
	if err != nil {
		return nil, err
	}
	// DNSQuery uses 4, 6 and 0 (both), unlike SocketContext. Match
	// the core's address family filter after normalizing mapped IPv4.
	matches := func(ip netip.Addr) bool {
		return q.IPVersion == 0 || q.IPVersion == 4 && ip.Is4() || q.IPVersion == 6 && ip.Is6()
	}
	changed := false
	n.mu.Lock()
	for i := range n.nodes {
		node := &n.nodes[i]
		if node.name == "" || !strings.EqualFold(node.name, q.Host) {
			continue
		}
		node.ips = slices.DeleteFunc(node.ips, matches)
		for _, ip := range ips {
			if ip = ip.Unmap(); matches(ip) {
				node.ips = append(node.ips, ip)
			}
		}
		n.routeVersion.Add(1)
		changed = true
	}
	n.mu.Unlock()
	if changed {
		s.permitNodes(n.log) // before the core connects to it
	}
	return ips, nil
}

// nodeAddrs are configured nodes, by the transport that they are for. Both lists
// are sorted.
type nodeAddrs struct {
	tcp, udp []netip.AddrPort
}

// permitNodes tells the system which nodes this process may connect to through
// the local TUN: the configured ones with a private address, for which route
// returns viaSystem unless the address is the network's own. log is that of the
// network that has changed.
func (s *sockets) permitNodes(log *slog.Logger) {
	s.permitting.Lock()
	defer s.permitting.Unlock()
	s.mu.Lock()
	nets := slices.Collect(maps.Values(s.nets))
	s.mu.Unlock()
	var now nodeAddrs
	for _, n := range nets {
		n.mu.Lock()
		for _, node := range n.nodes {
			for _, ip := range node.ips {
				if !private(ip) {
					continue
				}
				switch at := netip.AddrPortFrom(ip, node.port); node.scheme {
				case "tcp":
					now.tcp = append(now.tcp, at)
				case "udp":
					now.udp = append(now.udp, at)
				}
			}
		}
		n.mu.Unlock()
	}
	for _, list := range []*[]netip.AddrPort{&now.tcp, &now.udp} {
		slices.SortFunc(*list, netip.AddrPort.Compare)
		*list = slices.Compact(*list)
	}
	if slices.Equal(now.tcp, s.permitted.tcp) && slices.Equal(now.udp, s.permitted.udp) {
		return
	}
	if err := s.permit(now.tcp, now.udp); err != nil {
		// The next change tries again.
		if log != nil {
			log.Warn("cannot let EasyTier connect to its nodes through the other networks", "err", err)
		}
		return
	}
	s.permitted = now
}

// LookupTXT is how the core finds its default STUN servers.
func (s *sockets) LookupTXT(ctx context.Context, q platform.DNSQuery) (string, error) {
	if s.network(q.SocketMark) == nil || q.NetNS != nil {
		return "", errSocketDenied
	}
	return s.lookupTXT(ctx, q)
}

func (*sockets) LookupSRV(context.Context, platform.DNSQuery) ([]*net.SRV, error) {
	return nil, errSocketDenied
}

// A source address probe sends no data and can match either node transport.
const sourceProbe = "ip"

func (n *socketNetwork) isNode(scheme string, dst netip.AddrPort) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, node := range n.nodes {
		if (scheme == sourceProbe || node.scheme == scheme) && node.port == dst.Port() && slices.Contains(node.ips, dst.Addr()) {
			return true
		}
	}
	return false
}

type socketPath uint8

const (
	deny socketPath = iota
	viaPhysical
	viaSystem
)

// privateRanges are the ranges that the internet does not have, as the
// addresses in a LAN, a tailnet or another VPN are.
var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"), // carrier-grade NAT

	// For benchmarks. Fake IPs are in here: the ones of Polynet, for a node in
	// an overlapping network, and those of common proxy tools.
	netip.MustParsePrefix("198.18.0.0/15"),

	netip.MustParsePrefix("fc00::/7"),
}

// private reports whether ip, which is not an IPv4-mapped IPv6 address, is in
// one of privateRanges.
func private(ip netip.Addr) bool {
	ip = ip.WithZone("") // no Prefix contains an address with a zone
	return slices.ContainsFunc(privateRanges, func(r netip.Prefix) bool { return r.Contains(ip) })
}

// route implements ADR-030. An empty scheme never matches a configured
// node. The deadline limits how long UDP can reuse this decision.
func (n *socketNetwork) route(scheme string, dst netip.AddrPort) (socketPath, time.Time) {
	ip := dst.Addr().Unmap()
	if !ip.IsValid() || dst.Port() == 0 {
		return deny, time.Time{}
	}
	node := scheme != "" && n.isNode(scheme, netip.AddrPortFrom(ip, dst.Port()))
	ip = ip.WithZone("")
	addrs, until := n.local.get()
	if addrs == nil {
		return deny, until // cannot tell which addresses are ours
	}
	local := ip.IsLoopback() || addrs[ip] == ourAddress
	switch {
	case node && local:
		return viaSystem, until
	case node && private(ip) && !n.owns(ip):
		return viaSystem, until
	case !node && (local || !ip.IsGlobalUnicast() || addrs[ip] == broadcast):
		return deny, until
	default:
		return viaPhysical, until
	}
}

type localKind uint8

const (
	ourAddress localKind = iota + 1
	broadcast
)

// All networks see the same interfaces. Refresh lazily so that idle hosts
// need neither a timer nor a goroutine.
type localAddrs struct {
	read  func() ([]net.Addr, error)
	mu    sync.Mutex
	until time.Time
	ips   map[netip.Addr]localKind
}

func (a *localAddrs) invalidate() {
	a.mu.Lock()
	a.until = time.Time{}
	a.mu.Unlock()
}

func (a *localAddrs) get() (map[netip.Addr]localKind, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if !now.Before(a.until) {
		a.until = now.Add(3 * time.Second)
		addrs, err := a.read()
		if err != nil {
			a.ips = nil
		} else {
			a.ips = localAddresses(addrs)
		}
	}
	return a.ips, a.until
}

func localAddresses(addrs []net.Addr) map[netip.Addr]localKind {
	ips := make(map[netip.Addr]localKind)
	for _, addr := range addrs {
		subnet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		ip, ok := netip.AddrFromSlice(subnet.IP)
		if !ok {
			continue
		}
		ip = ip.Unmap()
		ips[ip] = ourAddress
		// macOS treats both the all-zero and all-one host numbers as
		// broadcasts. A local address takes precedence on overlapping links.
		if bits, size := subnet.Mask.Size(); ip.Is4() && size == 32 && bits < 31 {
			prefix := netip.PrefixFrom(ip, bits).Masked()
			for _, addr := range [...]netip.Addr{prefix.Addr(), netipx.PrefixLastIP(prefix)} {
				if ips[addr] != ourAddress {
					ips[addr] = broadcast
				}
			}
		}
	}
	return ips
}
