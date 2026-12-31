package view

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The colors, light and dark. There are no others.
var (
	windowColor   = s.LightDark(s.Hex("#ffffff"), s.Hex("#1e1e1e"))
	textColor     = s.LightDark(s.RGBA(0, 0, 0, .85), s.RGBA(255, 255, 255, .85))
	mutedColor    = s.LightDark(s.RGBA(0, 0, 0, .5), s.RGBA(255, 255, 255, .55))
	faintColor    = s.LightDark(s.RGBA(0, 0, 0, .25), s.RGBA(255, 255, 255, .25))
	accentColor   = s.LightDark(s.Hex("#007aff"), s.Hex("#0a84ff"))
	cardColor     = s.LightDark(s.RGBA(0, 0, 0, .02), s.RGBA(255, 255, 255, .05))
	sidebarColor  = s.LightDark(s.RGBA(0, 0, 0, .02), s.RGBA(255, 255, 255, .03))
	selectedColor = s.LightDark(s.RGBA(0, 0, 0, .05), s.RGBA(255, 255, 255, .08))
	pressedColor  = s.LightDark(s.RGBA(0, 0, 0, .1), s.RGBA(255, 255, 255, .12))
	dividerColor  = s.LightDark(s.RGBA(0, 0, 0, .05), s.RGBA(255, 255, 255, .08))
	axisColor     = s.LightDark(s.RGBA(0, 0, 0, .1), s.RGBA(255, 255, 255, .1))
	sentColor     = s.LightDark(s.RGBA(0, 0, 0, .3), s.RGBA(255, 255, 255, .3)) // in charts
	fieldColor    = s.LightDark(s.RGBA(0, 0, 0, .14), s.RGBA(255, 255, 255, .16))

	connectedColor = s.LightDark(s.Hex("#34c759"), s.Hex("#30d158")) // only for the dot of a connected network
	waitingColor   = s.LightDark(s.Hex("#ff9500"), s.Hex("#ff9f0a")) // for one that waits for the user
	troubleColor   = s.LightDark(s.Hex("#ff3b30"), s.Hex("#ff453a")) // for one that does not work
	mistakeColor   = s.LightDark(s.Hex("#d1211a"), s.Hex("#ff6961")) // only for texts about a mistake in a form

	// Of the app's icon. Honey is also behind the line of the latencies, and stands
	// for relays.
	honey, cream, soot = s.Hex("#f2c55c"), s.Hex("#fff8e8"), s.Hex("#1e1c1b")
)

// The sizes of text. There are no others. A line does not get higher when it has
// Chinese characters, and digits are all as wide.
var (
	pageTitle  = line(22, 31, s.Bold)
	sheetTitle = line(17, 24, s.Semibold)
	panelTitle = line(14, 20, s.Semibold)
	headline   = line(13, 18, s.Semibold)
	emphasized = line(13, 18, s.Medium)
	body       = line(13, 18, s.Regular)
	caption    = line(11, 15, s.Regular)

	muted = s.TextColor(mutedColor)
	// paragraph lets a text take several lines.
	paragraph = s.Of(s.SingleLine(false), s.NoWrap(false))
)

func line(size, height float32, w s.Weight) s.Attr {
	return s.Of(s.FontSize(size), s.FixedLineHeight(height), s.FontWeight(w), s.TextColor(textColor), s.SingleLine(true), s.FontFeatures("tnum"))
}

// row and card are what most of a page is made of.
var (
	row  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center))
	card = s.Of(s.Background(cardColor), s.Radius(10))
)

// How long things take to move. The user has to see where something went, but
// never waits for it: everything can be clicked at once. MyGo moves nothing for
// those who want less motion.
var (
	short = spring(280*time.Millisecond, 0)   // for what is small or happens often: a selection, a part that opens
	long  = spring(400*time.Millisecond, 0)   // for what goes across the page, or becomes something else
	pop   = spring(450*time.Millisecond, .35) // for what comes on, like the dot of a network
)

func spring(d time.Duration, bounce float64) ui.Animation {
	return ui.Animation{Spring: ui.SpringOptions{Duration: d, Bounce: bounce}}
}

// rolling is for a text with a number: the digits that change roll to the new
// ones. What else changes fades.
var rolling = ui.ContentTransition{Numeric: true, Animation: short}

// swaps is for what takes the place of something else where it is. What goes is
// gone first, so that there are never two on top of each other.
var swaps = s.Of(
	ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut, Delay: 80 * time.Millisecond}, Opacity: true, ExitDuration: 80 * time.Millisecond, ExitDelay: -1}),
	s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)),
)

// appears is for what comes and goes among other things.
var appears = s.Of(ui.Animate(&ui.Transition{Animation: short, Opacity: true}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0)))

// theme is that of a window: MyGo's own controls in the colors of the app.
func theme(c *ui.Context) {
	light, dark := ui.LightTheme().WithAccent(s.Hex("#007aff")), ui.DarkTheme().WithAccent(s.Hex("#0a84ff"))
	light.Text, light.Background = s.RGBA(0, 0, 0, .85), s.Hex("#ffffff")
	dark.Text, dark.Background = s.RGBA(255, 255, 255, .85), s.Hex("#1e1e1e")
	c.SetThemes(light, dark)
}
