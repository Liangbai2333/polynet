package ipc

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connectproto"
	"google.golang.org/protobuf/types/known/durationpb"

	"github.com/liangbai2333/polynet/internal/config"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/problem"
)

var codes = map[problem.Code]connect.Code{
	problem.PermissionDenied:   connect.CodePermissionDenied,
	problem.NetworkNotFound:    connect.CodeNotFound,
	problem.NetworkExists:      connect.CodeAlreadyExists,
	problem.LoginNotSupported:  connect.CodeFailedPrecondition,
	problem.NetworkPaused:      connect.CodeFailedPrecondition,
	problem.InvalidConfig:      connect.CodeInvalidArgument,
	problem.NetworkStartFailed: connect.CodeInternal,
	problem.NeedsApproval:      connect.CodeFailedPrecondition,
	problem.FakeipRangeFull:    connect.CodeFailedPrecondition,
	problem.DNSConflict:        connect.CodeFailedPrecondition,
	problem.DNSUpdateFailed:    connect.CodeInternal,
	problem.RouteConflict:      connect.CodeFailedPrecondition,
	problem.RouteUpdateFailed:  connect.CodeInternal,
	problem.FakeipRangeInUse:   connect.CodeFailedPrecondition,
	problem.RestartRequired:    connect.CodeFailedPrecondition,
	problem.UpdateUntrusted:    connect.CodeInvalidArgument,
	problem.UpdateNotNewer:     connect.CodeFailedPrecondition,
	problem.ServiceBusy:        connect.CodeUnavailable,
	problem.OtherDaemon:        connect.CodeFailedPrecondition,

	problem.NetworkNotConnected:  connect.CodeFailedPrecondition,
	problem.FirewallUpdateFailed: connect.CodeInternal,
}

// waitingForConfig is the code of every answer of a daemon that waits until its
// configuration file is valid. The problems are the same ones, invalid_config, as
// when a call has wrong settings or reloads a file that is not valid. Those have
// another code, because the daemon goes on as before.
const waitingForConfig = connect.CodeFailedPrecondition

func (s *service) rpcError(err error, sensitive bool) error {
	if err == nil {
		return nil
	}
	var pe *problem.Error
	cause := err
	if errors.As(err, &pe) {
		cause = pe.Err
	}
	if cause != nil {
		// A library may quote or otherwise transform credentials. Do not
		// format its error at all for a call carrying a secret.
		if sensitive {
			s.logger.Error("local API call failed", "errorType", fmt.Sprintf("%T", cause))
		} else {
			s.logger.Error("local API call failed", "error", cause.Error())
		}
	}
	if pe == nil || len(pe.Problems) == 0 {
		return connect.NewError(connect.CodeInternal, "The daemon could not complete the request.")
	}
	first := pe.Problems[0].Code
	code, ok := codes[first]
	if !ok {
		code = connect.CodeUnknown
	}
	return problemError(code, pe.Problems)
}

// problemError is the error with this code for problems, of which there has to be
// one.
func problemError(code connect.Code, problems []problem.Problem) error {
	result := connect.NewError(code, string(problems[0].Code))
	for _, p := range problems {
		detail, err := connectproto.NewErrorDetail(protoProblem(p))
		if err != nil {
			return connect.NewError(connect.CodeInternal, "Cannot encode problem details.")
		}
		result = result.WithDetail(detail)
	}
	return result
}

func (s *service) GetStatus(context.Context, *pb.GetStatusRequest) (*pb.GetStatusResponse, error) {
	return &pb.GetStatusResponse{Status: protoStatus(s.backend.Status())}, nil
}

func (s *service) WatchStatus(ctx context.Context, _ *pb.WatchStatusRequest, stream rpc.PolynetServiceWatchStatusServerStream) error {
	// Subscribe before taking the snapshot so there's no gap.
	changed, cancel := s.backend.SubscribeStatus()
	defer cancel()
	for {
		if err := s.authorize(ctx); err != nil {
			return err
		}
		if err := stream.Send(&pb.WatchStatusResponse{Status: protoStatus(s.backend.Status())}); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}

// trafficInterval is how often WatchTraffic sends.
const trafficInterval = time.Second

func (s *service) WatchTraffic(ctx context.Context, _ *pb.WatchTrafficRequest, stream rpc.PolynetServiceWatchTrafficServerStream) error {
	ticks := time.NewTicker(trafficInterval)
	defer ticks.Stop()
	for {
		if err := s.authorize(ctx); err != nil {
			return err
		}
		if err := stream.Send(protoTraffic(s.backend.Traffic())); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks.C:
		}
	}
}

