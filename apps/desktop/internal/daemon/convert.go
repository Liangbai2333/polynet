package daemon

import (
	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/problem"
)

func status(m *pb.Status) model.Status {
	d := m.GetDaemon()
	s := model.Status{
		StartedAt: d.GetStartedAt().AsTime(),
		Problems:  toProblems(m.GetForwarding().GetProblems()), Offline: m.GetOffline(),
	}
	for _, m := range m.GetNetworks() {
		n, ok := network(m)
		if !ok {
			continue
		}
		if s.Offline && n.State == model.Connected { // a tailnet goes on saying that it is
			n.State = model.Connecting
		}
		s.Networks = append(s.Networks, n)
	}
	return s
}

// network is not ok for a kind of network that this version of the app does not
// know.
func network(m *pb.NetworkStatus) (n model.Network, ok bool) {
	switch m.GetKind() {
	case pb.NetworkKind_NETWORK_KIND_TAILSCALE:
		n.Kind = model.Tailscale
	case pb.NetworkKind_NETWORK_KIND_EASYTIER:
		n.Kind = model.EasyTier
	default:
		return n, false
	}
	n.Name, n.State, n.Paused, n.Inbound = m.GetName(), states[m.GetState()], m.GetPaused(), m.GetInbound()
	n.LoginURL, n.Problems = m.GetLoginUrl(), toProblems(m.GetProblems())
	n.HostName, n.Addresses = m.GetSelf().GetName(), m.GetSelf().GetAddrs()
	for _, p := range m.GetPeers() {
		n.Devices = append(n.Devices, device(p))
	}
	for _, r := range m.GetMappings() {
		n.Mappings = append(n.Mappings, model.Mapping{Remote: r.GetRemote(), Local: r.GetLocal(), TakenByLAN: r.GetLan(), TakenBy: r.GetNetworks()})
	}
	if d := m.GetMagicDns(); d != nil {
		n.MagicDNS = &model.MagicDNS{Enabled: d.GetEnabled(), Suffix: d.GetSuffix()}
	}
	return n, true
}

// states has no entry for what this version does not know: Stopped.
var states = map[pb.NetworkState]model.NetworkState{
	pb.NetworkState_NETWORK_STATE_STARTING:    model.Starting,
	pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN: model.NeedsLogin,
	pb.NetworkState_NETWORK_STATE_CONNECTING:  model.Connecting,
	pb.NetworkState_NETWORK_STATE_CONNECTED:   model.Connected,
	pb.NetworkState_NETWORK_STATE_FAILED:      model.Failed,
}

func device(m *pb.Peer) model.Device {
	d := model.Device{
		ID: m.GetId(), Name: m.GetName(), Addresses: m.GetAddrs(), LocalAddresses: m.GetLocalAddrs(), Routes: m.GetRoutes(),
		Online: m.GetOnline(), ShortName: m.GetShortName(), System: m.GetOs(), Endpoint: m.GetEndpoint(),
	}
	switch m.GetPath() {
	case pb.PeerPath_PEER_PATH_DIRECT:
		d.Path = model.Direct
	case pb.PeerPath_PEER_PATH_RELAYED:
		d.Path = model.Relayed
		switch r := m.GetRelay(); r.GetKind() {
		case pb.RelayKind_RELAY_KIND_SERVER:
			d.Relay = model.Relay{Kind: model.RelayServer, Code: r.GetCode(), Name: r.GetName()}
		case pb.RelayKind_RELAY_KIND_PEER:
			d.Relay = model.Relay{Kind: model.RelayDevice, Name: r.GetName()}
		}
	}
	return d
}

func traffic(m *pb.WatchTrafficResponse) model.Traffic {
	t := model.Traffic{Elapsed: m.GetElapsed().AsDuration(), Networks: map[string]model.NetworkTraffic{}}
	for _, n := range m.GetNetworks() {
		out := model.NetworkTraffic{Total: toBytes(n.GetTotal()), Devices: map[string]model.Bytes{}}
		for _, p := range n.GetPeers() {
			out.Devices[p.GetId()] = toBytes(p.GetTotal())
		}
		for _, b := range n.GetMinutes() {
			out.Minutes = append(out.Minutes, toBytes(b))
		}
		t.Networks[n.GetName()] = out
	}
	return t
}

func toBytes(m *pb.Bytes) model.Bytes {
	return model.Bytes{Sent: m.GetSent(), Received: m.GetReceived()}
}

func toProblem(m *pb.Problem) model.Problem {
	return model.Problem{Code: problem.Code(m.GetCode()), Params: m.GetParams()}
}

func toProblems(ms []*pb.Problem) (out []model.Problem) {
	for _, m := range ms {
		out = append(out, toProblem(m))
	}
	return out
}

func settings(m *pb.NetworkConfig) (s model.Settings, ok bool) {
	// Unset means yes.
	accepts := func(v *bool) bool { return v == nil || *v }
	if t := m.GetTailscale(); t != nil {
		return model.Settings{Tailscale: &model.TailscaleSettings{ControlURL: t.GetControlUrl(), HostName: t.GetHostname(), AcceptRoutes: accepts(t.AcceptRoutes)}}, true
	}
	if e := m.GetEasytier(); e != nil {
		return model.Settings{EasyTier: &model.EasyTierSettings{
			NetworkName: e.GetNetworkName(), Nodes: e.GetPeers(), Address: e.GetIpv4(), HostName: e.GetHostname(),
			AcceptRoutes: accepts(e.AcceptRoutes), PublicRoutes: e.GetPublicRoutes(),
		}}, true
	}
	return s, false
}

// refusal is what stands in the configuration for accept: nothing if it is yes.
func refusal(accept bool) *bool {
	if accept {
		return nil
	}
	return new(false)
}

func tailscaleMessage(s *model.TailscaleSettings) *pb.TailscaleConfig {
	return &pb.TailscaleConfig{ControlUrl: s.ControlURL, Hostname: s.HostName, AcceptRoutes: refusal(s.AcceptRoutes)}
}

func easyTierMessage(s *model.EasyTierSettings) *pb.EasyTierConfig {
	return &pb.EasyTierConfig{
		NetworkName: s.NetworkName, NetworkSecret: s.Secret, Peers: s.Nodes, Ipv4: s.Address, Hostname: s.HostName,
		AcceptRoutes: refusal(s.AcceptRoutes), PublicRoutes: s.PublicRoutes,
	}
}
