package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/daemon"
	"github.com/liangbai2333/polynet/internal/files"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	rpc "github.com/liangbai2333/polynet/internal/gen/polynet/v1/polynetv1connect"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
	"github.com/liangbai2333/polynet/internal/update"
)

// serviceHost is what the commands that change the service use of this
// computer. Tests have their own.
type serviceHost struct {
	isRoot func() bool // whether this process may change the service
	paths  func() (config.Paths, error)

	version   string                 // of this program
	program   func() (string, error) // its path
	open      func(path string) (io.ReadCloser, error)
	supported bool // whether this system can have the service

	// keep makes sure that nobody else has access to a folder of the daemon's, and
	// that nobody else has put anything there. The commands that read or write
	// there as root call it first, like the daemon does.
	keep func(dir string) error

	install   func(ctx context.Context, program, version string, opts service.Options) (service.Installed, error)
	uninstall func(context.Context, service.Options) (found bool, err error)
	start     func(context.Context, service.Options) (already bool, err error)
	stop      func(context.Context, service.Options) (already bool, err error)
	status    func(context.Context) service.State
	account   func(name string) (ipc.Account, error)

	// logoutTimeout is how long logging out of one tailnet may take, and
	// reloadTimeout how long the daemon may take to read its configuration.
	logoutTimeout, reloadTimeout time.Duration

	// sendTimeout is how long the service may take to receive this program, and
	// updateTimeout how long to install it then. pollInterval is how often to
	// ask whether it is done, and steadyTime how long it then has to answer.
	sendTimeout, updateTimeout, pollInterval, steadyTime time.Duration
}

// boot is what starts a service again that was stopped. By default, Windows only
// saves its state when the user shuts it down, and starts anew after a restart.
var boot = map[bool]string{false: "boot", true: "restart"}[runtime.GOOS == "windows"]

func thisHost() serviceHost {
	return serviceHost{
		isRoot: privilege.Full,
		paths:  func() (config.Paths, error) { return config.DefaultPaths(false) },

		version:   daemon.Version(),
		program:   os.Executable,
		open:      func(path string) (io.ReadCloser, error) { return os.Open(path) },
		supported: runtime.GOOS == "darwin" || runtime.GOOS == "windows",
		keep:      keepPrivate,

		install:   service.Install,
		uninstall: service.Uninstall,
		start:     service.Start,
		stop:      service.Stop,
		status:    service.Status,
		account:   ipc.LookupAccount,

		logoutTimeout: 10 * time.Second,
		reloadTimeout: 20 * time.Second,

		// See UpdateDaemon in the .proto file. The installation itself looks at
		// the new version for 3 seconds before it is satisfied.
		sendTimeout:   2 * time.Minute,
		updateTimeout: 100 * time.Second,
		pollInterval:  500 * time.Millisecond,
		steadyTime:    4 * time.Second,
	}
}

// keepPrivate only does something on Windows, where everybody may make folders in
// ProgramData, and so ours before we do. On other systems only root can.
func keepPrivate(dir string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	return files.PrivateDir(dir, false)
}

