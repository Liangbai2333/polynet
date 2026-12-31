package easytier

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"strconv"
	"testing"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"
	apiinstance "github.com/easytier/easytier/easytier-go/proto/api/instance"
	"github.com/easytier/easytier/easytier-go/proto/common"

	"github.com/liangbai2333/polynet/internal/network"
)

// conn returns an open connection number id to url, which EasyTier has
// measured latency for unless that is 0.
func conn(id uint32, latency time.Duration, url, resolved string) *apiinstance.PeerConnInfo {
	c := &apiinstance.PeerConnInfo{
		ConnId: fmt.Sprintf("%08x-0000-0000-0000-000000000000", id),
		Tunnel: &common.TunnelInfo{RemoteAddr: &common.Url{Url: url}},
		Stats:  &apiinstance.PeerConnStats{LatencyUs: uint64(latency.Microseconds())},
	}
	if resolved != "" {
		c.Tunnel.ResolvedRemoteAddr = &common.Url{Url: resolved}
	}
	return c
}

func TestUUIDString(t *testing.T) {
	id := &common.UUID{Part1: 0x01234567, Part2: 0x89abcdef, Part3: 0x00112233, Part4: 0x44556677}
	if got, want := uuidString(id), "01234567-89ab-cdef-0011-223344556677"; got != want {
		t.Errorf("uuidString = %s, want %s", got, want)
	}
}

// TestLinks goes through what EasyTier lists for a peer with several
// connections. used is the number of the one that it sends over, or 0 if it
// has not chosen again yet.
func TestLinks(t *testing.T) {
	open := func(ids ...uint32) (conns []*apiinstance.PeerConnInfo) {
		for _, id := range ids {
			conns = append(conns, conn(id, time.Duration(id)*time.Millisecond, "tcp://192.0.2.1:1", ""))
		}
		return conns
	}
	closed := func(id uint32) *apiinstance.PeerConnInfo {
		c := open(id)[0]
		c.IsClosed = true
		return c
	}
	unmeasured := func(id uint32) *apiinstance.PeerConnInfo { return conn(id, 0, "tcp://192.0.2.1:1", "") }
	type step struct {
		at    int // seconds
		conns []*apiinstance.PeerConnInfo
		used  uint32
		want  uint32 // 0: none
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{"the one in use, not the fastest", []step{{0, open(1, 2, 3), 2, 2}}},
		{"none chosen yet: the fastest", []step{{0, open(3, 1, 2), 0, 1}}},
		{"none chosen yet: a measured one", []step{{0, append(open(3), unmeasured(1)), 0, 3}}},
		{"not chosen again yet", []step{{0, open(1, 2), 2, 2}, {5, open(1, 2), 0, 2}, {100, open(1, 2), 0, 2}}},
		{"no open one", []step{{0, open(1), 1, 1}, {1, append(open(), closed(1)), 1, 0}, {2, nil, 0, 0}, {3, open(2), 0, 2}}},
		{"closed", []step{{0, open(1, 2), 1, 1}, {1, append(open(2), closed(1)), 1, 2}}},
		{"gone", []step{{0, open(1, 2, 3), 1, 1}, {1, open(2, 3), 3, 3}}},
		{"another is used for long", []step{
			{0, open(1, 2), 1, 1}, {10, open(1, 2), 2, 1}, {39, open(1, 2), 2, 1}, {40, open(1, 2), 2, 2}, {41, open(1, 2), 1, 2},
		}},
		{"taking turns", []step{
			{0, open(1, 2), 1, 1}, {10, open(1, 2), 2, 1}, {35, open(1, 2), 1, 1}, {45, open(1, 2), 2, 1}, {74, open(1, 2), 2, 1}, {75, open(1, 2), 2, 2},
		}},
		{"others are used for long", []step{
			{0, open(1, 2, 3), 1, 1}, {10, open(1, 2, 3), 2, 1}, {25, open(1, 2, 3), 0, 1}, {39, open(1, 2, 3), 3, 1}, {40, open(1, 2, 3), 3, 3},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start := time.Now()
			var l links
			for _, s := range tt.steps {
				var used *common.UUID
				if s.used != 0 {
					used = &common.UUID{Part1: s.used}
				}
				peer := &corehost.PeerInfo{PeerId: 7, Conns: s.conns, DefaultConnId: used}
				l = l.update([]*corehost.PeerInfo{peer}, start.Add(time.Duration(s.at)*time.Second))
				got, ok := l[7]
				if want := conn(s.want, 0, "", "").ConnId; ok != (s.want != 0) || ok && got.conn.GetConnId() != want {
					t.Fatalf("after %d s: %v, want connection %d", s.at, l, s.want)
				}
			}
		})
	}

	// The latency is the new one, also of a connection that stays.
	peer := func(latency time.Duration) []*corehost.PeerInfo {
		return []*corehost.PeerInfo{{PeerId: 7, Conns: []*apiinstance.PeerConnInfo{conn(1, latency, "", "")}}}
	}
	l := links(nil).update(peer(time.Millisecond), time.Now())
	l = l.update(peer(5*time.Millisecond), time.Now())
	if got := l[7].conn.GetStats().GetLatencyUs(); got != 5000 {
		t.Errorf("latency after the second list is %d µs, want 5000", got)
	}
	if l = l.update(nil, time.Now()); len(l) != 0 {
		t.Errorf("a peer that is gone is still in links: %v", l)
	}
}

