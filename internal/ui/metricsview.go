package ui

import (
	"context"
	"errors"
	"image"
	"math"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/backend"
)

// metricSpans are the time ranges of the usage history.
var metricSpans = []struct {
	label string
	d     time.Duration
}{{"1h", time.Hour}, {"6h", 6 * time.Hour}, {"24h", 24 * time.Hour}, {"7d", 7 * 24 * time.Hour}}

// metricsRefresh is how often a visible history is read again.
const metricsRefresh = 30 * time.Second

// metricsView draws the usage history of an object, or of the cluster, from
// its Prometheus. It reads only while it is laid out.
type metricsView struct {
	app       *session
	cluster   *backend.Cluster
	gvr, path string
	span      int
	hist      *backend.MetricHistory
	err       error
	loading   bool
	cancel    context.CancelFunc
	nextAt    time.Time

	hoverAt  time.Time // the crosshair, shared by the charts
	hoverTag int       // chart under the pointer, -1 = none
	tags     [3]int
	spanBtns [4]widget.Clickable
	prefsBtn widget.Clickable
	list     widget.List
}

func newMetricsView(a *session) *metricsView {
	m := metricsView{app: a, hoverTag: -1}
	m.list.Axis = layout.Vertical
	return &m
}

// show selects what the view is about; "" and "" is the cluster.
func (m *metricsView) show(gvr, path string) {
	if m.gvr != gvr || m.path != path || m.cluster != m.app.cluster {
		m.gvr, m.path, m.cluster = gvr, path, m.app.cluster
		m.reset()
	}
}

// reset forgets the samples: the next frame reads them.
func (m *metricsView) reset() {
	m.stop()
	m.hist, m.err, m.nextAt = nil, nil, time.Time{}
}

func (m *metricsView) stop() {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.loading = false
}

func (m *metricsView) load() {
	c := m.cluster
	if c == nil {
		return
	}
	m.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	m.cancel, m.loading = cancel, true
	gvr, path, span := m.gvr, m.path, metricSpans[m.span].d
	go func() {
		h, err := c.UsageHistory(ctx, gvr, path, span)
		m.app.post(func() {
			if errors.Is(ctx.Err(), context.Canceled) {
				return // superseded
			}
			cancel()
			m.cancel, m.loading = nil, false
			m.nextAt = time.Now().Add(metricsRefresh)
			if m.err = err; err == nil {
				m.hist = h
			}
		})
	}()
}

// update handles the range buttons and reads the samples when they are due.
func (m *metricsView) update(gtx C) {
	for i := range metricSpans {
		if m.spanBtns[i].Clicked(gtx) && m.span != i {
			m.span = i // the previous samples stay, dimmed, until the new ones arrive
			m.stop()
			m.nextAt = time.Time{}
		}
	}
	if m.prefsBtn.Clicked(gtx) {
		m.app.openOverlay(newPrefsPanel(m.app, prefsUsage))
	}
	if m.loading || m.app.lost != nil {
		return
	}
	if wait := time.Until(m.nextAt); wait > 0 {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(wait)})
		return
	}
	m.load()
}

func (m *metricsView) spans(gtx C) D {
	var ch []layout.FlexChild
	for i, s := range metricSpans {
		ch = append(ch, layout.Rigid(func(gtx C) D {
			b, c := colorNRGBA{}, pal.TextDim
			if i == m.span {
				b, c = pal.Selected, pal.TextBright
			}
			return pillButton(gtx, m.app.th, &m.spanBtns[i], nil, s.label, c, b)
		}))
	}
	return rborder(gtx, pal.Border, pal.Bg, 7, func(gtx C) D {
		return inset(2).Layout(gtx, func(gtx C) D { return layout.Flex{}.Layout(gtx, ch...) })
	})
}

