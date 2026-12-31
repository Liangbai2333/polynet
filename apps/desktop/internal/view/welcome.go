package view

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// welcome fills the window as long as there is no network: first only a button,
// then the kinds of networks to choose from (Pages/WelcomePage.swift).
func (v *View) welcome() {
	choosing := ui.NewSignal(false)
	ui.DynamicOn(choosing.Get, func(is bool) {
		if is {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), comesFrom(0, 16)).Children(func() {
				v.kindChoice(func() { choosing.Set(false) })
			})
			return
		}
		choose := func() { choosing.Set(true) }
		ui.Shortcut(0, ui.KeyEnter, choose)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), comesFrom(0, -16)).Children(func() {
			fullPage(text.WelcomeTitle, text.WelcomeMessage, func() { mainButton(text.JoinNetwork).OnClick(choose) })
		})
	})
}

// comesFrom is for what takes the place of something else, a step to somewhere:
// it comes from there, and goes back there. What goes is gone before the rest can
// be read, so that there are never two texts on top of each other.
func comesFrom(x, y float32) s.Attr {
	move := spring(350*time.Millisecond, 0)
	move.Delay = 100 * time.Millisecond
	away := s.Of(s.Opacity(0), s.X(x), s.Y(y))
	return s.Of(ui.Animate(&ui.Transition{Animation: move, Opacity: true, Pose: true, ExitDuration: 120 * time.Millisecond, ExitDelay: -1}),
		s.Enter(away), s.Exit(away))
}

// point is one thing to know about a kind of network.
type point struct {
	icon *ui.SVG
	text func() string
}

var (
	personIcon, screenIcon      = icon("person"), icon("screen")
	keyIcon, meshIcon, linkIcon = icon("key"), icon("mesh"), icon("link")
)

// kindChoice explains the kinds of networks to somebody who has none yet
// (Pages/Joining/KindChoice.swift).
func (v *View) kindChoice(back func()) {
	backButton(text.Back, back).Style(s.Position(s.Absolute), s.Left(0), s.Top(16))
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text(text.ChoiceTitle).Style(pageTitle, s.MarginBottom(6)).Role(ui.RoleHeading)
		ui.Text(text.ChoiceMessage).Style(body, muted, s.MarginBottom(24))
		ui.Row().Style(s.Gap(20), s.Align(s.Stretch)).Children(func() {
			v.kindCard(model.Tailscale, text.ChoiceTailscale, text.ChoiceTailscaleJoin,
				point{personIcon, text.ChoiceTailscaleAccount}, point{screenIcon, text.ChoiceTailscaleAdmin}, point{serverIcon, text.ChoiceTailscaleHeadscale})
			v.kindCard(model.EasyTier, text.ChoiceEasyTier, text.ChoiceEasyTierJoin,
				point{keyIcon, text.ChoiceEasyTierPassword}, point{meshIcon, text.ChoiceEasyTierDirect}, point{linkIcon, text.ChoiceEasyTierNode})
		})
	})
}

func (v *View) kindCard(k model.Kind, summary, join func() string, points ...point) {
	ui.Column().Style(card, s.Width(320), s.Padding(20), s.Gap(18), s.Align(s.Start)).Role(ui.RoleGroup).Label(k.Name()).Children(func() {
		ui.Row().Style(row, s.Gap(12)).Children(func() {
			kindLogo(k)
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text(k.Name()).Style(sheetTitle).Role(ui.RoleHeading)
				ui.Text(summary).Style(body, muted)
			})
		})
		ui.Column().Style(s.Gap(12)).Children(func() {
			for _, p := range points {
				ui.Row().Style(row, s.Gap(10)).Children(func() {
					ui.Icon(p.icon).Style(s.Size(18), s.NoShrink(true), s.TextColor(textColor))
					ui.Text(p.text).Style(body)
				})
			}
		})
		mainButton(join).OnClick(func() { v.Sheet.Set(state.Sheet{Kind: state.JoinSheet, Join: k}) })
	})
}
