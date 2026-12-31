package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/liangbai2333/polynet/internal/daemon"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/logs"
	"github.com/liangbai2333/polynet/internal/service"
)

func (o *options) statusCommand(list bool) *cobra.Command {
	cmd := &cobra.Command{Use: "status", Short: "Show network status and peers", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := o.client()
			if err != nil {
				return err
			}
			res, err := c.GetStatus(cmd.Context(), &pb.GetStatusRequest{})
			if err != nil {
				return err
			}
			// Last, where a long table does not push it out of sight.
			defer o.warnVersion(cmd.ErrOrStderr(), res.Status)
			if o.json {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			return printStatus(cmd.OutOrStdout(), res.Status, list)
		},
	}
	if list {
		cmd.Use = "list"
		cmd.Short = "List configured networks"
	}
	return cmd
}

func printStatus(out io.Writer, status *pb.Status, list bool) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprint(w, "NETWORK\tTYPE\tSTATE")
	if !list {
		fmt.Fprint(w, "\tINBOUND\tDEVICE\tADDRESSES\tSENT\tRECEIVED\tDROPPED")
	}
	fmt.Fprintln(w)
	var peers bool
	for _, n := range status.GetNetworks() {
		kind := strings.ToLower(strings.TrimPrefix(n.Kind.String(), "NETWORK_KIND_"))
		fmt.Fprintf(w, "%s\t%s\t%s", printable(n.Name), kind, stateText(n))
		if !list {
			fmt.Fprintf(w, "\t%s\t%s\t%s", inboundText(n), printable(n.GetSelf().GetName()), printableList(usableAddrs(n.GetSelf().GetAddrs())))
			sent, received, dropped := "-", "-", "-"
			if t := n.Packets; t != nil {
				sent, received, dropped = fmt.Sprint(t.Sent), fmt.Sprint(t.Received), droppedText(t.Dropped)
			}
			fmt.Fprintf(w, "\t%s\t%s\t%s", sent, received, dropped)
			peers = peers || len(n.Peers) > 0
		}
		fmt.Fprintln(w)
	}
	if err := w.Flush(); err != nil || list {
		return err
	}
	fmt.Fprintf(out, "\n%s\n", forwardingText(status.GetForwarding()))
	if domains := status.GetForwarding().GetDnsDomains(); len(domains) > 0 {
		fmt.Fprintf(out, "DNS domains: %s\n", printableList(domains))
	}
	if server := status.GetForwarding().GetDnsServer(); server != "" {
		fmt.Fprintf(out, "DNS server: %s\n", printable(server))
	}
	if peers {
		fmt.Fprintln(w, "\nNETWORK\tPEER\tONLINE\tPATH\tLOCAL ADDRESS\tADDRESSES\tROUTES")
		for _, n := range status.Networks {
			for _, p := range n.Peers {
				fmt.Fprintf(w, "%s\t%s\t%t\t%s\t%s\t%s\t%s\n", printable(n.Name), printable(p.Name), p.Online,
					pathText(p.Path), cmp.Or(printableList(p.LocalAddrs), "-"),
					printableList(usableAddrs(p.Addrs)), printableList(p.Routes))
			}
		}
		if err := w.Flush(); err != nil {
			return err
		}
	}
	var moved bool
	for _, n := range status.GetNetworks() {
		// The peer table already has the peers' own addresses.
		listed := map[string]bool{}
		for _, p := range n.Peers {
			for _, a := range p.Addrs {
				listed[a+"/32"] = true
			}
		}
		for _, m := range n.Mappings {
			if listed[m.Remote] {
				continue
			}
			if !moved {
				fmt.Fprintln(w, "\nNETWORK\tSUBNET\tLOCAL SUBNET")
				moved = true
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", printable(n.Name), printable(m.Remote), cmp.Or(printable(m.Local), "unreachable"))
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if status.GetOffline() {
		fmt.Fprintln(out, "This device has no network connection.")
	}
	for _, n := range status.GetNetworks() {
		for _, p := range n.Problems {
			fmt.Fprintln(out, problemText(p))
		}
	}
	for _, p := range status.GetForwarding().GetProblems() {
		fmt.Fprintln(out, problemText(p))
	}
	for _, n := range status.GetNetworks() {
		if text := refusedText(n); text != "" {
			fmt.Fprintln(out, text)
		}
	}
	return nil
}

// stateText is n's state, like "CONNECTED", or "PAUSED".
func stateText(n *pb.NetworkStatus) string {
	if n.GetPaused() {
		return "PAUSED"
	}
	return strings.TrimPrefix(n.GetState().String(), "NETWORK_STATE_")
}

// maxRefused is how many refused ranges of a network the status lists. A
// device can claim thousands.
const maxRefused = 5

// refusedText says which ranges that n's peers claim are not used, and how to
// use them. It is "" if there are none.
func refusedText(n *pb.NetworkStatus) string {
	var listed []string
	count := 0
	for _, p := range n.Peers {
		for _, r := range p.RefusedRoutes {
			if count++; count <= maxRefused {
				listed = append(listed, fmt.Sprintf("%s from %q", r, cmp.Or(p.Name, p.Id)))
			}
		}
	}
	if count == 0 {
		return ""
	}
	if more := count - len(listed); more > 0 {
		listed = append(listed, fmt.Sprintf("and %d more", more))
	}
	return printable(fmt.Sprintf("Not used in %q: %s. By default, only ranges in 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 and the network's own range are used. To use another, add it to publicRoutes of this network in the configuration file. The largest allowed there is a /8.",
		n.Name, strings.Join(listed, ", ")))
}

// forwardingText is the status line about the local TUN.
func forwardingText(f *pb.Forwarding) string {
	if !f.GetEnabled() {
		if runtime.GOOS == "windows" {
			return "Not forwarding packets: that needs a daemon running as administrator."
		}
		return "Not forwarding packets: that needs macOS and a daemon running as root."
	}
	text := fmt.Sprintf("Forwarding on %s, address %s", printable(f.Interface), printable(f.Address))
	if dropped := droppedText(f.Dropped); dropped != "0" {
		text += ", dropped " + dropped
	}
	return text
}

// droppedText is the number of dropped packets, followed, if there are any,
// by the number for each reason, sorted by name.
func droppedText(byReason map[string]uint64) string {
	var total uint64
	var reasons []string
	for _, reason := range slices.Sorted(maps.Keys(byReason)) {
		total += byReason[reason]
		reasons = append(reasons, fmt.Sprintf("%s %d", printable(reason), byReason[reason]))
	}
	if total == 0 {
		return "0"
	}
	return fmt.Sprintf("%d (%s)", total, strings.Join(reasons, ", "))
}

func (o *options) logsCommand() *cobra.Command {
	var lines uint32
	var follow bool
	cmd := &cobra.Command{Use: "logs", Short: "Show recent daemon logs", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := o.client()
			if err != nil {
				return err
			}
			received := false
			err = func() error {
				stream, err := c.ReadLogs(cmd.Context(), &pb.ReadLogsRequest{Lines: lines, Follow: follow})
				if err != nil {
					return err
				}
				defer stream.Close()
				for {
					msg, err := stream.Receive()
					if errors.Is(err, io.EOF) {
						return nil
					}
					if err != nil {
						return err
					}
					received = true
					if err := o.printEntries(cmd.OutOrStdout(), msg); err != nil {
						return err
					}
				}
			}()
			// Without a daemon the log is still there. --socket names some
			// other daemon, whose log is not known.
			waiting := ipc.ConfigProblems(err)
			if err != nil && !received && o.socket == "" && (unavailable(err) || waiting != nil) {
				return o.logsFromFile(cmd, lines, follow, waiting)
			}
			return err
		},
	}
	cmd.Flags().Uint32VarP(&lines, "lines", "n", defaultLogLines, fmt.Sprintf("Number of recent entries (maximum %d)", maxLogLines))
	cmd.Flags().BoolVarP(&follow, "follow", "f", false, "Keep printing new log entries")
	return cmd
}

// The number of log entries: what the daemon does with the request, which
// reading the file does too.
const (
	defaultLogLines = 200
	maxLogLines     = 10000
)

// logsFromFile prints the recent entries from the log file, for when the
// daemon cannot be reached, or waits until what is wrong with its configuration
// file is fixed.
func (o *options) logsFromFile(cmd *cobra.Command, lines uint32, follow bool, waiting []*pb.Problem) error {
	paths, err := o.defaultPaths()
	if err != nil {
		return err
	}
	n := int(min(lines, maxLogLines))
	if n == 0 {
		n = defaultLogLines
	}
	stderr := cmd.ErrOrStderr()
	entries, err := logs.ReadFile(paths.Log, n)
	if err != nil {
		switch {
		case errors.Is(err, fs.ErrPermission):
			fmt.Fprintf(stderr, "Cannot read the log file %s. Reading it needs %s.\n", printable(paths.Log), rights(": run this command with "))
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintf(stderr, "There is no log file at %s.\n", printable(paths.Log))
		default:
			fmt.Fprintf(stderr, "Cannot read the log file: %s\n", printable(err.Error()))
		}
		if waiting != nil {
			o.waitingHint(stderr, waiting)
		} else {
			o.connectHint(stderr, o.state(cmd.Context()))
		}
		return errReported
	}
	// In pieces, as the daemon sends them.
	for batch := range slices.Chunk(entries, 100) {
		msg := &pb.ReadLogsResponse{}
		for _, e := range batch {
			msg.Entries = append(msg.Entries, logEntry(e))
		}
		if err := o.printEntries(cmd.OutOrStdout(), msg); err != nil {
			return err
		}
	}
	if follow && waiting != nil {
		fmt.Fprintln(stderr, "The Polynet daemon has not started yet, so new entries cannot be followed.")
		o.waitingHint(stderr, waiting)
	} else if follow {
		state := o.state(cmd.Context())
		not := "running"
		if state == service.Running {
			not = "answering"
		}
		fmt.Fprintf(stderr, "The Polynet daemon is not %s, so new entries cannot be followed.\n", not)
		o.connectHint(stderr, state)
	}
	var crashes []string
	current, previous := logs.CrashFiles(paths.Log)
	for _, path := range []string{current, previous} {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			at := info.ModTime().In(cmp.Or(o.location, time.Local)).Format(time.RFC3339)
			crashes = append(crashes, fmt.Sprintf("%s (%s)", printable(path), at))
		}
	}
	if len(crashes) > 0 {
		fmt.Fprintf(stderr, "The daemon has crashed. What it printed then is in %s.\n", strings.Join(crashes, " and "))
	}
	if follow {
		return errReported
	}
	return nil
}