func (o *options) serviceCommands(h serviceHost) []*cobra.Command {
	// withoutRoot is what everybody runs who is not root. Nil means that they
	// cannot run the command.
	command := func(use, short, long string, run, withoutRoot func(*serviceCommand) error) *cobra.Command {
		return &cobra.Command{Use: use, Short: short, Long: long, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				paths, err := h.paths()
				c := &serviceCommand{cmd: cmd, host: h, paths: paths, client: ipc.NewClient(paths.Socket), json: o.json}
				switch {
				case o.dev || cmd.Flags().Changed("socket"):
					err = fmt.Errorf("'%s' is for the installed service, so --dev and --socket do not work with it", cmd.CommandPath())
				case !h.isRoot() && withoutRoot == nil:
					err = c.needsRoot()
				case err != nil:
				case !h.isRoot():
					err = withoutRoot(c)
				default:
					err = run(c)
				}
				if errors.Is(err, errors.ErrUnsupported) {
					err = fmt.Errorf("installing Polynet as a service works only on macOS and Windows so far; run %s instead", privilege.Command("polynet daemon"))
				}
				if o.json {
					return c.printResult(err)
				}
				return err
			},
		}
	}
	var purge bool
	uninstall := command("uninstall", "Stop Polynet and remove it from this computer",
		"Stop Polynet and remove it from this computer. Its configuration, logins and logs stay, unless --purge is given.",
		func(c *serviceCommand) error { return c.uninstall(purge) }, nil)
	uninstall.Flags().BoolVar(&purge, "purge", false, "Also log out of the tailnets, and delete the configuration, the logins and the logs")
	var operator string
	var allowOlder bool
	everybody := "Root and administrators"
	if runtime.GOOS == "windows" {
		everybody = "Administrators"
	}
	install := command("install", "Install Polynet, or update it to this version",
		"Install this version of Polynet as a service, which runs now and after every boot. "+
			"If an earlier version is installed, this one takes its place, and the configuration and the logins stay. "+
			"Should this version not start, the one before runs again, with the configuration that it had.\n\n"+
			"This needs "+privilege.Means+", except for updating: without it, the service that runs replaces itself with this version "+
			"if it is a later one and has a signature that the service knows.\n\n"+
			everybody+" can use Polynet. For someone with a standard account, add --operator and their user name: "+
			"they can use all of Polynet then, except for the commands that need "+privilege.Means+".",
		func(c *serviceCommand) error { return c.install(operator, allowOlder) },
		func(c *serviceCommand) error {
			switch {
			case allowOlder, c.cmd.Flags().Changed("operator"):
				return c.needsRoot()
			case !h.supported:
				return errors.ErrUnsupported
			}
			return c.update()
		})
	install.Flags().StringVar(&operator, "operator", "", "Also let this `user` use Polynet; only for a standard account, because an administrator can anyway. Needs "+privilege.Means)
	install.Flags().BoolVar(&allowOlder, "allow-older", false, "Install this version even if a later one is installed. Needs "+privilege.Means)
	return []*cobra.Command{
		install,
		uninstall,
		command("start", "Start Polynet after 'polynet stop'", "", (*serviceCommand).start, nil),
		command("stop", "Stop Polynet until the next "+boot+" or 'polynet start'", "", (*serviceCommand).stop, nil),
	}
}

// serviceCommand is one run of a command that changes the service.
type serviceCommand struct {
	cmd    *cobra.Command
	host   serviceHost
	paths  config.Paths
	client rpc.PolynetServiceClient

	// With --json, nothing is printed before the command is done; see
	// printResult.
	json     bool
	intro    strings.Builder // to the error, if there is one
	warnings []*pb.Problem
}

// say prints a line. It ignores errors: these commands have to finish even if
// their terminal is gone.
func (c *serviceCommand) say(format string, args ...any) {
	if !c.json {
		fmt.Fprintf(c.cmd.OutOrStdout(), format+"\n", args...)
	}
}

// warn says what did not work although the command did. ps is that for the app.
func (c *serviceCommand) warn(ps []*pb.Problem, format string, args ...any) {
	if c.json {
		c.warnings = append(c.warnings, ps...)
		return
	}
	fmt.Fprintf(c.cmd.ErrOrStderr(), format+"\n", args...)
}

// introduce prints a line that belongs in front of the error that follows.
func (c *serviceCommand) introduce(format string, args ...any) {
	out := c.cmd.ErrOrStderr()
	if c.json {
		out = &c.intro
	}
	fmt.Fprintf(out, format+"\n", args...)
}

func (c *serviceCommand) options() service.Options {
	return service.Options{Answering: c.answering, Progress: func(line string) { c.say("%s", line) }, Config: c.paths.Config}
}

func (c *serviceCommand) needsRoot() error {
	return &serviceError{
		fmt.Sprintf("'%s' needs %s", c.cmd.CommandPath(), rights("; run it with ")),
		[]*pb.Problem{newProblem(problem.NeedsRoot, nil)},
	}
}

// rights is what a command needs to change the system, and then how to get that if
// that is something else, after how.
func rights(how string) string {
	if privilege.Means == privilege.Rights {
		return privilege.Rights
	}
	return privilege.Rights + how + privilege.Means
}

// answering is for service.Options.Answering. Its errors are for this program
// only: those that it shows must not look like they came from the API; see
// printError.
func (c *serviceCommand) answering(ctx context.Context) (string, error) {
	status, err := c.status(ctx)
	if ps := ipc.ConfigProblems(err); ps != nil {
		waits := new(problem.Error)
		for _, p := range ps {
			waits.Problems = append(waits.Problems, problem.Problem{Code: problem.Code(p.Code), Params: p.Params})
		}
		return "", waits
	}
	return printable(status.GetDaemon().GetVersion()), err
}

