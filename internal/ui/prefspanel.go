package ui

import (
	"fmt"

	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/backend"
	"github.com/twoojoo/kubeon/internal/prefs"
)

// PrefsPanel edits appearance, context safety, bookmarks and forwards.
type PrefsPanel struct {
	app  *session
	done bool

	darkBtn, lightBtn, protBtn, roBtn, pfBtn, closeBtn widget.Clickable
	updAutoBtn, updNowBtn, notifyBtn                   widget.Clickable
	bmDel                                              map[string]*widget.Clickable
	bmOpen                                             map[string]*widget.Clickable
	scaleBtn                                           map[string]*widget.Clickable
	prom                                               widget.Editor // address of the Prometheus, saved when valid
	promErr                                            error
	list                                               widget.List
}

func newPrefsPanel(a *session) *PrefsPanel {
	p := &PrefsPanel{app: a, bmDel: map[string]*widget.Clickable{}, bmOpen: map[string]*widget.Clickable{}, scaleBtn: map[string]*widget.Clickable{}}
	p.list.Axis = layout.Vertical
	p.prom.SingleLine = true
	if a.cluster != nil {
		p.prom.SetText(a.prefs.Prometheus(a.cluster.Context))
	}
	return p
}

func (p *PrefsPanel) Done() bool { return p.done }

func clickOf(m map[string]*widget.Clickable, k string) *widget.Clickable {
	c := m[k]
	if c == nil {
		c = new(widget.Clickable)
		m[k] = c
	}
	return c
}

