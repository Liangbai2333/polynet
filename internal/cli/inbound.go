package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/problem"
)

func (o *options) inboundCommand() *cobra.Command {
	return &cobra.Command{Use: "inbound NAME [on|off]", Args: cobra.RangeArgs(1, 2),
		Short: "Show or change whether a network's devices can connect to this one",
		Long: "Show or change whether a network's devices can connect to this one. They cannot unless you " +
			"turn it on. A change takes effect at once, and connections that are open stay open.",
		ValidArgsFunction: func(cmd *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
			if len(args) == 1 {
				return []string{"on", "off"}, cobra.ShellCompDirectiveNoFileComp
			}
			return o.completeNetworks(cmd, args, prefix)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				return o.showInbound(cmd, args[0])
			}
			if args[1] != "on" && args[1] != "off" {
				return fmt.Errorf("specify on or off, not %q", args[1])
			}
			return o.setInbound(cmd, args[0], args[1] == "on")
		},
	}
}

func (o *options) showInbound(cmd *cobra.Command, name string) error {
	c, err := o.client()
	if err != nil {
		return err
	}
	res, err := c.GetStatus(cmd.Context(), &pb.GetStatusRequest{})
	if err != nil {
		return err
	}
	n := findNetwork(res.Status, name)
	if n == nil {
		return problem.New(problem.NetworkNotFound, map[string]string{problem.ParamNetwork: name})
	}
	only := &pb.GetStatusResponse{Status: &pb.Status{Networks: []*pb.NetworkStatus{n}}}
	return o.result(cmd, only, nil, fmt.Sprintf("Inbound connections from %s are %s.", name, inboundText(n)))
}

func (o *options) setInbound(cmd *cobra.Command, name string, on bool) error {
	c, err := o.client()
	if err != nil {
		return err
	}
	res, err := c.SetInbound(cmd.Context(), &pb.SetInboundRequest{Name: name, Inbound: on})
	if err != nil || o.json {
		return o.result(cmd, res, err, "")
	}
	if !on {
		return o.result(cmd, res, nil, fmt.Sprintf(
			"Devices in %s can no longer connect to this device. Connections that are open already stay open.", name))
	}
	// It has worked. If this fails, only the words are less exact.
	status, _ := c.GetStatus(cmd.Context(), &pb.GetStatusRequest{})
	return o.result(cmd, res, nil, openedText(status.GetStatus(), name))
}

// openedText says who can connect to this device now that the network name lets
// connections in, and what s has that still keeps them out.
func openedText(s *pb.Status, name string) string {
	var text string
	n := findNetwork(s, name)
	switch n.GetKind() {
	case pb.NetworkKind_NETWORK_KIND_TAILSCALE:
		text = fmt.Sprintf("Devices in %s can now connect to this device, as far as the tailnet's access rules allow.", name)
	case pb.NetworkKind_NETWORK_KIND_EASYTIER:
		text = fmt.Sprintf("Every device in %s can now connect to this device. EasyTier has no access rules: anyone who knows the network's password can join.", name)
	default:
		text = fmt.Sprintf("Devices in %s can now connect to this device.", name)
	}
	if n != nil && n.State != pb.NetworkState_NETWORK_STATE_CONNECTED {
		text += fmt.Sprintf("\nThis device is not connected to %s now: the network's state is %s.", name, stateText(n))
	}
	if f := s.GetForwarding(); f != nil && !f.Enabled {
		text += "\n" + forwardingText(f)
	}
	return text
}

// inboundText says whether n lets connections in, in one word.
func inboundText(n *pb.NetworkStatus) string {
	if n.GetInbound() {
		return "on"
	}
	return "off"
}
