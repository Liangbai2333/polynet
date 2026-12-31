package easytier

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"

	"github.com/easytier/easytier/easytier-go/platform"
	"github.com/easytier/easytier/easytier-go/platform/netstd"
	"tailscale.com/net/netmon"
)

// sockets gives easytier-go every socket it uses. One Host runs all networks
// (ADR-019). The mark selects the network here and never reaches the OS.
type sockets struct {
	mu   sync.Mutex
	last uint32
	nets map[uint32]*socketNetwork

	permitting sync.Mutex // serializes permitNodes
	permitted  nodeAddrs  // what it has last given to permit
	permit     func(tcp, udp []netip.AddrPort) error

	local     localAddrs
	physical  func() physicalNetwork
	lookupIP  func(context.Context, platform.DNSQuery) ([]netip.Addr, error)
	lookupTXT func(context.Context, platform.DNSQuery) (string, error)
}

var (
	_ platform.SocketFactory        = (*sockets)(nil)
	_ platform.DNSResolver          = (*sockets)(nil)
	_ platform.ConnectorEnvironment = (*sockets)(nil)

	errSocketDenied = errors.New("easytier: socket request denied")
)

// underlay is what sockets needs to know about a network.
type underlay struct {
	log   *slog.Logger
	nodes []nodeURL // the nodes in its configuration

	owns func(netip.Addr) bool // Options.Owns, never nil
}

type socketNetwork struct {
	log      *slog.Logger
	owns     func(netip.Addr) bool
	local    *localAddrs
	closed   atomic.Bool
	physical func() physicalNetwork
	source   func(netip.AddrPort) netip.Addr

	changes      chan struct{}
	stop         chan struct{}
	sleeps       atomic.Uint64
	checks       atomic.Uint64
	routeVersion atomic.Uint64 // invalidates UDP decisions on DNS and system changes

	// watchChanges compares each check to the previous one and tells
	// Network.watch when the physical network goes away or comes back.
	previous       physicalNetwork
	previousSleeps uint64
	linkChanged    chan bool

	mu     sync.Mutex
	open   map[trackedSocket]uint64 // sleep count when opening began
	warned map[any]bool             // keyed by the three distinct platform purpose types
	nodes  []socketNode
}

// newSockets returns sockets without a network. system may be nil.
func newSockets(system System) *sockets {
	var physicalInterface func() int
	permit := func(tcp, udp []netip.AddrPort) error { return nil }
	if system != nil {
		physicalInterface, permit = system.PhysicalInterface, system.PermitOwn
	}
	return &sockets{
		nets:   make(map[uint32]*socketNetwork),
		permit: permit,
		physical: func() physicalNetwork {
			return currentPhysical(netmon.DefaultRoute, physicalInterface)
		},
		local:     localAddrs{read: net.InterfaceAddrs},
		lookupIP:  netstd.DNSResolver{}.LookupIP,
		lookupTXT: netstd.DNSResolver{}.LookupTXT,
	}
}

// add makes sockets serve the network u until remove. It returns the
// network's mark, which is never zero or used twice.
func (s *sockets) add(u underlay) (mark uint32) {
	n := &socketNetwork{
		log:         u.log,
		owns:        u.owns,
		local:       &s.local,
		physical:    s.physical,
		source:      udpSource,
		changes:     make(chan struct{}, 1),
		linkChanged: make(chan bool, 1),
		stop:        make(chan struct{}),
		open:        make(map[trackedSocket]uint64),
		warned:      make(map[any]bool),
	}
	for _, node := range u.nodes {
		n.nodes = append(n.nodes, newSocketNode(node))
	}
	s.mu.Lock()
	s.last++
	mark = s.last
	s.nets[mark] = n
	s.mu.Unlock()
	s.permitNodes(n.log)
	return mark
}

func (s *sockets) remove(mark uint32) {
	s.mu.Lock()
	n := s.nets[mark]
	if n != nil {
		n.closed.Store(true)
		delete(s.nets, mark)
	}
	s.mu.Unlock()
	if n != nil {
		close(n.stop)
		n.closeSockets()
		s.permitNodes(n.log)
	}
}

func (s *sockets) network(mark *uint32) *socketNetwork {
	if mark == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nets[*mark]
}

func (n *socketNetwork) denyPurpose(op string, purpose any) error {
	n.mu.Lock()
	warned := n.warned[purpose]
	n.warned[purpose] = true
	n.mu.Unlock()
	if !warned && n.log != nil {
		n.log.Warn("denied EasyTier socket purpose", "operation", op, "purpose", purpose)
	}
	return errSocketDenied
}

