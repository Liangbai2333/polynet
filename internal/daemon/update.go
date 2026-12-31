package daemon

import (
	"context"
	"errors"
	"io"
	"time"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/liangbai2333/polynet/internal/core"
	pb "github.com/liangbai2333/polynet/internal/gen/polynet/v1"
	"github.com/liangbai2333/polynet/internal/ipc"
	"github.com/liangbai2333/polynet/internal/problem"
	"github.com/liangbai2333/polynet/internal/service"
	"github.com/liangbai2333/polynet/internal/update"
)

// backend is what the local API calls.
type backend struct {
	*core.Core
	updates   *update.Receiver
	configDir string
	dev       bool
}

func (b backend) Reload(ctx context.Context) error {
	if err := keepPrivate(b.configDir, b.dev); err != nil {
		return err
	}
	return b.Core.Reload(ctx)
}

func (b backend) UpdateDaemon(_ context.Context, signature []byte, program io.Reader) error {
	return b.updates.Receive(signature, program)
}

// newReceiver returns what takes later versions of the daemon. If the last one
// could not be installed, the status says so from here on.
func (d *daemon) newReceiver() *update.Receiver {
	opts := update.Options{
		State:     d.paths.State,
		Version:   Version(),
		Key:       update.Key(),
		Installed: d.isService,
		Failed:    func(f *update.Failure) { d.core.SetFailedUpdate(failedUpdate(f)) },
		Logger:    d.logger,
	}
	if d.opts.updates != nil {
		d.opts.updates(&opts)
	}
	return update.NewReceiver(opts)
}

// cleanUpAfter is when a daemon has run for long enough that it need not be
// replaced by the version before. The installation decides that within 30 seconds.
// Tests shorten it.
var cleanUpAfter = time.Minute

// cleanUp removes what an interrupted installation left, if this is the installed
// service.
func (d *daemon) cleanUp(ctx context.Context) {
	cleanUp := d.opts.cleanUp
	if cleanUp == nil {
		if !d.isService {
			return
		}
		cleanUp = service.CleanUp
	}
	ticks := time.NewTicker(cleanUpAfter)
	defer ticks.Stop()
	logged := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks.C:
		}
		err := cleanUp()
		if err == nil {
			return
		}
		// Another command that is busy may need what there is. Any other error can
		// be over the next time too, such as too many open files.
		if !errors.Is(err, service.ErrBusy) && !logged {
			d.logger.Error("cannot remove what is left of an installation", "err", err)
			logged = true
		}
	}
}

// failedUpdate returns f for the status. A later version wrote the result, and
// it may have fields and codes that this one does not know.
func failedUpdate(f *update.Failure) *ipc.FailedUpdate {
	if f == nil {
		return nil
	}
	out := &ipc.FailedUpdate{Version: f.Version}
	var res pb.ServiceResult
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(f.Result, &res); err != nil {
		return out // the installation was interrupted
	}
	out.Detail = res.Detail
	for _, p := range res.Problems {
		out.Problems = append(out.Problems, problem.Problem{Code: problem.Code(p.Code), Params: p.Params})
	}
	return out
}
