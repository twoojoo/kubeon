package ui

import (
	"fmt"
	"image"

	"gioui.org/layout"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/backend"
	"github.com/twoojoo/kubeon/internal/prefs"
)

// Sections of the preferences. Those from prefsSafety on are of the connected
// context.
const (
	prefsAppearance = iota
	prefsNotifications
	prefsUpdates
	prefsSafety
	prefsUsage
	prefsSaved
)

// PrefsPanel edits appearance, context safety, bookmarks and forwards.
type PrefsPanel struct {
	app  *session
	done bool
	d    railDialog

	darkBtn, lightBtn, protBtn, roBtn, pfBtn widget.Clickable
	updAutoBtn, updNowBtn, notifyBtn         widget.Clickable
	scaleLess, scaleMore                     widget.Clickable
	bmDel                                    map[string]*widget.Clickable
	bmOpen                                   map[string]*widget.Clickable
	prom                                     widget.Editor // address of the Prometheus, saved when valid
	promErr                                  error
}

func newPrefsPanel(a *session, section int) *PrefsPanel {
	p := &PrefsPanel{app: a, bmDel: map[string]*widget.Clickable{}, bmOpen: map[string]*widget.Clickable{}}
	p.d.sel = section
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
	if p.scaleLess.Clicked(gtx) {
		a.zoom(-1)
	}
	if p.scaleMore.Clicked(gtx) {
		a.zoom(1)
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
	if p.d.close.Clicked(gtx) {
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

	items := []railItem{
		{ic: icSun, label: "Appearance"},
		{ic: icBell, label: "Notifications"},
		{ic: icDownload, label: "Updates"},
	}
	if ctx != "" {
		items = append(items,
			railItem{ic: icLock, label: "Safety", group: ctx, marked: a.prefs.Protected(ctx) || a.prefs.ReadOnly(ctx)},
			railItem{ic: icHPA, label: "Usage history", marked: a.prefs.Prometheus(ctx) != ""},
			railItem{ic: icBookmark, label: "Saved"},
		)
	}
	p.d.update(gtx, len(items))
	heading := items[p.d.sel].label
	if p.d.sel >= prefsSafety {
		heading += " · " + ctx
	}
	return p.d.Layout(gtx, th, 720, 440, "Preferences", items, heading, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, p.rows(ctx, bms)...)
	})
}

// rows are the settings of the selected section; those from prefsSafety on are
// of the context ctx.
func (p *PrefsPanel) rows(ctx string, bms []prefs.Bookmark) []layout.FlexChild {
	a, th := p.app, p.app.th
	row := func(title, desc string, control layout.Widget) layout.FlexChild {
		return layout.Rigid(func(gtx C) D { return settingRow(gtx, th, title, desc, control) })
	}
	onOff := func(cl *widget.Clickable, on bool) layout.Widget {
		return func(gtx C) D { return switchButton(gtx, cl, on) }
	}
	switch p.d.sel {
	case prefsNotifications:
		return []layout.FlexChild{
			row("Desktop notifications", "Cluster events are also sent to the desktop.", onOff(&p.notifyBtn, a.prefs.NotifyDesktop())),
		}
	case prefsUpdates:
		return []layout.FlexChild{
			row("Check for updates", "Once a day, on GitHub. Updates are verified before installing.", onOff(&p.updAutoBtn, a.prefs.UpdatesEnabled())),
			row(AppName+" "+Version, "Settings in "+shortPath(prefs.Dir()), func(gtx C) D {
				return pillButton(gtx, th, &p.updNowBtn, nil, "Check now", pal.Text, pal.Hover)
			}),
		}
	case prefsSafety:
		origin := "Set by you."
		if a.prefs.Contexts[ctx].Protected == nil {
			origin = "Detected from the name of the context."
		}
		return []layout.FlexChild{
			row("Protected (production)", "Red frame, the name to type before changes, tunnels to confirm. "+origin, onOff(&p.protBtn, a.prefs.Protected(ctx))),
			row("Read-only", "Blocks edits, deletes, scaling, shells and assistant actions. Port-forwards stay allowed.", onOff(&p.roBtn, a.prefs.ReadOnly(ctx))),
		}
	case prefsUsage:
		return []layout.FlexChild{layout.Rigid(p.layoutPrometheus)}
	case prefsSaved:
		return []layout.FlexChild{
			row("Port-forwards", itoa(a.prefs.PinnedForwards(ctx))+" pinned", func(gtx C) D {
				return pillButton(gtx, th, &p.pfBtn, nil, "Manage", pal.Text, pal.Hover)
			}),
			layout.Rigid(func(gtx C) D { return p.layoutBookmarks(gtx, bms) }),
		}
	}
	return []layout.FlexChild{
		layout.Rigid(p.layoutThemes),
		row("Interface size", "Also with "+shortcutLabel("+")+", "+shortcutLabel("−")+" and "+shortcutLabel("0")+".", func(gtx C) D {
			return stepper(gtx, th, &p.scaleLess, &p.scaleMore, fmt.Sprintf("%d%%", int(a.uiScale()*100+0.5)))
		}),
	}
}

