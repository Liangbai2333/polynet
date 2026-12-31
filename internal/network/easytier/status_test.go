package easytier

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"testing"
	"time"

	corehost "github.com/easytier/easytier/easytier-go"
	apiinstance "github.com/easytier/easytier/easytier-go/proto/api/instance"
	"github.com/easytier/easytier/easytier-go/proto/common"

	"github.com/liangbai2333/polynet/internal/network"
)

func inet(s string) *common.Ipv4Inet {
	p := netip.MustParsePrefix(s)
	b := p.Addr().As4()
	return &common.Ipv4Inet{
		Address:       &common.Ipv4Addr{Addr: uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])},
		NetworkLength: uint32(p.Bits()),
	}
}

func TestPeersFromRoutes(t *testing.T) {
	routes := []*corehost.Route{
		{PeerId: 30, Hostname: "relay", NextHopPeerId: 30, Cost: 1},
		{PeerId: 20, Hostname: "b", Ipv4Addr: inet("10.144.0.3/24"), NextHopPeerId: 30, Cost: 2},
		{PeerId: 10, Hostname: "b", Ipv4Addr: inet("10.144.0.2/24"), NextHopPeerId: 10, Cost: 1,
			ProxyCidrs: []string{"192.168.1.0/24", "10.0.0.5/16", "192.168.2.7", "garbage"}},
		{PeerId: 40, Hostname: "My NAS"},
	}
	got := peersFromRoutes(routes)
	want := []network.Peer{
		{ID: "30", Name: "relay", Online: true, Path: network.PathDirect},
		{ID: "20", Name: "b", Addrs: []netip.Addr{netip.MustParseAddr("10.144.0.3")}, Online: true, Path: network.PathRelayed},
		{ID: "10", Name: "b", Addrs: []netip.Addr{netip.MustParseAddr("10.144.0.2")},
			Routes: []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24"), netip.MustParsePrefix("10.0.0.0/16"), netip.MustParsePrefix("192.168.2.7/32")},
			Online: true, Path: network.PathDirect},
		{ID: "40", Name: "My NAS", Online: true, Path: network.PathUnknown},
	}
	if !slices.EqualFunc(got, want, peerEqual) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if peersFromRoutes(nil) != nil {
		t.Error("no routes should give nil")
	}
}

