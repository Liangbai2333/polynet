package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
)

func (o *options) netCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "net", Short: "Manage networks"}
	remove := &cobra.Command{Use: "remove NAME", Short: "Remove a network", Args: cobra.ExactArgs(1),
		ValidArgsFunction: o.completeNetworks,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := o.client()
			if err != nil {
				return err
			}
			before := o.before(cmd.Context(), c, args[0])
			res, err := c.RemoveNetwork(cmd.Context(), &pb.RemoveNetworkRequest{Name: args[0]})
			text := fmt.Sprintf("Removed %s.", args[0])
			if pausedTailnet(before) {
				text += " It was paused, so Polynet could not log out of it. This device may still be in the tailnet's list of devices: " +
					"remove it there yourself, in the admin console."
			}
			return o.result(cmd, res, err, text)
		},
	}
	cmd.AddCommand(o.addCommand(), remove, o.statusCommand(true))
	return cmd
}

func (o *options) addCommand() *cobra.Command {
	var kind, hostname, controlURL, networkName, ipv4 string
	var peers, publicRoutes []string
	var secretStdin, acceptRoutes bool
	cmd := &cobra.Command{Use: "add NAME --type tailscale|easytier", Short: "Add a network", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			n := &pb.NetworkConfig{Name: args[0]}
			// Unset means yes, and keeps it out of the configuration file.
			var accept *bool
			if cmd.Flags().Changed("accept-routes") {
				accept = &acceptRoutes
			}
			switch kind {
			case "tailscale":
				for _, flag := range []string{"network-name", "ipv4", "peer", "secret-stdin", "public-route"} {
					if cmd.Flags().Changed(flag) {
						return fmt.Errorf("--%s is only for EasyTier networks", flag)
					}
				}
				n.Kind = &pb.NetworkConfig_Tailscale{Tailscale: &pb.TailscaleConfig{
					ControlUrl: controlURL, Hostname: hostname, AcceptRoutes: accept,
				}}
			case "easytier":
				if cmd.Flags().Changed("control-url") {
					return errors.New("--control-url is only for Tailscale networks")
				}
				if !secretStdin {
					return errors.New("use --secret-stdin to read the EasyTier password")
				}
				secret, err := readSecret(cmd, "EasyTier password")
				if err != nil {
					return err
				}
				n.Kind = &pb.NetworkConfig_Easytier{Easytier: &pb.EasyTierConfig{
					NetworkName: networkName, NetworkSecret: secret, Peers: peers, Ipv4: ipv4, Hostname: hostname,
					AcceptRoutes: accept, PublicRoutes: publicRoutes,
				}}
			default:
				return errors.New("specify --type tailscale or --type easytier")
			}
			c, err := o.client()
			if err != nil {
				return err
			}
			res, err := c.AddNetwork(cmd.Context(), &pb.AddNetworkRequest{Network: n})
			return o.result(cmd, res, err, fmt.Sprintf("Added %s.", n.Name))
		},
	}
	f := cmd.Flags()
	f.StringVar(&kind, "type", "", "Network type (tailscale or easytier)")
	f.StringVar(&hostname, "hostname", "", "This device's name on the network")
	f.StringVar(&controlURL, "control-url", "", "Tailscale control server URL")
	f.BoolVar(&acceptRoutes, "accept-routes", true, "Reach the subnets that peers advertise")
	f.StringArrayVar(&publicRoutes, "public-route", nil, "Range not used by default that EasyTier peers may advertise or have (repeatable)")
	f.StringVar(&networkName, "network-name", "", "EasyTier network name")
	f.StringArrayVar(&peers, "peer", nil, "EasyTier peer URL (repeatable)")
	f.StringVar(&ipv4, "ipv4", "", "EasyTier IPv4 address with prefix length")
	f.BoolVar(&secretStdin, "secret-stdin", false, "Read the EasyTier password from stdin")
	return cmd
}
