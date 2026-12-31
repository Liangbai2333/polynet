package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/release"
	"github.com/liangbai2333/polynet/apps/desktop/internal/state"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// updateNotice is what the sidebar says about new versions of Polynet. The zero one is
// nothing.
type updateNotice struct {
	asks  bool            // whether to look for them
	newer release.Version // there is one
}

var noticeColor = s.LightDark(s.RGBA(0, 0, 0, .07), s.RGBA(255, 255, 255, .08))

// updateNotice is above the button at the bottom of the sidebar. It looks like the
// notice about the background service on the Mac (Pages/Service/ServicePage.swift).
func (v *View) updateNotice() {
	is := ui.NewMemo(func() updateNotice {
		if newer := v.Updates.Newer(); newer != (release.Version{}) {
			return updateNotice{newer: newer}
		}
		return updateNotice{asks: v.Updates.Asks()}
	})
	away := s.Of(s.Opacity(0), s.Y(12))
	ui.Show(func() bool { return is.Get() != updateNotice{} }, func() {
		ui.Box().Style(s.NoShrink(true), s.Padding(8, 10, 9, 10), s.MarginBottom(6), s.Radius(8), s.Background(noticeColor),
			ui.Animate(&ui.Transition{Animation: short, Opacity: true, Pose: true, Height: true}), s.Enter(away), s.Exit(away)).Children(func() {
			ui.DynamicOn(is.Get, func(n updateNotice) {
				ui.Column().Style(swaps, s.Gap(1)).Children(func() {
					if n.asks {
						noticeTexts(text.UpdateAskTitle, text.UpdateAskDetail)
						noticeLinks(func() {
							noticeLink(text.UpdateAskYes, func() { v.Updates.SetDaily(true) })
							noticeLink(text.UpdateAskNo, func() { v.Updates.SetDaily(false) })
						})
						return
					}
					noticeTexts(func() string { return text.UpdateAvailableTitle(n.newer.String()) }, text.UpdateAvailableDetail)
					noticeLinks(func() {
						noticeLink(text.UpdateDownload, v.Updates.Download)
						noticeLink(text.UpdateLater, v.Updates.Later)
					})
				})
			})
		})
	})
}

func noticeTexts(title, detail func() string) {
	ui.Text(title).Style(emphasized, paragraph, s.Pretty(true))
	ui.Text(detail).Style(caption, muted, paragraph, s.Pretty(true))
}

// noticeLinks are below each other if a font is too wide for both.
func noticeLinks(links func()) {
	ui.Row().Style(s.Wrap(true), s.GapX(8), s.GapY(4), s.MarginTop(5)).Children(links)
}

func noticeLink(title func() string, click func()) {
	textLink(title, click).Style(s.FontWeight(s.Regular), s.NoShrink(true))
}

// updateAnswer says what came of a check that the user has asked for.
func (v *View) updateAnswer() {
	read := func() { v.Updates.Answer.Set(state.NoAnswer) }
	ok := func() { mainButton(text.Ok).OnClick(read).AutoFocus() }
	ui.DialogFor(v.Updates.Answer, func(a state.UpdateAnswer, panel ui.Element) {
		switch a {
		case state.IsNewest:
			message(panel, text.UpdateNoneTitle, func() string { return text.UpdateNoneMessage(v.Updates.Current.String()) }, ok)
		case state.CheckFailed:
			message(panel, text.UpdateCheckFailedTitle, text.UpdateCheckFailedMessage, ok)
		case state.NewerExists:
			newer := ui.Untrack(v.Updates.Newer).String()
			message(panel, func() string { return text.UpdateAvailableTitle(newer) }, nil, func() {
				button(text.UpdateLater).OnClick(func() { v.Updates.Later(); read() })
				mainButton(text.UpdateDownload).OnClick(func() { v.Updates.Download(); read() }).AutoFocus()
			})
		}
	})
}

// about says what Polynet is, and which version.
func (v *View) about() {
	ui.Dialog(v.About, func(panel ui.Element) {
		panel.Style(messageLook).Label(text.AboutApp)
		ui.Row().Style(row, s.Gap(14)).Children(func() {
			appIcon(52)
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
				ui.Text(text.AppName).Style(sheetTitle).Role(ui.RoleHeading)
				ui.Text(func() string { return text.AboutVersion(v.Version) }).Style(body, muted, paragraph).Selectable()
			})
		})
		ui.Text(text.AboutNotAffiliated).Style(caption, muted, paragraph, s.MarginTop(8))
		if v.OpenLicenses != nil {
			ui.Row().Style(s.MarginTop(4)).Children(func() {
				// The size of caption, which would take the color of a link away.
				textLink(text.AboutLicenses, v.ShowLicenses).Style(s.FontSize(11), s.FixedLineHeight(15), s.FontWeight(s.Regular))
			})
		}
		sheetButtons(func() { mainButton(text.Ok).OnClick(func() { v.About.Set(false) }).AutoFocus() })
	})
}
