package easytier

import (
	"cmp"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"
	apiinstance "github.com/easytier/easytier/easytier-go/proto/api/instance"
	"github.com/easytier/easytier/easytier-go/proto/common"

	"github.com/liangbai2333/polynet/internal/network"
)

// This file takes the way to each peer, and how long it is, from ListPeer and
// ListRoute. What the fields mean comes from EasyTier's source at the commit
// that easytier-go embeds, see its internal/artifact/provenance.go. The files
// named here are in easytier-core/src/peers there; check them on upgrades.

// links has the connection to each peer with one that counts for its Endpoint
// and its latency, by peer ID.
//
// A peer can have several connections, for example over IPv4 and IPv6.
// PeerInfo.default_conn_id is the one that EasyTier sends over: the one with
// the lowest latency (conn/peer.rs, select_conn). With several, it chooses
// again every 5 seconds. Until it next sends something, the ID is zero. Two
// that are about as fast take turns, so links changes to another only once
// EasyTier has preferred others for linkTime. TCP and UDP flows do not take
// turns either: they stay with the connection that they started on.
type links map[uint32]link

type link struct {
	conn *apiinstance.PeerConnInfo

	// others is since when EasyTier has been using other connections instead.
	// It is zero if conn was the last one seen in use.
	others time.Time
}

// linkTime is how long EasyTier has to use other connections to a peer before
// one of them takes the place of an open one in links.
const linkTime = 30 * time.Second

// update returns the links after EasyTier has listed peers, at now. It leaves
// l as it is.
func (l links) update(peers []*corehost.PeerInfo, now time.Time) links {
	next := make(links, len(peers))
	for _, p := range peers {
		open := slices.DeleteFunc(slices.Clone(p.GetConns()), (*apiinstance.PeerConnInfo).GetIsClosed)
		if len(open) == 0 {
			continue
		}
		find := func(id string) *apiinstance.PeerConnInfo {
			i := slices.IndexFunc(open, func(c *apiinstance.PeerConnInfo) bool { return c.GetConnId() == id })
			if i < 0 {
				return nil
			}
			return open[i]
		}
		k, had := l[p.GetPeerId()]
		if had {
			k.conn = find(k.conn.GetConnId()) // with its new latency
		}
		used := find(uuidString(p.GetDefaultConnId()))
		switch {
		case k.conn == nil && used != nil:
			k = link{conn: used}
		case k.conn == nil:
			k = link{conn: slices.MinFunc(open, byLatency)}
		case used == nil: // EasyTier has not chosen again yet
		case used == k.conn:
			k.others = time.Time{}
		case k.others.IsZero():
			k.others = now
		case now.Sub(k.others) >= linkTime:
			k = link{conn: used}
		}
		next[p.GetPeerId()] = k
	}
	return next
}

// byLatency orders connections by latency, those without one last.
func byLatency(a, b *apiinstance.PeerConnInfo) int {
	// Unsigned, so that 0 becomes the highest.
	return cmp.Compare(a.GetStats().GetLatencyUs()-1, b.GetStats().GetLatencyUs()-1)
}

// uuidString returns id the way PeerConnInfo.conn_id is written.
func uuidString(id *common.UUID) string {
	s := fmt.Sprintf("%08x%08x%08x%08x", id.GetPart1(), id.GetPart2(), id.GetPart3(), id.GetPart4())
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}

// unknownLatency is what EasyTier counts for each part of a path that it does
// not know the latency of, in milliseconds (peer_center/instance.rs,
// calculate_cost). The members tell each other about once a minute, so this is
// so for a while after one has joined.
const unknownLatency = 500

// fill sets the Endpoint and Relay of peers, which are named already, and
// returns the latencies to those that have one, by Peer.ID.
//
// A direct peer's is that of its connection: PeerConnStats.latency_us, the
// round trip in microseconds, on average over the last 15 pings of EasyTier's
// own (conn/peer_conn_ping.rs). It is 0 before the first one has come back.
// EasyTier pings after 1, 2, 4 and up to 32 seconds, more often if packets get
// lost.
//
// A relayed peer's is Route.path_latency: the round trips between the members
// on the way, in milliseconds, added up (route/peer_ospf_route.rs,
// gen_next_hop_map_with_least_cost). A sum of unknownLatency or more has no
// latency here, because part of it may be made up.
func (l links) fill(peers []network.Peer, routes []*corehost.Route) map[string]time.Duration {
	byID := make(map[string]*corehost.Route, len(routes))
	for _, r := range routes {
		byID[peerID(r.GetPeerId())] = r
	}
	names := make(map[string]string, len(peers))
	for _, p := range peers {
		names[p.ID] = p.Name
	}
	latencies := make(map[string]time.Duration, len(peers))
	for i := range peers {
		p := &peers[i]
		r := byID[p.ID]
		switch p.Path { // unknown if the peer is offline
		case network.PathDirect:
			conn := l[r.GetPeerId()].conn
			p.Endpoint = endpoint(conn.GetTunnel())
			if us := conn.GetStats().GetLatencyUs(); us > 0 {
				latencies[p.ID] = time.Duration(us) * time.Microsecond
			}
		case network.PathRelayed:
			p.Relay = network.Relay{Kind: network.RelayPeer, Name: names[peerID(r.GetNextHopPeerId())]}
			if ms := r.GetPathLatency(); ms > 0 && ms < unknownLatency {
				latencies[p.ID] = time.Duration(ms) * time.Millisecond
			}
		}
	}
	return latencies
}

// endpoint returns the host and port of the other end of a tunnel, or "" if it
// has none, like a ring:// one. remote_addr is the URL as it was asked for,
// for a node in the configuration with its host name, and resolved_remote_addr
// has the address that this led to.
func endpoint(t *common.TunnelInfo) string {
	for _, u := range []*common.Url{t.GetResolvedRemoteAddr(), t.GetRemoteAddr()} {
		if n, ok := parseNodeURL(u.GetUrl()); ok {
			return net.JoinHostPort(n.host, n.port)
		}
	}
	return ""
}

// peerID returns an EasyTier peer ID as in network.Peer.ID.
func peerID(id uint32) string { return strconv.FormatUint(uint64(id), 10) }
