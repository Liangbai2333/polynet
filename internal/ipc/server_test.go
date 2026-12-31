package ipc_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/liangbai2333/polynet/internal/config"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/ipc/ipctest"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

func timeout(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// TestHeldConnections: connections that do nothing keep nobody from using the API.
func TestHeldConnections(t *testing.T) {
	path := ipctest.Serve(t, &ipctest.Backend{StatusFunc: func() ipc.Status { return ipc.Status{Version: "v1"} }}, nil)
	for range 100 {
		c, err := ipc.Dial(timeout(t), path)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	if res, err := ipc.NewClient(path).GetStatus(timeout(t), &pb.GetStatusRequest{}); err != nil || res.Status.Daemon.Version != "v1" {
		t.Errorf("GetStatus = %v, %v", res, err)
	}
}

func TestProtocols(t *testing.T) {
	now := time.Unix(10, 100)
	data := ipc.Status{Version: "daemon", StartedAt: now, Networks: []ipc.NetworkStatus{{
		Name: "home", Kind: network.KindTailscale, Status: network.Status{
			State: network.Connecting, LoginURL: "https://login.example.com",
			Problems: []problem.Problem{{Code: problem.NeedsApproval, Params: map[string]string{"network": "home"}}},
			Self:     network.Self{Name: "self", Addrs: []netip.Addr{netip.MustParseAddr("192.0.2.1")}},
			Peers: []network.Peer{{ID: "p", Name: "peer", Online: true, Path: network.PathRelayed,
				RefusedRoutes: []netip.Prefix{netip.MustParsePrefix("203.0.113.0/24")},
				Addrs:         []netip.Addr{netip.MustParseAddr("2001:db8::1")}, Routes: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}}},
		}, Inbound: true,
	}, {
		Name: "lab", Kind: network.KindEasyTier, Status: network.Status{State: network.Stopped}, Paused: true,
	}}}
	// The daemon does not forward, so there is no address and no traffic.
	want := &pb.Status{Daemon: &pb.Daemon{Version: "daemon", StartedAt: timestamppb.New(now)}, Forwarding: &pb.Forwarding{}, Networks: []*pb.NetworkStatus{{
		Name: "home", Kind: pb.NetworkKind_NETWORK_KIND_TAILSCALE, State: pb.NetworkState_NETWORK_STATE_CONNECTING,
		LoginUrl: "https://login.example.com", Problems: []*pb.Problem{{Code: "needs_approval", Params: map[string]string{"network": "home"}}},
		Self: &pb.Self{Name: "self", Addrs: []string{"192.0.2.1"}},
		Peers: []*pb.Peer{{
			Id: "p", Name: "peer", Online: true, Path: pb.PeerPath_PEER_PATH_RELAYED,
			Addrs: []string{"2001:db8::1"}, Routes: []string{"192.0.2.0/24"}, RefusedRoutes: []string{"203.0.113.0/24"},
		}},
		Inbound: true,
	}, {
		Name: "lab", Kind: pb.NetworkKind_NETWORK_KIND_EASYTIER, State: pb.NetworkState_NETWORK_STATE_STOPPED, Self: &pb.Self{}, Paused: true,
	}}}
	b := &ipctest.Backend{StatusFunc: func() ipc.Status { return data }, SubscribeFunc: func() (<-chan struct{}, func()) { return nil, func() {} }}
	path := ipctest.Serve(t, b, slog.Default())
	for name, opts := range map[string][]connecthttp.Option{"Connect": nil, "gRPC": {connecthttp.WithGRPC()}} {
		t.Run(name, func(t *testing.T) {
			ctx := timeout(t)
			c := ipc.NewClient(path, opts...)
			res, err := c.GetStatus(ctx, &pb.GetStatusRequest{})
			if err != nil || !proto.Equal(res.GetStatus(), want) {
				t.Errorf("GetStatus = %v, %v", res, err)
			}
			stream, err := c.WatchStatus(ctx, &pb.WatchStatusRequest{})
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			msg, err := stream.Receive()
			if err != nil || !proto.Equal(msg.GetStatus(), want) {
				t.Errorf("WatchStatus = %v, %v", msg, err)
			}
		})
	}
	t.Run("JSON", func(t *testing.T) {
		h := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return ipc.Dial(ctx, path)
		}}, Timeout: 5 * time.Second}
		defer h.CloseIdleConnections()
		post := func(method, contentType string, body io.Reader, wantStatus int) io.Reader {
			t.Helper()
			r, err := h.Post("http://localhost"+method, contentType, body)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { r.Body.Close() })
			if r.StatusCode != wantStatus || r.ProtoMajor != 1 {
				t.Fatalf("unexpected response: %s %s", r.Proto, r.Status)
			}
			return r.Body
		}
		body, err := io.ReadAll(post(rpc.PolynetServiceGetStatusProcedure, "application/json", strings.NewReader("{}"), http.StatusOK))
		var res pb.GetStatusResponse
		if err != nil || protojson.Unmarshal(body, &res) != nil || !proto.Equal(res.Status, want) {
			t.Error("wrong JSON status")
		}
		// A Connect streaming request has a flags byte and a big-endian length.
		frame := binary.BigEndian.AppendUint32([]byte{0}, 2)
		frame = append(frame, "{}"...)
		stream := post(rpc.PolynetServiceWatchStatusProcedure, "application/connect+json", bytes.NewReader(frame), http.StatusOK)
		var header [5]byte
		if _, err := io.ReadFull(stream, header[:]); err != nil || header[0] != 0 {
			t.Fatal("missing Connect frame")
		}
		body = make([]byte, binary.BigEndian.Uint32(header[1:]))
		var msg pb.WatchStatusResponse
		if _, err := io.ReadFull(stream, body); err != nil || protojson.Unmarshal(body, &msg) != nil || !proto.Equal(msg.Status, want) {
			t.Error("wrong JSON watch")
		}
		post(rpc.PolynetServiceWatchStatusProcedure, "application/json", strings.NewReader("{}"), http.StatusUnsupportedMediaType)
	})
}

