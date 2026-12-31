package ui

import (
	"image"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// Picker is a filterable list overlay (namespaces, contexts, command palette).
type Picker struct {
	app       *session
	title     string
	items     []string
	matches   []int
	sel       int
	allowFree bool
	onPick    func(string)
	exact     func(string) bool // free text accepted as-is when true
	free      bool              // the typed text is a value of its own (exact)
	hint      string            // editor placeholder
	okLabel   string            // when set, Cancel and OK buttons are shown
	icon      *widget.Icon      // item icon override
	done      bool
	focused   bool
	lastQ     string

	editor widget.Editor
	list   widget.List
	tag    int

	okBtn, cancelBtn widget.Clickable
}

// prefill proposes a value: it is selected, so typing replaces it.
func (p *Picker) prefill(s string) {
	p.editor.SetText(s)
	p.editor.SetCaret(p.editor.Len(), 0)
}

// setItems replaces the entries, keeping the typed text and the selection.
func (p *Picker) setItems(items []string) {
	cur := ""
	if p.sel >= 0 && p.sel < len(p.matches) {
		cur = p.items[p.matches[p.sel]]
	}
	pos := p.list.Position
	p.items, p.lastQ = items, "\x00"
	p.refilter()
	for i, m := range p.matches {
		if items[m] == cur {
			p.sel, p.list.Position = i, pos
			return
		}
	}
}

func newPicker(a *session, title string, items []string, allowFree bool, onPick func(string)) *Picker {
	p := Picker{app: a, title: title, items: items, allowFree: allowFree, onPick: onPick, lastQ: "\x00"}
	p.editor.SingleLine = true
	p.editor.Submit = true
	p.list.Axis = layout.Vertical
	return &p
}

func (p *Picker) Done() bool { return p.done }

func (p *Picker) refilter() {
	q := strings.ToLower(strings.TrimSpace(p.editor.Text()))
	if q == p.lastQ {
		return
	}
	p.lastQ = q
	p.matches = p.matches[:0]
	terms := strings.Fields(q)
	var prefix, rest []int
	for i, it := range p.items {
		l := strings.ToLower(it)
		ok := true
		for _, t := range terms {
			if !strings.Contains(l, t) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if len(terms) > 0 && strings.HasPrefix(l, terms[0]) {
			prefix = append(prefix, i)
		} else {
			rest = append(rest, i)
		}
	}
	p.matches = append(append(p.matches, prefix...), rest...)
	// what is highlighted is what Enter does: the typed text when it is a
	// command of its own, else the first match
	raw := strings.TrimSpace(p.editor.Text())
	p.free = p.allowFree && raw != "" && p.exact != nil && p.exact(raw)
	p.sel = p.firstSel()
	p.list.Position = layout.Position{}
}

// firstSel is the topmost selection: -1 stands for the typed text.
func (p *Picker) firstSel() int {
	if p.free {
		return -1
	}
	return 0
}

func (p *Picker) pick(gtx C) {
	p.refilter() // the last keystrokes may come in this same frame
	raw := strings.TrimSpace(p.editor.Text())
	var val string
	switch {
	case p.sel >= 0 && p.sel < len(p.matches):
		val = p.items[p.matches[p.sel]]
	case p.allowFree:
		val = raw
	default:
		return
	}
	p.done = true
	gtx.Execute(key.FocusCmd{})
	if val != "" {
		p.onPick(val)
	}
}

func (p *Picker) Layout(gtx C) D {
	th := p.app.th
	if !p.focused {
		gtx.Execute(key.FocusCmd{Tag: &p.editor})
		p.focused = true
	}
	for {
		ev, ok := gtx.Event(
			key.Filter{Focus: &p.editor, Name: key.NameUpArrow},
			key.Filter{Focus: &p.editor, Name: key.NameDownArrow},
			key.Filter{Focus: &p.editor, Name: key.NameTab},
		)
		if !ok {
			break
		}
		if e, ok := ev.(key.Event); ok && e.State == key.Press {
			switch e.Name {
			case key.NameUpArrow:
				p.sel = max(p.firstSel(), p.sel-1)
			case key.NameDownArrow, key.NameTab:
				p.sel = min(len(p.matches)-1, p.sel+1)
			}
			p.list.ScrollTo(max(0, p.sel-5))
		}
	}
	for {
		ev, ok := p.editor.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.SubmitEvent); ok {
			p.pick(gtx)
		}
	}
	p.refilter()
	if p.okBtn.Clicked(gtx) {
		p.pick(gtx)
	}
	if p.cancelBtn.Clicked(gtx) {
		p.done = true
	}

	w := min(gtx.Dp(640), gtx.Constraints.Max.X-gtx.Dp(40))
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	return rborder(gtx, pal.Border, pal.Panel, 10, func(gtx C) D {
		return inset(1).Layout(gtx, func(gtx C) D {
			return layout.Inset{}.Layout(gtx, func(gtx C) D {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return layout.Inset{Left: 14, Right: 14, Top: 10}.Layout(gtx, func(gtx C) D {
							return lbl(gtx, th, fontSans, 12, pal.TextDim, p.title)
						})
					}),
					layout.Rigid(func(gtx C) D {
						return insetHV(14, 10).Layout(gtx, func(gtx C) D {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx C) D { return mdi(gtx, icSearch, pal.Accent, 20) }),
								layout.Rigid(layout.Spacer{Width: 10}.Layout),
								layout.Flexed(1, func(gtx C) D {
									hint := p.hint
									if hint == "" {
										hint = "Type to filter…"
									}
									e := material.Editor(th, &p.editor, hint)
									e.TextSize = 16
									e.Color = pal.TextBright
									e.HintColor = pal.TextDim
									return e.Layout(gtx)
								}),
							)
						})
					}),
					layout.Rigid(func(gtx C) D { return hline(gtx, pal.Border) }),
					layout.Rigid(func(gtx C) D {
						if !p.free || len(p.items) == 0 {
							return D{}
						}
						sz := image.Pt(gtx.Constraints.Max.X, gtx.Dp(32))
						c := pal.TextDim
						if p.sel < 0 {
							c = pal.TextBright
							fillRRect(gtx, pal.Selected, image.Rect(gtx.Dp(6), 0, sz.X-gtx.Dp(6), sz.Y), gtx.Dp(5))
						}
						gtx.Constraints = layout.Exact(sz)
						return layout.Inset{Left: 16, Right: 16}.Layout(gtx, func(gtx C) D {
							return layout.W.Layout(gtx, func(gtx C) D {
								return iconText(gtx, th, icCommand, 13, c, "Run “"+strings.TrimSpace(p.editor.Text())+"”")
							})
						})
					}),
					layout.Rigid(func(gtx C) D {
						if p.okLabel == "" {
							return D{}
						}
						return insetHV(14, 12).Layout(gtx, func(gtx C) D {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, layout.Spacer{}.Layout),
								layout.Rigid(func(gtx C) D { return pillButton(gtx, th, &p.cancelBtn, nil, "Cancel", pal.Text, pal.Hover) }),
								layout.Rigid(layout.Spacer{Width: 8}.Layout),
								layout.Rigid(func(gtx C) D { return button(gtx, th, &p.okBtn, p.okLabel, pal.Primary) }),
							)
						})
					}),
					layout.Rigid(func(gtx C) D {
						if len(p.items) == 0 {
							return D{}
						}
						rh := gtx.Dp(32)
						n := min(len(p.matches), 14)
						gtx.Constraints.Max.Y = max(rh, n*rh)
						gtx.Constraints.Min.Y = gtx.Constraints.Max.Y
						area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
						event.Op(gtx.Ops, &p.tag)
						pointer.CursorPointer.Add(gtx.Ops)
						for {
							ev, ok := gtx.Event(pointer.Filter{Target: &p.tag, Kinds: pointer.Press})
							if !ok {
								break
							}
							if pe, ok := ev.(pointer.Event); ok {
								idx := p.list.Position.First + (int(pe.Position.Y)+p.list.Position.Offset)/rh
								if idx < len(p.matches) {
									p.sel = idx
									p.pick(gtx)
								}
							}
						}
						d := material.List(th, &p.list).Layout(gtx, len(p.matches), func(gtx C, i int) D {
							sz := image.Pt(gtx.Constraints.Max.X, rh)
							if i == p.sel {
								fillRRect(gtx, pal.Selected, image.Rect(gtx.Dp(6), 0, sz.X-gtx.Dp(6), rh), gtx.Dp(5))
							}
							gtx.Constraints = layout.Exact(sz)
							return layout.Inset{Left: unit.Dp(16)}.Layout(gtx, func(gtx C) D {
								return layout.W.Layout(gtx, func(gtx C) D {
									c, ic := pal.Text, pal.TextDim
									if i == p.sel {
										c, ic = pal.TextBright, pal.Accent
									}
									item := p.items[p.matches[i]]
									title, sub, hasSub := strings.Cut(item, "  ·  ")
									return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
										layout.Rigid(func(gtx C) D {
											ico := p.icon
											if ico == nil {
												ico = pickerIcon(item)
											}
											return mdi(gtx, ico, ic, 16)
										}),
										layout.Rigid(layout.Spacer{Width: 10}.Layout),
										layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 13, c, title) }),
										layout.Rigid(func(gtx C) D {
											if !hasSub {
												return D{}
											}
											return layout.Inset{Left: 10}.Layout(gtx, func(gtx C) D {
												return lbl(gtx, th, fontMono, 11, pal.TextDim, sub)
											})
										}),
									)
								})
							})
						})
						area.Pop()
						return d
					}),
				)
			})
		})
	})
}