// layoutPrometheus asks for the address of the Prometheus of the cluster.
func (p *PrefsPanel) layoutPrometheus(gtx C) D {
	th := p.app.th
	msg, c, b := "namespace/service:port, with a path if it has one. Read through the API server, never changed.", pal.TextDim, pal.Border
	if gtx.Focused(&p.prom) {
		b = pal.Accent
	}
	if p.promErr != nil {
		msg, c, b = p.promErr.Error(), pal.Err, pal.Err
	}
	return insetHV(0, 11).Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 13, pal.TextBright, "Prometheus address") }),
			layout.Rigid(layout.Spacer{Height: 8}.Layout),
			layout.Rigid(func(gtx C) D {
				return rborder(gtx, b, pal.Bg, 6, func(gtx C) D {
					gtx.Constraints.Min.X = gtx.Constraints.Max.X
					return insetHV(10, 7).Layout(gtx, func(gtx C) D {
						e := material.Editor(th, &p.prom, "found automatically")
						e.Font, e.TextSize, e.Color, e.HintColor = fontMono, 12, pal.Text, pal.TextDim
						return e.Layout(gtx)
					})
				})
			}),
			layout.Rigid(layout.Spacer{Height: 7}.Layout),
			layout.Rigid(func(gtx C) D { return note(gtx, th, c, msg) }),
		)
	})
}

func (p *PrefsPanel) layoutBookmarks(gtx C, bms []prefs.Bookmark) D {
	th := p.app.th
	ch := []layout.FlexChild{
		layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 13, pal.TextBright, "Bookmarks") }),
		layout.Rigid(layout.Spacer{Height: 5}.Layout),
	}
	if len(bms) == 0 {
		ch = append(ch, layout.Rigid(func(gtx C) D {
			return note(gtx, th, pal.TextDim, "None yet: press m on a resource view, or right-click → Bookmark.")
		}))
	}
	for _, b := range bms {
		ch = append(ch, layout.Rigid(func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					return clickOf(p.bmOpen, b.Name).Layout(gtx, func(gtx C) D {
						return insetHV(0, 5).Layout(gtx, func(gtx C) D {
							return iconText(gtx, th, iconFor(b.GVR), 12, pal.Text, b.Name)
						})
					})
				}),
				layout.Rigid(func(gtx C) D { return iconOnly(gtx, clickOf(p.bmDel, b.Name), icDelete, 14) }),
			)
		}))
	}
	return insetHV(0, 11).Layout(gtx, func(gtx C) D { return layout.Flex{Axis: layout.Vertical}.Layout(gtx, ch...) })
}

// layoutThemes shows the themes as small windows in their colors.
func (p *PrefsPanel) layoutThemes(gtx C) D {
	th := p.app.th
	card := func(cl *widget.Clickable, name string, q Palette) layout.FlexChild {
		sel := q.Light == pal.Light
		return layout.Flexed(1, func(gtx C) D {
			return cl.Layout(gtx, func(gtx C) D {
				b, c := pal.Border, pal.TextDim
				if cl.Hovered() {
					b, c = pal.TextDim, pal.Text
				}
				if sel {
					b, c = pal.Accent, pal.TextBright
				}
				return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D { return rborder(gtx, b, q.Bg, 8, func(gtx C) D { return themePreview(gtx, q) }) }),
					layout.Rigid(layout.Spacer{Height: 7}.Layout),
					layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 12.5, c, name) }),
				)
			})
		})
	}
	return layout.Inset{Top: 4, Bottom: 10}.Layout(gtx, func(gtx C) D {
		return layout.Flex{}.Layout(gtx,
			card(&p.darkBtn, "Dark", darkPal),
			layout.Rigid(layout.Spacer{Width: 12}.Layout),
			card(&p.lightBtn, "Light", lightPal),
		)
	})
}

// themePreview draws a sidebar and a table of resources with their states.
func themePreview(gtx C, q Palette) D {
	w, h := gtx.Constraints.Max.X, gtx.Dp(92)
	px := func(v int) int { return gtx.Dp(unit.Dp(v)) }
	fillRect(gtx, q.Sidebar, image.Rect(px(1), px(8), w/4, h-px(8)))
	bar := func(x, y, n int, c colorNRGBA) { fillRRect(gtx, c, image.Rect(x, px(y), x+px(n), px(y+4)), px(2)) }
	for i, n := range []int{22, 30, 18, 26} {
		bar(px(10), 20+i*15, n, q.TextDim)
	}
	x := w/4 + px(14)
	for i, s := range []struct {
		name  int
		state colorNRGBA
	}{{44, q.Ok}, {58, q.Ok}, {36, q.Warn}, {50, q.Err}} {
		y := 20 + i*15
		if i == 1 {
			fillRRect(gtx, q.Selected, image.Rect(x-px(6), px(y-5), w-px(8), px(y+9)), px(3))
		}
		bar(x, y, s.name, q.Text)
		bar(x+px(72), y, 20, s.state)
	}
	return D{Size: image.Pt(w, h)}
}