func TestFill(t *testing.T) {
	const direct, relayed = 1, 2 // peer IDs; 9 is a relay
	route := func(id, nextHop uint32, latency int32) *corehost.Route {
		return &corehost.Route{PeerId: id, Hostname: "peer" + strconv.Itoa(int(id)), NextHopPeerId: nextHop, PathLatency: latency}
	}
	relay := network.Relay{Kind: network.RelayPeer, Name: "peer9"}
	const none = -1
	tests := []struct {
		name     string
		route    *corehost.Route
		conn     *apiinstance.PeerConnInfo
		endpoint string
		relay    network.Relay
		latency  time.Duration
	}{
		{"direct", route(direct, direct, 7), conn(1, 40900*time.Microsecond, "tcp://192.0.2.1:11010", ""),
			"192.0.2.1:11010", network.Relay{}, 40900 * time.Microsecond},
		{"direct, not measured yet", route(direct, direct, 500), conn(1, 0, "udp://192.0.2.1:11010", ""),
			"192.0.2.1:11010", network.Relay{}, none},
		{"direct, slow", route(direct, direct, 700), conn(1, 700*time.Millisecond, "udp://192.0.2.1:11010", ""),
			"192.0.2.1:11010", network.Relay{}, 700 * time.Millisecond},
		{"direct, to a host name", route(direct, direct, 7), conn(1, time.Millisecond, "tcp://node.example:11010", "tcp://192.0.2.1:11010"),
			"192.0.2.1:11010", network.Relay{}, time.Millisecond},
		{"direct, to a host name that is all that is known", route(direct, direct, 7), conn(1, time.Millisecond, "tcp://node.example:11010", ""),
			"node.example:11010", network.Relay{}, time.Millisecond},
		{"direct, over IPv6", route(direct, direct, 7), conn(1, time.Millisecond, "udp://[2001:db8::1]:11010", ""),
			"[2001:db8::1]:11010", network.Relay{}, time.Millisecond},
		{"direct, in this process", route(direct, direct, 7), conn(1, time.Millisecond, "ring://2f1a3c1e-0000-4000-8000-000000000001", ""),
			"", network.Relay{}, time.Millisecond},
		{"direct, without a connection", route(direct, direct, 7), nil, "", network.Relay{}, none},
		{"relayed", route(relayed, 9, 102), nil, "", relay, 102 * time.Millisecond},
		{"relayed, with a connection too", route(relayed, 9, 102), conn(1, time.Millisecond, "tcp://192.0.2.1:11010", ""),
			"", relay, 102 * time.Millisecond},
		{"relayed, just below unknown", route(relayed, 9, 499), nil, "", relay, 499 * time.Millisecond},
		{"relayed, one part unknown", route(relayed, 9, 500), nil, "", relay, none},
		{"relayed, no part known", route(relayed, 9, 1000), nil, "", relay, none},
		{"relayed, no latency", route(relayed, 9, 0), nil, "", relay, none},
		{"relayed by one not listed", route(relayed, 8, 102), nil, "", network.Relay{Kind: network.RelayPeer}, 102 * time.Millisecond},
		{"no path", route(relayed, 0, 102), nil, "", network.Relay{}, none},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := links{}
			if tt.conn != nil {
				l[tt.route.PeerId] = link{conn: tt.conn}
			}
			routes := []*corehost.Route{route(9, 9, 3), tt.route}
			peers := peersFromRoutes(routes)
			latencies := l.fill(peers, routes)
			p := peers[1]
			if p.Endpoint != tt.endpoint || p.Relay != tt.relay {
				t.Errorf("Endpoint %q, Relay %+v; want %q, %+v", p.Endpoint, p.Relay, tt.endpoint, tt.relay)
			}
			want := map[string]time.Duration{}
			if tt.latency != none {
				want[p.ID] = tt.latency
			}
			if !maps.Equal(latencies, want) {
				t.Errorf("latencies = %v, want %v", latencies, want)
			}
		})
	}
}