func TestConnectedTo(t *testing.T) {
	conn := func(url string, closed bool) *apiinstance.PeerConnInfo {
		return &apiinstance.PeerConnInfo{
			Tunnel:   &common.TunnelInfo{RemoteAddr: &common.Url{Url: url}},
			IsClosed: closed,
		}
	}
	peer := func(id uint32, conns ...*apiinstance.PeerConnInfo) *corehost.PeerInfo {
		return &corehost.PeerInfo{PeerId: id, Conns: conns}
	}
	var nodes []nodeURL
	for _, s := range []string{"tcp://Node.example.com:11010", "udp://[::1]:11010"} {
		n, _ := parseNodeURL(s)
		nodes = append(nodes, n)
	}
	routes := []*corehost.Route{{PeerId: 1}, {PeerId: 2}}
	tests := []struct {
		name  string
		peers []*corehost.PeerInfo
		want  bool
	}{
		{"none", nil, false},
		{"other node", []*corehost.PeerInfo{peer(1, conn("tcp://192.0.2.1:11010", false))}, false},
		{"configured node", []*corehost.PeerInfo{
			peer(1, conn("tcp://192.0.2.1:11010", false)),
			peer(2, conn("tcp://node.example.com:11010", false)),
		}, true},
		{"IPv6 node", []*corehost.PeerInfo{peer(1, conn("udp://[0::1]:11010", false))}, true},
		{"closed connection", []*corehost.PeerInfo{peer(1, conn("tcp://node.example.com:11010", true))}, false},
		{"no route to the node", []*corehost.PeerInfo{peer(3, conn("tcp://node.example.com:11010", false))}, false},
		{"no tunnel", []*corehost.PeerInfo{peer(1, &apiinstance.PeerConnInfo{})}, false},
	}
	for _, tt := range tests {
		var w routeWatch
		state, _ := w.observe(tt.peers, routes, nodes, false, time.Now())
		if got := state == network.Connected; got != tt.want {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Feed successful ListPeer/ListRoute snapshots at known times, independently
// of the polling interval and of any other events in the network.
func TestRouteWatch(t *testing.T) {
	const url = "tcp://node.example.com:11010"
	node, _ := parseNodeURL(url)
	nodes := []nodeURL{node}
	peer := func(id uint32, conn, remote string, closed bool) *corehost.PeerInfo {
		return &corehost.PeerInfo{PeerId: id, Conns: []*apiinstance.PeerConnInfo{{
			ConnId: conn, Tunnel: &common.TunnelInfo{RemoteAddr: &common.Url{Url: remote}}, IsClosed: closed,
		}}}
	}
	a := peer(1, "a", url, false)
	b := peer(1, "b", url, false)
	other := peer(2, "c", url, false)
	open := []*corehost.PeerInfo{a}
	routed := []*corehost.Route{{PeerId: 1}}
	unrelated := []*corehost.Route{{PeerId: 3}}

	for _, tt := range []struct {
		name   string
		peers  []*corehost.PeerInfo
		routes []*corehost.Route
		joined bool
		state  network.State
	}{
		{"first join", open, nil, false, network.Connecting},
		{"unreachable", nil, nil, true, network.Connecting},
		{"closed", []*corehost.PeerInfo{peer(1, "a", url, true)}, nil, true, network.Connecting},
		{"unknown connection", []*corehost.PeerInfo{peer(1, "", url, false)}, nil, true, network.Connecting},
		{"direct member", []*corehost.PeerInfo{peer(1, "a", "tcp://other.example.com:11010", false)}, nil, true, network.Connecting},
		{"recovered at 7.9s", open, routed, true, network.Connected},
		{"another node connected", []*corehost.PeerInfo{other, a}, routed, true, network.Connected},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var w routeWatch
			now := time.Unix(0, 0)
			check := func(at time.Duration, peers []*corehost.PeerInfo, routes []*corehost.Route, want network.State) {
				t.Helper()
				state, restart := w.observe(peers, routes, nodes, tt.joined, now.Add(at))
				if state != want || restart {
					t.Fatalf("at %v got %v, restart %v, want %v without restart", at, state, restart, want)
				}
			}
			check(0, open, nil, network.Connecting)
			check(7900*time.Millisecond, tt.peers, tt.routes, tt.state)
			check(16*time.Second, tt.peers, tt.routes, tt.state)
			check(17*time.Second, open, nil, network.Connecting)
		})
	}
	t.Run("rejected attempts", func(t *testing.T) {
		var w routeWatch
		for i := range 20 {
			p := peer(1, strconv.Itoa(i), url, false)
			if _, restart := w.observe([]*corehost.PeerInfo{p}, nil, nodes, true, time.Unix(int64(i), 0)); restart {
				t.Fatalf("restarted after %d short connections", i+1)
			}
		}
	})
	t.Run("connection replaced and restart limited", func(t *testing.T) {
		var w routeWatch
		check := func(at time.Duration, want bool, peers ...*corehost.PeerInfo) {
			t.Helper()
			state, restart := w.observe(peers, unrelated, nodes, true, time.Unix(0, 0).Add(at))
			if state != network.Connecting || restart != want {
				t.Fatalf("at %v got %v, restart %v, want Connecting, restart %v", at, state, restart, want)
			}
		}
		check(0, false, a)
		check(7*time.Second, false, b)
		check(14900*time.Millisecond, false, other, b)
		check(15*time.Second, true, b, other)
		check(16*time.Second, false, a)
		check(24*time.Second, false, a)
		check(74900*time.Millisecond, false, a)
		check(75*time.Second, true, a)
	})
}

func TestOfflineWatch(t *testing.T) {
	closed := &apiinstance.PeerConnInfo{IsClosed: true}
	empty := []*corehost.PeerInfo{{PeerId: 1, Conns: []*apiinstance.PeerConnInfo{closed}}}
	direct := append(slices.Clone(empty), &corehost.PeerInfo{PeerId: 2, Conns: []*apiinstance.PeerConnInfo{closed, {}}})
	const (
		wait = network.Connecting
		up   = network.Connected
	)
	type step struct {
		ms      int
		renew   bool
		peers   []*corehost.PeerInfo
		state   network.State
		restart bool
	}
	for _, tt := range []struct {
		name   string
		joined bool
		steps  []step
	}{
		{"first join", false, []step{
			{0, false, nil, wait, false}, {20000, true, nil, wait, false},
		}},
		{"node alone went down", true, []step{
			{0, false, nil, wait, false}, {60000, false, nil, wait, false},
		}},
		{"renewed at 5s", true, []step{
			{0, false, empty, wait, false}, {5000, true, nil, wait, false},
			{9900, false, nil, wait, false}, {10000, false, empty, wait, true},
			{60000, false, empty, wait, false},
		}},
		{"recovered at 9.9s", true, []step{
			{0, true, nil, wait, false}, {9900, false, direct, up, false},
			{10000, false, nil, wait, false}, {20000, false, nil, wait, false},
		}},
		{"direct member", true, []step{
			{0, false, nil, wait, false}, {10000, true, direct, wait, false},
			{22000, false, direct, wait, false}, {23000, false, nil, wait, false},
			{33000, false, nil, wait, false},
		}},
		{"stale first snapshot", true, []step{
			{0, true, direct, up, false}, {2000, false, nil, wait, false},
			{11900, false, nil, wait, false}, {12000, false, nil, wait, true},
		}},
		{"healthy at notification", true, []step{
			{0, true, direct, up, false}, {60000, false, nil, wait, false},
			{70000, false, nil, wait, false},
		}},
		{"repeated changes", true, []step{
			{0, false, nil, wait, false}, {60000, true, nil, wait, true},
			{61000, true, nil, wait, false}, {69900, true, nil, wait, false},
			{70000, false, nil, wait, true}, {90000, false, nil, wait, false},
		}},
		{"connected without configured nodes", true, []step{
			{0, false, nil, up, false}, {10000, true, nil, up, false},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var w offlineWatch
			for _, s := range tt.steps {
				now := time.UnixMilli(int64(s.ms))
				if s.renew {
					w.change(true, now)
				}
				if got := w.observe(s.peers, s.state, tt.joined, now); got != s.restart {
					t.Fatalf("at %dms restart = %t, want %t", s.ms, got, s.restart)
				}
			}
		})
	}
	for _, tt := range []struct {
		name          string
		peers         []*corehost.PeerInfo
		down, restart bool
	}{
		{"failed refresh interrupts timing", nil, false, true},
		{"saw a connection despite route error", direct, false, false},
		{"link lost again", nil, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			n := new(Network)
			now := time.Unix(0, 0)
			n.offline.change(true, now)
			check := func(seconds int, want bool) {
				t.Helper()
				if got := n.offline.observe(nil, wait, true, now.Add(time.Duration(seconds)*time.Second)); got != want {
					t.Fatalf("after %ds restart = %t, want %t", seconds, got, want)
				}
			}
			check(0, false)
			if tt.down {
				n.offline.change(false, now.Add(5*time.Second))
			} else {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				n.refreshFailed(ctx, ctx.Err(), tt.peers)
			}
			check(8, false)
			check(10, false)
			check(18, tt.restart)
		})
	}
}

func TestWithoutLastInstance(t *testing.T) {
	c := Config{Hostname: "laptop", IPv4: netip.MustParsePrefix("10.144.144.5/24")}
	peer := func(name string, addrs ...string) network.Peer {
		p := network.Peer{Name: name}
		for _, a := range addrs {
			p.Addrs = append(p.Addrs, netip.MustParseAddr(a))
		}
		return p
	}
	peers := []network.Peer{
		peer("laptop", "10.144.144.5"), // the last instance
		peer("nas", "10.144.144.5"),
		peer("laptop", "10.144.144.7"),
		peer("laptop"),
	}
	if got := c.withoutLastInstance(slices.Clone(peers)); !samePeerNames(got, peers[1:]) {
		t.Errorf("got %+v, want %+v", got, peers[1:])
	}
}

func samePeerNames(a, b []network.Peer) bool {
	return slices.EqualFunc(a, b, func(a, b network.Peer) bool { return a.Name == b.Name && slices.Equal(a.Addrs, b.Addrs) })
}