func (s *service) PingPeer(ctx context.Context, req *pb.PingPeerRequest) (*pb.PingPeerResponse, error) {
	latency, ok, err := s.backend.PingPeer(ctx, req.Network, req.PeerId)
	res := &pb.PingPeerResponse{}
	if ok {
		res.Latency = durationpb.New(latency)
	}
	return res, s.rpcError(err, false)
}

func (s *service) GetNetworkConfig(_ context.Context, req *pb.GetNetworkConfigRequest) (*pb.GetNetworkConfigResponse, error) {
	n, hostname, err := s.backend.NetworkConfig(req.Name)
	if err != nil {
		// The configuration file has secrets.
		return nil, s.rpcError(err, true)
	}
	return &pb.GetNetworkConfigResponse{Network: protoNetworkConfig(n), DefaultHostname: hostname}, nil
}

func (s *service) UpdateNetwork(ctx context.Context, req *pb.UpdateNetworkRequest) (*pb.UpdateNetworkResponse, error) {
	err := s.backend.UpdateNetwork(ctx, config.Network{
		Name: req.Name, Tailscale: tailscaleConfig(req.GetTailscale()), EasyTier: easyTierConfig(req.GetEasytier()),
	})
	// Even without a new secret, the one that stays takes part.
	return &pb.UpdateNetworkResponse{}, s.rpcError(err, req.GetEasytier() != nil)
}

func (s *service) AddNetwork(ctx context.Context, req *pb.AddNetworkRequest) (*pb.AddNetworkResponse, error) {
	err := s.backend.AddNetwork(ctx, networkConfig(req.Network))
	return &pb.AddNetworkResponse{}, s.rpcError(err, req.Network.GetEasytier().GetNetworkSecret() != "")
}

func (s *service) RemoveNetwork(ctx context.Context, req *pb.RemoveNetworkRequest) (*pb.RemoveNetworkResponse, error) {
	return &pb.RemoveNetworkResponse{}, s.rpcError(s.backend.RemoveNetwork(ctx, req.Name), false)
}

func (s *service) Login(ctx context.Context, req *pb.LoginRequest) (*pb.LoginResponse, error) {
	return &pb.LoginResponse{}, s.rpcError(s.backend.Login(ctx, req.Name, req.AuthKey), req.AuthKey != "")
}

func (s *service) Logout(ctx context.Context, req *pb.LogoutRequest) (*pb.LogoutResponse, error) {
	return &pb.LogoutResponse{}, s.rpcError(s.backend.Logout(ctx, req.Name), false)
}

func (s *service) SetInbound(ctx context.Context, req *pb.SetInboundRequest) (*pb.SetInboundResponse, error) {
	return &pb.SetInboundResponse{}, s.rpcError(s.backend.SetInbound(ctx, req.Name, req.Inbound), false)
}

func (s *service) SetPaused(ctx context.Context, req *pb.SetPausedRequest) (*pb.SetPausedResponse, error) {
	return &pb.SetPausedResponse{}, s.rpcError(s.backend.SetPaused(ctx, req.Name, req.Paused), false)
}

func (s *service) Reload(ctx context.Context, _ *pb.ReloadRequest) (*pb.ReloadResponse, error) {
	return &pb.ReloadResponse{}, s.rpcError(s.backend.Reload(ctx), false)
}

func (s *service) Resolve(ctx context.Context, req *pb.ResolveRequest) (*pb.ResolveResponse, error) {
	ds, err := s.backend.Resolve(ctx, req.Query)
	return &pb.ResolveResponse{Destinations: protoDestinations(ds)}, s.rpcError(err, false)
}

func (s *service) ReadLogs(ctx context.Context, req *pb.ReadLogsRequest, stream rpc.PolynetServiceReadLogsServerStream) error {
	n := min(req.Lines, 10000)
	if n == 0 {
		n = 200
	}
	recent, next, cancel := s.backend.Logs(int(n), req.Follow)
	defer cancel()
	// Bound the size of each response, even for large histories.
	for batch := range slices.Chunk(recent, 100) {
		if err := s.authorize(ctx); err != nil {
			return err
		}
		msg := &pb.ReadLogsResponse{}
		for _, entry := range batch {
			msg.Entries = append(msg.Entries, protoEntry(entry))
		}
		if err := stream.Send(msg); err != nil {
			return err
		}
	}
	if !req.Follow {
		return nil
	}
	if len(recent) == 0 {
		if err := stream.SendHeaders(); err != nil {
			return err
		}
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case entry := <-next:
			if err := s.authorize(ctx); err != nil {
				return err
			}
			if err := stream.Send(&pb.ReadLogsResponse{Entries: []*pb.LogEntry{protoEntry(entry)}}); err != nil {
				return err
			}
		}
	}
}
