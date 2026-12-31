package view

import (
	"context"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/liangbai2333/polynet/apps/desktop/internal/model"
)

// latencies measures again and again how far away a device is, for as long as
// the component lasts that calls it. No measurement starts before the one before
// it is over.
func (v *View) latencies(key model.DeviceKey) *ui.Signal[model.Latencies] {
	c := ui.Current()
	all := ui.NewSignalFunc(model.Latencies(nil), nil)
	var start time.Time
	var measure func()
	gone := false
	cancel := c.After(0, func() { start = c.Now(); measure() })
	ui.OnCleanup(func() { gone = true; cancel() })
	measure = func() {
		began := c.Now()
		var latency time.Duration
		var answered bool
		v.Do(func(ctx context.Context) (err error) {
			latency, answered, err = v.Daemon.Ping(ctx, key)
			return err
		}, func(err error) {
			if gone {
				return
			}
			all.Update(func(l model.Latencies) model.Latencies { return l.Add(began.Sub(start), latency, answered, err) })
			cancel = c.After(max(began.Add(model.LatencyInterval).Sub(c.Now()), 0), measure)
		})
	}
	return all
}

const (
	chartHeight = 60
	latestDot   = 7
	chartMargin = 14 // between the latest latency and the right edge
	chartSpace  = 8  // what is left free above and below the line
)

// latencyChart is the last minute as a line that ends with the latest latency and
// goes on evenly (Pages/Devices/LatencyChart.swift). There are gaps where the
// device did not answer.
func latencyChart(all *ui.Signal[model.Latencies]) {
	c := ui.Current()
	active := c.WindowActive()
	var before model.LatencyScale
	var since time.Time // when the line began to go on from there
	el := ui.Box().Style(s.Height(chartHeight), s.NoShrink(true)).AccessHidden(true)
	ui.WatchFunc(all.Get, func(now, old model.Latencies) {
		scale, ok := old.Scale()
		if before, since = scale, c.Now(); !ok || len(now) < 2 || !active.Peek() {
			since = time.Time{}
		}
		el.Repaint()
	}, func(_, _ model.Latencies) bool { return false })
	el.Draw(func(p *ui.Painter, r ui.Rect) {
		l := all.Peek()
		scale, ok := l.Scale()
		if !ok {
			return
		}
		// Everything gets to its place in the second until the next latency.
		part := min(float64(p.Now().Sub(since))/float64(model.LatencyInterval), 1)
		if p.ReduceMotion() {
			part = 1
		}
		if part < 1 {
			p.AnimationFrameRate(30) // it moves slowly, so more would look the same
		}
		var lines [][]ui.Point // without gaps
		gap := true
		for _, m := range l {
			if m.Result != model.Answered {
				gap = true
				continue
			}
			x, y := scale.Point(m)
			if part < 1 {
				x0, y0 := before.Point(m)
				x, y = x0+(x-x0)*part, y0+(y-y0)*part
			}
			if gap {
				lines, gap = append(lines, nil), false
			}
			last := &lines[len(lines)-1]
			*last = append(*last, ui.Point{X: r.X + float32(x)*(r.W-chartMargin), Y: r.Y + chartSpace + float32(y)*(r.H-2*chartSpace)})
		}
		drawLatencies(p, r, lines, !gap)
	})
}

// drawLatencies draws the lines and what is below them. If the latest latency is
// known, it has a dot, and what is below it goes on to the edge.
func drawLatencies(p *ui.Painter, r ui.Rect, lines [][]ui.Point, latest bool) {
	end := r.X + r.W - chartMargin
	var line, area ui.Path
	top := r.Y + r.H
	var at float32 // how high the dot is
	for i, points := range lines {
		first, last := points[0], points[len(points)-1]
		line.MoveTo(first.X, first.Y)
		area.MoveTo(first.X, r.Y+r.H).LineTo(first.X, first.Y)
		top, at = min(top, first.Y), last.Y
		for _, c := range smooth(points) {
			line.CubeTo(c.first.X, c.first.Y, c.second.X, c.second.Y, c.to.X, c.to.Y)
			area.CubeTo(c.first.X, c.first.Y, c.second.X, c.second.Y, c.to.X, c.to.Y)
			if c.from.X <= end && end < c.to.X {
				at = c.y((end - c.from.X) / (c.to.X - c.from.X))
			}
			top = min(top, c.to.Y)
		}
		right := last.X
		if latest && i == len(lines)-1 {
			right = max(right, r.X+r.W)
			area.LineTo(right, last.Y)
		}
		area.LineTo(right, r.Y+r.H).Close()
	}
	// The color goes from the top of the chart to the bottom, and not from the top
	// of the line.
	from, to := float32(.55), float32(.04)
	p.Clip(r, 0, func() {
		p.FillPathGradient(&area, ui.LinearGradient{Angle: 180, From: honey.Alpha(from + (to-from)*(top-r.Y)/r.H), To: honey.Alpha(to)})
	})
	// The next latency comes in behind the dot.
	p.Clip(ui.Rect{X: r.X, Y: r.Y, W: r.W - chartMargin, H: r.H}, 0, func() { p.StrokePath(&line, 2, textColor) })
	if latest {
		p.Fill(ui.Rect{X: end - latestDot/2., Y: at - latestDot/2., W: latestDot, H: latestDot}, textColor, latestDot/2.)
	}
}

// curve is a part of a line from one point to the next. The other two are at a
// third and at two thirds of the way.
type curve struct{ from, first, second, to ui.Point }

func (c curve) y(part float32) float32 {
	rest := 1 - part
	return rest*rest*rest*c.from.Y + 3*rest*rest*part*c.first.Y + 3*rest*part*part*c.second.Y + part*part*part*c.to.Y
}

// smooth is a line through the points that is never beyond those in between:
// monotone cubic interpolation.
func smooth(points []ui.Point) []curve {
	slopes := make([]float32, len(points)-1)
	for i := range slopes {
		slopes[i] = (points[i+1].Y - points[i].Y) / max(points[i+1].X-points[i].X, .01)
	}
	// slope is how steep the line is at a point: level at the ends, and at the top
	// of a hill.
	slope := func(i int) float32 {
		if i == 0 || i == len(slopes) || slopes[i-1]*slopes[i] <= 0 {
			return 0
		}
		return 2 * slopes[i-1] * slopes[i] / (slopes[i-1] + slopes[i])
	}
	curves := make([]curve, len(slopes))
	for i := range curves {
		from, to := points[i], points[i+1]
		third := (to.X - from.X) / 3
		curves[i] = curve{from, ui.Point{X: from.X + third, Y: from.Y + third*slope(i)}, ui.Point{X: to.X - third, Y: to.Y - third*slope(i+1)}, to}
	}
	return curves
}
