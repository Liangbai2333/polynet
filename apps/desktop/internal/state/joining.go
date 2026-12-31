package state

import (
	"context"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

type JoinStep int

const (
	FillIn    JoinStep = iota
	Adding             // the daemon is adding the network
	LoggingIn          // to a tailnet
	// Cancelling: the user does not want the network after all, and it is being
	// removed.
	Cancelling
	Over
)

// Joining joins a network: what the user fills in, and the steps from there until
// the network can be shown (PolynetModel/Joining.swift).
type Joining struct {
	Form *ui.Store[model.Form]
	Step *ui.Signal[JoinStep]
	// Login is there from LoggingIn on.
	Login *Login

	app    *App
	cancel context.CancelFunc
	// known is closed once the app has heard of the network that the daemon has
	// added. Nil before and after that.
	network string
	known   chan struct{}
}

func (a *App) NewJoining(f model.Form) *Joining {
	return &Joining{Form: ui.NewStore(f), Step: ui.NewSignal(FillIn), app: a}
}

// Submit joins the network in the form. It does nothing if something in the form
// has to change first.
//
// The app keeps it until it has worked or the user does not want it any more:
// meanwhile the window can be closed and opened again.
func (j *Joining) Submit() {
	a := j.app
	if j.Step.Peek() != FillIn {
		return
	}
	others := a.NetworkNames()
	j.Form.Update(func(f *model.Form) { f.Check(others) })
	f := j.Form.Peek()
	if _, mistaken := f.FirstMistake(); mistaken {
		return
	}
	network, settings := f.Network(), f.Settings()
	ctx, cancel := context.WithCancel(a.ctx)
	j.cancel = cancel
	a.Joining.Set(j)
	j.Step.Set(Adding)
	a.Go(func() {
		defer cancel()
		j.join(ctx, network, settings, others)
	})
}

// Cancel stops joining. The network is removed again, unless the user has logged
// in meanwhile.
func (j *Joining) Cancel() {
	if s := j.Step.Peek(); s == Adding || s == LoggingIn {
		j.Step.Set(Cancelling)
		j.cancel()
	}
}

// join ends early if the context does.
func (j *Joining) join(ctx context.Context, network string, settings model.Settings, others []string) {
	a := j.app
	// Not with ctx: it has to be known whether the daemon has the network now.
	if err := a.Daemon.Add(a.ctx, network, settings); err != nil {
		j.refuse(ctx, model.AsDaemonError(err), others)
		return
	}
	var l *Login
	a.Post(func() {
		j.forget() // the daemon has the password now
		if settings.Tailscale != nil && ctx.Err() == nil {
			l = newLogin(a, network, &settings.Tailscale.ControlURL)
			j.Login = l
			j.Step.Set(LoggingIn)
		}
	})
	if l != nil && l.run(ctx) {
		ctx = a.ctx // it is too late to cancel
	}
	// A network that the app does not know yet has no page.
	known := make(chan struct{})
	a.Post(func() {
		j.network, j.known = network, known
		a.lookForNetwork()
	})
	select {
	case <-known:
	case <-ctx.Done():
	}
	// The user may have logged in while they cancelled. Then the network stays,
	// because the tailnet has this computer now.
	if ctx.Err() != nil && !a.isLoggedIn(network) {
		j.end("", a.Daemon.Remove(a.ctx, network))
		return
	}
	j.end(network, nil)
}

// refuse shows the form again, with everything that the user has filled in,
// unless they do not want the network any more.
func (j *Joining) refuse(ctx context.Context, err *model.DaemonError, others []string) {
	if ctx.Err() != nil {
		j.end("", nil)
		return
	}
	j.app.Post(func() {
		j.Form.Update(func(f *model.Form) { f.Refuse(err, others) })
		j.Step.Set(FillIn)
		j.app.leaveForm()
	})
}

// end shows the network that was joined, or closes the sheet if there is none.
// With an error, it could not be removed.
func (j *Joining) end(joined string, err error) {
	a := j.app
	a.Post(func() {
		j.forget()
		j.Step.Set(Over)
		a.Joining.Set(nil)
		if a.Sheet.Peek().Kind == JoinSheet { // something else may have taken its place
			if joined != "" {
				a.Page.Set(Page{Kind: NetworkPage, Network: joined})
			}
			a.Sheet.Set(Sheet{})
		}
		if err != nil {
			a.Failure.Set(model.AsDaemonError(err))
		}
	})
}

func (j *Joining) forget() { j.Form.Update((*model.Form).Forget) }

// Leave: the form is not shown any more. The password goes, unless the form was
// sent. Then it is still of use.
func (j *Joining) Leave() {
	if j.app.Joining.Peek() != j {
		j.forget()
	}
}

// leaveForm forgets the form that was sent and is there again, if the user has
// closed it since then or opened something else.
func (a *App) leaveForm() {
	if j := a.Joining.Peek(); j != nil && j.Step.Peek() == FillIn && a.Sheet.Peek().Kind != JoinSheet {
		a.Joining.Set(nil)
		j.forget()
	}
}

// lookForNetwork: what the daemon says has changed, or the network that is being
// joined is there now.
func (a *App) lookForNetwork() {
	j := a.Joining.Peek()
	if j == nil || j.known == nil {
		return
	}
	if _, ok := a.Connection.Peek().Status.Network(j.network); ok {
		close(j.known)
		j.known = nil
	}
}

// NetworkNames are the names that are taken, in the order of the configuration.
func (a *App) NetworkNames() (names []string) {
	for _, n := range a.Connection.Peek().Status.Networks {
		names = append(names, n.Name)
	}
	return names
}

// isLoggedIn asks the daemon, which may know more than the app.
func (a *App) isLoggedIn(network string) bool {
	for status, err := range a.Daemon.WatchStatus(a.ctx) {
		n, _ := status.Network(network)
		return err == nil && n.Kind == model.Tailscale && (n.State == model.Connected || n.State == model.Connecting)
	}
	return false
}
