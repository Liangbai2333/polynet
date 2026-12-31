// Package cli implements the polynet command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/signal"
	"time"

	"connectrpc.com/connect/v2"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
)

func Main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	o := &options{openURL: openURL, openTUN: daemon.OpenTUN}
	code := o.execute(ctx, o.root())
	stop()
	os.Exit(code)
}

type options struct {
	dev, json bool
	socket    string
	openURL   func(string) error
	openTUN   daemon.TUNOpener // nil: the daemon does not forward packets
	location  *time.Location   // for log times; nil means time.Local

	// Set by tests.
	paths         func(dev bool) (config.Paths, error) // instead of config.DefaultPaths
	serviceStatus func(context.Context) service.State  // instead of service.Status
}

// errReported is the error of a command that has said itself what is wrong.
var errReported = errors.New("already reported")

func (o *options) root() *cobra.Command {
	root := &cobra.Command{
		Use: "polynet", Short: "Manage local Polynet networks",
		SilenceUsage: true, SilenceErrors: true,
	}
	root.PersistentFlags().BoolVar(&o.dev, "dev", false, "Use the development daemon and paths")
	root.PersistentFlags().BoolVar(&o.json, "json", false, "Print protobuf JSON")
	root.PersistentFlags().StringVar(&o.socket, "socket", "", "Override the daemon socket path")
	// Flag parsers can include rejected values in their errors.
	root.SetFlagErrorFunc(func(c *cobra.Command, _ error) error {
		return fmt.Errorf("invalid flags, see %s --help", c.CommandPath())
	})
	root.AddCommand(o.statusCommand(false), o.netCommand(), o.loginCommand(),
		o.logoutCommand(), o.pauseCommand(), o.resumeCommand(), o.inboundCommand(), o.resolveCommand(), o.reloadCommand(),
		o.logsCommand(), o.versionCommand(), o.daemonCommand())
	root.AddCommand(o.serviceCommands(thisHost())...)
	return root
}

func (o *options) execute(ctx context.Context, root *cobra.Command) int {
	err := root.ExecuteContext(ctx)
	if err == nil {
		return 0
	}
	if !errors.Is(err, errReported) {
		o.printError(ctx, root.ErrOrStderr(), err)
	}
	return 1
}

// printError says what is wrong when a command returns err.
func (o *options) printError(ctx context.Context, out io.Writer, err error) {
	if ps := ipc.ConfigProblems(err); ps != nil {
		o.waitingHint(out, ps)
	} else if ps := problemsIn(err); len(ps) > 0 {
		o.printProblems(out, ps)
	} else if unavailable(err) {
		o.connectHint(out, o.state(ctx))
	} else {
		// Only an RPC error carries the daemon's words. The others are ours,
		// and may span lines, like cobra's suggestions.
		text := err.Error()
		if rpcErr := new(connect.Error); errors.As(err, &rpcErr) {
			text = printable(text)
		}
		fmt.Fprintln(out, text)
		if start, ok := errors.AsType[*service.StartError](err); ok {
			o.printProblems(out, newProblems(start.Problems))
		}
	}
}

// problemsIn returns the problems that err is made of, if any, whether it comes
// from the API or directly from a package, as with `polynet daemon`.
func problemsIn(err error) []*pb.Problem {
	ps := ipc.Problems(err)
	var pe *problem.Error
	if errors.As(err, &pe) {
		ps = append(ps, newProblems(pe.Problems)...)
	}
	return ps
}

// newProblems copies the parameters: printResult changes what JSON cannot have.
func newProblems(ps []problem.Problem) []*pb.Problem {
	var out []*pb.Problem
	for _, p := range ps {
		out = append(out, newProblem(p.Code, maps.Clone(p.Params)))
	}
	return out
}

func newProblem(code problem.Code, params map[string]string) *pb.Problem {
	return &pb.Problem{Code: string(code), Params: params}
}

func (o *options) printProblems(w io.Writer, ps []*pb.Problem) {
	for _, p := range ps {
		if o.json {
			_ = writeJSON(w, p)
		} else {
			fmt.Fprintln(w, problemText(p))
		}
	}
}

func unavailable(err error) bool {
	var op *net.OpError
	return connect.CodeOf(err) == connect.CodeUnavailable || (errors.As(err, &op) && op.Op == "dial")
}

func (o *options) client() (rpc.PolynetServiceClient, error) {
	path := o.socket
	if path == "" {
		paths, err := o.defaultPaths()
		if err != nil {
			return nil, err
		}
		path = paths.Socket
	}
	return ipc.NewClient(path), nil
}

func (o *options) completeNetworks(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	var names []string
	c, err := o.client()
	if len(args) == 0 && err == nil {
		ctx, cancel := context.WithTimeout(cmd.Context(), time.Second)
		defer cancel()
		if res, err := c.GetStatus(ctx, &pb.GetStatusRequest{}); err == nil {
			for _, n := range res.GetStatus().GetNetworks() {
				names = append(names, n.Name)
			}
		}
	}
	return names, cobra.ShellCompDirectiveNoFileComp
}

func writeJSON(w io.Writer, msg proto.Message) error {
	data, err := protojson.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

func (o *options) result(cmd *cobra.Command, res proto.Message, err error, text string) error {
	if err != nil {
		return err
	}
	if o.json {
		return writeJSON(cmd.OutOrStdout(), res)
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), text)
	return err
}

func (o *options) reloadCommand() *cobra.Command {
	return &cobra.Command{Use: "reload", Short: "Reload the daemon configuration", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := o.client()
			if err != nil {
				return err
			}
			res, err := c.Reload(cmd.Context(), &pb.ReloadRequest{})
			return o.result(cmd, res, err, "Configuration reloaded.")
		},
	}
}