// logEntry is e as the daemon sends it. Protobuf strings must be valid UTF-8.
func logEntry(e logs.Entry) *pb.LogEntry {
	valid := func(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }
	attrs := make(map[string]string, len(e.Attrs))
	for k, v := range e.Attrs {
		attrs[valid(k)] = valid(v)
	}
	return &pb.LogEntry{
		Time: timestamppb.New(e.Time), Level: e.Level.String(),
		Message: valid(e.Message), Attrs: attrs,
	}
}

func (o *options) printEntries(w io.Writer, msg *pb.ReadLogsResponse) error {
	if o.json {
		return writeJSON(w, msg)
	}
	for _, entry := range msg.Entries {
		_, err := fmt.Fprintf(w, "%s %-5s %s%s\n",
			entry.Time.AsTime().In(cmp.Or(o.location, time.Local)).Format(time.RFC3339),
			printable(entry.Level), printable(entry.Message), attributes(entry.Attrs))
		if err != nil {
			return err
		}
	}
	return nil
}

func attributes(attrs map[string]string) string {
	var text strings.Builder
	for _, k := range slices.Sorted(maps.Keys(attrs)) {
		fmt.Fprintf(&text, " %s=%s", printable(k), printable(attrs[k]))
	}
	return text.String()
}

func (o *options) versionCommand() *cobra.Command {
	return &cobra.Command{Use: "version", Short: "Show client and daemon versions", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client := daemon.Version()
			c, err := o.client()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 2*time.Second)
			defer cancel()
			res, err := c.GetStatus(ctx, &pb.GetStatusRequest{})
			daemon := res.GetStatus().GetDaemon().GetVersion()
			if o.json {
				versions := map[string]any{"client": client}
				if err == nil {
					versions["daemon"] = daemon
				}
				msg, encodeErr := structpb.NewStruct(versions)
				if encodeErr != nil {
					return encodeErr
				}
				if writeErr := writeJSON(cmd.OutOrStdout(), msg); writeErr != nil {
					return writeErr
				}
			} else {
				fmt.Fprintln(cmd.OutOrStdout(), "Client:", client)
				if err == nil {
					fmt.Fprintln(cmd.OutOrStdout(), "Daemon:", printable(daemon))
				}
			}
			o.warnVersion(cmd.ErrOrStderr(), res.GetStatus())
			if unavailable(err) || ctx.Err() == context.DeadlineExceeded {
				return nil
			}
			return err
		},
	}
}

