package tailscale

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"golang.org/x/net/idna"
	"tailscale.com/ipn"
	"tailscale.com/net/netknob"
	"tailscale.com/net/netns"
	"tailscale.com/net/netx"
	"tailscale.com/tsd"
	"tailscale.com/tsnet"
)

// ProxyFakeIPs is where proxy tools, and routers that run one, take the
// addresses from that they make up for names: their fake IPs. The proxy knows
// which name each one stands for. Only what follows the system's routes gets
// to it. Polynet's own range can be a part of this one.
var ProxyFakeIPs = netip.MustParsePrefix("198.18.0.0/15")

const (
	// controlLookupTimeout bounds one lookup of the control server's name.
	controlLookupTimeout = 3 * time.Second

	// boundDialTimeout bounds a dial on the physical interface. tsnet gives
	// a connection to the control server 10 seconds in all, and has to have
	// some left when a dial fails: see controlDialer.
	boundDialTimeout = 5 * time.Second
)

// ControlHost returns the host of the control server that a tailnet with this
// Config.ControlURL connects to: a name in the form in which tsnet asks DNS
// for it, or an IP address. It is empty if controlURL is not a URL.
func ControlHost(controlURL string) string {
	// tsnet takes Tailscale's old URL for the default one.
	if controlURL == "" || ipn.IsLoginServerSynonym(controlURL) {
		controlURL = ipn.DefaultControlURL
	}
	u, err := url.Parse(controlURL)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if ascii, err := idna.Lookup.ToASCII(host); err == nil {
		return ascii
	}
	return host
}

// controlPorts returns the ports at which tsnet connects to the control server
// at controlURL: the URL's own, and those that it falls back to.
func controlPorts(controlURL string) []uint16 {
	ports := []uint16{80, 443}
	if u, err := url.Parse(controlURL); err == nil {
		if p, err := strconv.ParseUint(u.Port(), 10, 16); err == nil {
			ports = append(ports, uint16(p))
		}
	}
	return ports
}

// controlDialer makes the connections that tsnet does not send over the
// tailnet (ADR-034). Its dial is for tsnet.Server.SystemDial.
//
// They are bound to the physical interface, as tsnet does it by itself, with
// one exception: if a proxy gave the control server a fake IP, only the
// system's routes lead there. Other fake IPs get no connection at all: tsnet
// also comes here for the DNS servers that the tailnet's admin chose. Over the
// system's routes, the admin could make this device connect to another network,
// or to anything that the proxy leads to. The control server can have tsnet
// send requests, too. An admin who also controls what its name resolves to can
// still get such a request to a fake IP that is not Polynet's, at one of the
// control server's ports.
//
// tsnet remembers the control server's address for 10 minutes. When a proxy
// starts or stops, it may lead nowhere from then on. tsnet asks DNS again if a
// dial fails, but not if the dial has waited until its context was done. So a
// fake IP that is not the control server's any more fails at once, and any
// other address before tsnet's time is up.
type controlDialer struct {
	host   string // the control server
	ports  []uint16
	bound  netx.DialFunc
	routed netx.DialFunc // over the system's routes
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)
	log    *slog.Logger

	// ours reports whether an address leads to one of Polynet's networks. It
	// is no proxy's then.
	ours func(netip.Addr) bool

	// recheck makes closeStale run soon. It does not block.
	recheck func()

	mu     sync.Mutex
	conns  map[*routedConn]struct{} // open connections from routed
	checks int                      // how often closeStale has started
}

func (n *Network) controlDialer(srv *tsnet.Server) *controlDialer {
	d := &controlDialer{
		host:   ControlHost(n.cfg.ControlURL),
		ports:  controlPorts(n.cfg.ControlURL),
		bound:  n.boundDial,
		routed: n.routedDial,
		lookup: n.lookupIP,
		log:    n.log,
		ours:   n.ours,

		recheck: n.checkControl,
	}
	if d.bound == nil {
		d.bound = dialBound(srv.Sys)
	}
	return d
}

// routedConn is a connection to the control server over the system's routes.
type routedConn struct {
	net.Conn
	addr netip.Addr
	d    *controlDialer
}

func (c *routedConn) Close() error {
	c.d.mu.Lock()
	delete(c.d.conns, c)
	c.d.mu.Unlock()
	return c.Conn.Close()
}

