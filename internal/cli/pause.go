package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
)

func (o *options) pauseCommand() *cobra.Command {
	return &cobra.Command{Use: "pause NAME", Short: "Disconnect from a network until you resume it", Args: cobra.ExactArgs(1),
		Long: "Disconnect from a network until you run 'polynet resume'. It stays paused after a restart. Its settings " +
			"stay too, and a tailnet needs no new login afterwards. Until then, other networks can use its addresses.",
		ValidArgsFunction: o.completeNetworks,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			text := fmt.Sprintf("Paused %s. Its devices cannot be reached until you run 'polynet resume %s'.", name, name)
			return o.setPaused(cmd, name, true, func(before *pb.NetworkStatus) string {
				if before.GetKind() == pb.NetworkKind_NETWORK_KIND_TAILSCALE &&
					before.State != pb.NetworkState_NETWORK_STATE_NEEDS_LOGIN {
					return text + " You stay logged in."
				}
				return text
			})
		},
	}
}

func (o *options) resumeCommand() *cobra.Command {
	return &cobra.Command{Use: "resume NAME", Short: "Connect to a paused network again", Args: cobra.ExactArgs(1),
		ValidArgsFunction: o.completeNetworks,
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.setPaused(cmd, args[0], false, func(*pb.NetworkStatus) string {
				return fmt.Sprintf("Resumed %s. Run 'polynet status' to see whether it is connected.", args[0])
			})
		},
	}
}

// setPaused pauses the network called name or resumes it, and prints what text
// returns for the network as it was before.
func (o *options) setPaused(cmd *cobra.Command, name string, paused bool, text func(before *pb.NetworkStatus) string) error {
	c, err := o.client()
	if err != nil {
		return err
	}
	before := o.before(cmd.Context(), c, name)
	res, err := c.SetPaused(cmd.Context(), &pb.SetPausedRequest{Name: name, Paused: paused})
	return o.result(cmd, res, err, text(before))
}

// before returns the network called name for a command that is about to change
// it, to say afterwards what that did. It is nil with --json, which has no use
// for it, and if it cannot be read: then the words are only less exact.
func (o *options) before(ctx context.Context, c rpc.PolynetServiceClient, name string) *pb.NetworkStatus {
	if o.json {
		return nil
	}
	res, _ := c.GetStatus(ctx, &pb.GetStatusRequest{})
	return findNetwork(res.GetStatus(), name)
}

// pausedTailnet reports whether n is a tailnet that nothing can log out of now.
func pausedTailnet(n *pb.NetworkStatus) bool {
	return n.GetPaused() && n.GetKind() == pb.NetworkKind_NETWORK_KIND_TAILSCALE
}
