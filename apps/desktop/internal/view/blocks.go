package view

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// What pages are made of (Components/Blocks.swift).

// page scrolls if it is longer than the window.
func page(content func()) {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.Padding(4, 20, 18, 20)).Children(content)
}

// pageHeader is the title of a page, with a line about its state. Icon and
// actions, which are at the end, may be nil. The style goes over that of the
// subtitle, which is not important otherwise.
func pageHeader(icon func(), title, subtitle func() string, actions func(), subtitleStyle ...s.Attr) {
	ui.Row().Style(row, s.Gap(14), s.MinHeight(49), s.NoShrink(true)).Children(func() {
		if icon != nil {
			icon()
		}
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Text(title).Style(pageTitle).Role(ui.RoleHeading).ContentTransition(rolling)
			ui.Text(subtitle).Style(body, muted).Style(subtitleStyle...).ContentTransition(rolling)
		})
		if actions != nil {
			ui.Row().Style(row, s.Gap(10), s.NoShrink(true)).Children(actions)
		}
	})
}

// sectionHeader is the title of a block on a page. Space is what is between it
// and the block above; trailing may be nil.
func sectionHeader(title func() string, space float32, trailing func()) {
	ui.Row().Style(row, s.Gap(6), s.PaddingTop(space), s.PaddingBottom(6), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(headline, s.Grow(1), s.Basis(0)).Role(ui.RoleHeading)
		if trailing != nil {
			trailing()
		}
	})
}

// cardOf is a block of rows with lines between them. Each child of content is a
// row.
func cardOf(content func()) ui.Element {
	return ui.Column().Style(card, s.PaddingX(14), s.NoShrink(true)).Children(func() {
		ui.Column().Style(s.Gap(1)).Dividers(s.Rule{Width: 1, Color: dividerColor}).Children(content)
	})
}

// infoRow is a row in a card: what it is on the left, its value or a control on
// the right. The detail may be nil. The style goes over that of the detail.
func infoRow(title, detail func() string, trailing func(), detailStyle ...s.Attr) {
	padding := float32(8)
	if detail != nil {
		padding = 9
	}
	ui.Row().Style(row, s.Gap(12), s.PaddingY(padding)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(body)
			if detail != nil {
				ui.Text(detail).Style(caption, muted).Style(detailStyle...)
			}
		})
		trailing()
	})
}

// fullPage fills the window, or the panel, when there is nothing else to show.
// The actions may be nil.
func fullPage(title, message func() string, actions func()) {
	underIcon(func() { notice(title, message, actions) })
}

// underIcon is a full page whose texts change while the app's icon stays.
func underIcon(content func()) {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(18)).Children(func() {
		appIcon(56)
		content()
	})
}

func notice(title, message func() string, actions func()) {
	ui.Column().Style(swaps, s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(title).Style(panelTitle).Role(ui.RoleHeading)
		ui.Text(message).Style(body, muted, paragraph, s.Pretty(true), s.TextAlign(s.Center), s.MaxWidth(320), s.MarginTop(3))
		if actions != nil {
			ui.Row().Style(row, s.Gap(8), s.MarginTop(17)).Children(actions)
		}
	})
}

// button and mainButton are the buttons of the app, all as high. The main one is
// what the user most likely wants.
func button[V ui.StringValue](title V) ui.Element {
	return ui.Button(title).Style(buttonLook, s.TextColor(textColor), s.Background(selectedColor), s.Hover(s.Background(pressedColor)), s.Pressed(s.Background(faintColor)))
}

func mainButton[V ui.StringValue](title V) ui.Element {
	return ui.PrimaryButton(title).Style(buttonLook)
}

var buttonLook = s.Of(s.Height(24), s.MinHeight(0), s.Padding(0, 12), s.BorderWidth(0), s.Radius(6), s.FontSize(13), s.NoShrink(true))

// textLink is a button that is only a text in the accent color, for the edges of
// the window and the panel.
func textLink(text func() string, click func()) ui.Element {
	return ui.ButtonBase().Label(text).OnClick(click).
		Style(s.FontSize(13), s.FixedLineHeight(18), s.FontWeight(s.Medium), s.TextColor(accentColor), s.Radius(4), s.Pressed(s.Opacity(.6))).Children(func() {
		ui.Text(text).Style(s.SingleLine(true))
	})
}

// rowLook is for a row in cardOf that goes somewhere when it is clicked. The
// pointer makes it stand out, almost up to the edge of the card, because nothing
// else shows that it can be. cardLook is for a card.
var (
	rowLook  = s.Of(s.MarginX(-10), s.PaddingX(10), s.Radius(7), s.Hover(s.Background(selectedColor)), s.Pressed(s.Background(pressedColor)))
	cardLook = s.Of(card, s.Hover(s.Background(selectedColor)), s.Pressed(s.Background(pressedColor), s.Scale(.97)),
		ui.Animate(&ui.Transition{Animation: pop, Pose: true}))
)

// linkRow holds a row of a card with rowLook, apart from the lines above and
// below it, and keeps those as long as in other cards.
func linkRow(content func()) ui.Element { return ui.Box().Style(s.PaddingY(2)).Children(content) }

// emptyState is what a page says when it has nothing else to show. The actions
// may be nil.
func emptyState(title, message func() string, actions func()) {
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.PaddingBottom(66)).Children(func() {
		ui.Text(title).Style(sheetTitle).Role(ui.RoleHeading)
		ui.Text(message).Style(body, muted, paragraph, s.TextAlign(s.Center), s.MaxWidth(360))
		if actions != nil {
			ui.Row().Style(row, s.Gap(8), s.MarginTop(14)).Children(actions)
		}
	})
}

// disclosure says whether what belongs to a row is shown below it, in the color
// of the text around it.
func disclosure(open func() bool) {
	ui.Icon(chevronIcon).Style(s.Size(10), s.NoShrink(true), s.When(open, s.Rotate(90)), ui.Animate(&ui.Transition{Animation: short, Pose: true}))
}

var backIcon = icon("back")

// backButton leaves a page, as Esc does.
func backButton(title func() string, back func()) ui.Element {
	ui.Shortcut(0, ui.KeyEscape, back)
	return ui.ButtonBase().Label(title).OnClick(back).
		Style(s.Gap(6), s.Radius(4), s.AlignSelf(s.Start), s.TextColor(accentColor), s.Pressed(s.Opacity(.6))).Children(func() {
		ui.Icon(backIcon).Style(s.Size(7, 12))
		ui.Text(title).Style(body, s.TextColor(accentColor))
	})
}
