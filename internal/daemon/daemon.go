// Package daemon is the background service, `polynet daemon`. It puts the
// configuration, the log, core and the local API together, makes sure only
// one daemon runs at a time, and stops everything in order on SIGTERM or
// SIGINT.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/core"
	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/logs"
	"github.com/liangbai2333/polynet/internal/osnet"
	"github.com/liangbai2333/polynet/internal/privilege"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
	"github.com/liangbai2333/polynet/internal/update"
)

// Options configure Run.
type Options struct {
	// Dev runs the daemon as the current user, with every file under the
	// user's configuration directory (config.DefaultPaths). Logs are also
	// written to Stderr.
	Dev bool

	// Debug logs at debug level.
	Debug bool

	// Stderr receives the logs in dev mode, and otherwise only what is wrong with
	// the configuration file. Nil means os.Stderr.
	Stderr io.Writer

	// OpenTUN opens the local TUN, normally the function OpenTUN. It is
	// called only as root. If it is nil or returns errors.ErrUnsupported, the
	// daemon joins networks but forwards no packets. It has to be asked for
	// so that no test changes this machine by accident, even as root.
	OpenTUN TUNOpener

	// Ready is called once, when the daemon answers at the local API, also if it
	// only says there that it waits for a valid configuration file. Nil means that
	// nobody wants to know.
	Ready func()

	// Set by tests.
	paths  *config.Paths     // instead of config.DefaultPaths
	noSTUN bool              // core.Options.NoSTUN
	root   func() bool       // instead of privilege.Full
	trace  func(step string) // called before each step of stopping

	updates  func(*update.Options) // changes how the daemon takes new versions
	cleanUp  func() error          // instead of service.CleanUp, also if this is not the service
	service  func() bool           // instead of service.IsService
	cleanDNS func() error          // instead of the function cleanDNS
}

func (o Options) isRoot() bool {
	if o.root != nil {
		return o.root()
	}
	return privilege.Full()
}

func (o Options) isService() bool {
	if o.service != nil {
		return o.service()
	}
	return service.IsService()
}

// shutdownTimeout bounds stopping; after it, Run returns even if something
// is stuck, and the process exits. A service that is still running 20 seconds
// after it was told to stop is killed, by launchd or, on Windows, by the command
// that stops it. Tests shorten it.
var shutdownTimeout = 15 * time.Second

// lockName is the single-instance lock in the state directory. Network
// names cannot start with ".", so it is never a network's directory.
const lockName = ".lock"

// tsnetCredentials are the environment variables through which tsnet
// (tailscale.com v1.106.7, tsnet.Server's getAuthKey, getClientSecret,
// getClientID, getIDToken and getAudience) picks up credentials or
// obtains them: an auth key, an OAuth client secret, or workload identity
// federation. Polynet logs in only through the API, so Run removes them.
var tsnetCredentials = []string{
	"TS_AUTHKEY",
	"TS_AUTH_KEY",
	"TS_CLIENT_SECRET",
	"TS_CLIENT_ID",
	"TS_ID_TOKEN",
	"TS_AUDIENCE",
}