// Confirm is a yes/no modal with optional boolean options.
type Confirm struct {
	app        *session
	title, msg string
	danger     bool
	optLabels  []string
	opts       []bool
	optBtns    []widget.Clickable
	onOK       func(opts []bool)
	done       bool
	ok, cancel widget.Clickable

	// protected contexts: the user must type typeName to enable OK
	typeName string
	prodCtx  string
	typed    widget.Editor
	focused  bool
}

func (c *Confirm) armed() bool {
	return c.typeName == "" || strings.TrimSpace(c.typed.Text()) == c.typeName
}

func (c *Confirm) accept() {
	if !c.armed() {
		return
	}
	c.done = true
	c.onOK(c.opts)
}

// newConfirm: danger dialogs offer a single "force" option.
func newConfirm(a *session, title, msg string, danger bool, onOK func(bool)) *Confirm {
	var labels []string
	if danger && title == "Delete" {
		labels = []string{"Force (grace 0)"}
	}
	return newConfirmOpts(a, title, msg, danger, labels, make([]bool, len(labels)), func(o []bool) {
		onOK(len(o) > 0 && o[0])
	})
}

func newConfirmOpts(a *session, title, msg string, danger bool, labels []string, defaults []bool, onOK func([]bool)) *Confirm {
	return &Confirm{app: a, title: title, msg: msg, danger: danger, optLabels: labels,
		opts: append([]bool(nil), defaults...), optBtns: make([]widget.Clickable, len(labels)), onOK: onOK}
}

