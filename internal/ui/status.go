package ui

import (
	"fmt"
	"strings"
	"time"

	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"k8s.io/apimachinery/pkg/util/duration"
)

const (
	infoStatusFor = 8 * time.Second
	errStatusFor  = time.Minute
)

// statusLeft is how long the status message stays; <= 0 = nothing to show.
func (a *App) statusLeft() time.Duration {
	if a.status == "" {
		return 0
	}
	d := infoStatusFor
	if a.statusErr {
		d = errStatusFor
	}
	return d - time.Since(a.statusAt)
}

// layoutStatusMsg shows the last message. An error can be opened in full or
// dismissed; both kinds go away by themselves.
func (a *session) layoutStatusMsg(gtx C) D {
	if a.statusDismiss.Clicked(gtx) {
		a.status = ""
	}
	if a.statusBtn.Clicked(gtx) && a.statusErr && a.status != "" {
		a.App.overlay = newTextDialog(a, "Error", a.status)
	}
	left := a.statusLeft()
	if left <= 0 {
		return D{}
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(left)})
	th, fg := a.th, pal.OnAccent
	if !a.statusErr {
		return a.tipIconText(gtx, icStatusDone, a.status, pal.Text)
	}
	return rbg(gtx, pal.Err, 4, func(gtx C) D {
		return insetHV(6, 0).Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx C) D {
					gtx.Constraints.Min.X = 0
					if a.statusBtn.Hovered() {
						a.hint("status", a.status+"\n\nClick for the full text")
					}
					return a.statusBtn.Layout(gtx, func(gtx C) D { return iconText(gtx, th, icError, 12, fg, a.status) })
				}),
				layout.Rigid(func(gtx C) D {
					a.tipFor(&a.statusDismiss, "Dismiss")
					return a.statusDismiss.Layout(gtx, func(gtx C) D {
						return inset(4).Layout(gtx, func(gtx C) D { return mdiInline(gtx, icClose, fg, 13) })
					})
				}),
			)
		})
	})
}

func (a *session) tipIconText(gtx C, ic *widget.Icon, s string, c colorNRGBA) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D { return mdiInline(gtx, ic, c, 15) }),
		layout.Rigid(layout.Spacer{Width: 6}.Layout),
		layout.Rigid(func(gtx C) D { return a.tipLbl(gtx, "status", fontSans, 12, c, s) }),
	)
}

// tipIcon is iconOnly with a tooltip.
func (a *App) tipIcon(gtx C, cl *widget.Clickable, ic *widget.Icon, size unit.Dp, tip string) D {
	a.tipFor(cl, tip)
	return iconOnly(gtx, cl, ic, size)
}

// tipPill is an icon-only pillButton with a tooltip.
func (a *App) tipPill(gtx C, cl *widget.Clickable, ic *widget.Icon, tip string, fg, bgc colorNRGBA) D {
	a.tipFor(cl, tip)
	return pillButton(gtx, a.th, cl, ic, "", fg, bgc)
}

// tipFor names a control that has only an icon while the pointer is on it.
func (a *App) tipFor(cl *widget.Clickable, tip string) {
	if cl.Hovered() {
		a.hint(fmt.Sprintf("btn/%p", cl), tip)
	}
}

// TextDialog shows a long text, selectable and copyable.
type TextDialog struct {
	app               *session
	title, text       string
	done              bool
	list              widget.List
	copyBtn, closeBtn widget.Clickable
}

func newTextDialog(a *session, title, text string) *TextDialog {
	d := &TextDialog{app: a, title: title, text: text}
	d.list.Axis = layout.Vertical
	return d
}

func (d *TextDialog) Done() bool { return d.done }

