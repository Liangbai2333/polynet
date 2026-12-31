package core

import (
	"context"
	"time"

	"github.com/liangbai2333/polynet/internal/problem"
)

// pingTimeout is how long PingPeer waits for an answer. The GUI asks every
// second while it shows a peer.
const pingTimeout = 3 * time.Second

// PingPeer measures the latency to a peer of the named network; see
// ipc.Backend.
func (c *Core) PingPeer(ctx context.Context, name, peerID string) (latency time.Duration, ok bool, err error) {
	e := c.find(name)
	if e == nil {
		return 0, false, problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
	}
	if e.net == nil { // paused, or it could not be created
		return 0, false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	latency, ok = e.net.Ping(ctx, peerID)
	return latency, ok, nil
}