func (c *Confirm) Done() bool { return c.done }

// handleKeys: Enter accepts, unless another control has the focus (then it
// presses that one); Tab moves between the controls of the dialog.
func (c *Confirm) handleKeys(gtx C) {
	stops := []event.Tag{}
	if c.typeName != "" {
		stops = append(stops, &c.typed)
	}
	for i := range c.optBtns {
		stops = append(stops, &c.optBtns[i])
	}
	stops = append(stops, &c.cancel, &c.ok)
	at := -1
	for i, s := range stops {
		if gtx.Focused(s) {
			at = i
		}
	}
	filters := []event.Filter{key.Filter{Name: key.NameTab, Optional: key.ModShift}}
	if at < 0 || stops[at] == event.Tag(&c.ok) || stops[at] == event.Tag(&c.typed) {
		filters = append(filters, key.Filter{Name: key.NameReturn}, key.Filter{Name: key.NameEnter})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		if e.Name != key.NameTab {
			c.accept()
			return
		}
		switch {
		case !e.Modifiers.Contain(key.ModShift):
			at = (at + 1) % len(stops)
		case at <= 0:
			at = len(stops) - 1
		default:
			at--
		}
		gtx.Execute(key.FocusCmd{Tag: stops[at]})
	}
}

// focusRing outlines the control Enter would press.
func focusRing(gtx C, tag event.Tag, w layout.Widget) D {
	c := colorNRGBA{}
	if gtx.Focused(tag) {
		c = pal.TextBright
	}
	return widget.Border{Color: c, CornerRadius: 7, Width: 1.5}.Layout(gtx, func(gtx C) D { return inset(2).Layout(gtx, w) })
}

