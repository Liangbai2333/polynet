package tailscale

import (
	"context"
	"errors"
	"fmt"

	"tailscale.com/ipn"
)

// acceptRoutes makes sure that the backend's RouteAll pref, given the prefs
// as just read, is what Config.AcceptRoutes says. With RouteAll on, tsnet
// sends packets for a subnet to the peer that advertises it, and takes
// packets from the subnet that come through that peer.
//
// tsnet starts with RouteAll at its default, which depends on the platform,
// and logging out brings that back.
func (n *Network) acceptRoutes(ctx context.Context, prefs *ipn.Prefs) error {
	want := n.cfg.AcceptRoutes
	if prefs.RouteAll == want {
		return nil
	}
	got, err := n.editPrefs(ctx, &ipn.MaskedPrefs{
		Prefs:       ipn.Prefs{RouteAll: want},
		RouteAllSet: true,
	})
	if err != nil {
		return fmt.Errorf("setting RouteAll to %v: %w", want, err)
	}
	if got.RouteAll != want {
		return errors.New("the backend did not change RouteAll")
	}
	return nil
}