func (d *controlDialer) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	at, err := netip.ParseAddrPort(addr)
	ip := at.Addr().Unmap()
	if err != nil || !ProxyFakeIPs.Contains(ip) || d.ours(ip) {
		ctx, cancel := context.WithTimeout(ctx, boundDialTimeout)
		defer cancel()
		return d.bound(ctx, network, addr)
	}
	if !slices.Contains(d.ports, at.Port()) {
		return nil, d.refuse(at, "the control server is not at this port")
	}
	d.mu.Lock()
	checks := d.checks
	d.mu.Unlock()
	addrs, err := d.addrs(ctx)
	if err != nil {
		return nil, d.refuse(at, "looking up the control server: "+err.Error())
	}
	if !hasFakeIP(addrs, ip) {
		return nil, d.refuse(at, "it is not the control server's")
	}
	if d.ours(ip) { // the routes may have come during the lookup
		return nil, d.refuse(at, "it is in one of Polynet's networks")
	}
	d.log.Debug("tailscale: the control server has a fake IP; connecting over the system's routes", "addr", at)
	conn, err := d.routed(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	c := &routedConn{conn, ip, d}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conns == nil {
		d.conns = make(map[*routedConn]struct{})
	}
	d.conns[c] = struct{}{}
	if d.checks != checks { // the check did not see c
		d.recheck()
	}
	return c, nil
}

func (d *controlDialer) refuse(at netip.AddrPort, why string) error {
	d.log.Debug("tailscale: not connecting to a fake IP", "addr", at, "why", why)
	return fmt.Errorf("not connecting to the fake IP %v: %s", at, why)
}

// hasFakeIP reports whether a proxy gave the name with the addresses addrs the
// fake IP ip. The name has no real IPv4 address then.
func hasFakeIP(addrs []netip.Addr, ip netip.Addr) bool {
	return slices.Contains(addrs, ip) &&
		!slices.ContainsFunc(addrs, func(a netip.Addr) bool { return a.Is4() && !ProxyFakeIPs.Contains(a) })
}

// addrs asks the system's resolver for the control server's addresses.
func (d *controlDialer) addrs(ctx context.Context) ([]netip.Addr, error) {
	ctx, cancel := context.WithTimeout(ctx, controlLookupTimeout)
	defer cancel()
	addrs, err := d.lookup(ctx, d.host)
	if err != nil {
		return nil, err
	}
	addrs = slices.Clone(addrs)
	for i, a := range addrs {
		addrs[i] = a.Unmap()
	}
	return addrs, nil
}

// closeStale closes the connections over the system's routes to addresses that
// the control server does not have any more: the proxy that knew them is gone,
// and tsnet would take up to two minutes to notice. It asks DNS only if there
// is such a connection, and closes none if that fails.
func (d *controlDialer) closeStale(ctx context.Context) {
	d.mu.Lock()
	d.checks++
	conns := make([]*routedConn, 0, len(d.conns))
	for c := range d.conns {
		conns = append(conns, c)
	}
	d.mu.Unlock()
	if len(conns) == 0 {
		return
	}
	addrs, err := d.addrs(ctx)
	if err != nil {
		d.log.Debug("tailscale: looking up the control server after a change of the system", "err", err)
		return
	}
	for _, c := range conns {
		if !hasFakeIP(addrs, c.addr) {
			d.log.Info("tailscale: the control server does not have this fake IP any more; connecting again", "addr", c.addr)
			c.Close()
		}
	}
}

// checkControl makes closeStaleLoop call closeStale, without waiting for it.
func (n *Network) checkControl() {
	select {
	case n.staleControl <- struct{}{}:
	default:
	}
}

// closeStaleLoop calls closeStale after checkControl, once for all calls that
// come while it runs.
func (n *Network) closeStaleLoop(ctx context.Context, d *controlDialer) {
	defer n.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-n.staleControl:
			d.closeStale(ctx)
		}
	}
}

// ours reports whether addr is one of Polynet's own fake IPs, or leads into
// its TUN for another reason. The first does not depend on RoutedToTUN, which
// knows nothing yet while the networks start.
func (n *Network) ours(addr netip.Addr) bool {
	return n.opts.FakeIPs.Contains(addr) || n.opts.RoutedToTUN != nil && n.opts.RoutedToTUN(addr)
}

// dialBound returns a function that dials as a tsnet.Server does without a
// SystemDial: on the physical interface that its network monitor finds. sys is
// the server's Sys method.
//
// The monitor is there when tsnet calls this, also before Start has returned:
// Start sets it before it starts anything that dials.
func dialBound(sys func() *tsd.System) netx.DialFunc {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		s := sys()
		if s == nil {
			return nil, errors.New("tsnet has not started")
		}
		dialer, ok := s.Dialer.GetOK()
		if !ok || dialer.NetMon() == nil {
			return nil, errors.New("tsnet has no network monitor yet")
		}
		return netns.NewDialer(dialer.Logf, dialer.NetMon()).DialContext(ctx, network, addr)
	}
}

// dialRouted dials over the system's routes.
func dialRouted(ctx context.Context, network, addr string) (net.Conn, error) {
	d := net.Dialer{KeepAlive: netknob.PlatformTCPKeepAlive()} // as netns.NewDialer
	return d.DialContext(ctx, network, addr)
}

// lookupIP asks the system's resolver for the addresses of host.
func lookupIP(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}
