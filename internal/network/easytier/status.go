package easytier

import (
	"maps"
	"net/netip"
	"slices"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"

	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

// peersFromRoutes turns ListRoute's answer into peers. Their Name is still the
// hostname, see named, and they have all the addresses and subnets that they
// claim, see accept. EasyTier lists only the members it can reach, so every
// peer is online.
func peersFromRoutes(routes []*corehost.Route) []network.Peer {
	if len(routes) == 0 {
		return nil
	}
	peers := make([]network.Peer, 0, len(routes))
	for _, r := range routes {
		p := network.Peer{
			ID:     peerID(r.GetPeerId()),
			Name:   r.GetHostname(),
			Online: true,
			Path:   routePath(r),
		}
		if a, ok := routeAddr(r); ok {
			p.Addrs = []netip.Addr{a}
		}
		for _, s := range r.GetProxyCidrs() {
			if pfx, err := parseSubnet(s); err == nil {
				p.Routes = append(p.Routes, pfx.Masked())
			}
		}
		peers = append(peers, p)
	}
	return peers
}

// lastInstanceTime is how long after the start of an instance the nodes may
// still list the one before it.
const lastInstanceTime = 30 * time.Second

// withoutLastInstance returns the peers without this device itself. After its
// instance has been replaced, or Polynet has been killed, the nodes list the
// old one too until they notice, over UDP for about 10 s. Later, one with this
// device's name and address is another device, which the user should see.
func (c Config) withoutLastInstance(peers []network.Peer) []network.Peer {
	return slices.DeleteFunc(peers, func(p network.Peer) bool {
		return p.Name == c.Hostname && slices.Contains(p.Addrs, c.IPv4.Addr())
	})
}

// parseSubnet reads a subnet the way EasyTier writes it: that of a single
// address has no "/32".
func parseSubnet(s string) (netip.Prefix, error) {
	if a, err := netip.ParseAddr(s); err == nil {
		return a.Prefix(a.BitLen())
	}
	return netip.ParsePrefix(s)
}

// routePath tells whether traffic to the route's peer goes straight to it or
// through another member: direct routes have the peer itself as the next hop
// (and cost 1).
func routePath(r *corehost.Route) network.Path {
	switch r.GetNextHopPeerId() {
	case 0:
		return network.PathUnknown
	case r.GetPeerId():
		return network.PathDirect
	}
	return network.PathRelayed
}

func routeAddr(r *corehost.Route) (netip.Addr, bool) {
	v := r.GetIpv4Addr().GetAddress().GetAddr()
	if v == 0 {
		return netip.Addr{}, false
	}
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}), true
}

const routeTimeout = 8 * time.Second

// EasyTier's peers/route/peer_ospf_route.rs::clear_expired_peer runs every
// minute. If it drops a disconnected node's info after 90s without updates, the
// node can still have the old session and think we already have its routes.
// The connection comes back, but we cannot send to it. A new instance gets
// a new ID and forces a fresh exchange. On easytier-go upgrades, check for
// resync after eviction: without this workaround, close the UDP sockets
// just before the 180 s sweep and verify ListRoute and both directions recover.
type routeWatch struct {
	since   map[nodeConn]time.Time
	retryAt time.Time
}

type nodeConn struct {
	peer uint32
	id   string
}

