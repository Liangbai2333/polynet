package view

import (
	"embed"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/assets/brands"
)

//go:embed icons
var iconFiles embed.FS

// icon reads icons/<name>.svg. The files have one color, which the text around
// them gives them.
func icon(name string) *ui.SVG {
	data, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(data)
}

var (
	letterIcon  = icon("letter")
	displayIcon = icon("display")
	chevronIcon = icon("chevron")
)

// statusDot is how a network is doing, as a small sign before its name
// (Components/StatusDot.swift).
func statusDot(condition func() model.Condition) {
	ui.Box().Style(s.Size(16), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true).Children(func() {
		ui.DynamicOn(condition, func(c model.Condition) {
			sign := ui.Box().Style(s.Size(8), s.Radius(4), s.Position(s.Absolute), s.Left(4), s.Top(4),
				ui.Animate(&ui.Transition{Animation: pop, Pose: true, Opacity: true}), s.Enter(s.Scale(.3), s.Opacity(0)), s.Exit(s.Scale(.3), s.Opacity(0)))
			switch c {
			case model.IsConnected:
				sign.Style(s.Background(connectedColor))
			case model.IsConnecting:
				// Comes and goes slowly, as long as nobody knows how it ends.
				faint := ui.Keyframes([]ui.Keyframe{{Value: 1}, {Value: .35, At: 800 * time.Millisecond, Ease: ui.EaseInOut}}, ui.KeyframeOptions{Repeat: ui.RepeatForever, Alternate: true})
				sign.Children(func() {
					ui.Box().Style(s.Size(8), s.Radius(4), s.Background(faintColor), ui.LiveOpacity(faint))
				})
			case model.IsPaused:
				sign.Style(s.BorderWidth(1.5), s.BorderColor(faintColor))
			case model.NeedsUserLogin, model.NeedsApproval:
				attentionSign(sign, waitingColor)
			default:
				attentionSign(sign, troubleColor)
			}
		})
	})
}

// attentionSign is an exclamation mark in a circle.
func attentionSign(e ui.Element, color s.Color) {
	e.Style(s.Size(14), s.Left(1), s.Top(1), s.Radius(7), s.Background(color)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(ui.Rect{X: r.X + 6.2, Y: r.Y + 3, W: 1.6, H: 5}, s.Hex("#ffffff"), .8)
		p.Fill(ui.Rect{X: r.X + 6.1, Y: r.Y + 9.2, W: 1.8, H: 1.8}, s.Hex("#ffffff"), .9)
	})
}

// places are where the dots of the app's icon are, from the middle of the ring,
// and how large, for a ring with a radius of 6.5. Three go around clockwise
// (Components/LiveIcon.swift; assets/icon/generate.py has the same).
var places = []struct {
	dots   [][2]float32
	radius float32
}{
	{nil, 0},
	{[][2]float32{{0, 0}}, 2},
	{[][2]float32{{-1.75, 1.75}, {1.75, -1.75}}, 1.55},
	{[][2]float32{{0, -2.1}, {2, 1.4}, {-2, 1.4}}, 1.45},
	{[][2]float32{{-1.75, -1.75}, {1.75, -1.75}, {-1.75, 1.75}, {1.75, 1.75}}, 1.25},
	{[][2]float32{{-2.15, -2.15}, {2.15, -2.15}, {0, 0}, {-2.15, 2.15}, {2.15, 2.15}}, 1.1},
}

const mostDots = 5

// iconDots are the networks that get a dot. The connected ones come first, so
// that there are always as many filled dots as in the tray.
func iconDots(networks []bool) []bool {
	circles := mostDots
	for _, connected := range networks {
		if connected {
			circles--
		}
	}
	var dots []bool
	for _, connected := range networks {
		if !connected {
			circles--
		}
		if (connected || circles >= 0) && len(dots) < mostDots {
			dots = append(dots, connected)
		}
	}
	return dots
}

// letter is the P of the app's icon with its ring filled (assets/icon/app.svg).
const letter = `<circle cx="518" cy="434" r="200" fill="#fff8e8"/><path fill-rule="evenodd" fill="#1e1c1b" d="M286 434A232 232 0 1 1 481.975 663.186A90 90 0 0 0 378 752.094V814A8 8 0 0 1 370 822H294A8 8 0 0 1 286 814ZM356 434A162 162 0 1 0 680 434A162 162 0 1 0 356 434Z"/>`