// daemonThere reports whether a daemon is at the socket, also one that waits for a
// valid configuration file.
func (c *serviceCommand) daemonThere(ctx context.Context) bool {
	_, err := c.answering(ctx)
	_, waits := errors.AsType[*problem.Error](err)
	return err == nil || waits
}

func (c *serviceCommand) status(ctx context.Context) (*pb.Status, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	res, err := c.client.GetStatus(ctx, &pb.GetStatusRequest{})
	return res.GetStatus(), err
}

// state asks the system what it does with the service, even if the command was
// cancelled.
func (c *serviceCommand) state() service.State {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.cmd.Context()), statusTimeout)
	defer cancel()
	return c.host.status(ctx)
}

func (c *serviceCommand) install(operator string, allowOlder bool) error {
	account, err := c.operator(operator)
	if err != nil {
		return err
	}
	version := c.host.version
	for _, dir := range []string{filepath.Dir(c.paths.Config), c.paths.State, filepath.Dir(c.paths.Log)} {
		if err := c.host.keep(dir); err != nil {
			return fmt.Errorf("nothing was changed, because the daemon could not start: %w", err)
		}
	}
	// The daemon would not start with an invalid configuration.
	cfg, err := config.Load(c.paths.Config)
	if err != nil {
		// It need not be invalid for a later version.
		if running, _ := c.answering(c.cmd.Context()); !allowOlder && update.Newer(running, version) {
			return &service.OlderError{Installed: running, Version: version}
		}
		c.introduce("Nothing was changed, because the configuration file %s has to be right first:", c.paths.Config)
		return err
	}
	program, err := c.host.program()
	if err != nil {
		return err
	}
	opts := c.options()
	opts.AllowOlder = allowOlder
	opts.Received = c.received(program)
	res, err := c.host.install(c.cmd.Context(), program, version, opts)
	if err != nil {
		return err
	}
	// Only now: a first installation that fails must not leave a permission
	// behind that nobody remembers.
	if account != nil && !account.Admin {
		err = c.allow(account.Name)
	}
	c.sayInstalled(res.Unchanged)
	if res.NoCommand != nil {
		c.warn([]*pb.Problem{newProblem(problem.CommandNotCreated, map[string]string{problem.ParamDetail: res.NoCommand.Error()})},
			"The polynet command was not created: %v", res.NoCommand)
	}
	if res.NoFirewall != nil {
		c.warn([]*pb.Problem{newProblem(problem.FirewallUpdateFailed, map[string]string{problem.ParamDetail: res.NoFirewall.Error()})},
			"Windows's firewall may keep other devices from connecting directly, so connections can be slower: %v", res.NoFirewall)
	}
	switch {
	case err != nil:
		return err
	case account == nil:
	case account.Admin:
		c.say("%s is an administrator, who can use Polynet anyway.", account.Name)
	default:
		c.say("%s can use Polynet now.", account.Name)
	}
	c.sayNext(len(cfg.Networks))
	return nil
}

// received reports whether the service has received the program from a client, and
// runs it to replace itself. The client's program can have been Homebrew's, which
// has its own polynet command, or not. This path does not tell, but the command is
// there already if there is to be one (docs/decisions.md ADR-035).
func (c *serviceCommand) received(program string) bool {
	dir, err := os.Stat(filepath.Dir(program))
	if err != nil {
		return false
	}
	folder, err := os.Stat(update.Folder(c.paths.State))
	return err == nil && os.SameFile(dir, folder)
}

func (c *serviceCommand) sayInstalled(already bool) {
	if already {
		c.say("Polynet %s is installed and running already.", c.host.version)
	} else {
		c.say("Polynet %s is installed and running. It starts by itself after every boot.", c.host.version)
	}
}

// sayNext says what is left to do after installing, with so many networks.
func (c *serviceCommand) sayNext(networks int) {
	if networks == 0 {
		c.say("Next, add a network: see 'polynet net add --help'.")
	}
}

