package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/service"
	"github.com/liangbai2333/polynet/internal/update"
)

// statusTimeout bounds asking the system what it does with the daemon.
const statusTimeout = 2 * time.Second

func (o *options) defaultPaths() (config.Paths, error) {
	if o.paths != nil {
		return o.paths(o.dev)
	}
	return config.DefaultPaths(o.dev)
}

// installed says whether the command talks to the installed service, not to a
// daemon that --dev or --socket names.
func (o *options) installed() bool { return !o.dev && o.socket == "" }

// state is what the system does with the installed service, if that is the
// daemon the command talks to.
func (o *options) state(ctx context.Context) service.State {
	if !o.installed() {
		return service.Unknown
	}
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	if o.serviceStatus != nil {
		return o.serviceStatus(ctx)
	}
	return service.Status(ctx)
}

// connectHint says why the daemon cannot be reached and what to do about it,
// given o.state.
func (o *options) connectHint(w io.Writer, state service.State) {
	switch {
	case o.socket != "":
		fmt.Fprintf(w, "Cannot connect to the Polynet daemon at %s.\n", printable(o.socket))
		return
	case o.dev:
		fmt.Fprintln(w, "Cannot connect to the Polynet daemon. Start it with 'polynet daemon --dev' and use --dev on client commands.")
		return
	}
	switch state {
	case service.NotInstalled:
		fmt.Fprintf(w, "The Polynet background service is not installed. Run %s.\n", privilege.Command("polynet install"))
	case service.Stopped:
		fmt.Fprintf(w, "The Polynet background service is not running. Run %s.\n", privilege.Command("polynet start"))
		if runtime.GOOS != "windows" {
			fmt.Fprintln(w, "If it did not start by itself after the Mac restarted, check that polynet is not turned off in System Settings > General > Login Items & Extensions.")
		}
	case service.Failing:
		fmt.Fprintf(w, "The Polynet background service exits as soon as it starts. Run %s to see why.\n", privilege.Command("polynet logs"))
	case service.Running:
		fmt.Fprintf(w, "The Polynet background service is running but did not answer. Try again in a few seconds, and run %s to see what it is doing.\n", privilege.Command("polynet logs"))
	default:
		fmt.Fprintf(w, "Cannot connect to the Polynet daemon. Start it with %s.\n", privilege.Command("polynet daemon"))
	}
}

// waitingHint says why the daemon has not started anything yet: ps is what is wrong
// with its configuration file.
func (o *options) waitingHint(w io.Writer, ps []*pb.Problem) {
	file := "configuration file"
	if paths, err := o.defaultPaths(); err == nil && o.socket == "" {
		file += " " + printable(paths.Config)
	}
	fmt.Fprintf(w, "Polynet cannot start, because its %s has errors:\n", file)
	o.printProblems(w, ps)
	fmt.Fprintln(w, "Once the file is fixed, Polynet starts by itself within a few seconds.")
}

// warnVersion says that the installed service is not the same version as this
// program, if s, its status, shows that.
func (o *options) warnVersion(w io.Writer, s *pb.Status) {
	running, own := s.GetDaemon().GetVersion(), daemon.Version()
	if !o.installed() || running == "" || running == own {
		return
	}
	program, err := os.Executable()
	fmt.Fprintln(w, versionWarning(printable(running), own, err == nil && signed(program)))
}

// versionWarning is the warning that the service is version running, and this
// program version own. signed says whether this program has a signature, with
// which the service may replace itself.
func versionWarning(running, own string, signed bool) string {
	const versions = "Warning: the Polynet background service is version %s, but this command is version %s. "
	switch {
	case update.Newer(running, own):
		// Installing this program would be a step back.
		return fmt.Sprintf(versions+"This command is older; replace it with the newer version.", running, own)
	case update.Newer(own, running) && signed:
		return fmt.Sprintf(versions+"To update the service, run 'polynet install'; if that does not work, run %s.", running, own, privilege.Command("polynet install"))
	}
	return fmt.Sprintf(versions+"To update the service, run %s.", running, own, privilege.Command("polynet install"))
}

// signed reports whether there is a signature for program.
func signed(program string) bool {
	_, file, err := signatureFile(program)
	if err == nil {
		_, err = os.Stat(file)
	}
	return err == nil
}