// Layout draws the view of the details drawer: a chart under the other.
func (m *metricsView) Layout(gtx C) D {
	m.update(gtx)
	th := m.app.th
	switch {
	case m.hist == nil && m.err != nil:
		return layout.Center.Layout(gtx, func(gtx C) D {
			return inset(20).Layout(gtx, func(gtx C) D {
				gtx.Constraints.Min = image.Point{}
				gtx.Constraints.Max.X = min(gtx.Constraints.Max.X, gtx.Dp(440))
				return m.problem(gtx)
			})
		})
	case m.hist == nil:
		return layout.Center.Layout(gtx, func(gtx C) D { return lbl(gtx, th, fontSans, 13, pal.TextDim, "Loading…") })
	}
	n := len(m.hist.Charts)
	return inset(12).Layout(gtx, func(gtx C) D {
		return material.List(th, &m.list).Layout(gtx, n+2, func(gtx C, i int) D {
			switch {
			case i == 0:
				return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx C) D {
					return layout.W.Layout(gtx, func(gtx C) D {
						gtx.Constraints.Min = image.Point{}
						return m.spans(gtx)
					})
				})
			case i == n+1:
				return m.source(gtx)
			}
			return layout.Inset{Bottom: 12}.Layout(gtx, func(gtx C) D { return m.chart(gtx, i-1, pal.Bg) })
		})
	})
}

// problem says why there is nothing to draw, and what to do about it.
func (m *metricsView) problem(gtx C) D {
	th := m.app.th
	msg := m.err.Error()
	if errors.Is(m.err, backend.ErrNoPrometheus) {
		msg += ".\n\nUsage history comes from a Prometheus running in the cluster. If there is one, set its service in the preferences."
	}
	return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return m.app.selText(gtx, "metricserr", fontSans, 13, pal.Text, msg, 0) }),
		layout.Rigid(layout.Spacer{Height: 12}.Layout),
		layout.Rigid(func(gtx C) D { return pillButton(gtx, th, &m.prefsBtn, icSettings, "Preferences", pal.Text, pal.Hover) }),
	)
}

func (m *metricsView) source(gtx C) D {
	s, c := "Prometheus "+m.hist.Source, pal.TextDim
	if m.err != nil { // the samples on screen are the last ones read
		s, c = "Not updated: "+m.err.Error(), pal.Warn
	}
	return lbl(gtx, m.app.th, fontSans, 11, c, s)
}

// section draws the history of the cluster in the overview, side by side.
func (m *metricsView) section(gtx C) D {
	m.update(gtx)
	th := m.app.th
	if m.hist == nil {
		if m.err == nil {
			return lbl(gtx, th, fontSans, 12, pal.TextDim, "Usage history: loading…")
		}
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D { return lbl(gtx, th, fontSans, 12, pal.TextDim, "Usage history: "+m.err.Error()) }),
			layout.Rigid(func(gtx C) D {
				return pillButton(gtx, th, &m.prefsBtn, icSettings, "Preferences", pal.TextDim, colorNRGBA{})
			}),
		)
	}
	var ch []layout.FlexChild
	for i := range m.hist.Charts {
		if i > 0 {
			ch = append(ch, layout.Rigid(layout.Spacer{Width: 12}.Layout))
		}
		ch = append(ch, layout.Flexed(1, func(gtx C) D { return m.chart(gtx, i, pal.Panel) }))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 14, pal.TextBright, "Usage history of all nodes") }),
				layout.Rigid(layout.Spacer{Width: 10}.Layout),
				layout.Flexed(1, m.source),
				layout.Rigid(m.spans),
			)
		}),
		layout.Rigid(layout.Spacer{Height: 10}.Layout),
		layout.Rigid(func(gtx C) D { return layout.Flex{}.Layout(gtx, ch...) }),
	)
}

// seriesColor: the second line of a chart is told by its legend too.
func seriesColor(i int) colorNRGBA {
	if i == 0 {
		return pal.Accent
	}
	if pal.Light {
		return rgb(0xc96f00)
	}
	return rgb(0xd9822b)
}

// niceMax rounds the top of an axis up so that its half is round too.
func niceMax(v float64, u backend.MetricUnit) float64 {
	scale, least := 1.0, 2.0
	if u == backend.UnitCores {
		least = 0.002 // labels are in millicores
	} else { // 1024-based units
		for v/scale >= 1000 {
			scale *= 1024
		}
	}
	x := max(v/scale, least)
	p := math.Pow(10, math.Floor(math.Log10(x)))
	for _, f := range []float64{1, 2, 4, 6, 8} {
		if x <= f*p*1.0001 {
			return f * p * scale
		}
	}
	return 10 * p * scale
}