// observe reports the network state and whether to replace the instance.
// Only a continuous connection to a configured node counts. A node that
// rejects our secret can briefly appear in ListPeer on every attempt.
func (w *routeWatch) observe(peers []*corehost.PeerInfo, routes []*corehost.Route, nodes []nodeURL, joined bool, now time.Time) (network.State, bool) {
	if len(nodes) == 0 {
		return network.Connected, false
	}
	var missing map[nodeConn]time.Time
	var stuck bool
	for _, p := range peers {
		for _, c := range p.GetConns() {
			if c.GetIsClosed() {
				continue
			}
			// Connections keep the URL they were dialed with, host name and all.
			u, ok := parseNodeURL(c.GetTunnel().GetRemoteAddr().GetUrl())
			if !ok || !slices.Contains(nodes, u) {
				continue
			}
			if slices.ContainsFunc(routes, func(r *corehost.Route) bool { return r.GetPeerId() == p.GetPeerId() }) {
				w.since = nil
				return network.Connected, false
			}
			if !joined || c.GetConnId() == "" {
				continue
			}
			k := nodeConn{p.GetPeerId(), c.GetConnId()}
			since, ok := w.since[k]
			if !ok {
				since = now
			}
			if missing == nil {
				missing = make(map[nodeConn]time.Time)
			}
			missing[k] = since
			if now.Sub(since) >= routeTimeout {
				stuck = true
			}
		}
	}
	w.since = missing
	if stuck && !now.Before(w.retryAt) {
		w.since = nil
		w.retryAt = now.Add(time.Minute)
		return network.Connecting, true
	}
	return network.Connecting, false
}

const offlineTimeout = 10 * time.Second

// EasyTier's connectivity/manual/mod.rs::RetryBackoff can keep a manual
// connector asleep for 60s after a long outage. UpdateEnvironment doesn't
// wake it. On easytier-go upgrades, check for an immediate retry API or
// automatic reset: after 3 minutes offline, restore the link and confirm
// a new dial within seconds without replacing the instance.
type offlineWatch struct {
	since, retryAt time.Time
	graceUntil     time.Time
	pending        bool
}

// ListPeer can still show the old sockets on the first refresh. Allow
// two normal poll intervals to see the loss. Once observed, keep the
// signal for that outage only, even across failed list calls.
func (w *offlineWatch) change(up bool, now time.Time) {
	w.graceUntil = time.Time{}
	if !up {
		w.pending = false
	} else if !w.since.IsZero() {
		w.pending = true
	} else if !w.pending {
		w.graceUntil = now.Add(4 * time.Second)
	}
}

func (w *offlineWatch) observe(peers []*corehost.PeerInfo, state network.State, joined bool, now time.Time) bool {
	if !joined || state != network.Connecting || hasOpenConnection(peers) {
		w.since = time.Time{}
		w.pending = false
		return false
	}
	if w.since.IsZero() {
		w.since = now
		w.pending = w.pending || now.Before(w.graceUntil)
		w.graceUntil = time.Time{}
	}
	if !w.pending || now.Sub(w.since) < offlineTimeout || now.Before(w.retryAt) {
		return false
	}
	w.pending = false
	w.retryAt = now.Add(10 * time.Second)
	return true
}

// Even a direct connection to a member other than a configured node can
// still carry packets while Connecting. Never retire it to speed up a dial.
func hasOpenConnection(peers []*corehost.PeerInfo) bool {
	for _, p := range peers {
		for _, c := range p.GetConns() {
			if !c.GetIsClosed() {
				return true
			}
		}
	}
	return false
}

func statusEqual(a, b *network.Status) bool {
	return a.State == b.State &&
		a.LoginURL == b.LoginURL &&
		slices.EqualFunc(a.Problems, b.Problems, problemEqual) &&
		a.Self.Name == b.Self.Name &&
		slices.Equal(a.Self.Addrs, b.Self.Addrs) &&
		slices.EqualFunc(a.Peers, b.Peers, peerEqual)
}

func problemEqual(a, b problem.Problem) bool {
	return a.Code == b.Code && maps.Equal(a.Params, b.Params)
}

func peerEqual(a, b network.Peer) bool {
	return a.ID == b.ID &&
		a.Name == b.Name &&
		slices.Equal(a.Addrs, b.Addrs) &&
		slices.Equal(a.Routes, b.Routes) &&
		slices.Equal(a.RefusedRoutes, b.RefusedRoutes) &&
		a.Online == b.Online &&
		a.Path == b.Path &&
		a.Endpoint == b.Endpoint &&
		a.Relay == b.Relay
}
