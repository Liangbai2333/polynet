package cli

import (
	"context"
	"errors"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/liangbai2333/polynet/internal/daemon"
	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/service"
)

func (o *options) daemonCommand() *cobra.Command {
	var debug bool
	end := "SIGTERM or SIGINT"
	if runtime.GOOS == "windows" {
		end = "Ctrl+C"
	}
	cmd := &cobra.Command{Use: "daemon", Short: "Run the Polynet daemon", Args: cobra.NoArgs,
		Long: "Run the Polynet daemon in the foreground until " + end + ". It needs " + privilege.Rights + ", " +
			"unless --dev runs it as the current user with its files in the user's configuration directory.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("socket") {
				return errors.New("--socket is only for client commands; the daemon uses its default socket")
			}
			return service.Run(cmd.Context(), func(ctx context.Context, ready func()) error {
				return daemon.Run(ctx, daemon.Options{
					Dev: o.dev, Debug: debug, Stderr: cmd.ErrOrStderr(), OpenTUN: o.openTUN, Ready: ready,
				})
			})
		},
	}
	cmd.Flags().BoolVar(&debug, "debug", false, "Log at debug level")
	return cmd
}
