package ui

import (
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"
)

// shortcut is one line of the help panel.
type shortcut struct{ keys, what string }

type shortcutGroup struct {
	title string
	items []shortcut
}

// shortcutGroups documents handleKeys, the terminal and the pointer.
func shortcutGroups() []shortcutGroup {
	sc := shortcutLabel
	return []shortcutGroup{
		{"GENERAL", []shortcut{
			{": or " + sc("K"), "command palette: resources, ns, ctx, pf, xray…"},
			{"? or F1", "this help"},
			{"n / 0", "choose the namespace / all namespaces"},
			{"b or Esc", "back, or close what is open"},
			{sc("T") + " / " + sc("W"), "new tab / close tab"},
			{"Ctrl Tab", "next tab (Shift: previous)"},
			{sc("1") + "…9", "switch cluster"},
			{sc("B"), "show or hide the sidebar"},
			{"a", "assistant"},
			{sc(","), "preferences"},
			{sc("+") + " / " + sc("−") + " / " + sc("0"), "interface size"},
		}},
		{"TABLE", []shortcut{
			{"↑ ↓ or j k", "move (g / G: first / last)"},
			{"/", "filter: regex, -f fuzzy, -l label=value"},
			{"Enter", "open: details, or the pods of a namespace"},
			{"Space", "select the row (" + sc("click") + ", Shift click)"},
			{sc("A"), "select all rows"},
			{"w", "more columns"},
			{"m", "bookmark this view"},
			{"Ctrl R", "refresh"},
		}},
		{"RESOURCE", []shortcut{
			{"d / y / e", "describe / YAML / edit"},
			{"l / p", "logs / logs of the previous run"},
			{"s", "shell (pods)"},
			{"Shift F", "port-forward"},
			{"x", "XRay; decode (secrets)"},
			{"v", "values (Helm)"},
			{"r", "restart; drain (nodes)"},
			{"c / u", "cordon / uncordon (nodes)"},
			{"Ctrl D", "delete the selected rows"},
			{"Ctrl K", "delete the current row"},
		}},
		{"SHELL", []shortcut{
			{"Shift Esc", "leave the shell (Esc goes to the program)"},
			{"Ctrl Shift P", "command palette"},
			{"Ctrl Shift C / V", "copy the selection / paste"},
			{"Shift PgUp / PgDn", "scroll back (or the wheel)"},
		}},
	}
}

// HelpPanel lists the shortcuts.
type HelpPanel struct {
	app      *session
	done     bool
	list     widget.List
	closeBtn widget.Clickable
}

func newHelpPanel(a *session) *HelpPanel {
	p := &HelpPanel{app: a}
	p.list.Axis = layout.Vertical
	return p
}

func (p *HelpPanel) Done() bool { return p.done }

func (p *HelpPanel) Layout(gtx C) D {
	th := p.app.th
	if p.closeBtn.Clicked(gtx) {
		p.done = true
	}
	group := func(g shortcutGroup) layout.Widget {
		return func(gtx C) D {
			ch := []layout.FlexChild{layout.Rigid(func(gtx C) D {
				return layout.Inset{Top: 12, Bottom: 4}.Layout(gtx, func(gtx C) D { return lbl(gtx, th, fontSans, 11, pal.TextDim, g.title) })
			})}
			for _, s := range g.items {
				ch = append(ch, layout.Rigid(func(gtx C) D {
					return layout.Inset{Bottom: 3}.Layout(gtx, func(gtx C) D {
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D {
								gtx.Constraints.Min.X = gtx.Dp(150)
								return layout.W.Layout(gtx, func(gtx C) D { return keyChip(gtx, th, s.keys) })
							}),
							layout.Flexed(1, func(gtx C) D { return lbl(gtx, th, fontSans, 12, pal.Text, s.what) }),
						)
					})
				}))
			}
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
		}
	}
	gg := shortcutGroups()
	w := min(gtx.Dp(900), gtx.Constraints.Max.X-gtx.Dp(40))
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	twoCols := w >= gtx.Dp(760)
	return rborder(gtx, pal.Border, pal.Panel, 10, func(gtx C) D {
		return inset(18).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D { return iconText(gtx, th, icInfo, 16, pal.TextBright, "Keyboard shortcuts") }),
						layout.Rigid(func(gtx C) D { return iconOnly(gtx, &p.closeBtn, icClose, 16) }),
					)
				}),
				scrollBody(th, &p.list, func(gtx C) D {
					col := func(gg ...shortcutGroup) layout.Widget {
						return func(gtx C) D {
							var ch []layout.FlexChild
							for _, g := range gg {
								ch = append(ch, layout.Rigid(group(g)))
							}
							return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
						}
					}
					if !twoCols {
						return col(gg...)(gtx)
					}
					return layout.Flex{}.Layout(gtx,
						layout.Flexed(1, col(gg[0], gg[3])),
						layout.Rigid(layout.Spacer{Width: 20}.Layout),
						layout.Flexed(1, col(gg[1], gg[2])),
					)
				}),
			)
		})
	})
}

// scrollBody is the part of a dialog between its fixed header and footer: as
// tall as its content, scrolling when the window is too short for it.
func scrollBody(th *material.Theme, l *widget.List, w layout.Widget) layout.FlexChild {
	return layout.Flexed(1, func(gtx C) D {
		gtx.Constraints.Min.Y = 0
		return material.List(th, l).Layout(gtx, 1, func(gtx C, _ int) D { return w(gtx) })
	})
}