func (s *sockets) ConnectTCP(ctx context.Context, o platform.TCPConnectOptions) (net.Conn, error) {
	n := s.network(o.Bind.Context.SocketMark)
	if n == nil {
		return nil, errSocketDenied
	}
	var scheme string
	switch o.Purpose {
	case platform.TCPConnectManual:
		scheme = "tcp"
	case platform.TCPConnectDirect, platform.TCPConnectHolePunch:
	case platform.TCPConnectSTUNProbe:
		// Whoever answers the queries for the servers chooses the address and
		// the port. A server there could not tell this device's public address.
		if private(o.RemoteAddr.AddrPort().Addr().Unmap()) {
			return nil, errSocketDenied
		}
	default:
		return nil, n.denyPurpose("ConnectTCP", o.Purpose)
	}
	when := n.opening()
	path, _ := n.route(scheme, o.RemoteAddr.AddrPort())
	if path == deny {
		return nil, errSocketDenied
	}
	o.Bind.Context.SocketMark = nil
	var conn net.Conn
	var index int
	var err error
	if path == viaSystem {
		conn, err = netstd.SocketFactory{}.ConnectTCP(ctx, o)
	} else {
		index = n.physical().index
		conn, err = connectBoundTCP(ctx, o, index)
	}
	if err != nil {
		return nil, err
	}
	return n.trackTCP(conn, index, when)
}

func (s *sockets) ListenTCP(ctx context.Context, o platform.TCPListenOptions) (net.Listener, error) {
	n := s.network(o.Bind.Context.SocketMark)
	if n == nil {
		return nil, errSocketDenied
	}
	if o.Purpose != platform.TCPListenHolePunch {
		return nil, n.denyPurpose("ListenTCP", o.Purpose)
	}
	o.Bind.Context.SocketMark = nil
	when := n.opening()
	index := n.physical().index
	l, err := listenBoundTCP(ctx, o, index)
	if err != nil {
		return nil, err
	}
	listener := &tcpListener{l, n.tcpBinding(l.Addr(), index)}
	if err := n.track(listener, when); err != nil {
		return nil, err
	}
	return listener, nil
}

func (s *sockets) BindUDP(ctx context.Context, o platform.UDPBindOptions) (net.PacketConn, error) {
	n := s.network(o.Context.SocketMark)
	if n == nil {
		return nil, errSocketDenied
	}
	switch o.Purpose {
	case platform.UDPBindHolePunchControl, platform.UDPBindHolePunchCandidate, platform.UDPBindDirect, platform.UDPBindSTUNProbe:
	default:
		return nil, n.denyPurpose("BindUDP", o.Purpose)
	}
	o.Context.SocketMark = nil
	// Keep netstd's option validation and address family selection. No
	// datagrams can be sent until we return the bound socket to the core.
	when := n.opening()
	pc, err := (netstd.SocketFactory{}).BindUDP(ctx, o)
	if err != nil {
		return nil, err
	}
	c := &udpSocket{
		PacketConn: pc,
		network:    n,
		canUnbind:  o.Purpose == platform.UDPBindDirect,
	}
	c.bind = func(on bool) error {
		var p physicalNetwork
		if on {
			p = n.physical()
		}
		if err := bindUDP(pc, on, p.index); err != nil {
			return err
		}
		c.physical = p
		return nil
	}
	if err := c.bind(true); err != nil {
		pc.Close()
		return nil, err
	}
	if err := n.track(c, when); err != nil {
		return nil, err
	}
	return c, nil
}

func (s *sockets) LocalAddrForRemote(ctx context.Context, remote *net.UDPAddr, c platform.SocketContext) (net.Addr, error) {
	n := s.network(c.SocketMark)
	if n == nil || c.NetNS != nil {
		return nil, errSocketDenied
	}
	// EasyTier probes the source address over UDP before dialing IPv6
	// nodes, including those configured for TCP.
	path, _ := n.route(sourceProbe, remote.AddrPort())
	if path == deny {
		return nil, errSocketDenied
	}
	dialer := net.Dialer{}
	if path == viaPhysical {
		dialer.Control = udpControl(n.physical().index)
	}
	network := "udp6"
	if remote.IP.To4() != nil {
		network = "udp4"
	}
	conn, err := dialer.DialContext(ctx, network, remote.String())
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	return conn.LocalAddr(), nil
}
