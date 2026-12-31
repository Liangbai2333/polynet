package ipc

import (
	"fmt"
	"maps"
	"slices"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/liangbai2333/polynet/internal/config"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/network"
	"github.com/liangbai2333/polynet/internal/problem"
)

func networkConfig(n *pb.NetworkConfig) config.Network {
	return config.Network{
		Name: n.GetName(), Inbound: n.GetInbound(), Paused: n.GetPaused(),
		Tailscale: tailscaleConfig(n.GetTailscale()), EasyTier: easyTierConfig(n.GetEasytier()),
	}
}

func tailscaleConfig(t *pb.TailscaleConfig) *config.Tailscale {
	if t == nil {
		return nil
	}
	return &config.Tailscale{ControlURL: t.ControlUrl, Hostname: t.Hostname, AcceptRoutes: t.AcceptRoutes}
}

func easyTierConfig(e *pb.EasyTierConfig) *config.EasyTier {
	if e == nil {
		return nil
	}
	return &config.EasyTier{
		NetworkName: e.NetworkName, NetworkSecret: e.NetworkSecret,
		Peers: e.Peers, IPv4: e.Ipv4, Hostname: e.Hostname,
		AcceptRoutes: e.AcceptRoutes, PublicRoutes: e.PublicRoutes,
	}
}

// protoNetworkConfig leaves out the secret, whether or not n has it.
func protoNetworkConfig(n config.Network) *pb.NetworkConfig {
	out := &pb.NetworkConfig{Name: n.Name, Inbound: n.Inbound, Paused: n.Paused}
	if t := n.Tailscale; t != nil {
		out.Kind = &pb.NetworkConfig_Tailscale{Tailscale: &pb.TailscaleConfig{
			ControlUrl: t.ControlURL, Hostname: t.Hostname, AcceptRoutes: t.AcceptRoutes,
		}}
	}
	if e := n.EasyTier; e != nil {
		out.Kind = &pb.NetworkConfig_Easytier{Easytier: &pb.EasyTierConfig{
			NetworkName: e.NetworkName, Peers: e.Peers, Ipv4: e.IPv4, Hostname: e.Hostname,
			AcceptRoutes: e.AcceptRoutes, PublicRoutes: e.PublicRoutes,
		}}
	}
	return out
}

var kinds = map[network.Kind]pb.NetworkKind{
	network.KindTailscale: pb.NetworkKind_NETWORK_KIND_TAILSCALE,
	network.KindEasyTier:  pb.NetworkKind_NETWORK_KIND_EASYTIER,
}

var states = map[network.State]pb.NetworkState{
	network.Stopped:    pb.NetworkState_NETWORK_STATE_STOPPED,
	network.Starting:   pb.NetworkState_NETWORK_STATE_STARTING,
	network.NeedsLogin: pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN,
	network.Connecting: pb.NetworkState_NETWORK_STATE_CONNECTING,
	network.Connected:  pb.NetworkState_NETWORK_STATE_CONNECTED,
	network.Failed:     pb.NetworkState_NETWORK_STATE_FAILED,
}

var paths = map[network.Path]pb.PeerPath{
	network.PathDirect:  pb.PeerPath_PEER_PATH_DIRECT,
	network.PathRelayed: pb.PeerPath_PEER_PATH_RELAYED,
}

var relays = map[network.RelayKind]pb.RelayKind{
	network.RelayServer: pb.RelayKind_RELAY_KIND_SERVER,
	network.RelayPeer:   pb.RelayKind_RELAY_KIND_PEER,
}

func addresses[T fmt.Stringer](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = v.String()
	}
	return out
}

// optional is a's string, or "" for the zero Addr or Prefix, whose string is
// "invalid IP" or "invalid Prefix".
func optional(a interface {
	IsValid() bool
	String() string
}) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

func protoDestinations(ds []Destination) []*pb.Destination {
	out := make([]*pb.Destination, len(ds))
	for i, d := range ds {
		out[i] = &pb.Destination{
			Network: d.Network, Peer: d.Peer,
			Address: optional(d.Address), LocalAddress: optional(d.Local),
		}
	}
	return out
}

func protoProblem(p problem.Problem) *pb.Problem {
	return &pb.Problem{Code: string(p.Code), Params: p.Params}
}