// sampleAt is the sample nearest to t, if there is one within a step.
func sampleAt(pp []backend.MetricPoint, t time.Time, step time.Duration) (backend.MetricPoint, bool) {
	best, dist := backend.MetricPoint{}, step+1
	for _, p := range pp {
		if d := p.T.Sub(t).Abs(); d < dist {
			best, dist = p, d
		}
	}
	return best, dist <= step
}

// chart draws one measure. Its header shows the last values, or those under
// the crosshair.
func (m *metricsView) chart(gtx C, i int, back colorNRGBA) D {
	th, h := m.app.th, m.hist
	ch := &h.Charts[i]
	at, live := h.End, m.hoverTag < 0
	if !live {
		at = m.hoverAt
	}
	alpha := uint8(0xff)
	if m.span < len(metricSpans) && h.End.Sub(h.Start) != metricSpans[m.span].d {
		alpha = 0x70 // another range is loading
	}
	head := []layout.FlexChild{
		layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 13, pal.TextBright, ch.Title) }),
		layout.Flexed(1, layout.Spacer{}.Layout),
	}
	for j, s := range ch.Series {
		p, ok := sampleAt(s.Points, at, h.Step)
		if live && len(s.Points) > 0 && !ok { // it ended: the last known value
			p, ok = s.Points[len(s.Points)-1], true
		}
		v := "—"
		if ok {
			v = ch.Unit.Format(p.V)
		}
		head = append(head,
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			layout.Rigid(func(gtx C) D {
				w, t := gtx.Dp(10), gtx.Dp(2)
				fillRect(gtx, seriesColor(j), image.Rect(0, 0, w, t))
				return D{Size: image.Pt(w, t)}
			}),
			layout.Rigid(layout.Spacer{Width: 5}.Layout),
			layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 11, pal.TextDim, s.Name) }),
			layout.Rigid(layout.Spacer{Width: 5}.Layout),
			layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 12, pal.TextBright, v) }),
		)
	}
	return rbg(gtx, back, 10, func(gtx C) D {
		gtx.Constraints.Min = image.Pt(gtx.Constraints.Max.X, 0)
		return inset(14).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return layout.Flex{Alignment: layout.Middle}.Layout(gtx, head...) }),
				layout.Rigid(layout.Spacer{Height: 10}.Layout),
				layout.Rigid(func(gtx C) D { return m.plot(gtx, i, alpha) }),
			)
		})
	})
}