// The relay has the name that it has among the peers, not its hostname.
func TestFillNamesRelay(t *testing.T) {
	routes := []*corehost.Route{
		{PeerId: 1, Hostname: "nas", Ipv4Addr: inet("10.144.0.3/24"), NextHopPeerId: 1},
		{PeerId: 2, Hostname: "nas", Ipv4Addr: inet("10.144.0.4/24"), NextHopPeerId: 2},
		{PeerId: 3, Hostname: "phone", Ipv4Addr: inet("10.144.0.5/24"), NextHopPeerId: 2},
	}
	peers := named(peersFromRoutes(routes), "me", netip.MustParsePrefix("10.144.0.2/24"))
	links(nil).fill(peers, routes)
	names := map[string]string{}
	for _, p := range peers {
		names[p.ID] = p.Name
	}
	for _, p := range peers {
		if p.ID == "3" && (p.Relay.Name != names["2"] || p.Relay.Name == names["1"] || p.Relay.Name == "nas") {
			t.Errorf("Relay = %+v, want the name of peer 2 in %v", p.Relay, names)
		}
	}
}

// Each of the fields alone makes a new status, which signals Changed.
func TestPathChangesStatus(t *testing.T) {
	status := func(f func(*network.Peer)) *network.Status {
		p := network.Peer{ID: "1", Path: network.PathDirect, Endpoint: "192.0.2.1:1"}
		f(&p)
		return &network.Status{Peers: []network.Peer{p}}
	}
	old := status(func(*network.Peer) {})
	if !statusEqual(old, status(func(*network.Peer) {})) {
		t.Error("equal statuses differ")
	}
	for name, f := range map[string]func(*network.Peer){
		"Endpoint":   func(p *network.Peer) { p.Endpoint = "192.0.2.2:1" },
		"Relay.Kind": func(p *network.Peer) { p.Relay.Kind = network.RelayPeer },
		"Relay.Name": func(p *network.Peer) { p.Relay.Name = "nas" },
	} {
		if statusEqual(old, status(f)) {
			t.Errorf("a new %s does not count as a change", name)
		}
	}
}

func TestPingNeedsConnection(t *testing.T) {
	latencies := map[string]time.Duration{"1": 7 * time.Millisecond}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tt := range []struct {
		name  string
		ctx   context.Context
		state network.State
		peers []network.Peer
		id    string
		want  time.Duration
	}{
		{"connected", t.Context(), network.Connected, []network.Peer{{ID: "2"}, {ID: "1", Online: true}}, "1", 7 * time.Millisecond},
		{"not connected, with a direct path left", t.Context(), network.Connecting, []network.Peer{{ID: "1", Online: true}}, "1", 0},
		{"offline", t.Context(), network.Connected, []network.Peer{{ID: "1"}}, "1", 0},
		{"gone", t.Context(), network.Connected, []network.Peer{{ID: "2", Online: true}}, "1", 0},
		{"not measured", t.Context(), network.Connected, []network.Peer{{ID: "2", Online: true}}, "2", 0},
		{"ctx is done", canceled, network.Connected, []network.Peer{{ID: "1", Online: true}}, "1", 0},
	} {
		var n Network
		n.status.Store(&network.Status{State: tt.state, Peers: tt.peers})
		n.latencies.Store(&latencies)
		if d, ok := n.Ping(tt.ctx, tt.id); d != tt.want || ok != (tt.want != 0) {
			t.Errorf("%s: Ping = %v, %t; want %v", tt.name, d, ok, tt.want)
		}
	}
}
