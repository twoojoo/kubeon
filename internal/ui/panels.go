package ui

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
)

// Side panels: the sidebar, the details drawer and the assistant are resized
// by dragging their edge; sizes are saved. The main area keeps a usable
// width: when the window is too narrow the sidebar steps aside, then the
// assistant shrinks.

const (
	sidebarWidth   = unit.Dp(240) // default
	sidebarMin     = unit.Dp(180)
	sidebarMax     = unit.Dp(400)
	aiWidth        = unit.Dp(420) // default
	aiMin          = unit.Dp(300)
	aiMax          = unit.Dp(900)
	drawerFraction = 0.45 // default, of the main area
	drawerMin      = unit.Dp(300)
	mainMin        = unit.Dp(480) // what the main area needs
	splitWidth     = unit.Dp(5)
)

// panels is the state of the resizable layout.
type panels struct {
	side, ai, drawer splitter
	sidePx, aiPx     int // this frame; sidePx 0 = hidden
	sideAuto         bool
	sideForced       bool // shown by the user although the window is narrow
	menuBtn          widget.Clickable
}

// splitter is a draggable edge between two panels.
type splitter struct {
	tag      int
	dragging bool
	hover    bool
	fromX    int // pointer and size at press
	fromSize int
}

// update handles the drag. size is the current size of the panel, dir +1
// when it grows to the right. It returns the wanted size, and whether the
// drag just ended (time to save). The pointer is read in window coordinates:
// the splitter itself moves along.
func (s *splitter) update(gtx C, pointerX, size, dir int) (want int, moved, done bool) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &s.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Enter | pointer.Leave})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			s.dragging, s.fromX, s.fromSize = true, pointerX, size
		case pointer.Drag:
			moved = s.dragging
		case pointer.Release, pointer.Cancel:
			done = s.dragging
			s.dragging = false
		case pointer.Enter:
			s.hover = true
		case pointer.Leave:
			s.hover = false
		}
	}
	return s.fromSize + dir*(pointerX-s.fromX), moved, done
}

func (s *splitter) Layout(gtx C) D {
	sz := image.Pt(gtx.Dp(splitWidth), gtx.Constraints.Max.Y)
	fillRect(gtx, pal.Panel, image.Rectangle{Max: sz})
	c, w := pal.Border, gtx.Dp(1)
	if s.hover || s.dragging {
		c, w = pal.Accent, gtx.Dp(3)
	}
	x := (sz.X - w) / 2
	fillRect(gtx, c, image.Rect(x, 0, x+w, sz.Y))
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	pointer.CursorColResize.Add(gtx.Ops)
	event.Op(gtx.Ops, &s.tag)
	return D{Size: sz}
}

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

func dpOr(v float32, def unit.Dp) unit.Dp {
	if v > 0 {
		return unit.Dp(v)
	}
	return def
}

// updatePanels computes the panel sizes of this frame.
func (a *App) updatePanels(gtx C) {
	p, w := &a.panels, gtx.Constraints.Max.X
	side := clampInt(gtx.Dp(dpOr(a.prefs.SidebarWidth, sidebarWidth)), gtx.Dp(sidebarMin), gtx.Dp(sidebarMax))
	ai := clampInt(gtx.Dp(dpOr(a.prefs.AssistantWidth, aiWidth)), gtx.Dp(aiMin), max(gtx.Dp(aiMin), min(w/2, gtx.Dp(aiMax))))

	if want, moved, done := p.side.update(gtx, a.pointer.X, side, 1); moved || done {
		side = clampInt(want, gtx.Dp(sidebarMin), gtx.Dp(sidebarMax))
		a.prefs.SidebarWidth = float32(side) / gtx.Metric.PxPerDp
		a.savePanels(done)
	}
	if want, moved, done := p.ai.update(gtx, a.pointer.X, ai, -1); moved || done {
		ai = clampInt(want, gtx.Dp(aiMin), max(gtx.Dp(aiMin), min(w/2, gtx.Dp(aiMax))))
		a.prefs.AssistantWidth = float32(ai) / gtx.Metric.PxPerDp
		a.savePanels(done)
	}

	need := gtx.Dp(mainMin)
	if a.cur.drawer.open {
		need += gtx.Dp(drawerMin)
	}
	if !a.cur.ai.open {
		ai = 0
	}
	free := w - gtx.Dp(clusterBarWidth) - gtx.Dp(1) - ai
	p.sideAuto = free-side < need
	if !p.sideAuto {
		p.sideForced = false
	}
	if a.prefs.SidebarHidden || p.sideAuto && !p.sideForced {
		side = 0
	}
	if over := need - (free - side); over > 0 && ai > 0 {
		ai = max(gtx.Dp(aiMin), ai-over)
	}
	p.sidePx, p.aiPx = side, ai
}

func (a *App) savePanels(done bool) {
	if !done {
		return
	}
	if err := a.prefs.Save(); err != nil {
		a.flash("save preferences: "+err.Error(), true)
	}
}

// toggleSidebar shows or hides the sidebar.
func (a *App) toggleSidebar() {
	p := &a.panels
	switch {
	case p.sidePx > 0:
		p.sideForced = false
		if !p.sideAuto { // else it was only forced open: back to automatic
			a.prefs.SidebarHidden = true
		}
	default:
		a.prefs.SidebarHidden = false
		p.sideForced = true
	}
	a.savePanels(true)
	a.invalidate()
}

// withDrawer lays out a page with the details drawer next to it.
func (a *session) withDrawer(gtx C, page layout.Widget) D {
	if !a.drawer.open {
		return page(gtx)
	}
	s, w := &a.panels.drawer, gtx.Constraints.Max.X
	lo := min(gtx.Dp(drawerMin), w/2)
	hi := max(lo, w-gtx.Dp(drawerMin))
	f := float32(drawerFraction)
	if v := a.prefs.DrawerFraction; v > 0 && v < 1 {
		f = v
	}
	dw := clampInt(int(f*float32(w)), lo, hi)
	if want, moved, done := s.update(gtx, a.pointer.X, dw, -1); moved || done {
		dw = clampInt(want, lo, hi)
		a.prefs.DrawerFraction = float32(dw) / float32(w)
		a.savePanels(done)
	}
	return layout.Flex{}.Layout(gtx,
		layout.Flexed(1, page),
		layout.Rigid(s.Layout),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints = layout.Exact(image.Pt(dw, gtx.Constraints.Max.Y))
			return a.drawer.Layout(gtx)
		}),
	)
}