// operator returns the account called name, which is to use Polynet, or nil if
// --operator is not given. An error means that nobody can add it to the
// configuration, and that nothing has been changed yet.
func (c *serviceCommand) operator(name string) (*ipc.Account, error) {
	if !c.cmd.Flags().Changed("operator") {
		return nil, nil
	}
	account, err := c.host.account(name)
	_, unknown := errors.AsType[user.UnknownUserError](err)
	switch {
	case unknown, err == nil && !strings.EqualFold(account.Name, name):
		// The system also finds accounts by other names than the user name, like
		// the full name, which another account could have as well.
		return nil, &serviceError{
			fmt.Sprintf("nothing was changed, because there is no user %q on this computer", name),
			[]*pb.Problem{newProblem(problem.UserNotFound, map[string]string{problem.ParamUser: name})},
		}
	case err != nil:
		return nil, fmt.Errorf("nothing was changed, because looking up the user %q failed: %v", name, err)
	case !account.Admin && !config.IsUserName(account.Name):
		return nil, fmt.Errorf("nothing was changed, because the user name %q cannot be in the configuration file: only letters, digits, '.', '_' and '-' can", account.Name)
	}
	return &account, nil
}

// allow lets the user called name use Polynet, which is installed and runs.
func (c *serviceCommand) allow(name string) error {
	_, err := config.AddOperator(c.paths.Config, name)
	if err == nil {
		// Also if the name was there before: the daemon need not know yet,
		// because this failed the last time.
		ctx, cancel := context.WithTimeout(c.cmd.Context(), c.host.reloadTimeout)
		defer cancel()
		_, err = c.client.Reload(ctx, &pb.ReloadRequest{})
	}
	if err == nil {
		return nil
	}
	detail := apiErrorText(err)
	return &serviceError{
		fmt.Sprintf("%s cannot use Polynet yet: %s Run this command again to try once more", name, detail),
		[]*pb.Problem{newProblem(problem.OperatorNotAdded, map[string]string{problem.ParamUser: name, problem.ParamDetail: detail})},
	}
}

func (c *serviceCommand) start() error {
	already, err := c.host.start(c.cmd.Context(), c.options())
	if err != nil {
		return err
	}
	if already {
		c.say("Polynet is running already.")
	} else {
		c.say("Polynet is running.")
	}
	return nil
}

func (c *serviceCommand) stop() error {
	already, err := c.host.stop(c.cmd.Context(), c.options())
	if err != nil {
		return err
	}
	if already {
		c.say("Polynet is stopped already.")
	} else {
		c.say("Polynet is stopped.")
	}
	c.say("It starts again after the next %s, or with %s.", boot, privilege.Command("polynet start"))
	return nil
}

