package view

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/apps/desktop/internal/text"
)

// trafficHour is the last hour of some networks, if anything is known.
type trafficHour struct {
	model.Hour
	known bool
}

func (h trafficHour) empty() bool { return !h.known || h.Highest() == 0 }

// trafficSection is the title and the chart for the traffic of some networks
// (Components/TrafficChart.swift). Height is that of the chart with its labels.
func (v *View) trafficSection(networks func() []string, space, height float32) {
	hour := ui.NewMemo(func() trafficHour {
		m := v.Traffic.Get()
		h, ok := m.Hour(networks())
		return trafficHour{h, ok}
	})
	sectionHeader(text.TrafficTitle, space, func() {
		// The chart says the same in one sentence.
		ui.Row().Style(row, s.Gap(14), s.Invisible(func() bool { return !hour.Get().known })).AccessHidden(true).Children(func() {
			legend(textColor, func() string { return text.TrafficDownload(model.FormatBytes(float64(hour.Get().Total().Received))) })
			legend(sentColor, func() string { return text.TrafficUpload(model.FormatBytes(float64(hour.Get().Total().Sent))) })
		})
	})
	trafficChart(hour).Style(s.Height(height))
}

func legend(color s.Color, name func() string) {
	ui.Row().Style(row, s.Gap(5)).Children(func() {
		ui.Box().Style(s.Size(8), s.Radius(2), s.Background(color))
		ui.Text(name).Style(caption, muted).ContentTransition(rolling)
	})
}

// trafficChart has a bar for every minute: what came in, and above it what went
// out. The bars grow when the page opens, and when the upper line gets to stand
// for more or less.
func trafficChart(hour ui.Reader[trafficHour]) ui.Element {
	return ui.Column().Style(card, s.Padding(5, 14, 7, 14), s.NoShrink(true)).Role(ui.RoleImage).Label(func() string {
		h := hour.Get()
		switch {
		case !h.known:
			return text.TrafficTitle()
		case h.empty():
			return text.TrafficNone()
		}
		total := h.Total()
		return text.TrafficSummary{
			Download: model.FormatBytes(float64(total.Received)), Upload: model.FormatBytes(float64(total.Sent)), Highest: model.FormatBytes(h.Highest()),
		}.String()
	}).Children(func() {
		ui.Text(func() string { h := hour.Get(); return model.FormatBytes(h.Top()) }).
			Style(caption, muted, s.AlignSelf(s.End), s.MarginBottom(2), s.Invisible(func() bool { return hour.Get().empty() }))
		bars(hour)
		ui.Row().Children(func() {
			ui.Text(text.TrafficHourAgo).Style(caption, muted, s.Grow(1))
			ui.Text(text.TrafficNow).Style(caption, muted)
		})
	})
}

func bars(hour ui.Reader[trafficHour]) {
	top := ui.NewAnimated(float32(ui.Untrack(hour.Get).Top()), long)
	ui.Watch(func() float32 { h := hour.Get(); return float32(h.Top()) }, func(v, _ float32) { top.Set(v) })
	grown := ui.NewAnimated(0, spring(600*time.Millisecond, 0))
	grown.Set(1)
	el := ui.Box().Style(s.Grow(1), s.MarginBottom(5), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Show(func() bool { h := hour.Get(); return h.known && h.empty() }, func() { ui.Text(text.TrafficNone).Style(caption, muted) })
	})
	ui.Effect(func() {
		_, _, _ = hour.Get(), top.Get(), grown.Get()
		el.Repaint()
	})
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		h := hour.Peek()
		height := r.H - 1 // the lower line is below the bars
		p.Fill(ui.Rect{X: r.X, Y: r.Y + height, W: r.W, H: 1}, axisColor, 0)
		if h.empty() {
			return
		}
		p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W, H: 1}, axisColor, 0)
		width := r.W * 6 / 544
		step := (r.W - width) / float32(len(h.Minutes)-1)
		for i, m := range h.Minutes {
			sum := float32(m.Received) + float32(m.Sent)
			if sum == 0 {
				continue
			}
			// Something is not nothing, however little it is.
			whole := max(sum/top.Peek()*height*grown.Peek(), 1.5)
			received := whole * float32(m.Received) / sum
			x, bottom := r.X+float32(i)*step, r.Y+height
			round := min(1.5, whole)
			if m.Sent > 0 {
				p.FillRadii(ui.Rect{X: x, Y: bottom - whole, W: width, H: whole - received}, [4]float32{round, round, 0, 0}, sentColor)
				round = 0
			}
			p.FillRadii(ui.Rect{X: x, Y: bottom - received, W: width, H: received}, [4]float32{round, round, 0, 0}, textColor)
		}
	})
}