func TestForwardingStatus(t *testing.T) {
	data := ipc.Status{
		Forwarding: ipc.Forwarding{
			Enabled: true, Interface: "utun7", Address: netip.MustParseAddr("198.19.0.1"),
			Dropped: map[string]uint64{"ipv6": 2, "no_route": 10},
			Problems: []problem.Problem{
				{Code: problem.RouteConflict, Params: map[string]string{"route": "100.64.0.1/32", "interface": "utun4"}},
				{Code: problem.RestartRequired, Params: map[string]string{"field": "fakeipRange"}},
			},
			DNSDomains: []string{"home", "tail1234.ts.net"}, DNSServer: netip.MustParseAddrPort("127.0.0.1:15353"),
		},
		Networks: []ipc.NetworkStatus{
			{
				Name: "home", Packets: &ipc.Packets{Sent: 3, Received: 4, Dropped: map[string]uint64{"bad_source": 1, "queue_full": 2}},
				Status: network.Status{Peers: []network.Peer{{ID: "p1"}, {ID: "p2"}}},
				Mappings: []ipc.Mapping{
					{Remote: netip.MustParsePrefix("10.0.5.0/24"), Local: netip.MustParsePrefix("198.19.63.0/24")},
					{Remote: netip.MustParsePrefix("10.8.0.0/16")}, // no room
				},
				LocalAddrs: map[string][]netip.Addr{"p1": {netip.MustParseAddr("198.19.1.0")}},
			},
			{Name: "idle", Packets: &ipc.Packets{}},
			{Name: "lab"}, // packets are not forwarded to it
		},
	}
	want := &pb.Forwarding{
		Enabled: true, Interface: "utun7", Address: "198.19.0.1",
		Dropped: map[string]uint64{"ipv6": 2, "no_route": 10},
		Problems: []*pb.Problem{
			{Code: "route_conflict", Params: map[string]string{"route": "100.64.0.1/32", "interface": "utun4"}},
			{Code: "restart_required", Params: map[string]string{"field": "fakeipRange"}},
		},
		DnsDomains: []string{"home", "tail1234.ts.net"}, DnsServer: "127.0.0.1:15353",
	}
	home := &pb.NetworkStatus{
		Peers: []*pb.Peer{{Id: "p1", LocalAddrs: []string{"198.19.1.0"}}, {Id: "p2"}},
		Mappings: []*pb.Mapping{
			{Remote: "10.0.5.0/24", Local: "198.19.63.0/24"},
			{Remote: "10.8.0.0/16"},
		},
	}
	traffic := []*pb.Packets{
		{Sent: 3, Received: 4, Dropped: map[string]uint64{"bad_source": 1, "queue_full": 2}},
		{},
		nil,
	}
	b := &ipctest.Backend{StatusFunc: func() ipc.Status { return data }}
	res, err := ipc.NewClient(ipctest.Serve(t, b, slog.New(slog.DiscardHandler))).GetStatus(timeout(t), &pb.GetStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if got := res.GetStatus().GetForwarding(); !proto.Equal(got, want) {
		t.Errorf("forwarding = %v, want %v", got, want)
	}
	networks := res.GetStatus().GetNetworks()
	if len(networks) != len(traffic) {
		t.Fatalf("%d networks, want %d", len(networks), len(traffic))
	}
	if got := (&pb.NetworkStatus{Peers: networks[0].Peers, Mappings: networks[0].Mappings}); !proto.Equal(got, home) {
		t.Errorf("home = %v, want %v", got, home)
	}
	for i, n := range networks {
		// An unset message and an empty one differ.
		if got := n.GetPackets(); !proto.Equal(got, traffic[i]) {
			t.Errorf("%s: traffic = %v, want %v", n.GetName(), got, traffic[i])
		}
	}
}

func TestFailedUpdate(t *testing.T) {
	data := ipc.Status{Version: "v0.1.0"}
	b := &ipctest.Backend{StatusFunc: func() ipc.Status { return data }}
	client := ipc.NewClient(ipctest.Serve(t, b, slog.New(slog.DiscardHandler)))
	for _, c := range []struct {
		failed *ipc.FailedUpdate
		want   *pb.FailedUpdate
	}{
		{nil, nil},
		{&ipc.FailedUpdate{Version: "v0.2.0"}, &pb.FailedUpdate{Version: "v0.2.0"}},
		{
			&ipc.FailedUpdate{Version: "v0.2.0", Problems: []problem.Problem{{Code: problem.ServiceBusy}}, Detail: "It is busy."},
			&pb.FailedUpdate{Version: "v0.2.0", Problems: []*pb.Problem{{Code: "service_busy"}}, Detail: "It is busy."},
		},
	} {
		data.FailedUpdate = c.failed
		res, err := client.GetStatus(timeout(t), &pb.GetStatusRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Status.Daemon.FailedUpdate; !proto.Equal(got, c.want) {
			t.Errorf("failed update = %v, want %v", got, c.want)
		}
	}
}

func TestDetails(t *testing.T) {
	data := ipc.Status{Offline: true, Networks: []ipc.NetworkStatus{
		{
			Name: "home", Kind: network.KindTailscale, Status: network.Status{
				MagicDNS: &network.MagicDNS{Enabled: true, Suffix: "tail1234.ts.net"},
				Self:     network.Self{Name: "laptop"},
				Peers: []network.Peer{
					{ID: "1", Name: "nas", Path: network.PathDirect, OS: "linux", Endpoint: "[2001:db8::1]:41641"},
					{ID: "2", Name: "phone", Path: network.PathRelayed, OS: "iOS", Relay: network.Relay{Kind: network.RelayServer, Code: "tok", Name: "Tokyo"}},
				},
			},
			ShortNames: map[string]bool{"laptop": true, "phone": true},
		},
		{
			Name: "lab", Kind: network.KindEasyTier, Status: network.Status{
				Self:  network.Self{Name: "laptop"},
				Peers: []network.Peer{{ID: "3", Name: "nas", Path: network.PathRelayed, Relay: network.Relay{Kind: network.RelayPeer, Name: "node"}}},
			},
			ShortNames: map[string]bool{"nas": true},
			Mappings: []ipc.Mapping{{
				Remote: netip.MustParsePrefix("10.0.5.0/24"), Local: netip.MustParsePrefix("198.19.63.0/24"), LAN: true, Networks: []string{"home"},
			}},
		},
	}}
	want := &pb.Status{Offline: true, Networks: []*pb.NetworkStatus{
		{
			Name: "home", Kind: pb.NetworkKind_NETWORK_KIND_TAILSCALE, State: pb.NetworkState_NETWORK_STATE_STOPPED,
			MagicDns: &pb.MagicDNS{Enabled: true, Suffix: "tail1234.ts.net"},
			Self:     &pb.Self{Name: "laptop", ShortName: true},
			Peers: []*pb.Peer{
				{Id: "1", Name: "nas", Path: pb.PeerPath_PEER_PATH_DIRECT, Os: "linux", Endpoint: "[2001:db8::1]:41641"},
				{
					Id: "2", Name: "phone", Path: pb.PeerPath_PEER_PATH_RELAYED, Os: "iOS", ShortName: true,
					Relay: &pb.Relay{Kind: pb.RelayKind_RELAY_KIND_SERVER, Code: "tok", Name: "Tokyo"},
				},
			},
		},
		{
			Name: "lab", Kind: pb.NetworkKind_NETWORK_KIND_EASYTIER, State: pb.NetworkState_NETWORK_STATE_STOPPED,
			Self: &pb.Self{Name: "laptop"},
			Peers: []*pb.Peer{{
				Id: "3", Name: "nas", Path: pb.PeerPath_PEER_PATH_RELAYED, ShortName: true,
				Relay: &pb.Relay{Kind: pb.RelayKind_RELAY_KIND_PEER, Name: "node"},
			}},
			Mappings: []*pb.Mapping{{Remote: "10.0.5.0/24", Local: "198.19.63.0/24", Lan: true, Networks: []string{"home"}}},
		},
	}}
	b := &ipctest.Backend{StatusFunc: func() ipc.Status { return data }}
	res, err := ipc.NewClient(ipctest.Serve(t, b, slog.New(slog.DiscardHandler))).GetStatus(timeout(t), &pb.GetStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	got := res.Status
	got.Daemon, got.Forwarding = nil, nil
	if !proto.Equal(got, want) {
		t.Errorf("status = %v, want %v", got, want)
	}
}

func TestWatchTraffic(t *testing.T) {
	var calls atomic.Uint64
	minute := time.Date(2026, 12, 27, 10, 5, 0, 0, time.UTC)
	b := &ipctest.Backend{TrafficFunc: func() ipc.Traffic {
		n := calls.Add(1)
		home := ipc.NetworkTraffic{Name: "home", Total: ipc.Bytes{Sent: 10 * n, Received: 7}, Peers: map[string]ipc.Bytes{
			"b": {Sent: 10 * n}, "a": {Received: 5},
		}}
		home.Minutes[0].Received = 7
		home.Minutes[ipc.TrafficMinutes-1].Sent = 10 * n
		return ipc.Traffic{Elapsed: time.Duration(n) * time.Second, Minute: minute, Networks: []ipc.NetworkTraffic{home, {Name: "idle"}}}
	}}
	stream, err := ipc.NewClient(ipctest.Serve(t, b, slog.Default())).WatchTraffic(timeout(t), &pb.WatchTrafficRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	begin := time.Now()
	for n := range uint64(3) {
		n++
		got, err := stream.Receive()
		if err != nil {
			t.Fatal(err)
		}
		minutes := func(first, last *pb.Bytes) []*pb.Bytes {
			out := []*pb.Bytes{first}
			for range 58 {
				out = append(out, &pb.Bytes{})
			}
			return append(out, last)
		}
		want := &pb.WatchTrafficResponse{
			Elapsed: durationpb.New(time.Duration(n) * time.Second), Minute: timestamppb.New(minute),
			Networks: []*pb.NetworkTraffic{
				{
					Name: "home", Total: &pb.Bytes{Sent: 10 * n, Received: 7},
					Peers:   []*pb.PeerTraffic{{Id: "a", Total: &pb.Bytes{Received: 5}}, {Id: "b", Total: &pb.Bytes{Sent: 10 * n}}},
					Minutes: minutes(&pb.Bytes{Received: 7}, &pb.Bytes{Sent: 10 * n}),
				},
				{Name: "idle", Total: &pb.Bytes{}, Minutes: minutes(&pb.Bytes{}, &pb.Bytes{})},
			},
		}
		if !proto.Equal(got, want) {
			t.Errorf("message %d = %v, want %v", n, got, want)
		}
	}
	if d := time.Since(begin); d < 1500*time.Millisecond {
		t.Errorf("three messages in %v, want one per second", d)
	}
}

func TestPingPeer(t *testing.T) {
	b := &ipctest.Backend{PingFunc: func(name, peerID string) (time.Duration, bool, error) {
		switch name + "/" + peerID {
		case "home/p1":
			return 12500 * time.Microsecond, true, nil
		case "home/p2":
			return 0, false, nil
		}
		return 0, false, problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
	}}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	for id, want := range map[string]*pb.PingPeerResponse{
		"p1": {Latency: durationpb.New(12500 * time.Microsecond)},
		"p2": {},
	} {
		if got, err := c.PingPeer(timeout(t), &pb.PingPeerRequest{Network: "home", PeerId: id}); err != nil || !proto.Equal(got, want) {
			t.Errorf("PingPeer(%s) = %v, %v; want %v", id, got, err, want)
		}
	}
	if _, err := c.PingPeer(timeout(t), &pb.PingPeerRequest{Network: "lab"}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("unknown network: %v", err)
	}
}

func TestResolve(t *testing.T) {
	addr := netip.MustParseAddr
	b := &ipctest.Backend{ResolveFunc: func(query string) ([]ipc.Destination, error) {
		if query != "db.home" {
			return nil, nil
		}
		return []ipc.Destination{
			{Network: "home", Peer: "db", Address: addr("100.64.0.1"), Local: addr("198.19.1.0")},
			{Network: "corp", Address: addr("10.0.0.1")},
		}, nil
	}}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	for query, want := range map[string]*pb.ResolveResponse{
		"db.home": {Destinations: []*pb.Destination{
			{Network: "home", Peer: "db", Address: "100.64.0.1", LocalAddress: "198.19.1.0"},
			{Network: "corp", Address: "10.0.0.1"},
		}},
		"example.com": {},
	} {
		if got, err := c.Resolve(timeout(t), &pb.ResolveRequest{Query: query}); err != nil || !proto.Equal(got, want) {
			t.Errorf("Resolve(%q) = %v, %v; want %v", query, got, err, want)
		}
	}
}

func TestRequestLimit(t *testing.T) {
	b := &ipctest.Backend{RemoveFunc: func(string) error { return nil }}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	_, err := c.RemoveNetwork(timeout(t), &pb.RemoveNetworkRequest{Name: strings.Repeat("x", 1<<20)})
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Errorf("limit returned %v", connect.CodeOf(err))
	}
}

func TestAddNetwork(t *testing.T) {
	got := make(chan config.Network, 1)
	b := &ipctest.Backend{AddFunc: func(n config.Network) error { got <- n; return nil }}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	for _, tc := range []struct {
		in   *pb.NetworkConfig
		want config.Network
	}{
		{nil, config.Network{}},
		{&pb.NetworkConfig{Name: "home", Inbound: true}, config.Network{Name: "home", Inbound: true}},
		{&pb.NetworkConfig{Name: "home", Paused: true}, config.Network{Name: "home", Paused: true}},
		{&pb.NetworkConfig{Name: "UPPER", Kind: &pb.NetworkConfig_Tailscale{Tailscale: &pb.TailscaleConfig{ControlUrl: "bad", Hostname: "a"}}},
			config.Network{Name: "UPPER", Tailscale: &config.Tailscale{ControlURL: "bad", Hostname: "a"}}},
		{&pb.NetworkConfig{Name: "home", Kind: &pb.NetworkConfig_Tailscale{Tailscale: &pb.TailscaleConfig{AcceptRoutes: new(false)}}},
			config.Network{Name: "home", Tailscale: &config.Tailscale{AcceptRoutes: new(false)}}},
		{
			&pb.NetworkConfig{Name: "lab", Kind: &pb.NetworkConfig_Easytier{Easytier: &pb.EasyTierConfig{
				NetworkName: "n", NetworkSecret: "test value", Hostname: "a", Ipv4: "bad", Peers: []string{"first", "second"},
				AcceptRoutes: new(false), PublicRoutes: []string{"worse"},
			}}},
			config.Network{Name: "lab", EasyTier: &config.EasyTier{
				NetworkName: "n", NetworkSecret: "test value", Hostname: "a", IPv4: "bad", Peers: []string{"first", "second"},
				AcceptRoutes: new(false), PublicRoutes: []string{"worse"},
			}},
		},
	} {
		if _, err := c.AddNetwork(timeout(t), &pb.AddNetworkRequest{Network: tc.in}); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(<-got, tc.want) {
			t.Error("network was changed")
		}
	}
}

func TestNetworkConfig(t *testing.T) {
	const secret = "synthetic test password"
	configs := map[string]config.Network{
		"home": {Name: "home", Inbound: true, Tailscale: &config.Tailscale{ControlURL: "https://hs.example.com", Hostname: "a", AcceptRoutes: new(false)}},
		// The backend should not return the secret. If it does, it ends here.
		"lab": {Name: "lab", Paused: true, EasyTier: &config.EasyTier{
			NetworkName: "n", NetworkSecret: secret, Hostname: "b", IPv4: "10.144.0.2/24", Peers: []string{"tcp://node.example.com:11010"},
			PublicRoutes: []string{"203.0.113.0/24"},
		}},
	}
	b := &ipctest.Backend{ConfigFunc: func(name string) (config.Network, string, error) { return configs[name], "laptop", nil }}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	for name, want := range map[string]*pb.NetworkConfig{
		"home": {Name: "home", Inbound: true, Kind: &pb.NetworkConfig_Tailscale{Tailscale: &pb.TailscaleConfig{
			ControlUrl: "https://hs.example.com", Hostname: "a", AcceptRoutes: new(false),
		}}},
		"lab": {Name: "lab", Paused: true, Kind: &pb.NetworkConfig_Easytier{Easytier: &pb.EasyTierConfig{
			NetworkName: "n", Hostname: "b", Ipv4: "10.144.0.2/24", Peers: []string{"tcp://node.example.com:11010"},
			PublicRoutes: []string{"203.0.113.0/24"},
		}}},
	} {
		got, err := c.GetNetworkConfig(timeout(t), &pb.GetNetworkConfigRequest{Name: name})
		if err != nil || !proto.Equal(got.GetNetwork(), want) || got.GetDefaultHostname() != "laptop" {
			t.Errorf("GetNetworkConfig(%s) is wrong; error %v", name, err)
		}
	}
}

func TestUpdateNetwork(t *testing.T) {
	got := make(chan config.Network, 1)
	b := &ipctest.Backend{UpdateFunc: func(n config.Network) error { got <- n; return nil }}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	for _, tc := range []struct {
		in   *pb.UpdateNetworkRequest
		want config.Network
	}{
		{&pb.UpdateNetworkRequest{Name: "home"}, config.Network{Name: "home"}},
		{&pb.UpdateNetworkRequest{Name: "home", Kind: &pb.UpdateNetworkRequest_Tailscale{Tailscale: &pb.TailscaleConfig{Hostname: "a"}}},
			config.Network{Name: "home", Tailscale: &config.Tailscale{Hostname: "a"}}},
		{&pb.UpdateNetworkRequest{Name: "lab", Kind: &pb.UpdateNetworkRequest_Easytier{Easytier: &pb.EasyTierConfig{NetworkName: "n", Peers: []string{"first"}}}},
			config.Network{Name: "lab", EasyTier: &config.EasyTier{NetworkName: "n", Peers: []string{"first"}}}},
	} {
		if _, err := c.UpdateNetwork(timeout(t), tc.in); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(<-got, tc.want) {
			t.Error("the settings were changed")
		}
	}
}

// TestSwitches checks SetInbound and SetPaused, which work alike.
func TestSwitches(t *testing.T) {
	var got []string
	record := func(what string) func(name string, on bool) error {
		return func(name string, on bool) error {
			got = append(got, fmt.Sprint(what, " ", name, " ", on))
			if name == "lab" {
				return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
			}
			return nil
		}
	}
	b := &ipctest.Backend{InboundFunc: record("inbound"), PausedFunc: record("paused")}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	for what, set := range map[string]func(name string, on bool) error{
		"inbound": func(name string, on bool) error {
			_, err := c.SetInbound(timeout(t), &pb.SetInboundRequest{Name: name, Inbound: on})
			return err
		},
		"paused": func(name string, on bool) error {
			_, err := c.SetPaused(timeout(t), &pb.SetPausedRequest{Name: name, Paused: on})
			return err
		},
	} {
		got = nil
		for _, on := range []bool{true, false} {
			if err := set("home", on); err != nil {
				t.Fatal(err)
			}
		}
		if err := set("lab", true); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("%s, unknown network: %v", what, err)
		}
		if want := []string{what + " home true", what + " home false", what + " lab true"}; !reflect.DeepEqual(got, want) {
			t.Errorf("calls %q, want %q", got, want)
		}
	}
}

func TestProblemDetails(t *testing.T) {
	cases := map[problem.Code]connect.Code{
		problem.PermissionDenied: connect.CodePermissionDenied, problem.NetworkNotFound: connect.CodeNotFound,
		problem.NetworkExists: connect.CodeAlreadyExists, problem.LoginNotSupported: connect.CodeFailedPrecondition,
		problem.InvalidConfig: connect.CodeInvalidArgument, problem.NetworkStartFailed: connect.CodeInternal,
		problem.NeedsApproval: connect.CodeFailedPrecondition,
		problem.NetworkPaused: connect.CodeFailedPrecondition, problem.NetworkNotConnected: connect.CodeFailedPrecondition,
		problem.FakeipRangeFull: connect.CodeFailedPrecondition, problem.RouteConflict: connect.CodeFailedPrecondition,
		problem.FakeipRangeInUse: connect.CodeFailedPrecondition, problem.RestartRequired: connect.CodeFailedPrecondition,
		problem.RouteUpdateFailed: connect.CodeInternal, problem.DNSUpdateFailed: connect.CodeInternal,
		problem.DNSConflict: connect.CodeFailedPrecondition,
		"future_problem":    connect.CodeUnknown,
	}
	for code, want := range cases {
		t.Run(string(code), func(t *testing.T) {
			b := &ipctest.Backend{ReloadFunc: func() error {
				return fmt.Errorf("wrapper: %w", &problem.Error{Problems: []problem.Problem{
					{Code: code, Params: map[string]string{"key": "value"}}, {Code: problem.NetworkExists},
				}, Err: errors.New("private cause")})
			}}
			c := ipc.NewClient(ipctest.Serve(t, b, slog.New(slog.DiscardHandler)))
			_, err := c.Reload(timeout(t), &pb.ReloadRequest{})
			ps := ipc.Problems(err)
			if connect.CodeOf(err) != want || len(ps) != 2 || ps[0].Code != string(code) ||
				ps[0].Params["key"] != "value" || ps[1].Code != "network_exists" || strings.Contains(err.Error(), "private") {
				t.Errorf("wrong error code or details: %v", connect.CodeOf(err))
			}
		})
	}
}

func TestPrivateErrors(t *testing.T) {
	const password, key = "synthetic test password", "synthetic test key"
	var log bytes.Buffer
	b := &ipctest.Backend{
		AddFunc:   func(n config.Network) error { return errors.New("private add " + n.EasyTier.NetworkSecret) },
		LoginFunc: func(_, key string) error { return errors.New("private login " + key) },
		// These two may quote the secret that is in the configuration file.
		UpdateFunc: func(config.Network) error { return errors.New("private update " + password) },
		ConfigFunc: func(string) (config.Network, string, error) {
			return config.Network{}, "", errors.New("private config " + password)
		},
	}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.New(slog.NewTextHandler(&log, nil))))
	ctx := timeout(t)
	_, addErr := c.AddNetwork(ctx, &pb.AddNetworkRequest{Network: &pb.NetworkConfig{
		Kind: &pb.NetworkConfig_Easytier{Easytier: &pb.EasyTierConfig{NetworkSecret: password}},
	}})
	_, loginErr := c.Login(ctx, &pb.LoginRequest{AuthKey: key})
	_, updateErr := c.UpdateNetwork(ctx, &pb.UpdateNetworkRequest{Kind: &pb.UpdateNetworkRequest_Easytier{Easytier: &pb.EasyTierConfig{}}})
	_, configErr := c.GetNetworkConfig(ctx, &pb.GetNetworkConfigRequest{})
	for _, err := range []error{addErr, loginErr, updateErr, configErr} {
		if connect.CodeOf(err) != connect.CodeInternal || len(ipc.Problems(err)) > 0 ||
			strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), password) || strings.Contains(err.Error(), key) {
			t.Error("unsafe response")
		}
	}
	if strings.Contains(log.String(), password) || strings.Contains(log.String(), key) || strings.Count(log.String(), "errorType") != 4 {
		t.Error("unsafe or missing diagnostics")
	}
}