func (c *Confirm) Layout(gtx C) D {
	th := c.app.th
	if !c.focused && c.typeName == "" {
		// the focus starts on the main button and Tab stays in the dialog
		gtx.Execute(key.FocusCmd{Tag: &c.ok})
		c.focused = true
	}
	c.handleKeys(gtx)
	if c.typeName != "" {
		if !c.focused {
			c.typed.SingleLine, c.typed.Submit = true, true
			gtx.Execute(key.FocusCmd{Tag: &c.typed})
			c.focused = true
		}
		for {
			ev, ok := c.typed.Update(gtx)
			if !ok {
				break
			}
			if _, ok := ev.(widget.SubmitEvent); ok {
				c.accept()
			}
		}
	}
	if c.ok.Clicked(gtx) {
		c.accept()
	}
	if c.cancel.Clicked(gtx) {
		c.done = true
	}
	for i := range c.optBtns {
		if c.optBtns[i].Clicked(gtx) {
			c.opts[i] = !c.opts[i]
		}
	}
	w := min(gtx.Dp(460), gtx.Constraints.Max.X-gtx.Dp(40))
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	return rborder(gtx, pal.Border, pal.Panel, 10, func(gtx C) D {
		return inset(1).Layout(gtx, func(gtx C) D {
			return layout.Inset{}.Layout(gtx, func(gtx C) D {
				return inset(18).Layout(gtx, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							ic, col := icInfo, pal.Accent
							if c.danger {
								ic, col = icWarning, pal.Err
							}
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx C) D {
									return rbg(gtx, withAlpha(col, 0x30), 18, func(gtx C) D {
										return inset(7).Layout(gtx, func(gtx C) D { return mdi(gtx, ic, col, 20) })
									})
								}),
								layout.Rigid(layout.Spacer{Width: 12}.Layout),
								layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 17, pal.TextBright, c.title) }),
							)
						}),
						layout.Rigid(layout.Spacer{Height: 10}.Layout),
						layout.Rigid(func(gtx C) D {
							l := material.Body1(th, c.msg)
							l.Color = pal.Text
							return l.Layout(gtx)
						}),
						layout.Rigid(func(gtx C) D {
							if c.typeName == "" {
								if c.app.ctx == "" {
									return D{}
								}
								return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D { // which cluster this acts on
									return iconText(gtx, th, icCluster, 12, pal.TextDim, c.app.ctx)
								})
							}
							return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
									layout.Rigid(func(gtx C) D {
										return rbg(gtx, withAlpha(pal.Err, 0x22), 6, func(gtx C) D {
											gtx.Constraints.Min.X = gtx.Constraints.Max.X
											return insetHV(9, 6).Layout(gtx, func(gtx C) D {
												return iconText(gtx, th, icWarning, 12, pal.Err, "Protected context: "+c.prodCtx)
											})
										})
									}),
									layout.Rigid(layout.Spacer{Height: 10}.Layout),
									layout.Rigid(func(gtx C) D {
										return lbl(gtx, th, fontSans, 12, pal.Text, "Type "+c.typeName+" to confirm")
									}),
									layout.Rigid(layout.Spacer{Height: 4}.Layout),
									layout.Rigid(func(gtx C) D {
										b := pal.Border
										if c.armed() {
											b = pal.Ok
										} else if gtx.Focused(&c.typed) {
											b = pal.Err
										}
										return rborder(gtx, b, pal.Bg, 6, func(gtx C) D {
											gtx.Constraints.Min.X = gtx.Constraints.Max.X
											return insetHV(8, 6).Layout(gtx, func(gtx C) D {
												e := material.Editor(th, &c.typed, c.typeName)
												e.Font, e.TextSize, e.Color, e.HintColor = fontMono, 13, pal.TextBright, withAlpha(pal.TextDim, 0x80)
												return e.Layout(gtx)
											})
										})
									}),
								)
							})
						}),
						layout.Rigid(func(gtx C) D {
							if len(c.optLabels) == 0 {
								return D{}
							}
							var ch []layout.FlexChild
							for i := range c.optLabels {
								i := i
								ch = append(ch, layout.Rigid(func(gtx C) D {
									return focusRing(gtx, &c.optBtns[i], func(gtx C) D {
										return toggle(gtx, th, &c.optBtns[i], c.optLabels[i], c.opts[i])
									})
								}))
							}
							return layout.Inset{Top: 12}.Layout(gtx, func(gtx C) D {
								return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
							})
						}),
						layout.Rigid(layout.Spacer{Height: 16}.Layout),
						layout.Rigid(func(gtx C) D {
							return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
								layout.Flexed(1, layout.Spacer{}.Layout),
								layout.Rigid(func(gtx C) D {
									return focusRing(gtx, &c.cancel, func(gtx C) D { return pillButton(gtx, th, &c.cancel, nil, "Cancel", pal.Text, pal.Hover) })
								}),
								layout.Rigid(layout.Spacer{Width: 8}.Layout),
								layout.Rigid(func(gtx C) D {
									col := pal.Primary
									if c.danger {
										col = pal.Err
									}
									if !c.armed() {
										col = pal.Border
									}
									return focusRing(gtx, &c.ok, func(gtx C) D { return button(gtx, th, &c.ok, c.title, col) })
								}),
							)
						}),
					)
				})
			})
		})
	})
}

// pickerIcon picks an icon for a picker entry.
func pickerIcon(item string) *widget.Icon {
	if _, gvr, ok := strings.Cut(item, "  ·  "); ok {
		return iconFor(gvr)
	}
	switch {
	case strings.HasPrefix(item, "ns ") || item == "All namespaces":
		return icNamespace
	case strings.HasPrefix(item, "ctx "):
		return icCluster
	case strings.Contains(item, "→"):
		return icForward
	case strings.Contains(item, ":") && !strings.Contains(item, " "):
		return icForward
	}
	return icCommand
}