// plate is the app's icon without dots, with the ring cut at the edge.
var plate = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="52" height="52" viewBox="0 0 52 52"><rect width="52" height="52" fill="#f2c55c"/><g transform="translate(-20.441 -12.91) scale(.089655)">` + letter + `</g></svg>`))

// liveIcon is the app's icon with a dot for each network, filled if it is
// connected. A new one comes on, and the others move over for it.
func liveIcon(networks func() []bool, size float32) {
	dots := deepMemo(func() []bool { return iconDots(networks()) })
	// One that is not there waits where it would be the last one.
	target := func(dots []bool, i int) (x, y, radius, open float32) {
		if i >= len(dots) {
			at := places[i+1].dots[i]
			return at[0], at[1], 0, 0
		}
		at := places[len(dots)]
		if !dots[i] {
			open = .65
		}
		return at.dots[i][0], at.dots[i][1], at.radius, open
	}
	var x, y, radius, open [mostDots]*ui.Animated
	for i := range x {
		a, b, c, d := target(ui.Untrack(dots.Get), i)
		x[i], y[i], radius[i], open[i] = ui.NewAnimated(a, pop), ui.NewAnimated(b, pop), ui.NewAnimated(c, pop), ui.NewAnimated(d, pop)
	}
	ui.WatchFunc(dots.Get, func(dots, _ []bool) {
		for i := range x {
			a, b, c, d := target(dots, i)
			x[i].Set(a)
			y[i].Set(b)
			radius[i].Set(c)
			open[i].Set(d)
		}
	}, slices.Equal)
	el := ui.Box().Style(s.Size(size), s.NoShrink(true)).AccessHidden(true)
	ui.Effect(func() {
		for i := range x {
			_, _, _, _ = x[i].Get(), y[i].Get(), radius[i].Get(), open[i].Get()
		}
		el.Repaint()
	})
	el.Draw(func(p *ui.Painter, box ui.Rect) {
		p.Clip(box, size/4, func() {
			p.Image(plate, box, ui.Contain)
			unit := size * .4 / 6.5
			for i := range x {
				r := max(radius[i].Peek(), 0) * .9 * unit
				at := ui.Rect{X: box.X + size/2 + x[i].Peek()*unit - r, Y: box.Y + size/2 + y[i].Peek()*unit - r, W: 2 * r, H: 2 * r}
				p.Fill(at, soot, r)
				if hole := r * max(open[i].Peek(), 0); hole > .1 {
					p.Fill(ui.Rect{X: at.X + r - hole, Y: at.Y + r - hole, W: 2 * hole, H: 2 * hole}, cream, hole)
				}
			}
		})
	})
}

// whole is the app's icon as the start menu has it.
var whole = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="56" height="56" viewBox="100 100 824 824"><rect x="100" y="100" width="824" height="824" fill="#f2c55c"/>` + letter + `</svg>`))

func appIcon(size float32) {
	ui.Image(whole).Style(s.Size(size), s.Radius(size/4), s.NoShrink(true)).AccessHidden(true)
}

// The logos as Tailscale and EasyTier draw them.
var (
	tailscaleLogo = ui.MustParseSVG(brands.Tailscale)
	easyTierLogo  = picture(brands.EasyTier)
)

func picture(png []byte) *ui.Bitmap {
	b, err := ui.DecodeBitmap(png)
	if err != nil {
		panic(err)
	}
	return b
}

// kindLogo is the logo of a kind of network on a white tile, as in its own app
// (Pages/Joining/KindLogo.swift).
func kindLogo(k model.Kind) {
	ui.Box().Style(s.Size(48), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center), s.Radius(11), s.Background(s.Hex("#ffffff")),
		s.BorderWidth(1), s.BorderColor(s.RGBA(0, 0, 0, .06))).AccessHidden(true).Children(func() {
		if k == model.EasyTier {
			ui.Image(easyTierLogo).Style(s.Size(34)) // it is round, and looks smaller than it is
		} else {
			ui.Image(tailscaleLogo).Style(s.Size(30))
		}
	})
}