func protoForwarding(f Forwarding) *pb.Forwarding {
	out := &pb.Forwarding{
		Enabled: f.Enabled, Interface: f.Interface, Address: optional(f.Address),
		Dropped: f.Dropped, DnsDomains: f.DNSDomains,
	}
	if f.DNSServer.IsValid() {
		out.DnsServer = f.DNSServer.String()
	}
	for _, p := range f.Problems {
		out.Problems = append(out.Problems, protoProblem(p))
	}
	return out
}

func protoStatus(s Status) *pb.Status {
	out := &pb.Status{
		Daemon:     &pb.Daemon{Version: s.Version, StartedAt: timestamppb.New(s.StartedAt)},
		Forwarding: protoForwarding(s.Forwarding),
		Offline:    s.Offline,
	}
	if f := s.FailedUpdate; f != nil {
		out.Daemon.FailedUpdate = &pb.FailedUpdate{Version: f.Version, Detail: f.Detail}
		for _, p := range f.Problems {
			out.Daemon.FailedUpdate.Problems = append(out.Daemon.FailedUpdate.Problems, protoProblem(p))
		}
	}
	for _, n := range s.Networks {
		status := &pb.NetworkStatus{
			Name: n.Name, Kind: kinds[n.Kind], State: states[n.State], LoginUrl: n.LoginURL,
			Self:    &pb.Self{Name: n.Self.Name, Addrs: addresses(n.Self.Addrs), ShortName: n.ShortNames[n.Self.Name]},
			Inbound: n.Inbound, Paused: n.Paused,
		}
		if p := n.Packets; p != nil {
			status.Packets = &pb.Packets{Sent: p.Sent, Received: p.Received, Dropped: p.Dropped}
		}
		if m := n.MagicDNS; m != nil {
			status.MagicDns = &pb.MagicDNS{Enabled: m.Enabled, Suffix: m.Suffix}
		}
		for _, p := range n.Problems {
			status.Problems = append(status.Problems, protoProblem(p))
		}
		for _, p := range n.Peers {
			peer := &pb.Peer{
				Id: p.ID, Name: p.Name, Addrs: addresses(p.Addrs), Routes: addresses(p.Routes),
				Online: p.Online, Path: paths[p.Path], LocalAddrs: addresses(n.LocalAddrs[p.ID]),
				RefusedRoutes: addresses(p.RefusedRoutes),
				Os:            p.OS, Endpoint: p.Endpoint, ShortName: n.ShortNames[p.Name],
			}
			if kind := relays[p.Relay.Kind]; kind != pb.RelayKind_RELAY_KIND_UNSPECIFIED {
				peer.Relay = &pb.Relay{Kind: kind, Code: p.Relay.Code, Name: p.Relay.Name}
			}
			status.Peers = append(status.Peers, peer)
		}
		for _, m := range n.Mappings {
			status.Mappings = append(status.Mappings, &pb.Mapping{
				Remote: m.Remote.String(), Local: optional(m.Local), Lan: m.LAN, Networks: m.Networks,
			})
		}
		out.Networks = append(out.Networks, status)
	}
	return out
}

func protoBytes(b Bytes) *pb.Bytes {
	return &pb.Bytes{Sent: b.Sent, Received: b.Received}
}

func protoTraffic(t Traffic) *pb.WatchTrafficResponse {
	out := &pb.WatchTrafficResponse{Elapsed: durationpb.New(t.Elapsed), Minute: timestamppb.New(t.Minute)}
	for _, n := range t.Networks {
		network := &pb.NetworkTraffic{Name: n.Name, Total: protoBytes(n.Total)}
		for _, id := range slices.Sorted(maps.Keys(n.Peers)) {
			network.Peers = append(network.Peers, &pb.PeerTraffic{Id: id, Total: protoBytes(n.Peers[id])})
		}
		for _, m := range n.Minutes {
			network.Minutes = append(network.Minutes, protoBytes(m))
		}
		out.Networks = append(out.Networks, network)
	}
	return out
}

func protoEntry(e LogEntry) *pb.LogEntry {
	return &pb.LogEntry{
		Time: timestamppb.New(e.Time), Level: e.Level.String(),
		Message: e.Message, Attrs: e.Attrs,
	}
}