// printable returns s with everything that unicode.IsPrint rejects, and any
// invalid UTF-8, written as Go escapes. Text from the daemon can come from
// other networks, and must not control the terminal or add lines.
func printable(s string) string {
	var out strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&out, `\x%02x`, s[0])
		case unicode.IsPrint(r):
			out.WriteString(s[:size])
		default:
			quoted := strconv.QuoteRune(r)
			out.WriteString(quoted[1 : len(quoted)-1])
		}
		s = s[size:]
	}
	return out.String()
}

// printableList is the values as one printable list.
func printableList(values []string) string {
	return printable(strings.Join(values, ", "))
}

// usableAddrs returns a device's addresses for people to use: without the IPv6
// ones, which Polynet does not forward to. Tailscale gives every device one. A
// device that has no others keeps them, or it would seem to have no address.
// The JSON output has them all.
func usableAddrs(addrs []string) []string {
	usable := slices.DeleteFunc(slices.Clone(addrs), func(s string) bool {
		a, err := netip.ParseAddr(s)
		return err == nil && a.Is6()
	})
	if len(usable) == 0 {
		return addrs
	}
	return usable
}

// pathText is a peer's path for the status table. A path is unknown until
// traffic picks one, and is shown as "-" until then.
func pathText(p pb.PeerPath) string {
	if p == pb.PeerPath_PEER_PATH_UNSPECIFIED {
		return "-"
	}
	return strings.TrimPrefix(p.String(), "PEER_PATH_")
}
