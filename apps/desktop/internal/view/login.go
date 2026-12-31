package view

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
	"github.com/liangbai2333/polynet/internal/problem"
)

// loginSheet logs in to a tailnet that is there already (Pages/LoginSheet.swift).
func (v *View) loginSheet(panel ui.Element, network string) {
	ctx, stop := context.WithCancel(context.Background())
	ui.OnCleanup(stop)
	v.sheetWithCancel(panel, v.closeSheet)
	panel.Label(text.LoginTitle)
	v.login(v.LogIn(ctx, network), func() bool { return false }, v.closeSheet)
}

// login is what the user sees while they log in in the browser
// (Pages/Joining/LoginView.swift).
func (v *View) login(l *state.Login, cancelling func() bool, cancel func()) {
	phase := l.Phase.Get
	ui.DynamicOn(func() bool { return phase().Step == state.LoginConnected }, func(connected bool) {
		if connected {
			ui.Column().Style(swaps).Children(func() { v.loginDone(l.Network) })
			return
		}
		// The focus is not on a button: Enter should not cancel what goes on by itself.
		page := ui.Column().Style(swaps).Focusable().TabStop(false).AutoFocus(ui.FocusOptions{NoRing: true})
		page.Role(ui.RoleGroup).Label(func() string { return loginTitle(phase(), l.Network) }).Children(func() {
			ui.DynamicOn(func() string { return loginTitle(phase(), l.Network) }, func(title string) {
				ui.Text(title).Style(sheetTitle, swaps).Role(ui.RoleHeading)
			})
			ui.Column().Style(s.MinHeight(18), s.MarginBottom(16)).Role(ui.RoleStatus).Children(func() {
				ui.DynamicOn(func() string { return loginMessage(phase()) }, func(message string) { ui.Text(message).Style(body, muted, paragraph, swaps) })
			})
			loginCard(phase, l.Network)
			ui.Row().Style(row, s.Gap(8), s.Justify(s.End)).Children(func() {
				button(text.Cancel).OnClick(cancel).Disabled(cancelling)
				ui.DynamicOn(func() loginAction { return actionFor(phase().Step) }, func(a loginAction) {
					switch a {
					case canRetry:
						ui.Shortcut(0, ui.KeyEnter, l.Retry)
						mainButton(text.Retry).OnClick(l.Retry).Disabled(cancelling)
					case canReopen:
						button(text.LoginReopen).OnClick(l.Reopen).Disabled(func() bool { return cancelling() || !phase().HasPage() })
					}
				})
			})
		})
	})
}

// loginAction is what the user can do besides cancelling.
type loginAction int

const (
	nothingToDo loginAction = iota
	canRetry
	canReopen
)

func actionFor(step state.LoginStep) loginAction {
	switch step {
	case state.LoginFailed, state.LoginUnsafeLink, state.LoginSlow:
		return canRetry
	case state.LoginConnecting:
		return nothingToDo
	}
	return canReopen
}

func loginTitle(p state.LoginPhase, network string) string {
	switch p.Step {
	case state.LoginFailed, state.LoginUnsafeLink:
		return text.NetworkLoginFailedTitle()
	case state.LoginConnecting, state.LoginConnected:
		return text.NetworkConnectingTitle(network)
	}
	return text.LoginTitle()
}

func loginMessage(p state.LoginPhase) string {
	switch p.Step {
	case state.LoginSlow:
		return text.LoginSlow()
	case state.LoginOffline:
		return text.LoginOffline()
	case state.LoginOpened:
		return text.LoginOpened()
	case state.LoginReplaced:
		return text.LoginReplaced()
	case state.LoginNotOpened:
		return text.LoginNotOpened()
	case state.LoginConnecting, state.LoginConnected:
		return text.LoginConnecting()
	case state.LoginUnsafeLink:
		return text.LoginUnsafeLink()
	case state.LoginFailed:
		return errorText(p.Err)
	case state.LoginInterrupted:
		return text.LoginInterrupted()
	}
	return text.LoginPreparing()
}

// loginCard has the link to log in with, or what exactly went wrong.
func loginCard(phase func() state.LoginPhase, network string) {
	type content struct {
		link, unsafeLink, detail string
		nothing                  bool
	}
	ui.DynamicOn(func() content {
		switch p := phase(); {
		case p.HasPage():
			return content{link: p.Link}
		case p.Step == state.LoginUnsafeLink:
			return content{unsafeLink: p.Link}
		case p.Step == state.LoginFailed:
			detail := loginDetail(p.Err)
			return content{detail: detail, nothing: detail == ""}
		}
		return content{}
	}, func(c content) {
		if c.nothing {
			return
		}
		ui.Row().Style(row, card, swaps, s.Gap(12), s.MinHeight(40), s.Padding(0, 8, 0, 14), s.MarginBottom(18)).Children(func() {
			switch {
			case c.link != "":
				// Everyone knows that it is https, but not that it is not.
				ui.Text(strings.TrimPrefix(c.link, "https://")).Style(body, muted, s.Grow(1), s.Basis(0), s.MinWidth(0)).TruncateMiddle().Selectable()
				copyTextButton(func() string { return c.link }, text.LoginCopyLink)
			case c.unsafeLink != "":
				ui.Text(c.unsafeLink).Style(body, muted, s.Grow(1), s.Basis(0), s.MinWidth(0)).TruncateMiddle().Selectable()
			case c.detail != "":
				ui.Text(c.detail).Style(body, muted, paragraph, s.MaxLines(6), s.PaddingY(11), s.Grow(1), s.Basis(0), s.MinWidth(0)).Selectable()
			default:
				ui.Spinner().Label(func() string { return loginTitle(phase(), network) })
			}
		})
	})
}

// loginDetail is what the control server says about a login that it refused, in
// English. It may be empty.
func loginDetail(err *model.DaemonError) string {
	if err.Kind != model.Refused || len(err.Problems) == 0 || err.Problems[0].Code != problem.LoginFailed {
		return ""
	}
	return err.Problems[0].Params[problem.ParamDetail]
}

// loginDone shows for a moment that the network has connected, before its page
// does: the dot of the network comes on (Components/ConnectedIcon.swift).
func (v *View) loginDone(network string) {
	on := ui.NewSignal(false)
	ui.Current().After(150*time.Millisecond, func() { on.Set(true) }) // not before the user can see it
	// As large as before, so that the sheet does not jump.
	ui.Column().Style(s.Height(140), s.Align(s.Center), s.Justify(s.Center), s.Gap(14)).Children(func() {
		liveIcon(func() (dots []bool) {
			for _, n := range v.Status().Networks {
				if n.Condition() == model.IsConnected && (n.Name != network || on.Get()) {
					dots = append(dots, true)
				}
			}
			return dots
		}, 52)
		ui.Text(func() string { return text.LoginConnectedTitle(network) }).Style(sheetTitle, s.MaxWidth(s.Fill)).TruncateMiddle().Role(ui.RoleStatus)
	})
}