func (m *metricsView) plot(gtx C, i int, alpha uint8) D {
	th, h := m.app.th, m.hist
	ch := &h.Charts[i]
	size := image.Pt(gtx.Constraints.Max.X, gtx.Dp(110))
	axis := gtx.Dp(18) // time labels
	top := 0.0
	for _, s := range ch.Series {
		for _, p := range s.Points {
			top = max(top, p.V)
		}
	}
	if top == 0 && len(ch.Series[0].Points) == 0 {
		gtx.Constraints = layout.Exact(image.Pt(size.X, size.Y+axis))
		return layout.Center.Layout(gtx, func(gtx C) D { return lbl(gtx, th, fontSans, 12, pal.TextDim, "No samples in this range") })
	}
	top = niceMax(top, ch.Unit)
	total := h.End.Sub(h.Start)
	x := func(t time.Time) float32 { return float32(float64(size.X) * float64(t.Sub(h.Start)) / float64(total)) }
	y := func(v float64) float32 { return float32(float64(size.Y) * (1 - v/top)) }

	m.hover(gtx, i, size, total)

	for k := range 3 { // recessive grid: top, half and zero
		gy := (size.Y - gtx.Dp(1)) * k / 2
		fillRect(gtx, pal.Border, image.Rect(0, gy, size.X, gy+gtx.Dp(1)))
	}
	for j, s := range ch.Series {
		c := seriesColor(j)
		c.A = alpha
		for _, run := range splitRuns(s.Points, h.Step) {
			if len(ch.Series) == 1 && len(run) > 1 { // a light wash under a line alone
				var p clip.Path
				p.Begin(gtx.Ops)
				p.MoveTo(f32.Pt(x(run[0].T), float32(size.Y)))
				for _, q := range run {
					p.LineTo(f32.Pt(x(q.T), y(q.V)))
				}
				p.LineTo(f32.Pt(x(run[len(run)-1].T), float32(size.Y)))
				p.Close()
				paint.FillShape(gtx.Ops, withAlpha(c, alpha/8), clip.Outline{Path: p.End()}.Op())
			}
			if len(run) == 1 {
				r, px, py := gtx.Dp(2), int(x(run[0].T)), int(y(run[0].V))
				paint.FillShape(gtx.Ops, c, clip.Ellipse(image.Rect(px-r, py-r, px+r, py+r)).Op(gtx.Ops))
				continue
			}
			var p clip.Path
			p.Begin(gtx.Ops)
			for k, q := range run {
				if pt := f32.Pt(x(q.T), y(q.V)); k == 0 {
					p.MoveTo(pt)
				} else {
					p.LineTo(pt)
				}
			}
			paint.FillShape(gtx.Ops, c, clip.Stroke{Path: p.End(), Width: float32(gtx.Dp(2))}.Op())
		}
	}
	label := func(px, py int, s string, end bool) {
		mac := op.Record(gtx.Ops)
		g := gtx
		g.Constraints = layout.Constraints{Max: image.Pt(size.X, axis)}
		d := lbl(g, th, fontSans, 10, pal.TextDim, s)
		call := mac.Stop()
		if end {
			px -= d.Size.X
		}
		st := op.Offset(image.Pt(max(0, min(px, size.X-d.Size.X)), py)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
	}
	label(0, gtx.Dp(3), ch.Unit.Format(top), false)
	label(0, size.Y/2+gtx.Dp(3), ch.Unit.Format(top/2), false)
	format := "15:04"
	if total > 24*time.Hour {
		format = "2 Jan 15:04"
	}
	if m.hoverTag >= 0 {
		cx := int(x(m.hoverAt))
		fillRect(gtx, pal.TextDim, image.Rect(cx, 0, cx+gtx.Dp(1), size.Y))
		for j, s := range ch.Series {
			if p, ok := sampleAt(s.Points, m.hoverAt, h.Step); ok {
				r, px, py := gtx.Dp(4), int(x(p.T)), int(y(p.V))
				paint.FillShape(gtx.Ops, seriesColor(j), clip.Ellipse(image.Rect(px-r, py-r, px+r, py+r)).Op(gtx.Ops))
			}
		}
		label(cx-gtx.Dp(14), size.Y+gtx.Dp(3), m.hoverAt.Format(format), false)
	} else {
		label(0, size.Y+gtx.Dp(3), h.Start.Format(format), false)
		label(size.X, size.Y+gtx.Dp(3), h.End.Format(format), true)
	}
	return D{Size: image.Pt(size.X, size.Y+axis)}
}

// hover moves the crosshair to the sample nearest to the pointer.
func (m *metricsView) hover(gtx C, i int, size image.Point, total time.Duration) {
	tag := &m.tags[i]
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Move | pointer.Enter | pointer.Leave | pointer.Cancel})
		if !ok {
			break
		}
		e, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		if e.Kind == pointer.Leave || e.Kind == pointer.Cancel {
			if m.hoverTag == i {
				m.hoverTag = -1
			}
			continue
		}
		f := max(0, min(1, float64(e.Position.X)/float64(max(1, size.X))))
		m.hoverTag = i
		m.hoverAt = m.hist.Start.Add(time.Duration(f * float64(total)).Round(m.hist.Step))
	}
	st := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, tag)
	st.Pop()
}

// splitRuns cuts the samples where some are missing: a gap is not a line.
func splitRuns(pp []backend.MetricPoint, step time.Duration) [][]backend.MetricPoint {
	var out [][]backend.MetricPoint
	start := 0
	for i := 1; i <= len(pp); i++ {
		if i == len(pp) || pp[i].T.Sub(pp[i-1].T) > step*3/2 {
			out = append(out, pp[start:i])
			start = i
		}
	}
	return out
}
