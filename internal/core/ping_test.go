package core

import (
	"context"
	"testing"
	"time"

	"github.com/liangbai2333/polynet/internal/problem"
)

func TestPingPeer(t *testing.T) {
	h := newHarness(t)
	h.start(file(ts("home"), paused(ts("corp"))))
	h.net("home").OnPing(func(ctx context.Context, peerID string) (time.Duration, bool) {
		if d, ok := ctx.Deadline(); !ok || time.Until(d) > pingTimeout {
			t.Error("the ping has no limit")
		}
		return 7 * time.Millisecond, peerID == "p1"
	})
	for _, tt := range []struct {
		network, peer string
		want          time.Duration
		ok            bool
	}{
		{"home", "p1", 7 * time.Millisecond, true},
		{"home", "p2", 7 * time.Millisecond, false},
		{"corp", "p1", 0, false}, // paused
	} {
		if d, ok, err := h.c.PingPeer(t.Context(), tt.network, tt.peer); err != nil || d != tt.want || ok != tt.ok {
			t.Errorf("PingPeer(%s, %s) = %v, %t, %v; want %v, %t", tt.network, tt.peer, d, ok, err, tt.want, tt.ok)
		}
	}
	_, _, err := h.c.PingPeer(t.Context(), "lab", "p1")
	if p := problemOf(t, err); p.Code != problem.NetworkNotFound || p.Params[problem.ParamNetwork] != "lab" {
		t.Errorf("unknown network: %v", p)
	}
}
