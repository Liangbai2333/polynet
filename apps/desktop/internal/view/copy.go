package view

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

var copyIcon, checkIcon = icon("copy"), icon("check")

// copyMoment is how long a button says that it has copied.
const copyMoment = 1500 * time.Millisecond

// copying copies a text, and says for a moment that it did
// (Components/CopyButton.swift).
func copying(value func() string) (copied *ui.Signal[bool], click func()) {
	copied = ui.NewSignal(false)
	stop := func() {}
	return copied, func() {
		c := ui.Current()
		c.WriteClipboard(value())
		c.Announce(text.Copied())
		copied.Set(true)
		stop() // a second click starts the moment again
		stop = c.After(copyMoment, func() { copied.Set(false) })
	}
}

// copyButton is only an icon. The title says what it copies.
func copyButton(value, title func() string) ui.Element {
	copied, click := copying(value)
	return ui.ButtonBase().Label(title).Tooltip(title).OnClick(click).
		Style(s.Size(16), s.NoShrink(true), s.HitSlop(4), s.Radius(4), s.TextColor(mutedColor), s.Pressed(s.Opacity(.6))).Children(func() {
		ui.Icon(func() *ui.SVG {
			if copied.Get() {
				return checkIcon
			}
			return copyIcon
		}).Style(s.Size(16)).ContentTransition(ui.ContentTransition{Animation: short})
	})
}

// copyTextButton is a button with the title on it.
func copyTextButton(value, title func() string) ui.Element {
	copied, click := copying(value)
	// Both texts are there, so that the button keeps its width.
	place := s.Of(s.ColumnStart(1), s.RowStart(1), s.SingleLine(true), ui.Animate(&ui.Transition{Animation: short, Opacity: true}))
	return button("").Label(title).OnClick(click).Style(s.TextColor(textColor)).Children(func() {
		ui.Box().Style(s.Columns(s.Tracks(s.FitContent())), s.JustifyItems(s.Center)).AccessHidden(true).Children(func() {
			ui.Text(title).Style(place, s.When(copied, s.Opacity(0)))
			ui.Text(text.Copied).Style(place, s.When(func() bool { return !copied.Get() }, s.Opacity(0)))
		})
	})
}

// copyLine is a row in a card with something that can be copied, like an
// address. The detail may be nil; copy is the name of the button.
type copyLine struct{ title, detail, value, copy func() string }

func copyRow(l copyLine) {
	// A long value leaves room for what it is.
	most := s.Percent(75)
	if l.detail != nil {
		most = s.Percent(50)
	}
	infoRow(l.title, l.detail, func() {
		ui.Row().Style(row, s.Gap(4), s.MaxWidth(most)).Children(func() {
			copyButton(l.value, l.copy)
			ui.Text(l.value).Style(body, muted, s.Shrink(1)).TruncateMiddle()
		})
	})
}
