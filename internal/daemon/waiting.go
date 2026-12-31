package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/liangbai2333/polynet/internal/config"
	"github.com/liangbai2333/polynet/internal/files"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/problem"
)

// configInterval is how often a daemon that waits for its configuration file
// looks at it. Tests shorten it.
var configInterval = 2 * time.Second

// loadConfig returns the configuration. If the file is not valid, it waits until
// it is: meanwhile the local API answers every call with the problems, and nothing
// else has been started. It calls report with the problems, first and whenever
// they change, and ready once the API answers. When loadConfig returns, nothing is
// left of that API.
//
// If it has to wait, it also calls clean, once. That can take seconds, so the API
// does not wait for it: the system, and whoever installs this version, want to hear
// from it soon. But loadConfig does before it returns, because what comes next sets
// up what clean removes.
//
// Any other error of the file ends it, also while it waits, and so does ctx, whose
// error it returns then, without waiting for clean.
func loadConfig(ctx context.Context, paths config.Paths, dev bool, report func(error), ready, clean func(), logger *slog.Logger) (_ *config.Config, err error) {
	file := watch(paths.Config) // before reading it, so that no change is missed
	cfg, err := config.Load(paths.Config)
	invalid, ok := errors.AsType[*problem.Error](err)
	if !ok {
		return cfg, configError(paths.Config, err)
	}
	report(configError(paths.Config, invalid))
	var current atomic.Pointer[problem.Error]
	current.Store(invalid)

	cleaned := make(chan struct{})
	go func() {
		defer close(cleaned)
		clean()
	}()
	defer func() {
		select {
		case <-cleaned:
		case <-ctx.Done():
			err = ctx.Err()
		}
	}()

	l, err := ipc.Listen(paths.Socket)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", paths.Socket, err)
	}
	srv := ipc.NewWaitingServer(func() []problem.Problem { return current.Load().Problems }, dev, logger)
	served := make(chan struct{})
	var serveErr error
	go func() {
		defer close(served)
		serveErr = srv.Serve(l)
	}()
	defer func() {
		srv.Close()
		<-served
		if err := ipc.Remove(paths.Socket); err != nil {
			logger.Error("cannot remove the socket", "err", err)
		}
	}()
	ready()

	ticks := time.NewTicker(configInterval)
	defer ticks.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-served:
			return nil, fmt.Errorf("serving the local API: %w", serveErr)
		case <-ticks.C:
		}
		if !file.changed() {
			continue
		}
		if err := keepPrivate(filepath.Dir(paths.Config), dev); err != nil {
			return nil, err
		}
		cfg, err := config.Load(paths.Config)
		invalid, ok := errors.AsType[*problem.Error](err)
		if !ok {
			return cfg, configError(paths.Config, err)
		}
		report(configError(paths.Config, invalid))
		current.Store(invalid)
	}
}

// keepPrivate makes the configuration private again on Windows. A file that an
// administrator has moved there still lets those in that it did before, and its
// folder does not keep them out.
func keepPrivate(dir string, dev bool) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	return files.PrivateDir(dir, dev)
}

// watched is a file that somebody is about to change.
type watched struct {
	path string
	read glance // what it was when it was last to be read
	last glance
}

func watch(path string) *watched {
	now := look(path)
	return &watched{path, now, now}
}

// changed reports whether to read the file again. Call it every now and then: it
// waits until the file stays as it is from one call to the next. Before that,
// somebody may be in the middle of writing it, and an empty file, or none, is a
// valid configuration without networks.
func (w *watched) changed() bool {
	now := look(w.path)
	settled := now.same(w.last)
	w.last = now
	if !settled || now.same(w.read) {
		return false
	}
	w.read = now
	return true
}

// glance is what tells whether a file has changed, without reading it.
type glance struct {
	info os.FileInfo // nil if there is an error
	err  error
}

func look(path string) glance {
	info, err := os.Stat(path)
	if err != nil {
		return glance{err: err}
	}
	// Otherwise Windows would only be asked which file this is when it is compared,
	// and there can be another one by then.
	os.SameFile(info, info)
	return glance{info: info}
}

func (g glance) same(other glance) bool {
	if g.err != nil || other.err != nil {
		return g.err != nil && other.err != nil && g.err.Error() == other.err.Error()
	}
	return os.SameFile(g.info, other.info) && g.info.Size() == other.info.Size() && g.info.ModTime().Equal(other.info.ModTime())
}
