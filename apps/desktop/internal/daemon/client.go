// Package daemon talks to the daemon on this computer and puts what it says
// into the words of package model.
package daemon

import (
	"context"
	"errors"
	"io"
	"iter"
	"time"

	"connectrpc.com/connect/v2"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
)

// Client is a model.Daemon. It connects when that is first needed, and again
// whenever the connection broke.
type Client struct{ service rpc.PolynetServiceClient }

// New connects to the local API at path (config.Paths.Socket).
func New(path string) *Client { return &Client{ipc.NewClient(path)} }

func (c *Client) WatchStatus(ctx context.Context) iter.Seq2[model.Status, error] {
	return watch(ctx, func(ctx context.Context) (receiver[pb.WatchStatusResponse], error) {
		return c.service.WatchStatus(ctx, &pb.WatchStatusRequest{})
	}, func(m *pb.WatchStatusResponse) model.Status { return status(m.GetStatus()) })
}

func (c *Client) WatchTraffic(ctx context.Context) iter.Seq2[model.Traffic, error] {
	return watch(ctx, func(ctx context.Context) (receiver[pb.WatchTrafficResponse], error) {
		return c.service.WatchTraffic(ctx, &pb.WatchTrafficRequest{})
	}, traffic)
}

type receiver[M any] interface{ Receive() (*M, error) }

// watch gives the messages of a call that the daemon ends only by failing or
// stopping.
func watch[M, T any](ctx context.Context, open func(context.Context) (receiver[M], error), convert func(*M) T) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var none T
		ctx, cancel := context.WithCancel(ctx) // which also ends the call
		defer cancel()
		stream, err := open(ctx)
		if err != nil {
			yield(none, daemonError(err))
			return
		}
		for {
			m, err := stream.Receive()
			if err != nil {
				yield(none, daemonError(err))
				return
			}
			if !yield(convert(m), nil) {
				return
			}
		}
	}
}

func (c *Client) Ping(ctx context.Context, device model.DeviceKey) (time.Duration, bool, error) {
	r, err := c.service.PingPeer(ctx, &pb.PingPeerRequest{Network: device.Network, PeerId: device.Device})
	if err != nil {
		return 0, false, daemonError(err)
	}
	return r.GetLatency().AsDuration(), r.Latency != nil, nil
}

func (c *Client) Resolve(ctx context.Context, query string) ([]model.Destination, error) {
	r, err := c.service.Resolve(ctx, &pb.ResolveRequest{Query: query})
	if err != nil {
		return nil, daemonError(err)
	}
	var out []model.Destination
	for _, d := range r.GetDestinations() {
		out = append(out, model.Destination{Network: d.GetNetwork(), Device: d.GetPeer(), Address: d.GetAddress(), LocalAddress: d.GetLocalAddress()})
	}
	return out, nil
}

func (c *Client) Add(ctx context.Context, network string, s model.Settings) error {
	n := &pb.NetworkConfig{Name: network}
	if s.Tailscale != nil {
		n.Kind = &pb.NetworkConfig_Tailscale{Tailscale: tailscaleMessage(s.Tailscale)}
	} else {
		n.Kind = &pb.NetworkConfig_Easytier{Easytier: easyTierMessage(s.EasyTier)}
	}
	_, err := c.service.AddNetwork(ctx, &pb.AddNetworkRequest{Network: n})
	return daemonError(err)
}

func (c *Client) Remove(ctx context.Context, network string) error {
	_, err := c.service.RemoveNetwork(ctx, &pb.RemoveNetworkRequest{Name: network})
	return daemonError(err)
}

func (c *Client) Settings(ctx context.Context, network string) (model.Settings, string, error) {
	r, err := c.service.GetNetworkConfig(ctx, &pb.GetNetworkConfigRequest{Name: network})
	if err != nil {
		return model.Settings{}, "", daemonError(err)
	}
	s, ok := settings(r.GetNetwork())
	if !ok {
		return model.Settings{}, "", &model.DaemonError{Text: "the daemon sent settings of an unknown kind"}
	}
	return s, r.GetDefaultHostname(), nil
}

func (c *Client) Update(ctx context.Context, network string, s model.Settings) error {
	r := &pb.UpdateNetworkRequest{Name: network}
	if s.Tailscale != nil {
		r.Kind = &pb.UpdateNetworkRequest_Tailscale{Tailscale: tailscaleMessage(s.Tailscale)}
	} else {
		r.Kind = &pb.UpdateNetworkRequest_Easytier{Easytier: easyTierMessage(s.EasyTier)}
	}
	_, err := c.service.UpdateNetwork(ctx, r)
	return daemonError(err)
}

func (c *Client) Login(ctx context.Context, network string) error {
	_, err := c.service.Login(ctx, &pb.LoginRequest{Name: network})
	return daemonError(err)
}

func (c *Client) Logout(ctx context.Context, network string) error {
	_, err := c.service.Logout(ctx, &pb.LogoutRequest{Name: network})
	return daemonError(err)
}

func (c *Client) SetPaused(ctx context.Context, network string, paused bool) error {
	_, err := c.service.SetPaused(ctx, &pb.SetPausedRequest{Name: network, Paused: paused})
	return daemonError(err)
}

func (c *Client) SetInbound(ctx context.Context, network string, allowed bool) error {
	_, err := c.service.SetInbound(ctx, &pb.SetInboundRequest{Name: network, Inbound: allowed})
	return daemonError(err)
}

// daemonError is nil for no error.
func daemonError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, io.EOF) { // the daemon has ended a call that has no end
		return &model.DaemonError{Kind: model.Unreachable, Text: err.Error()}
	}
	e := &model.DaemonError{Text: err.Error()}
	for _, p := range ipc.Problems(err) {
		e.Problems = append(e.Problems, toProblem(p))
	}
	switch code := connect.CodeOf(err); {
	case code == connect.CodePermissionDenied:
		e.Kind = model.NotAllowed
	case code == connect.CodeUnimplemented:
		e.Kind = model.Outdated
	case ipc.ConfigProblems(err) != nil:
		e.Kind = model.Misconfigured
	case len(e.Problems) > 0: // also of a daemon that says that something is unavailable
		e.Kind = model.Refused
	case code == connect.CodeUnavailable:
		e.Kind = model.Unreachable
	}
	return e
}
