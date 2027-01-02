package ui

import (
	"image"

	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

const formPad = unit.Dp(24)

// railItem is a section of a dialog with a rail.
type railItem struct {
	ic     *widget.Icon
	label  string
	group  string // caption above the item, when it starts a group
	marked bool   // something is set in the section
}

// railDialog is a dialog of a fixed size with its sections on the left:
// switching section moves nothing.
type railDialog struct {
	btns  []widget.Clickable
	sel   int
	rail  layout.List
	list  widget.List // of the section
	close widget.Clickable
}

// update handles the clicks on n sections.
func (d *railDialog) update(gtx C, n int) {
	for len(d.btns) < n {
		d.btns = append(d.btns, widget.Clickable{})
	}
	for i := range d.btns[:n] {
		if d.btns[i].Clicked(gtx) && d.sel != i {
			d.sel = i
			d.list.Position = layout.Position{}
		}
	}
	if d.sel >= n {
		d.sel = 0
	}
}

// Layout draws the dialog; update must have been called with the same items.
func (d *railDialog) Layout(gtx C, th *material.Theme, width, height unit.Dp, title string, items []railItem, heading string, body layout.Widget) D {
	w := min(gtx.Dp(width), gtx.Constraints.Max.X-gtx.Dp(40))
	h := min(gtx.Dp(height), gtx.Constraints.Max.Y-gtx.Dp(20))
	gtx.Constraints = layout.Exact(image.Pt(max(0, w), max(0, h)))
	railW := gtx.Dp(188)
	if w < gtx.Dp(560) {
		railW = gtx.Dp(140)
	}
	d.rail.Axis = layout.Vertical
	return rborder(gtx, pal.Border, pal.Panel, 12, func(gtx C) D {
		return inset(1).Layout(gtx, func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X, gtx.Constraints.Max.X = railW, railW
					sz, r := gtx.Constraints.Max, gtx.Dp(11)
					paint.FillShape(gtx.Ops, pal.Sidebar, clip.RRect{Rect: image.Rectangle{Max: sz}, NW: r, SW: r}.Op(gtx.Ops))
					layout.Inset{Left: 10, Right: 10, Top: 20, Bottom: 10}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								return layout.Inset{Left: 10, Bottom: 16}.Layout(gtx, func(gtx C) D { return lbl(gtx, th, fontBold, 13, pal.TextBright, title) })
							}),
							layout.Flexed(1, func(gtx C) D {
								return d.rail.Layout(gtx, len(items), func(gtx C, i int) D { return d.railEntry(gtx, th, i, items[i]) })
							}),
						)
					})
					return D{Size: sz}
				}),
				layout.Rigid(func(gtx C) D { return vline(gtx, pal.Border) }),
				layout.Flexed(1, func(gtx C) D { return d.column(gtx, th, heading, body) }),
			)
		})
	})
}

func (d *railDialog) railEntry(gtx C, th *material.Theme, i int, it railItem) D {
	cl := &d.btns[i]
	entry := func(gtx C) D {
		return cl.Layout(gtx, func(gtx C) D {
			b, c, ic := colorNRGBA{}, pal.Text, pal.TextDim
			if cl.Hovered() {
				b = pal.Hover
			}
			if i == d.sel {
				b, c, ic = pal.Selected, pal.TextBright, pal.Accent
			}
			return rbg(gtx, b, 7, func(gtx C) D {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return insetHV(10, 8).Layout(gtx, func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx C) D { return mdi(gtx, it.ic, ic, 16) }),
						layout.Rigid(layout.Spacer{Width: 10}.Layout),
						layout.Flexed(1, func(gtx C) D { return lbl(gtx, th, fontSans, 13, c, it.label) }),
						layout.Rigid(func(gtx C) D {
							if !it.marked {
								return D{}
							}
							return dot(gtx, pal.Accent, 6)
						}),
					)
				})
			})
		})
	}
	return layout.Inset{Bottom: 2}.Layout(gtx, func(gtx C) D {
		if it.group == "" {
			return entry(gtx)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				return layout.Inset{Left: 10, Right: 10, Top: 16, Bottom: 6}.Layout(gtx, func(gtx C) D {
					return lbl(gtx, th, fontSans, 11, pal.TextDim, it.group)
				})
			}),
			layout.Rigid(entry),
		)
	})
}

// column lays out the heading and the scrollable body of a section.
func (d *railDialog) column(gtx C, th *material.Theme, heading string, body layout.Widget) D {
	d.list.Axis = layout.Vertical
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return layout.Inset{Left: formPad, Right: 14, Top: 18, Bottom: 14}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return lbl(gtx, th, fontSans, 17, pal.TextBright, heading) }),
					layout.Rigid(func(gtx C) D { return iconOnly(gtx, &d.close, icClose, 16) }),
				)
			})
		}),
		layout.Flexed(1, func(gtx C) D {
			return material.List(th, &d.list).Layout(gtx, 1, func(gtx C, _ int) D {
				return layout.Inset{Left: formPad, Right: formPad, Bottom: 14}.Layout(gtx, body)
			})
		}),
	)
}

// note is an explanation, on as many lines as it takes.
func note(gtx C, th *material.Theme, c colorNRGBA, s string) D {
	l := material.Body2(th, s)
	l.Font, l.Color, l.TextSize = fontSans, c, 12
	return l.Layout(gtx)
}

// settingRow is a setting with its explanation on the left and its control on
// the right.
func settingRow(gtx C, th *material.Theme, title, desc string, control layout.Widget) D {
	return insetHV(0, 11).Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 13, pal.TextBright, title) }),
					layout.Rigid(func(gtx C) D {
						if desc == "" {
							return D{}
						}
						return layout.Inset{Top: 3}.Layout(gtx, func(gtx C) D { return note(gtx, th, pal.TextDim, desc) })
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Width: 24}.Layout),
			layout.Rigid(func(gtx C) D { gtx.Constraints.Min = image.Point{}; return control(gtx) }),
		)
	})
}

// switchButton is an on/off switch.
func switchButton(gtx C, cl *widget.Clickable, on bool) D {
	return cl.Layout(gtx, func(gtx C) D {
		w, h, m := gtx.Dp(34), gtx.Dp(20), gtx.Dp(3)
		track, knob, x := pal.Border, pal.TextDim, m
		if on {
			track, knob, x = pal.Primary, pal.OnPrimary, w-h+m
		}
		if cl.Hovered() {
			track = lighten(track, 0.12)
		}
		fillRRect(gtx, track, image.Rect(0, 0, w, h), h/2)
		k := h - 2*m
		fillRRect(gtx, knob, image.Rect(x, m, x+k, m+k), k/2)
		pointer.CursorPointer.Add(gtx.Ops)
		return D{Size: image.Pt(w, h)}
	})
}

// stepper shows a value between a minus and a plus button.
func stepper(gtx C, th *material.Theme, less, more *widget.Clickable, value string) D {
	return rborder(gtx, pal.Border, pal.Bg, 7, func(gtx C) D {
		return inset(2).Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return pillButton(gtx, th, less, nil, "−", pal.Text, colorNRGBA{}) }),
				layout.Rigid(func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Dp(48)
					gtx.Constraints.Max.X = gtx.Constraints.Min.X
					return lblAlign(gtx, th, fontSans, 13, pal.TextBright, value, text.Middle)
				}),
				layout.Rigid(func(gtx C) D { return pillButton(gtx, th, more, nil, "+", pal.Text, colorNRGBA{}) }),
			)
		})
	})
}
