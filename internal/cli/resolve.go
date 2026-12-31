package cli

import (
	"cmp"
	"fmt"
	"io"
	"net/netip"
	"text/tabwriter"

	"github.com/spf13/cobra"

	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
)

func (o *options) resolveCommand() *cobra.Command {
	return &cobra.Command{Use: "resolve QUERY", Args: cobra.ExactArgs(1),
		Short: "Show which network a name or address belongs to and the address to use for it on this device",
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := o.client()
			if err != nil {
				return err
			}
			res, err := c.Resolve(cmd.Context(), &pb.ResolveRequest{Query: args[0]})
			if err != nil {
				return err
			}
			if o.json {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			return printDestinations(cmd.OutOrStdout(), args[0], res.Destinations)
		},
	}
}

// printDestinations shows where query leads, in the daemon's order.
func printDestinations(out io.Writer, query string, destinations []*pb.Destination) error {
	if len(destinations) == 0 {
		_, err := fmt.Fprintf(out, "No network has %q.\n", query)
		return err
	}
	// An address leads nowhere itself if no destination is used by that
	// address on this device.
	addr, err := netip.ParseAddr(query)
	elsewhere := err == nil
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "NETWORK\tPEER\tADDRESS\tLOCAL ADDRESS")
	for _, d := range destinations {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", printable(d.Network), cmp.Or(printable(d.Peer), "-"),
			printable(d.Address), cmp.Or(printable(d.LocalAddress), "unreachable"))
		if local, err := netip.ParseAddr(d.LocalAddress); err == nil && local == addr.Unmap() {
			elsewhere = false
		}
	}
	if err := w.Flush(); err != nil || !elsewhere {
		return err
	}
	_, err = fmt.Fprintf(out, "\nOn this device, %s itself does not lead to any of these networks.\n", query)
	return err
}
