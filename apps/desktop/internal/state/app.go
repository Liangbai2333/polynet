// Package state has what the app knows and what the user is doing, as signals
// that the views follow. Everything in it belongs to the main thread; what
// takes time runs in goroutines through App.Do.
package state

import (
	"context"
	"reflect"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

// App is the state of the whole app, for all its windows.
type App struct {
	// Daemon is for what only one page needs, such as the latency of its device.
	// Its methods block: call them in Do.
	Daemon model.Daemon

	Connection ui.Store[model.Connection]
	// Traffic is up to date only while something uses it (UseTraffic).
	Traffic ui.Store[model.Meter]

	// Page, Sheet and Failure are where the user is in the main window. Pages and
	// the panel change them to go somewhere.
	Page  *ui.Signal[Page]
	Sheet *ui.Signal[Sheet]
	// Failure is why something that the user asked for did not happen. It is shown
	// once, over whatever is open.
	Failure *ui.Signal[*model.DaemonError]

	// Joining is the network that is being joined, from when its form is sent until
	// it has worked or the user does not want it any more. The sheet to join a
	// network goes on with this one. Nil if there is none.
	Joining *ui.Signal[*Joining]

	// About is whether the window says what Polynet is.
	About   *ui.Signal[bool]
	Updates *Updates

	// Shown is what the window and the panel show, before any choice of the user.
	Shown *ui.Memo[model.Shown]

	// OpenPage opens a page in the browser. It opens anything else as well, so only
	// openLink calls it, and Updates with a page of ours.
	OpenPage func(url string) error
	// OpenLicenses opens the licenses of the third-party software, a file of our
	// installer. Nil if it is not there, as with an app that was not installed.
	OpenLicenses func() error

	// Go starts a goroutine. Post runs a function on the main thread and waits for
	// it; there it runs at once. Tests have both call it at once.
	Go   func(func())
	Post func(func())
	// UsesTraffic is false in tests, which set Traffic themselves.
	UsesTraffic bool

	ctx         context.Context
	trafficUses int
	stopTraffic context.CancelFunc
}

// New makes the state of an app that has not asked the daemon anything yet. Post
// runs a function on the main thread; ctx ends with the app. Installed says whether
// the background service is on this computer, and has to be quick.
func New(ctx context.Context, d model.Daemon, installed func() bool, post func(func())) *App {
	a := &App{
		Daemon: d, Go: func(f func()) { go f() }, Post: post, UsesTraffic: true, ctx: ctx,
		Page: ui.NewSignal(Page{}), Sheet: ui.NewSignal(Sheet{}), Failure: ui.NewSignal[*model.DaemonError](nil),
		Joining: ui.NewSignal[*Joining](nil), About: ui.NewSignal(false),
	}
	a.Updates = newUpdates(a)
	ui.Watch(a.Sheet.Get, func(_, _ Sheet) { a.leaveForm() })
	ui.WatchFunc(a.Connection.Get, func(_, _ model.Connection) { a.lookForNetwork() }, nil)
	a.Shown = ui.NewMemoFunc(func() model.Shown { return model.Show(a.Connection.Get(), installed) },
		func(x, y model.Shown) bool { return reflect.DeepEqual(x, y) })
	return a
}

// Follow follows the daemon until the app ends.
func (a *App) Follow() {
	a.Go(func() {
		model.Follow(a.ctx, a.Daemon, func(c model.Connection) { a.Post(func() { a.Connection.Set(c) }) })
	})
}

// UseTraffic follows the traffic as long as the component lasts that calls it.
// Every window that shows some calls it.
func (a *App) UseTraffic() {
	if !a.UsesTraffic {
		return
	}
	if a.trafficUses++; a.trafficUses == 1 {
		ctx, cancel := context.WithCancel(a.ctx)
		a.stopTraffic = cancel
		a.Go(func() {
			model.FollowTraffic(ctx, a.Daemon, func(t model.Traffic) {
				a.Post(func() { a.Traffic.Set(a.Traffic.Peek().Add(t)) })
			})
		})
	}
	ui.OnCleanup(func() {
		if a.trafficUses--; a.trafficUses == 0 {
			a.stopTraffic()
		}
	})
}

// Status is what the daemon says. The views of networks read it.
func (a *App) Status() model.Status { return a.Shown.Get().Status }

// Listed is the status as lists show it: while this computer is offline, the
// networks are reconnecting.
func (a *App) Listed() model.Status { return a.Status().Reconnecting() }

// Do runs work, which may take long, and then done with its error on the main
// thread. Done may be nil. Work must not touch any signal.
func (a *App) Do(work func(ctx context.Context) error, done func(error)) {
	a.Go(func() {
		err := work(a.ctx)
		if done != nil && a.ctx.Err() == nil {
			a.Post(func() { done(err) })
		}
	})
}

// ShowLicenses is what the link to the licenses does.
func (a *App) ShowLicenses() {
	a.Do(func(context.Context) error { return a.OpenLicenses() }, func(err error) {
		if err != nil {
			a.Failure.Set(model.AsDaemonError(err))
		}
	})
}