func (p *PrefsPanel) Layout(gtx C) D {
	a, th := p.app, p.app.th
	save := func() {
		if err := a.prefs.Save(); err != nil {
			a.flash("save preferences: "+err.Error(), true)
		}
	}
	if p.updAutoBtn.Clicked(gtx) {
		a.prefs.SetUpdates(!a.prefs.UpdatesEnabled())
		save()
		if a.prefs.UpdatesEnabled() {
			a.checkUpdates(false)
		}
	}
	if p.notifyBtn.Clicked(gtx) {
		a.prefs.SetNotifyDesktop(!a.prefs.NotifyDesktop())
		save()
	}
	if p.updNowBtn.Clicked(gtx) {
		p.done = true
		a.checkUpdates(true)
	}
	if p.darkBtn.Clicked(gtx) && a.prefs.Theme != "dark" {
		a.toggleTheme()
	}
	if p.lightBtn.Clicked(gtx) && a.prefs.Theme != "light" {
		a.toggleTheme()
	}
	for _, s := range uiScales {
		if clickOf(p.scaleBtn, fmt.Sprint(s)).Clicked(gtx) {
			a.setUIScale(s)
		}
	}
	ctx := ""
	if a.cluster != nil {
		ctx = a.cluster.Context
	}
	if ctx != "" && p.protBtn.Clicked(gtx) {
		a.prefs.SetPolicy(ctx, !a.prefs.Protected(ctx), a.prefs.ReadOnly(ctx))
		save()
	}
	if ctx != "" && p.roBtn.Clicked(gtx) {
		a.prefs.SetPolicy(ctx, a.prefs.Protected(ctx), !a.prefs.ReadOnly(ctx))
		save()
	}
	for {
		ev, ok := p.prom.Update(gtx)
		if !ok {
			break
		}
		if _, ok := ev.(widget.ChangeEvent); !ok || ctx == "" {
			continue
		}
		addr := p.prom.Text()
		if p.promErr = backend.CheckPrometheusAddr(addr); p.promErr == nil {
			a.prefs.SetPrometheus(ctx, addr)
			a.cluster.SetPrometheus(addr)
			a.drawer.metrics.reset()
			a.ovw.usage.reset()
			save()
		}
	}
	if p.pfBtn.Clicked(gtx) {
		a.openOverlay(newPortForwardPanel(a))
		return D{}
	}
	if p.closeBtn.Clicked(gtx) {
		p.done = true
	}
	var bms []prefs.Bookmark
	if ctx != "" {
		bms = a.prefs.BookmarksFor(ctx)
	}
	for _, b := range bms {
		b := b
		if clickOf(p.bmDel, b.Name).Clicked(gtx) {
			a.prefs.RemoveBookmark(b)
			save()
		}
		if clickOf(p.bmOpen, b.Name).Clicked(gtx) {
			p.done = true
			a.openBookmark(b)
		}
	}

	section := func(title string) layout.FlexChild {
		return layout.Rigid(func(gtx C) D {
			return layout.Inset{Top: 14, Bottom: 6}.Layout(gtx, func(gtx C) D {
				return lbl(gtx, th, fontSans, 11, pal.TextDim, title)
			})
		})
	}
	w := min(gtx.Dp(560), gtx.Constraints.Max.X-gtx.Dp(40))
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	return rborder(gtx, pal.Border, pal.Panel, 10, func(gtx C) D {
		return inset(18).Layout(gtx, func(gtx C) D {
			head := layout.Rigid(func(gtx C) D {
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx C) D { return iconText(gtx, th, icSettings, 16, pal.TextBright, "Preferences") }),
					layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontMono, 11, pal.TextDim, AppName+" "+Version) }),
					layout.Rigid(layout.Spacer{Width: 10}.Layout),
					layout.Rigid(func(gtx C) D { return iconOnly(gtx, &p.closeBtn, icClose, 16) }),
				)
			})
			items := []layout.FlexChild{
				section("APPEARANCE"),
				layout.Rigid(func(gtx C) D {
					seg := func(cl *widget.Clickable, ic *widget.Icon, txt string, on bool) layout.FlexChild {
						return layout.Rigid(func(gtx C) D {
							b, c := colorNRGBA{}, pal.TextDim
							if on {
								b, c = pal.Selected, pal.TextBright
							}
							return pillButton(gtx, th, cl, ic, txt, c, b)
						})
					}
					return rborder(gtx, pal.Border, pal.Bg, 7, func(gtx C) D {
						return inset(2).Layout(gtx, func(gtx C) D {
							return layout.Flex{}.Layout(gtx,
								seg(&p.darkBtn, icMoon, "Dark", !pal.Light),
								seg(&p.lightBtn, icSun, "Light", pal.Light),
							)
						})
					})
				}),
				section("INTERFACE SIZE"),
				layout.Rigid(func(gtx C) D {
					cur := a.uiScale()
					var ch []layout.FlexChild
					for _, s := range uiScales {
						ch = append(ch, layout.Rigid(func(gtx C) D {
							b, c := colorNRGBA{}, pal.TextDim
							if s == cur {
								b, c = pal.Selected, pal.TextBright
							}
							return pillButton(gtx, th, clickOf(p.scaleBtn, fmt.Sprint(s)), nil, fmt.Sprintf("%d%%", int(s*100+0.5)), c, b)
						}))
					}
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx C) D {
							return rborder(gtx, pal.Border, pal.Bg, 7, func(gtx C) D {
								return inset(2).Layout(gtx, func(gtx C) D { return layout.Flex{}.Layout(gtx, ch...) })
							})
						}),
						layout.Rigid(func(gtx C) D {
							return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
								return lbl(gtx, th, fontSans, 11, pal.TextDim, "Also with "+shortcutLabel("+")+", "+shortcutLabel("−")+" and "+shortcutLabel("0"))
							})
						}),
					)
				}),
			}
			items = append(items,
				section("NOTIFICATIONS"),
				layout.Rigid(func(gtx C) D {
					return toggle(gtx, th, &p.notifyBtn, "Send cluster events to the desktop", a.prefs.NotifyDesktop())
				}),
				section("UPDATES"),
				layout.Rigid(func(gtx C) D {
					return toggle(gtx, th, &p.updAutoBtn, "Check for new releases (daily, GitHub); updates are verified before installing", a.prefs.UpdatesEnabled())
				}),
				layout.Rigid(func(gtx C) D {
					return layout.Inset{Top: 6}.Layout(gtx, func(gtx C) D {
						return pillButton(gtx, th, &p.updNowBtn, icDownload, "Check now", pal.Text, pal.Hover)
					})
				}),
			)
			if ctx != "" {
				items = append(items,
					section("SAFETY FOR CONTEXT "+upper(ctx)),
					layout.Rigid(func(gtx C) D {
						return toggle(gtx, th, &p.protBtn, "Protected (production): red frame, type the name to confirm changes, confirm tunnels", a.prefs.Protected(ctx))
					}),
					layout.Rigid(func(gtx C) D {
						note := "set explicitly"
						if _, ok := a.prefs.Contexts[ctx]; !ok || a.prefs.Contexts[ctx].Protected == nil {
							note = "auto-detected from the context name"
						}
						return layout.Inset{Left: 40, Bottom: 6}.Layout(gtx, func(gtx C) D {
							return lbl(gtx, th, fontSans, 11, pal.TextDim, note)
						})
					}),
					layout.Rigid(func(gtx C) D {
						return toggle(gtx, th, &p.roBtn, "Read-only: block edits, deletes, scaling, shells and assistant actions (port-forwards stay allowed)", a.prefs.ReadOnly(ctx))
					}),
					section("USAGE HISTORY (PROMETHEUS)"),
					layout.Rigid(func(gtx C) D {
						return rborder(gtx, pal.Border, pal.Bg, 6, func(gtx C) D {
							gtx.Constraints.Min.X = gtx.Constraints.Max.X
							return insetHV(10, 7).Layout(gtx, func(gtx C) D {
								e := material.Editor(th, &p.prom, "found automatically")
								e.Font, e.TextSize, e.Color, e.HintColor = fontMono, 12, pal.Text, pal.TextDim
								return e.Layout(gtx)
							})
						})
					}),
					layout.Rigid(func(gtx C) D {
						msg, c := "namespace/service:port, with a path if it has one. Read through the API server, never changed.", pal.TextDim
						if p.promErr != nil {
							msg, c = p.promErr.Error(), pal.Err
						}
						return layout.Inset{Top: 5}.Layout(gtx, func(gtx C) D { return lbl(gtx, th, fontSans, 11, c, msg) })
					}),
					section("PORT-FORWARDS"),
					layout.Rigid(func(gtx C) D {
						n := a.prefs.PinnedForwards(ctx)
						return pillButton(gtx, th, &p.pfBtn, icForward, "Manage port-forwards ("+itoa(n)+" pinned)", pal.Text, pal.Hover)
					}),
					section("BOOKMARKS"),
					layout.Rigid(func(gtx C) D {
						if len(bms) == 0 {
							return lbl(gtx, th, fontSans, 12, pal.TextDim, "None yet — press m on a resource view (or right-click → Bookmark).")
						}
						var ch []layout.FlexChild
						for _, b := range bms {
							b := b
							ch = append(ch, layout.Rigid(func(gtx C) D {
								return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
									layout.Flexed(1, func(gtx C) D {
										return clickOf(p.bmOpen, b.Name).Layout(gtx, func(gtx C) D {
											return insetHV(4, 4).Layout(gtx, func(gtx C) D {
												return iconText(gtx, th, iconFor(b.GVR), 12, pal.Text, b.Name)
											})
										})
									}),
									layout.Rigid(func(gtx C) D { return iconOnly(gtx, clickOf(p.bmDel, b.Name), icDelete, 14) }),
								)
							}))
						}
						return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...)
					}),
				)
			}
			items = append(items, layout.Rigid(func(gtx C) D {
				return layout.Inset{Top: 14}.Layout(gtx, func(gtx C) D {
					return lbl(gtx, th, fontSans, 11, pal.TextDim, "Saved in "+shortPath(prefs.Dir())+"/settings.json")
				})
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, head,
				scrollBody(th, &p.list, func(gtx C) D {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx, items...)
				}))
		})
	})
}
