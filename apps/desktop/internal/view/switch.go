package view

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// pauseSwitch turns a network off and on (Components/PauseToggle.swift).
func (v *View) pauseSwitch(n *ui.Store[model.Network]) {
	name := n.Peek().Name
	v.daemonSwitch(func() bool { return !n.Get().Paused }, func(ctx context.Context, on bool) error {
		return v.Daemon.SetPaused(ctx, name, !on)
	}).Label(func() string { return text.NetworkEnabled(name) })
}

// statusPatience is how long the daemon may take to say what it has just
// changed. It answers a request first, and the new status comes a moment later.
const statusPatience = time.Second

// daemonSwitch is on while is says so. It shows what the user chose at once, and
// what the daemon says as soon as that is about the same.
func (v *View) daemonSwitch(is func() bool, set func(ctx context.Context, on bool) error) ui.Element {
	c := ui.Current()
	on := ui.NewSignal(ui.Untrack(is))
	asking, asked := false, false // what for
	// Set once the daemon has done it, until its status says so.
	var stopWaiting func()
	settle := func() {
		if stopWaiting != nil {
			stopWaiting()
			stopWaiting = nil
		}
		asking = false
		on.Set(is())
	}
	ui.Watch(is, func(now, _ bool) {
		if !asking || stopWaiting != nil && now == on.Peek() {
			settle()
		}
	})
	ui.Watch(on.Get, func(want, _ bool) {
		if asking {
			// It cannot be disabled meanwhile: then it would lose the focus, and who uses
			// the keyboard would start again at the top.
			on.Set(asked)
			return
		}
		if want == is() {
			return
		}
		asking, asked = true, want
		v.Do(func(ctx context.Context) error { return set(ctx, want) }, func(err error) {
			if err != nil {
				v.Failure.Set(model.AsDaemonError(err))
			}
			if err != nil || is() == want {
				settle()
				return
			}
			stopWaiting = c.After(statusPatience, settle)
		})
	})
	return ui.Switch(on, "")
}
