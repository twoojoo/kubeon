package ui

import (
	"fmt"
	"image"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const clusterBarWidth = unit.Dp(52)

// barItem is the state of a cluster's icon in the bar.
type barItem struct {
	click   widget.Clickable
	menuTag int
}

// clusterBar is the column of open clusters on the left edge.
type clusterBar struct {
	list   widget.List
	addBtn widget.Clickable
}

// state is the connection state of the session: its label and color.
func (s *session) state() (string, colorNRGBA) {
	switch {
	case s.cluster != nil && s.lost != nil:
		return "connection lost", pal.Err
	case s.cluster != nil:
		return "connected · " + s.cluster.Version(), pal.Ok
	case s.connecting != "":
		return "connecting…", pal.Warn
	case s.connErr != nil:
		return "connection failed", pal.Err
	}
	return "disconnected", pal.TextDim
}

func (a *App) layoutClusterBar(gtx C) D {
	b := &a.bar
	b.list.Axis = layout.Vertical
	w := gtx.Dp(clusterBarWidth)
	gtx.Constraints = layout.Exact(image.Pt(w, gtx.Constraints.Max.Y))
	fill(gtx, pal.Header)
	if b.addBtn.Clicked(gtx) {
		a.cur.pickContext()
	}
	if b.addBtn.Hovered() {
		a.hint("bar/add", "Open a cluster")
	}
	if a.panels.menuBtn.Clicked(gtx) {
		a.toggleSidebar()
	}
	open := a.sessions // closing one while drawing must not shift the others
	bars := func(gtx C) D {
		l := material.List(a.th, &b.list)
		l.AnchorStrategy = material.Overlay // a reserved scrollbar column would cut the icons
		return l.Layout(gtx, len(open)+1, func(gtx C, i int) D {
			gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
			if i == len(open) {
				return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
					return layout.Center.Layout(gtx, func(gtx C) D { return iconOnly(gtx, &b.addBtn, icAdd, 20) })
				})
			}
			return a.layoutBarItem(gtx, open[i], i)
		})
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(layout.Spacer{Height: 6}.Layout),
		layout.Flexed(1, bars),
		layout.Rigid(func(gtx C) D {
			gtx.Constraints.Min.X = w
			tip := "Hide the sidebar"
			if a.panels.sidePx == 0 {
				tip = "Show the sidebar"
			}
			return layout.Inset{Top: 6, Bottom: 8}.Layout(gtx, func(gtx C) D {
				return layout.Center.Layout(gtx, func(gtx C) D {
					return a.tipIcon(gtx, &a.panels.menuBtn, icMenu, 20, tip+"  ("+shortcutLabel("B")+")")
				})
			})
		}),
	)
}