// Run runs the daemon until ctx is done or the process gets SIGTERM or
// SIGINT, then stops it and returns nil. It returns an error if the daemon
// cannot start, including when another daemon is running, if the local TUN or
// the local API breaks, or if stopping takes longer than shutdownTimeout. On
// Windows, Ctrl+C is SIGINT, and closing the terminal or shutting down is
// SIGTERM.
//
// With an invalid configuration file, the daemon says at the local API what is
// wrong with it, and starts once it is valid.
//
// As root, it forwards packets between this device and the networks. As
// another user, which needs Options.Dev, it only joins the networks.
func Run(ctx context.Context, opts Options) error {
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	if !opts.Dev && !opts.isRoot() {
		return errors.New("polynet daemon needs " + privilege.Rights + "; to run it as yourself, with its files in your own directory, add --dev")
	}
	cleared := clearCredentials()
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}
	paths, err := daemonPaths(opts)
	if err != nil {
		return err
	}

	// The socket is created in the configuration file's directory in dev
	// mode, so nobody else may write to it (ipc.Listen). That directory comes
	// first because on Windows the others are in it.
	for _, dir := range []string{filepath.Dir(paths.Config), paths.State, filepath.Dir(paths.Log)} {
		if err := files.PrivateDir(dir, opts.Dev); err != nil {
			return err
		}
	}
	lock, err := acquireLock(filepath.Join(paths.State, lockName))
	if err != nil {
		return err
	}
	defer lock.Close()

	level := slog.LevelInfo
	if opts.Debug {
		level = slog.LevelDebug
	}
	log, err := logs.Open(logs.Options{Path: paths.Log, Level: level})
	if err != nil {
		return fmt.Errorf("opening the log: %w", err)
	}
	logger := log.Logger()
	if opts.Dev {
		logger = slog.New(teeHandler{logger.Handler(), slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})})
	}
	logger.Info("polynet daemon starting", "version", Version(), "dev", opts.Dev, "pid", os.Getpid(), "config", paths.Config)
	logger.Debug("paths", "state", paths.State, "log", paths.Log, "socket", paths.Socket)
	if len(cleared) > 0 {
		logger.Warn("removed Tailscale credentials from the environment; log in with polynet login instead", "variables", strings.Join(cleared, ","))
	}
	// Only now: the lock keeps a second daemon away from the files.
	recordCrashes(paths.Log, logger)

	isService := opts.isService()
	ready := sync.OnceFunc(func() {
		if opts.Ready != nil {
			opts.Ready()
		}
	})
	report := func(invalid error) {
		logger.Error("waiting for a valid configuration file", "err", invalid)
		if !opts.Dev { // or else it is there already
			fmt.Fprintf(stderr, "%v\nPolynet starts once the file is valid.\n", invalid)
		}
	}
	// Waiting can take days. What the last daemon left if it was killed would lead
	// queries to an address where anybody can answer them.
	clean := func() {
		if !isService {
			return
		}
		f := opts.cleanDNS
		if f == nil {
			f = cleanDNS
		}
		if err := f(); err != nil {
			logger.Error("cannot remove what an earlier daemon left in the system's DNS settings", "err", err)
		}
	}
	cfg, err := loadConfig(ctx, paths, opts.Dev, report, ready, clean, logger)
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		logger.Info("polynet daemon stopped")
		return log.Close()
	}
	if err != nil {
		logger.Error("cannot start", "err", err)
		log.Close()
		return err
	}

	tun, err := openTUN(opts, cfg, logger)
	if err != nil {
		logger.Error("cannot start", "err", err)
		log.Close()
		return err
	}
	// The TUN is core's from here on: stopping core closes it.
	c := core.New(core.Options{
		Paths: paths, Log: log, Logger: logger, Version: Version(), NoSTUN: opts.noSTUN,
		DeviceName: osnet.DeviceName,
		TUN:        tun, LocalAddr: cfg.LocalAddr(), FakeipRange: cfg.FakeipPrefix(),
	})
	d := &daemon{opts: opts, paths: paths, isService: isService, log: log, logger: logger, core: c}
	if err := c.Start(ctx, cfg); err != nil {
		return d.fail(err)
	}
	l, err := ipc.Listen(paths.Socket)
	if err != nil {
		return d.fail(fmt.Errorf("listening on %s: %w", paths.Socket, err))
	}
	d.updates = d.newReceiver()
	d.srv = ipc.NewServer(backend{c, d.updates, filepath.Dir(paths.Config), opts.Dev}, opts.Dev, logger)
	served := make(chan error, 1)
	go func() { served <- d.srv.Serve(l) }()
	logger.Info("polynet daemon ready", "socket", paths.Socket)
	ready()
	go d.cleanUp(ctx)

	var reason error
	select {
	case <-ctx.Done():
		logger.Info("polynet daemon stopping")
	case err := <-served:
		reason = fmt.Errorf("serving the local API: %w", err)
		logger.Error("polynet daemon stopping", "err", reason)
	case err := <-c.ForwardingFailed():
		reason = fmt.Errorf("forwarding packets: %w", err)
		logger.Error("polynet daemon stopping", "err", reason)
	}
	return errors.Join(reason, d.stop())
}

