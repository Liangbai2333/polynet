package view

import (
	"reflect"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// network is one network (Pages/NetworkPage.swift). The header stays when the
// page shows something else, because the user may have done that with its switch.
func (v *View) network(name string) {
	n := v.follow(name)
	content := ui.NewMemo(func() model.Content { return n.Get().Content(v.Status().Offline) })
	page(func() {
		// As high as the window, so that a message is in the middle of it.
		ui.Column().Style(s.MinHeight(s.Fill), s.NoShrink(true)).Children(func() {
			v.networkHeader(n)
			ui.DynamicOn(func() model.Content {
				if c := content.Get(); c.Kind != model.ContentDetails {
					return c
				}
				return model.Content{} // the details follow the network themselves
			}, func(c model.Content) {
				ui.Column().Style(swaps, s.Grow(1), s.NoShrink(true)).Children(func() {
					if c.Kind != model.ContentDetails {
						v.networkMessage(n, c)
						return
					}
					serversLost(content)
					v.networkDetails(n)
				})
			})
		})
	})
}

// follow is a network as a store of its own. If somebody removes the network, it
// stays as it was, for the moment until its page is gone.
func (v *View) follow(name string) *ui.Store[model.Network] {
	find := func() model.Network { n, _ := v.Listed().Network(name); return n }
	n := ui.NewStore(ui.Untrack(find))
	ui.WatchFunc(find, func(now, _ model.Network) {
		if now.Name != "" {
			n.Set(now)
		}
	}, func(a, b model.Network) bool { return reflect.DeepEqual(a, b) })
	return n
}

func (v *View) networkHeader(n *ui.Store[model.Network]) {
	name := n.Peek().Name
	needsLogin := n.Select(func(n *model.Network) bool { return n.Condition() == model.NeedsUserLogin })
	ui.Box().Style(s.PaddingBottom(16), s.NoShrink(true)).Children(func() {
		pageHeader(func() { kindLogo(n.Peek().Kind) }, func() string { return name }, func() string {
			n, m := n.Get(), v.Traffic.Get()
			state := n.Kind.Name() + " · " + conditionText(n.Condition())
			if n.Condition() == model.IsConnected && m.Latest != nil {
				return state + " · " + speedText(m.NetworkSpeed(name))
			}
			return state
		}, func() {
			v.networkMenu(n)
			// Until the user logs in there is nothing to turn on.
			ui.Show(func() bool { return !needsLogin.Get() }, func() { v.pauseSwitch(n) })
		}, s.When(needsLogin, s.TextColor(textColor)))
	})
}

// opens is for a button that opens a sheet about a network.
func (v *View) opens(kind state.SheetKind, network string) func() {
	return func() { v.Sheet.Set(state.Sheet{Kind: kind, Network: network}) }
}

var moreIcon = icon("more")

// networkMenu is what else can be done with a network.
func (v *View) networkMenu(n *ui.Store[model.Network]) {
	name := n.Peek().Name
	button("").Label(text.MoreActions).Tooltip(text.MoreActions).Style(s.Size(32, 24), s.Padding(0), s.Radius(12)).
		Children(func() { ui.Icon(moreIcon).Style(s.Size(16), s.TextColor(textColor)) }).
		PopoverMenuButton(func(m *ui.Menu) {
			n := n.Get()
			m.Item(text.ChangeSettings()).OnClick(v.opens(state.SettingsSheet, name))
			m.Separator()
			if n.Kind == model.Tailscale {
				// The daemon cannot log out of a network that does not run.
				c := n.Condition()
				m.Item(text.LogOut()).Disabled(c == model.IsPaused || c == model.NeedsUserLogin).OnClick(v.opens(state.LogoutSheet, name))
				m.Separator()
			}
			m.Item(text.RemoveNetwork()).OnClick(v.opens(state.RemoveSheet, name))
		}, ui.PopoverMenuButtonOptions{Placement: ui.Placement{Align: s.End}})
}

// networkMessage is for a network without details to show.
func (v *View) networkMessage(n *ui.Store[model.Network], c model.Content) {
	name := n.Peek().Name
	about := func(title func(network string) string) func() string { return func() string { return title(name) } }
	open := func(title func() string, kind state.SheetKind) func() {
		return func() {
			click := v.opens(kind, name)
			mainButton(title).OnClick(click)
			ui.Shortcut(0, ui.KeyEnter, click)
		}
	}
	logIn, change := open(text.NetworkLogIn, state.LoginSheet), open(text.ChangeSettings, state.SettingsSheet)
	switch c.Kind {
	case model.ContentPaused:
		emptyState(about(text.NetworkPausedTitle), text.NetworkPausedMessage, nil)
	case model.ContentConnecting:
		emptyState(about(text.NetworkConnectingTitle), text.NetworkConnectingMessage, nil)
	case model.ContentOffline:
		emptyState(text.OfflineTitle, text.OfflineMessage, nil)
	case model.ContentNeedsLogin:
		emptyState(text.NetworkNeedsLoginTitle, text.NetworkNeedsLoginMessage, logIn)
	case model.ContentLoginExpired:
		emptyState(text.NetworkLoginExpiredTitle, text.NetworkLoginExpiredMessage, logIn)
	case model.ContentLoginFailed:
		emptyState(text.NetworkLoginFailedTitle, text.NetworkLoginFailedMessage, func() { withDetail(logIn, c.Detail) })
	case model.ContentNeedsApproval:
		emptyState(text.NetworkNeedsApprovalTitle, text.NetworkNeedsApprovalMessage, nil)
	case model.ContentCannotConnect:
		title := about(text.NetworkCannotConnectTitle)
		if c.FakeIP != (model.FakeIP{}) {
			emptyState(title, func() string { return fakeIPText(c.FakeIP) }, func() { copyDomain(c.FakeIP) })
			return
		}
		emptyState(title, func() string {
			if n.Get().Kind == model.EasyTier {
				return text.NetworkCannotConnectEasyTier()
			}
			return text.NetworkCannotConnectTailscale()
		}, change)
	case model.ContentStartFailed:
		emptyState(about(text.NetworkStartFailedTitle), text.NetworkStartFailedMessage, func() { withDetail(change, c.Detail) })
	}
}

func fakeIPText(ip model.FakeIP) string {
	return text.NetworkFakeIPMessage{Host: ip.Host, Address: ip.Address}.String()
}

func copyDomain(ip model.FakeIP) {
	copyTextButton(func() string { return ip.Host }, text.CopyDomain)
}

// withDetail is a button, and below it what exactly went wrong, in English as
// the daemon says it, for whoever can help.
func withDetail(button func(), detail string) {
	open := ui.NewSignal(false)
	ui.Column().Style(s.Align(s.Center), s.Gap(14)).Children(func() {
		ui.Row().Children(button)
		if detail == "" {
			return
		}
		ui.Column().Style(s.Width(360), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.ButtonBase().Label(text.ProblemDetails).Expanded(open).OnClick(func() { open.Set(!open.Peek()) }).
				Style(s.Gap(4), s.Radius(4), muted).Children(func() {
				ui.Text(text.ProblemDetails).Style(body, muted)
				disclosure(open.Get)
			})
			ui.Show(open, func() {
				ui.Row().Style(card, appears, s.Width(s.Fill), s.Align(s.Start), s.Gap(8), s.Padding(10)).Children(func() {
					ui.Text(detail).Style(caption, muted, paragraph, s.MaxLines(8), s.Grow(1), s.Basis(0), s.MinWidth(0)).Selectable()
					copyButton(func() string { return detail }, text.CopyDetails)
				})
			})
		})
	})
}

// serversLost is what still works in a network that has lost its servers. That
// it tries again is in the header.
func serversLost(content ui.Reader[model.Content]) {
	ui.Show(func() bool { return content.Get().ServersLost }, func() {
		cardOf(func() {
			ui.Text(text.NetworkServersLost).Style(body, paragraph, s.PaddingY(8))
			ui.DynamicOn(func() model.FakeIP { return content.Get().FakeIP }, func(ip model.FakeIP) {
				if ip == (model.FakeIP{}) {
					return
				}
				ui.Row().Style(row, s.Gap(12), s.PaddingY(8)).Children(func() {
					ui.Text(func() string { return fakeIPText(ip) }).Style(body, paragraph, s.Grow(1), s.Basis(0), s.MinWidth(0))
					copyDomain(ip)
				})
			})
		}).Style(appears, s.MarginBottom(12))
	})
}