func (a *App) layoutBarItem(gtx C, s *session, i int) D {
	if s.bar.click.Clicked(gtx) {
		a.switchTo(s)
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &s.bar.menuTag, Kinds: pointer.Press})
		if !ok {
			break
		}
		if e, ok := ev.(pointer.Event); ok && e.Buttons.Contain(pointer.ButtonSecondary) {
			a.clusterMenu(s)
		}
	}
	state, stateC := s.state()
	if s.bar.click.Hovered() {
		tip := s.ctx + "\n" + state
		if i < 9 {
			tip += "  (" + shortcutLabel(itoa(i+1)) + ")"
		}
		a.hint("bar/"+s.ctx, tip)
	}
	protected := a.prefs.Protected(s.ctx)
	tile := gtx.Dp(48)
	sz := image.Pt(gtx.Constraints.Max.X, tile)
	if protected {
		sz.Y += gtx.Dp(14) // room for the PROD label
	}
	gtx.Constraints = layout.Exact(sz)
	defer clip.Rect{Max: sz}.Push(gtx.Ops).Pop()
	dims := s.bar.click.Layout(gtx, func(gtx C) D {
		const av = 34
		p := image.Pt((sz.X-gtx.Dp(av))/2, (tile-gtx.Dp(av))/2)
		box := image.Rectangle{Min: p, Max: p.Add(image.Pt(gtx.Dp(av), gtx.Dp(av)))}
		switch {
		case s == a.cur:
			fillRRect(gtx, withAlpha(pal.Accent, 0x50), image.Rect(gtx.Dp(4), gtx.Dp(2), sz.X-gtx.Dp(4), sz.Y-gtx.Dp(2)), gtx.Dp(8))
			fillRRect(gtx, pal.Accent, image.Rect(0, gtx.Dp(8), gtx.Dp(3), sz.Y-gtx.Dp(8)), gtx.Dp(1))
		case s.bar.click.Hovered():
			fillRRect(gtx, pal.TextDim, image.Rect(0, gtx.Dp(16), gtx.Dp(3), sz.Y-gtx.Dp(16)), gtx.Dp(1))
		}
		at := func(p image.Point, w layout.Widget) {
			st := op.Offset(p).Push(gtx.Ops)
			g := gtx
			g.Constraints = layout.Constraints{Max: sz}
			w(g)
			st.Pop()
		}
		at(p, func(gtx C) D { return avatarText(gtx, a.th, s.ctx, distinctInitials(s.ctx, a.contexts), av) })
		r := gtx.Dp(12)
		fillRRect(gtx, pal.Header, image.Rect(box.Max.X-r+gtx.Dp(3), box.Max.Y-r+gtx.Dp(3), box.Max.X+gtx.Dp(3), box.Max.Y+gtx.Dp(3)), r/2)
		at(image.Pt(box.Max.X-gtx.Dp(7), box.Max.Y-gtx.Dp(7)), func(gtx C) D { return dot(gtx, stateC, 8) })
		if protected { // a label, not an outline: that reads as "selected"
			m := op.Record(gtx.Ops)
			g := gtx
			g.Constraints = layout.Constraints{Max: sz}
			d := rbg(g, pal.Err, 4, func(gtx C) D {
				return insetHV(4, 0).Layout(gtx, func(gtx C) D { return lbl(gtx, a.th, fontSans, 9, pal.OnAccent, "PROD") })
			})
			c := m.Stop()
			st := op.Offset(image.Pt((sz.X-d.Size.X)/2, box.Max.Y+gtx.Dp(5))).Push(gtx.Ops)
			c.Add(gtx.Ops)
			st.Pop()
		}
		if s.unread > 0 {
			n := itoa(s.unread)
			if s.unread > 99 {
				n = "99+"
			}
			m := op.Record(gtx.Ops)
			g := gtx
			g.Constraints = layout.Constraints{Max: sz}
			d := rbg(g, pal.Err, 7, func(gtx C) D {
				return insetHV(4, 0).Layout(gtx, func(gtx C) D { return lbl(gtx, a.th, fontSans, 10, pal.OnAccent, n) })
			})
			c := m.Stop()
			st := op.Offset(image.Pt(sz.X-d.Size.X-gtx.Dp(2), gtx.Dp(1))).Push(gtx.Ops)
			c.Add(gtx.Ops)
			st.Pop()
		}
		return D{Size: sz}
	})
	// right click, under the clickable's own area
	pass := pointer.PassOp{}.Push(gtx.Ops)
	event.Op(gtx.Ops, &s.bar.menuTag)
	pass.Pop()
	return dims
}

// clusterMenu is the context menu of a cluster's icon.
func (a *App) clusterMenu(s *session) {
	items := []*menuItem{
		{icon: icCluster, label: "Show", action: func() { a.switchTo(s) }},
		{icon: icRestart, label: "Reconnect", action: func() { a.confirmReconnect(s) }},
		{icon: icClose, label: "Close", danger: true, action: func() { a.confirmClose(s) }},
	}
	a.overlay = &ContextMenu{app: a.cur, at: a.pointer, title: s.ctx, items: items, sel: -1}
}

// confirmReconnect drops and re-opens the connection; a working one asks
// first, since its shells, logs and tunnels end.
func (a *App) confirmReconnect(s *session) {
	if s.cluster == nil {
		s.connect()
		return
	}
	a.overlay = newConfirm(s, "Reconnect",
		fmt.Sprintf("Reconnect to %s?\n\nIts shells, logs and tunnels are closed (pinned tunnels are re-opened).", s.ctx), false,
		func(bool) { s.connect() })
}