func TestQuotedCredential(t *testing.T) {
	var log bytes.Buffer
	b := &ipctest.Backend{
		LoginFunc:  func(_, key string) error { return fmt.Errorf("invalid input %q", key) },
		ReloadFunc: func() error { return errors.New("disk unavailable") },
	}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.New(slog.NewTextHandler(&log, nil))))
	_, err := c.Login(timeout(t), &pb.LoginRequest{AuthKey: "synthetic\ttest"})
	if connect.CodeOf(err) != connect.CodeInternal || strings.Contains(err.Error(), "synthetic") {
		t.Error("unsafe login response")
	}
	_, err = c.Reload(timeout(t), &pb.ReloadRequest{})
	if connect.CodeOf(err) != connect.CodeInternal || strings.Contains(err.Error(), "disk unavailable") {
		t.Error("unsafe reload response")
	}
	if strings.Contains(log.String(), "synthetic") || !strings.Contains(log.String(), "disk unavailable") {
		t.Error("unsafe or missing error diagnostics")
	}
}

func TestWatchStatus(t *testing.T) {
	var version atomic.Int64
	changed := make(chan struct{}, 1)
	done := make(chan struct{})
	b := &ipctest.Backend{
		StatusFunc:    func() ipc.Status { return ipc.Status{Version: strconv.FormatInt(version.Load(), 10)} },
		SubscribeFunc: func() (<-chan struct{}, func()) { return changed, func() { close(done) } },
	}
	c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
	ctx := timeout(t)
	stream, err := c.WatchStatus(ctx, &pb.WatchStatusRequest{})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	read := func() string {
		t.Helper()
		msg, err := stream.Receive()
		if err != nil {
			t.Fatal(err)
		}
		return msg.GetStatus().GetDaemon().GetVersion()
	}
	if read() != "0" {
		t.Fatal("missing initial status")
	}
	for i := 1; i <= 1000; i++ {
		version.Store(int64(i))
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	for read() != "1000" {
	}
	stream.Close()
	select {
	case <-done:
	case <-ctx.Done():
		t.Error("subscription not canceled")
	}
}

func TestReadLogs(t *testing.T) {
	for _, tc := range []struct {
		lines  uint32
		want   int
		follow bool
	}{{0, 200, true}, {^uint32(0), 10000, false}} {
		ctx := timeout(t)
		next := make(chan ipc.LogEntry, 1)
		done := make(chan struct{})
		b := &ipctest.Backend{LogsFunc: func(n int, follow bool) ([]ipc.LogEntry, <-chan ipc.LogEntry, func()) {
			if n != tc.want || follow != tc.follow {
				t.Errorf("Logs(%d,%v)", n, follow)
			}
			return []ipc.LogEntry{{Message: "past"}}, next, func() { close(done) }
		}}
		c := ipc.NewClient(ipctest.Serve(t, b, slog.Default()))
		stream, err := c.ReadLogs(ctx, &pb.ReadLogsRequest{Lines: tc.lines, Follow: tc.follow})
		if err != nil {
			t.Fatal(err)
		}
		msg, err := stream.Receive()
		if err != nil || len(msg.Entries) != 1 || msg.Entries[0].Message != "past" {
			t.Fatal("bad history")
		}
		if tc.follow {
			now := time.Unix(100, 0)
			next <- ipc.LogEntry{Time: now, Level: slog.LevelWarn, Message: "new", Attrs: map[string]string{"network": "home"}}
			msg, err = stream.Receive()
			if err != nil || len(msg.Entries) != 1 || msg.Entries[0].Message != "new" ||
				msg.Entries[0].Level != "WARN" || !msg.Entries[0].Time.AsTime().Equal(now) || msg.Entries[0].Attrs["network"] != "home" {
				t.Fatal("bad follow")
			}
		} else if _, err = stream.Receive(); !errors.Is(err, io.EOF) {
			t.Error("missing EOF")
		}
		stream.Close()
		select {
		case <-done:
		case <-ctx.Done():
			t.Error("logs not canceled")
		}
	}
}
