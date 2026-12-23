package ui

import (
	"image"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
)

// dockTab is a session shown in the bottom dock (logs, shell).
type dockTab interface {
	Title() string
	Icon() *widget.Icon
	Layout(gtx C) D
	Close()
	Focused(gtx C) bool
}

// Dock is Lens' bottom panel hosting log and terminal tabs.
type Dock struct {
	app     *session
	tabs    []dockTab
	active  int
	height  int // px; 0 = default
	tabBtn  []widget.Clickable
	closeBt []widget.Clickable
	minBtn  widget.Clickable
	hidden  bool

	bar      layout.List // tabs, scrolled when they don't fit
	wheelTag int
	reveal   bool // scroll the bar to the active tab

	dragTag  int
	dragging bool
	grabY    float32 // pointer offset inside the grip at press
	curH     int
	top      int // dock top in the parent, as laid out last frame
}

func newDock(a *session) *Dock { return &Dock{app: a} }

func (d *Dock) add(t dockTab) {
	d.tabs = append(d.tabs, t)
	d.active = len(d.tabs) - 1
	d.hidden, d.reveal = false, true
}

func (d *Dock) closeTab(i int) {
	if i < 0 || i >= len(d.tabs) {
		return
	}
	d.tabs[i].Close()
	d.tabs = append(d.tabs[:i], d.tabs[i+1:]...)
	// click states follow their tabs
	if i < len(d.tabBtn) {
		d.tabBtn = append(d.tabBtn[:i], d.tabBtn[i+1:]...)
	}
	if i < len(d.closeBt) {
		d.closeBt = append(d.closeBt[:i], d.closeBt[i+1:]...)
	}
	if i < d.active { // keep the same tab active
		d.active--
	}
	if d.active >= len(d.tabs) {
		d.active = len(d.tabs) - 1
	}
}

func (d *Dock) closeAll() {
	for _, t := range d.tabs {
		t.Close()
	}
	d.tabs, d.active = nil, 0
}

func (d *Dock) focused(gtx C) bool {
	if d.hidden || d.active < 0 || d.active >= len(d.tabs) {
		return false
	}
	return d.tabs[d.active].Focused(gtx)
}

// shellFocused reports whether a pod shell has the keyboard.
func (d *Dock) shellFocused(gtx C) bool {
	if d.hidden || d.active < 0 || d.active >= len(d.tabs) {
		return false
	}
	t, ok := d.tabs[d.active].(*Terminal)
	return ok && t.Focused(gtx)
}

// focusActive gives the keyboard to the visible shell; other tabs give it
// back to the table.
func (d *Dock) focusActive(gtx C) {
	if t, ok := d.tabs[d.active].(*Terminal); ok && !d.hidden {
		gtx.Execute(key.FocusCmd{Tag: &t.tag})
		return
	}
	gtx.Execute(key.FocusCmd{})
}

// openLogs shows the logs of an object, in the tab that already has them if any.
func (d *Dock) openLogs(gvr, path string, previous bool) {
	for i, t := range d.tabs {
		if l, ok := t.(*LogView); ok && l.gvr == gvr && l.path == path && l.previous == previous && !l.ended() {
			d.active, d.hidden, d.reveal = i, false, true
			return
		}
	}
	d.add(newLogView(d.app, gvr, path, previous))
}

func (d *Dock) openShell(path, container string) {
	d.add(newTerminal(d.app, path, container))
}

// Layout draws the dock (nothing when there are no tabs).
func (d *Dock) Layout(gtx C) D {
	if len(d.tabs) == 0 {
		return D{}
	}
	if len(d.tabBtn) < len(d.tabs) {
		d.tabBtn = make([]widget.Clickable, len(d.tabs)+4)
		d.closeBt = make([]widget.Clickable, len(d.tabs)+4)
	}
	for i := range d.tabs {
		if d.tabBtn[i].Clicked(gtx) {
			d.active, d.hidden = i, false
			d.focusActive(gtx)
		}
	}
	for i := range d.tabs {
		if d.closeBt[i].Clicked(gtx) {
			d.closeTab(i)
			if len(d.tabs) == 0 {
				return D{}
			}
			break
		}
	}
	if d.minBtn.Clicked(gtx) {
		d.hidden = !d.hidden
		d.focusActive(gtx)
	}

	maxH := gtx.Constraints.Max.Y
	d.drag(gtx, maxH)
	h := d.height
	if h == 0 {
		h = maxH * 42 / 100
	}
	h = max(gtx.Dp(120), min(h, maxH-gtx.Dp(120)))
	barH := gtx.Dp(32)
	if d.hidden {
		h = barH
	} else {
		d.curH = h
	}
	d.top = maxH - h

	gtx.Constraints = layout.Exact(image.Pt(gtx.Constraints.Max.X, h))
	fill(gtx, pal.Bg)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return d.layoutBar(gtx, barH) }),
		layout.Flexed(1, func(gtx C) D {
			if d.hidden {
				return D{}
			}
			return d.tabs[d.active].Layout(gtx)
		}),
	)
}