func (c *serviceCommand) uninstall(purge bool) error {
	ctx := c.cmd.Context()
	opts := c.options()
	// On Windows, somebody else can have made the folder, so that it leads to files
	// that they want read or deleted. Then nothing in it is Polynet's.
	dir := filepath.Dir(c.paths.Config)
	if _, err := os.Lstat(dir); err == nil && c.host.keep(dir) != nil {
		opts.Config = ""
	}
	dirs, err := dataDirs(c.paths)
	if purge {
		if err != nil {
			return err
		}
		c.logOut(opts.Config)
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	found, err := c.host.uninstall(ctx, opts)
	if err != nil {
		return err
	}
	if found {
		c.say("Polynet is removed.")
	} else {
		c.say("Polynet is not installed.")
	}
	if !purge {
		dirs = slices.DeleteFunc(dirs, func(dir string) bool {
			_, err := os.Lstat(dir)
			return errors.Is(err, fs.ErrNotExist)
		})
		if len(dirs) > 0 {
			c.say("Its configuration, logins and logs are still in:")
			for _, dir := range dirs {
				c.say("  %s", dir)
			}
			c.say("To delete them too, use %s, or delete these folders yourself.", privilege.Command("polynet uninstall --purge"))
		}
		return nil
	}
	if c.daemonThere(context.WithoutCancel(ctx)) {
		return &serviceError{
			"another Polynet daemon is running, not started by the system, so the configuration, the logins and the logs were not deleted; stop it and run this command again",
			[]*pb.Problem{newProblem(problem.OtherDaemon, nil)},
		}
	}
	var texts []string
	var left []*pb.Problem
	for _, dir := range dirs {
		switch deleted, err := c.deleteDir(dir); {
		case err != nil:
			texts = append(texts, err.Error())
			left = append(left, newProblem(problem.DataNotDeleted, map[string]string{problem.ParamPath: dir, problem.ParamDetail: err.Error()}))
		case deleted:
			c.say("Deleted %s.", dir)
		}
	}
	if len(left) > 0 {
		return &serviceError{strings.Join(texts, "\n"), left}
	}
	return nil
}

// deleteDir deletes dir with everything in it, and reports whether it was
// there.
func (c *serviceCommand) deleteDir(dir string) (deleted bool, err error) {
	switch info, err := os.Lstat(dir); {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case !info.IsDir():
		return false, fmt.Errorf("%s is not a folder, so it was left alone", dir)
	}
	if err := c.host.keep(dir); err != nil {
		return false, err
	}
	return true, files.RemoveAll(dir)
}

// dataDirs returns the directories with what the daemon writes: configuration,
// state and logs. Purging deletes them with everything in them, so a path that
// does not look like one of Polynet's own directories is an error.
func dataDirs(p config.Paths) ([]string, error) {
	var dirs []string
	for _, path := range []string{p.Config, p.State, p.Log} {
		dir := filepath.Dir(path)
		if slices.ContainsFunc(dirs, func(d string) bool {
			return strings.HasPrefix(dir+string(filepath.Separator), d+string(filepath.Separator))
		}) {
			continue // it is that one, or in it
		}
		if !filepath.IsAbs(dir) || !strings.EqualFold(filepath.Base(dir), "polynet") {
			return nil, fmt.Errorf("%s is not a folder of Polynet's own", dir)
		}
		dirs = append(dirs, dir)
	}
	return dirs, nil
}

// logOut logs out of every tailnet, so that this device does not stay in their
// lists, and says where that did not work. file is the configuration file, or ""
// if it cannot be trusted.
func (c *serviceCommand) logOut(file string) {
	ctx := c.cmd.Context()
	status, err := c.status(ctx)
	if err != nil {
		// The names help, but the configuration need not be valid.
		var names []string
		var cfg *config.Config
		err := errors.New("not a file of Polynet's")
		if file != "" {
			cfg, err = config.Load(file)
		}
		if err == nil {
			for _, n := range cfg.Networks {
				if n.Tailscale != nil {
					names = append(names, n.Name)
				}
			}
		}
		if err != nil || len(names) > 0 {
			c.warn(notRemoved(names...), "Polynet does not answer, so it cannot log out of your tailnets%s. Remove this device from them yourself, in their admin consoles.", listed(names))
		}
		return
	}
	for _, n := range status.GetNetworks() {
		if n.Kind != pb.NetworkKind_NETWORK_KIND_TAILSCALE || ctx.Err() != nil {
			continue
		}
		name := printable(n.Name)
		if pausedTailnet(n) {
			c.warn(notRemoved(n.Name), "%s is paused, so Polynet cannot log out of it. Remove this device from %s yourself, in its admin console.", name, name)
			continue
		}
		c.say("Logging out of %s.", name)
		logoutCtx, cancel := context.WithTimeout(ctx, c.host.logoutTimeout)
		_, err := c.client.Logout(logoutCtx, &pb.LogoutRequest{Name: n.Name})
		cancel()
		if err != nil {
			c.warn(notRemoved(n.Name), "That did not work: %s Remove this device from %s yourself, in its admin console.", apiErrorText(err), name)
		}
	}
}

// notRemoved is the warning that this device stays in the lists of these
// tailnets, or, without any, of those that there may be.
func notRemoved(networks ...string) []*pb.Problem {
	if len(networks) == 0 {
		return []*pb.Problem{newProblem(problem.DeviceNotRemoved, nil)}
	}
	var ps []*pb.Problem
	for _, name := range networks {
		ps = append(ps, newProblem(problem.DeviceNotRemoved, map[string]string{problem.ParamNetwork: name}))
	}
	return ps
}

// listed is " (a, b)", or "" without names.
func listed(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// apiErrorText is an error of the local API, or of changing the configuration
// file, as sentences.
func apiErrorText(err error) string {
	var texts []string
	for _, p := range problemsIn(err) {
		texts = append(texts, problemText(p))
	}
	switch {
	case len(texts) > 0:
		return strings.Join(texts, " ")
	case errors.Is(err, context.DeadlineExceeded):
		return "it took too long."
	}
	return printable(strings.TrimSuffix(err.Error(), ".")) + "."
}