// daemon is a started daemon, for stopping it.
type daemon struct {
	opts      Options
	paths     config.Paths
	isService bool // see service.IsService
	log       *logs.Log
	logger    *slog.Logger
	core      *core.Core

	// Both are nil until the API is set up.
	updates *update.Receiver
	srv     *http.Server
}

// stop stops the API, the core (forwarding, then the networks and the
// EasyTier host), the log, and removes the socket, in that order. If that
// takes longer than shutdownTimeout, it removes the socket and returns an
// error without waiting further. Should the TUN still be open then, the
// system removes it when the process exits.
func (d *daemon) stop() error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- d.stopSteps(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		d.logger.Error("polynet daemon took too long to stop; exiting anyway", "timeout", shutdownTimeout)
		if d.srv != nil {
			d.removeSocket()
		}
		return fmt.Errorf("stopping took longer than %v", shutdownTimeout)
	}
}

func (d *daemon) stopSteps(ctx context.Context) error {
	var errs []error
	if d.srv != nil {
		d.trace("api")
		if err := d.srv.Close(); err != nil {
			errs = append(errs, fmt.Errorf("stopping the local API: %w", err))
		}
		// Nobody can send a program any more, so this does not take long.
		d.updates.Close(ctx)
	}
	d.trace("core")
	if err := d.core.Close(ctx); err != nil {
		errs = append(errs, fmt.Errorf("stopping the networks: %w", err))
	}
	d.logger.Info("polynet daemon stopped")
	d.trace("log")
	if err := d.log.Close(); err != nil {
		errs = append(errs, fmt.Errorf("closing the log: %w", err))
	}
	if d.srv != nil {
		d.trace("socket")
		d.removeSocket()
	}
	return errors.Join(errs...)
}

// fail stops a daemon that could not finish starting and returns err.
func (d *daemon) fail(err error) error {
	d.logger.Error("cannot start", "err", err)
	return errors.Join(err, d.stop())
}

func (d *daemon) removeSocket() {
	if err := ipc.Remove(d.paths.Socket); err != nil {
		d.logger.Error("cannot remove the socket", "err", err)
	}
}

func (d *daemon) trace(step string) {
	if d.opts.trace != nil {
		d.opts.trace(step)
	}
}

func daemonPaths(opts Options) (config.Paths, error) {
	if opts.paths != nil {
		return *opts.paths, nil
	}
	return config.DefaultPaths(opts.Dev)
}

// clearCredentials removes tsnetCredentials from the environment and
// returns the names of those that were set.
func clearCredentials() []string {
	var cleared []string
	for _, name := range tsnetCredentials {
		if _, ok := os.LookupEnv(name); ok {
			os.Unsetenv(name)
			cleared = append(cleared, name)
		}
	}
	return cleared
}

// configError describes an invalid configuration file with all its
// problems, one per line. Problems never contain values from the file. It returns
// nil for no error.
func configError(path string, err error) error {
	if err == nil {
		return nil
	}
	var pe *problem.Error
	if !errors.As(err, &pe) {
		return fmt.Errorf("reading the configuration file: %w", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "the configuration file %s is invalid:", path)
	for _, p := range pe.Problems {
		field := p.Params[problem.ParamField]
		if field == "" {
			field = "(file)"
		}
		fmt.Fprintf(&b, "\n  %s: %s", field, p.Params[problem.ParamReason])
		if detail := p.Params[problem.ParamDetail]; detail != "" {
			fmt.Fprintf(&b, ": %s", detail)
		}
	}
	return errors.New(b.String())
}