func (d *TextDialog) Layout(gtx C) D {
	a, th := d.app, d.app.th
	if d.closeBtn.Clicked(gtx) {
		d.done = true
	}
	if d.copyBtn.Clicked(gtx) {
		copyText(gtx, d.text)
		a.flash("Copied to clipboard", false)
	}
	w := min(gtx.Dp(720), gtx.Constraints.Max.X-gtx.Dp(40))
	gtx.Constraints.Min.X, gtx.Constraints.Max.X = w, w
	gtx.Constraints.Max.Y = min(gtx.Constraints.Max.Y, gtx.Dp(520))
	return rborder(gtx, pal.Border, pal.Panel, 10, func(gtx C) D {
		return inset(18).Layout(gtx, func(gtx C) D {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx C) D {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx C) D { return iconText(gtx, th, icError, 16, pal.Err, d.title) }),
						layout.Rigid(func(gtx C) D {
							return pillButton(gtx, th, &d.copyBtn, icCopyText, "Copy", pal.Text, pal.Hover)
						}),
						layout.Rigid(layout.Spacer{Width: 8}.Layout),
						layout.Rigid(func(gtx C) D { return iconOnly(gtx, &d.closeBtn, icClose, 16) }),
					)
				}),
				layout.Rigid(layout.Spacer{Height: 12}.Layout),
				scrollBody(th, &d.list, func(gtx C) D {
					return a.selText(gtx, "textdialog", fontMono, 12, pal.Text, d.text, 0)
				}),
			)
		})
	})
}

// ---- lost connection ----

// onConnection records that the API server stopped or resumed answering.
func (s *session) onConnection(err error, last time.Time) {
	if (err == nil) == (s.lost == nil) {
		return
	}
	s.lost, s.lastSeen = err, last
	if err != nil {
		s.flash("Connection to "+s.ctx+" lost: "+err.Error(), true)
		return
	}
	s.flash("Connection to "+s.ctx+" restored", false)
	if s.active() { // read again what may have changed meanwhile
		if s.page != "" && s.view.watch != nil {
			s.view.refresh()
		}
		s.drawer.reload()
	}
}

// layoutLost is the strip above the page while the server doesn't answer.
func (s *session) layoutLost(gtx C) D {
	if s.lost == nil || s.cluster == nil {
		return D{}
	}
	if s.reconnectBtn.Clicked(gtx) {
		s.confirmReconnect(s)
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second)}) // the age below
	th := s.th
	return bg(gtx, withAlpha(pal.Err, 0x40), func(gtx C) D {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		return insetHV(14, 5).Layout(gtx, func(gtx C) D {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx C) D { return mdi(gtx, icCloudOff, pal.Err, 16) }),
				layout.Rigid(layout.Spacer{Width: 8}.Layout),
				layout.Flexed(1, func(gtx C) D {
					return s.tipLbl(gtx, "lost", fontSans, 13, pal.TextBright, fmt.Sprintf("Connection lost: showing data from %s ago, retrying (%v)",
						duration.HumanDuration(time.Since(s.lastSeen)), s.lost))
				}),
				layout.Rigid(func(gtx C) D {
					return pillButton(gtx, th, &s.reconnectBtn, icRestart, "Reconnect", pal.Text, colorNRGBA{})
				}),
			)
		})
	})
}

// ---- closing the window ----

// closeLosses lists what closing the window would interrupt.
func (a *App) closeLosses() []string {
	shells, tunnels := 0, 0
	drafts := map[string]bool{}
	for k := range a.drafts {
		drafts[k] = true
	}
	for _, s := range a.sessions {
		shells += s.openShells()
		if s.cluster != nil {
			tunnels += len(s.cluster.PortForwards())
		}
		if s.drawer.open && s.drawer.editing && s.drawer.dirty {
			drafts[s.drawer.draftKey()] = true
		}
	}
	var out []string
	add := func(n int, what string) {
		if n > 0 {
			out = append(out, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(shells, "open shell(s)")
	add(tunnels, "port-forward(s)")
	add(len(drafts), "unsaved YAML edit(s)")
	return out
}

// requestClose closes the window, asking first when work would be lost.
func (a *App) requestClose() {
	perform := func() {
		a.closing = true
		if a.w != nil {
			a.w.Perform(system.ActionClose)
		}
	}
	what := a.closeLosses()
	if len(what) == 0 {
		perform()
		return
	}
	a.overlay = newConfirm(a.cur, "Quit", "Quit "+AppName+"?\n\nYou will lose "+strings.Join(what, ", ")+".", true, func(bool) { perform() })
}

func (s *session) openShells() int {
	n := 0
	for _, t := range s.dock.tabs {
		if tm, ok := t.(*Terminal); ok && tm.running() {
			n++
		}
	}
	return n
}