// scrollBar moves the tab bar: the wheel (vertical too) scrolls it, and a tab
// that was just activated comes into view.
func (d *Dock) scrollBar(gtx C) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.wheelTag, Kinds: pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok && len(d.tabs) > 0 {
			p := &d.bar.Position
			p.Offset += int(pe.Scroll.Y)
			p.BeforeEnd = true
		}
	}
	p := &d.bar.Position
	if d.reveal && (d.active <= p.First || d.active >= p.First+p.Count-1) {
		// fully visible only if the bar starts from it, or it all fits
		p.First, p.Offset, p.BeforeEnd = d.active, 0, true
	}
	d.reveal = false
}

// drag resizes the dock from its top-edge grip. Pointer positions are
// relative to the grip, which moves while dragging: they are turned into
// absolute positions with the dock's top of the frame they were hit-tested in,
// and the height is set from that absolute position (no accumulated deltas,
// which overshoot when several drag events arrive in one frame). Events are
// read before the height is computed so the dock follows in the same frame.
func (d *Dock) drag(gtx C, maxH int) {
	prevTop := d.top
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &d.dragTag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			break
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			d.dragging, d.grabY, d.height = true, pe.Position.Y, d.curH
		case pointer.Drag:
			if d.dragging {
				y := float32(prevTop) + pe.Position.Y - d.grabY // where the dock top should be
				d.height = maxH - int(y+0.5)
			}
		case pointer.Release, pointer.Cancel:
			d.dragging = false
		}
	}
}

func (d *Dock) layoutBar(gtx C, barH int) D {
	th := d.app.th
	sz := image.Pt(gtx.Constraints.Max.X, barH)
	fillRect(gtx, pal.Header, image.Rectangle{Max: sz})
	fillRect(gtx, pal.Border, image.Rect(0, 0, sz.X, gtx.Dp(1)))

	gtx.Constraints = layout.Exact(sz)
	dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx C) D {
			d.scrollBar(gtx)
			// around the list, which only takes horizontal scrolling
			defer clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops).Pop()
			event.Op(gtx.Ops, &d.wheelTag)
			return d.bar.Layout(gtx, len(d.tabs), func(gtx C, i int) D {
				t := d.tabs[i]
				active := i == d.active
				m := op.Record(gtx.Ops)
				dims := layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return d.tabBtn[i].Layout(gtx, func(gtx C) D {
							c := pal.TextDim
							if active || d.tabBtn[i].Hovered() {
								c = pal.TextBright
							}
							return layout.Inset{Left: 12, Right: 4, Top: 6, Bottom: 6}.Layout(gtx, func(gtx C) D {
								return iconText(gtx, th, t.Icon(), 12, c, t.Title())
							})
						})
					}),
					layout.Rigid(func(gtx C) D {
						return layout.Inset{Right: 6}.Layout(gtx, func(gtx C) D { return d.app.tipIcon(gtx, &d.closeBt[i], icClose, 12, "Close") })
					}),
				)
				call := m.Stop()
				if active {
					fillRect(gtx, pal.Panel, image.Rectangle{Max: image.Pt(dims.Size.X, barH)})
					fillRect(gtx, pal.Accent, image.Rect(0, barH-gtx.Dp(2), dims.Size.X, barH))
				}
				call.Add(gtx.Ops)
				return D{Size: image.Pt(dims.Size.X, barH)}
			})
		}),
		layout.Rigid(func(gtx C) D {
			ic, tip := icExpand, "Minimize"
			if d.hidden {
				ic, tip = icExpandLess, "Restore"
			}
			return d.app.tipIcon(gtx, &d.minBtn, ic, 16, tip)
		}),
		layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
	)

	// drag the top edge to resize; last, as the tab list covers the whole bar
	grip := clip.Rect{Max: image.Pt(sz.X, gtx.Dp(5))}.Push(gtx.Ops)
	pointer.CursorRowResize.Add(gtx.Ops)
	event.Op(gtx.Ops, &d.dragTag)
	grip.Pop()
	return dims
}
