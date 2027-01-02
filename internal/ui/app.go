// Package ui is the native Gio front-end of kubeon.
package ui

import (
	"fmt"
	"image"
	"log/slog"
	"math"
	"sync"
	"time"

	"gioui.org/app"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/ai"
	"github.com/twoojoo/kubeon/internal/backend"
	"github.com/twoojoo/kubeon/internal/notify"
	"github.com/twoojoo/kubeon/internal/prefs"
	"github.com/twoojoo/kubeon/internal/safety"
)

// Options configure the UI.
type Options struct {
	Kubeconfig string
	Context    string
	Namespace  string
	Resource   string
}

// App is the root UI state. All fields are owned by the UI goroutine;
// background work hands results back through post.
type App struct {
	w    *app.Window
	th   *material.Theme
	opts Options

	inboxMx sync.Mutex
	inbox   []func()

	contexts  []string
	sessions  []*session // open clusters, in bar order
	cur       *session   // the one on screen (never nil; empty before the first cluster)
	bar       clusterBar
	restoring bool          // re-opening the clusters of the last run
	connSlots chan struct{} // bounds the connections made while restoring
	dropFocus bool          // clear the keyboard focus on the next frame
	aiCfg     *ai.Config
	drafts    map[string]string // unsaved YAML edits, by context and object

	status       string
	statusErr    bool
	statusHealth bool // it is a cluster event, not the outcome of an action
	statusAt     time.Time

	statusBtn, statusDismiss widget.Clickable
	panels                   panels
	closing                  bool // the window was asked to close

	title *TitleBar
	prefs *prefs.Prefs

	maximized, winFocused  bool
	cornerRadius           int // of the window in pixels, 0 when square
	rootTag                int
	pointer                image.Point
	pendingCopy            *string
	backdropTag, dialogTag int
	overlay                overlay
	overlayShown           overlay // the one drawn in the last frame

	pfBtn         widget.Clickable
	bellBtn       widget.Clickable
	updBtn        widget.Clickable
	upd           updState
	tip           tooltip
	tipTags       map[string]*tipTag
	frame         uint64
	sels          map[string]*selState
	selFocused    bool        // a selectable text has the keyboard focus (this frame)
	selWasFocused bool        // … in the previous frame (keys are handled first)
	lineSel       *lineSelect // line selection with the focus (this frame)
	lineSelPrev   *lineSelect

	events   []clusterEvent // of every open cluster
	notifier *notify.Notifier

	onInvalidate func() // headless harness hook
}

// overlay is a modal layer (picker, confirm dialog).
type overlay interface {
	Layout(gtx C) D
	// Close reports whether the overlay asked to be dismissed.
	Done() bool
}

// Run opens the main window and blocks until it is closed.
// Version is the kubeon release, shown in the preferences.
var Version = "dev"

func Run(opts Options) error {
	a := newApp(opts, new(app.Window))
	a.w.Option(app.Title(AppName), app.Size(unit.Dp(1440), unit.Dp(900)), app.MinSize(unit.Dp(800), unit.Dp(500)),
		app.Decorated(false), app.CornerRadius(desktopCornerRadius()))
	a.start()

	errc := make(chan error, 1)
	go func() { errc <- a.loop() }()
	app.Main()
	return <-errc
}

func newApp(opts Options, w *app.Window) *App {
	a := App{opts: opts, th: newTheme(), w: w, prefs: prefs.Load(), tipTags: map[string]*tipTag{}, sels: map[string]*selState{},
		aiCfg: ai.LoadConfig(), drafts: map[string]string{}, connSlots: make(chan struct{}, maxRestoreConnects)}
	setTheme(a.th, a.prefs.Theme)
	if w != nil {
		a.notifier = notify.New(AppName)
	}
	a.title = newTitleBar(&a)
	a.cur = newSession(&a, "")
	return &a
}

// maxRestoreConnects is how many background clusters connect at once on start.
const maxRestoreConnects = 3

// start lists contexts and opens the clusters of the last run, or the initial one.
func (a *App) start() {
	if err := a.prefs.LoadError; err != nil {
		a.flash("Settings reset: "+err.Error(), true)
	}
	a.startUpdateChecks()
	opts := a.opts
	names, current, err := backend.Contexts(opts.Kubeconfig)
	if err != nil {
		a.cur.connErr = err
	}
	a.contexts = safety.FilterContexts(names)
	a.cur.firstNS, a.cur.firstRes = opts.Namespace, opts.Resource
	target := opts.Context
	if target == "" && a.restore() {
		return
	}
	if target == "" {
		target = current
	}
	if target != "" {
		if err := safety.CheckContext(target); err != nil {
			a.cur.connErr = err
			return
		}
		a.openCluster(target)
	} else if err == nil {
		a.cur.connErr = fmt.Errorf("no usable context in %s", opts.Kubeconfig)
	}
}

// reloadContexts reads the context names again: they may have changed since
// the start. Open clusters are not affected.
func (a *App) reloadContexts() {
	if names, _, err := backend.Contexts(a.opts.Kubeconfig); err == nil {
		a.contexts = safety.FilterContexts(names)
	}
}

func (a *App) loop() error {
	var ops op.Ops
	for {
		switch e := a.w.Event().(type) {
		case app.DestroyEvent:
			a.shutdown()
			return e.Err
		case app.ConfigEvent:
			a.maximized = e.Config.Mode == app.Maximized || e.Config.Mode == app.Fullscreen
			a.winFocused = e.Config.Focused
			a.cornerRadius = e.Config.CornerRadius
			a.w.Invalidate()
		case app.FrameEvent:
			a.drain()
			gtx := app.NewContext(&ops, e)
			a.layout(gtx)
			e.Frame(gtx.Ops)
		}
	}
}

// post schedules f on the UI goroutine and wakes the window.
func (a *App) post(f func()) {
	a.inboxMx.Lock()
	a.inbox = append(a.inbox, f)
	a.inboxMx.Unlock()
	a.invalidate()
}

func (a *App) drain() {
	a.inboxMx.Lock()
	q := a.inbox
	a.inbox = nil
	a.inboxMx.Unlock()
	for _, f := range q {
		f()
	}
}

func (a *App) shutdown() {
	for _, s := range a.sessions {
		s.release()
	}
}

// flash shows a status message.
func (a *App) flash(msg string, isErr bool) {
	a.status, a.statusErr, a.statusAt, a.statusHealth = msg, isErr, time.Now(), false
	if isErr {
		slog.Warn(msg)
	}
	a.invalidate()
}

// refreshNamespaces reads the namespaces again, then calls done.
func (a *session) refreshNamespaces(done func(error)) {
	c := a.cluster
	if c == nil {
		return
	}
	go func() {
		nss, err := c.Namespaces()
		a.post(func() {
			if a.cluster != c {
				return
			}
			if err == nil {
				a.namespaces = nss
			}
			done(err)
		})
	}()
}

// openResource navigates from the sidebar/palette: resets history.
func (a *session) openResource(gvr string) {
	a.navStack = nil
	a.show(navState{page: gvr, gvr: gvr})
}

func (a *session) setNamespace(ns string) {
	a.ns = ns
	a.show(a.current())
}

// textFocused reports whether a text input currently owns the keyboard.
func (a *session) textFocused(gtx C) bool {
	if a.overlay != nil {
		return true
	}
	return gtx.Focused(&a.view.filter) || a.drawer.focused(gtx) || a.dock.focused(gtx) || a.ai.focused(gtx) ||
		a.rbac.focused(gtx)
}

func (a *App) layout(gtx C) {
	if s := float32(a.uiScale()); s != 1 {
		gtx.Metric.PxPerDp *= s
		gtx.Metric.PxPerSp *= s
	}
	a.frame++
	a.selWasFocused, a.selFocused = a.selFocused, false
	a.lineSelPrev, a.lineSel = a.lineSel, nil
	if a.dropFocus {
		a.dropFocus = false
		gtx.Execute(key.FocusCmd{})
	}
	fill(gtx, pal.Bg)
	if a.overlay != nil && a.overlay.Done() {
		a.overlay = nil
		gtx.Execute(key.FocusCmd{})
	}
	a.cur.handleKeys(gtx)
	s := a.cur // a shortcut may have switched cluster
	if a.pendingCopy != nil {
		copyText(gtx, *a.pendingCopy)
		a.flash("Copied to clipboard", false)
		a.pendingCopy = nil
	}

	// root handler: tracks the pointer in window coordinates (context menus)
	root := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.rootTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &a.rootTag, Kinds: pointer.Move | pointer.Press | pointer.Drag})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok {
			a.pointer = pe.Position.Round()
		}
	}
	defer root.Pop()
	a.updatePanels(gtx)

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(a.title.Layout),
		layout.Flexed(1, func(gtx C) D {
			return layout.Flex{}.Layout(gtx,
				layout.Rigid(a.layoutClusterBar),
				layout.Rigid(func(gtx C) D { return vline(gtx, pal.Border) }),
				layout.Rigid(func(gtx C) D {
					if a.panels.sidePx == 0 {
						return D{}
					}
					return s.sidebar.Layout(gtx)
				}),
				layout.Flexed(1, s.layoutMain),
				layout.Rigid(func(gtx C) D {
					if !s.ai.open {
						return D{}
					}
					return layout.Flex{}.Layout(gtx,
						layout.Rigid(a.panels.ai.Layout),
						layout.Rigid(s.ai.Layout),
					)
				}),
			)
		}),
		layout.Rigid(s.layoutStatus),
	)

	a.cur.layoutPolicyFrame(gtx)
	if a.overlay != a.overlayShown {
		if a.overlay != nil { // keys must not reach a shell or editor under a dialog
			gtx.Execute(key.FocusCmd{})
		}
		a.overlayShown = a.overlay
	}
	if a.overlay != nil {
		a.layoutModal(gtx)
	}
	a.layoutTooltip(gtx)
	a.layoutWindowOutline(gtx)
	a.pruneSels()
}

// layoutModal draws the active overlay over a dimmed backdrop. A click on
// the backdrop (outside the dialog) dismisses it, like Esc.
func (a *App) layoutModal(gtx C) {
	gtx.Constraints.Min = gtx.Constraints.Max
	size := gtx.Constraints.Max
	ov := a.overlay

	// lay out the dialog first (recorded) to know its bounds
	m := op.Record(gtx.Ops)
	top := gtx.Dp(90)
	dg := gtx
	dg.Constraints.Min = image.Point{}
	if size.Y < gtx.Dp(700) { // a short window: use its height
		top = gtx.Dp(30)
	}
	dg.Constraints.Max.Y = max(0, size.Y-top-gtx.Dp(16))
	anchored, isMenu := ov.(interface{ anchor() image.Point })
	if isMenu {
		dg.Constraints.Max.Y = size.Y
	}
	dims := ov.Layout(dg)
	content := m.Stop()
	x := (size.X - dims.Size.X) / 2
	box := image.Rectangle{Min: image.Pt(x, top), Max: image.Pt(x+dims.Size.X, top+dims.Size.Y)}
	if isMenu {
		// popup at the pointer, kept inside the window
		p := anchored.anchor()
		p.X = max(0, min(p.X, size.X-dims.Size.X-gtx.Dp(4)))
		if p.Y+dims.Size.Y > size.Y {
			p.Y = max(0, p.Y-dims.Size.Y)
		}
		box = image.Rectangle{Min: p, Max: p.Add(dims.Size)}
	}

	// backdrop: dims the app, swallows input, dismisses on press
	backdrop := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.backdropTag)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &a.backdropTag, Kinds: pointer.Press | pointer.Release | pointer.Cancel | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}})
		if !ok {
			break
		}
		if pe, ok := ev.(pointer.Event); ok && pe.Kind == pointer.Press && !pe.Position.Round().In(box) && a.overlay == ov {
			a.overlay = nil
			gtx.Execute(key.FocusCmd{})
		}
	}
	if !isMenu {
		fill(gtx, pal.Backdrop)
	}
	backdrop.Pop()

	// dialog: a blocker under its content keeps clicks on padding/labels
	// from reaching the backdrop
	st := op.Offset(box.Min).Push(gtx.Ops)
	blk := clip.Rect{Max: dims.Size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &a.dialogTag)
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: &a.dialogTag, Kinds: pointer.Press | pointer.Release | pointer.Cancel | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}}); !ok {
			break
		}
	}
	content.Add(gtx.Ops)
	blk.Pop()
	st.Pop()
}

func (a *session) layoutMain(gtx C) D {
	if a.cluster == nil {
		return a.layoutWelcome(gtx)
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(a.layoutLost),
		layout.Rigid(a.layoutTabs),
		layout.Flexed(1, func(gtx C) D {
			switch a.page {
			case overviewGVR:
				return a.ovw.Layout(gtx)
			case rbacPage:
				return a.withDrawer(gtx, a.rbac.Layout)
			case sanitizerPage:
				return a.withDrawer(gtx, a.san.Layout)
			case xrayPage:
				return a.withDrawer(gtx, a.xray.Layout)
			}
			return a.withDrawer(gtx, a.view.Layout)
		}),
		layout.Rigid(a.dock.Layout),
	)
}

func (a *session) layoutWelcome(gtx C) D {
	return layout.Center.Layout(gtx, func(gtx C) D {
		return layout.Flex{Axis: layout.Vertical, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx C) D {
				if a.connErr != nil {
					return rbg(gtx, withAlpha(pal.Err, 0x30), 36, func(gtx C) D {
						return inset(18).Layout(gtx, func(gtx C) D { return mdi(gtx, icCloudOff, pal.Err, 40) })
					})
				}
				return drawWordmark(gtx, 64)
			}),
			layout.Rigid(layout.Spacer{Height: 14}.Layout),
			layout.Rigid(func(gtx C) D {
				return lbl(gtx, a.th, fontSans, 13, pal.TextDim, "native Kubernetes IDE · powered by k9s")
			}),
			layout.Rigid(layout.Spacer{Height: 12}.Layout),
			layout.Rigid(func(gtx C) D {
				switch {
				case a.connecting != "":
					return lbl(gtx, a.th, fontSans, 15, pal.Text, "Connecting to "+a.connecting+"…")
				case a.connErr != nil:
					gtx.Constraints.Max.X = gtx.Dp(700)
					return a.selText(gtx, "connErr", fontSans, 16, pal.Err, a.connErr.Error(), 0)
				default:
					return lbl(gtx, a.th, fontSans, 15, pal.Text, "Select a context")
				}
			}),
			layout.Rigid(layout.Spacer{Height: 16}.Layout),
			layout.Rigid(func(gtx C) D {
				if a.ctxBtn.Clicked(gtx) {
					a.pickContext()
				}
				if a.retryBtn.Clicked(gtx) {
					a.connect()
				}
				if a.connecting != "" {
					return D{}
				}
				choose := func(gtx C) D {
					return pillButton(gtx, a.th, &a.ctxBtn, icCluster, "Choose context", pal.OnPrimary, pal.Primary)
				}
				if a.ctx == "" || a.connErr == nil {
					return choose(gtx)
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx C) D {
						return pillButton(gtx, a.th, &a.retryBtn, icRestart, "Retry", pal.OnPrimary, pal.Primary)
					}),
					layout.Rigid(layout.Spacer{Width: 8}.Layout),
					layout.Rigid(choose),
				)
			}),
		)
	})
}

func (a *session) layoutStatus(gtx C) D {
	h := gtx.Dp(26)
	gtx.Constraints.Min.Y, gtx.Constraints.Max.Y = h, h
	fill(gtx, pal.Sidebar)
	th := a.th
	fg := pal.TextDim
	center := func(w layout.Widget) layout.Widget {
		return func(gtx C) D {
			gtx.Constraints.Min.Y = h
			return layout.W.Layout(gtx, w)
		}
	}
	if a.pfBtn.Clicked(gtx) {
		a.openOverlay(newPortForwardPanel(a))
	}
	if a.bellBtn.Clicked(gtx) {
		a.openOverlay(newNotifPanel(a))
	}
	if a.updBtn.Clicked(gtx) && a.upd.rel != nil {
		a.overlay = newUpdateDialog(a.App)
	}
	return insetHV(10, 0).Layout(gtx, func(gtx C) D {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(center(func(gtx C) D {
				if a.cluster == nil {
					return iconText(gtx, th, icCloudOff, 12, fg, "no cluster")
				}
				return iconText(gtx, th, icCluster, 12, fg, a.cluster.Context)
			})),
			layout.Rigid(center(func(gtx C) D {
				if a.cluster == nil {
					return D{}
				}
				return layout.Inset{Left: 16}.Layout(gtx, func(gtx C) D {
					return iconText(gtx, th, icInfo, 12, fg, "Kubernetes "+a.cluster.Version())
				})
			})),
			layout.Rigid(center(func(gtx C) D {
				if a.cluster == nil {
					return D{}
				}
				n := len(a.cluster.PortForwards())
				if n == 0 {
					return D{}
				}
				return layout.Inset{Left: 16}.Layout(gtx, func(gtx C) D {
					return a.pfBtn.Layout(gtx, func(gtx C) D {
						return iconText(gtx, th, icForward, 12, fg, itoa(n)+" port-forward(s)")
					})
				})
			})),
			layout.Rigid(layout.Spacer{Width: 20}.Layout),
			layout.Flexed(1, center(a.layoutStatusMsg)),
			layout.Rigid(center(func(gtx C) D {
				if a.upd.rel == nil {
					return D{}
				}
				txt := "Update " + a.upd.rel.Version
				if a.upd.ready {
					txt = "Restart to update"
				}
				return layout.Inset{Right: 12}.Layout(gtx, func(gtx C) D {
					return a.updBtn.Layout(gtx, func(gtx C) D {
						return rbg(gtx, withAlpha(rgb(0x000000), 0x30), 4, func(gtx C) D {
							return insetHV(6, 2).Layout(gtx, func(gtx C) D {
								return iconText(gtx, th, icDownload, 12, fg, txt)
							})
						})
					})
				})
			})),
			layout.Rigid(center(func(gtx C) D {
				if len(a.sessions) == 0 {
					return D{}
				}
				return layout.Inset{Right: 6}.Layout(gtx, func(gtx C) D {
					return a.bellBtn.Layout(gtx, func(gtx C) D {
						ic := icBell
						switch {
						case !a.prefs.NotifyDesktop():
							ic = icBellOff
						case a.totalUnread() > 0:
							ic = icBellActive
						}
						return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx C) D { return mdi(gtx, ic, fg, 16) }),
							layout.Rigid(func(gtx C) D {
								if a.totalUnread() == 0 {
									return D{}
								}
								return layout.Inset{Left: 3}.Layout(gtx, func(gtx C) D {
									return badge(gtx, th, itoa(a.totalUnread()), pal.OnAccent, pal.Err)
								})
							}),
						)
					})
				})
			})),
			layout.Rigid(center(func(gtx C) D {
				hints := a.keyHints(gtx)
				if len(hints) > 1 && a.statusLeft() > 0 && gtx.Constraints.Max.X < gtx.Dp(800) {
					hints = hints[:1] // leave room for the message
				}
				var ch []layout.FlexChild
				for _, k := range hints {
					k := k
					ch = append(ch, layout.Rigid(func(gtx C) D {
						return layout.Inset{Left: 10}.Layout(gtx, func(gtx C) D { return keyHint(gtx, th, k[0], k[1]) })
					}))
				}
				return layout.Flex{Alignment: layout.Middle}.Layout(gtx, ch...)
			})),
		)
	})
}

// keyHints are the shortcuts that do something right now.
func (a *session) keyHints(gtx C) [][2]string {
	switch {
	case a.dock.shellFocused(gtx):
		return [][2]string{{"shift+esc", "leave the shell"}, {"ctrl+shift+c", "copy"}, {"ctrl+shift+p", "command"}}
	case a.cluster == nil:
		return nil
	}
	h := [][2]string{{"?", "help"}, {":", "command"}}
	if a.view.gvr == "" || a.page == xrayPage { // not a table
		return h
	}
	h = append(h, [2]string{"/", "filter"})
	if _, ok := a.view.selected(); !ok {
		return h
	}
	gvr := a.view.gvr
	if a.cluster.IsLoggable(gvr) {
		h = append(h, [2]string{"l", "logs"})
	}
	if gvr == "v1/pods" && !a.readOnly() {
		h = append(h, [2]string{"s", "shell"})
	}
	h = append(h, [2]string{"d", "describe"})
	if !isHelm(gvr) {
		h = append(h, [2]string{"y", "yaml"})
	}
	if !a.readOnly() && (gvr == backend.HelmGVR || !isHelm(gvr) && a.cluster.CanVerb(gvr, "delete")) {
		h = append(h, [2]string{"^d", "delete"})
	}
	return h
}

// keyHint draws a keyboard chip followed by its meaning.
func keyHint(gtx C, th *material.Theme, k, what string) D {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx C) D {
			return rbg(gtx, pal.Hover, 3, func(gtx C) D {
				return insetHV(5, 1).Layout(gtx, func(gtx C) D {
					return lbl(gtx, th, fontMono, 11, pal.Text, k)
				})
			})
		}),
		layout.Rigid(layout.Spacer{Width: 4}.Layout),
		layout.Rigid(func(gtx C) D { return lbl(gtx, th, fontSans, 11, pal.TextDim, what) }),
	)
}

func (a *App) invalidate() {
	if a.w != nil {
		a.w.Invalidate()
	} else if a.onInvalidate != nil {
		a.onInvalidate()
	}
}

// pageTitleSafe names the current main page (for assistant context).
func (a *session) pageTitleSafe() string {
	switch a.page {
	case overviewGVR:
		return "Cluster overview"
	case sanitizerPage:
		return "Sanitizer"
	case rbacPage:
		return "RBAC Explorer"
	case xrayPage:
		return "XRay of " + titleFor(a.xray.gvr)
	case "":
		return ""
	}
	return a.view.title
}

// UI scale steps (Ctrl+= / Ctrl+- / Ctrl+0, Preferences → Interface size).
var uiScales = []float64{0.8, 0.9, 1, 1.1, 1.25, 1.4, 1.6, 1.8}

func (a *App) uiScale() float64 {
	s := a.prefs.UIScale
	if !(s > 0) || math.IsInf(s, 0) { // unset or a corrupt settings file
		return 1
	}
	return max(uiScales[0], min(uiScales[len(uiScales)-1], s))
}

// setUIScale applies and saves an interface size.
func (a *App) setUIScale(s float64) {
	s = max(uiScales[0], min(uiScales[len(uiScales)-1], s))
	a.prefs.UIScale = s
	a.flash(fmt.Sprintf("Interface size %d%%", int(s*100+0.5)), false)
	if err := a.prefs.Save(); err != nil {
		a.flash("save preferences: "+err.Error(), true)
	}
}

// zoom moves the interface size one step (dir = +1 / -1, 0 = reset).
func (a *App) zoom(dir int) {
	if dir == 0 {
		a.setUIScale(1)
		return
	}
	cur := a.uiScale()
	if dir > 0 {
		for _, s := range uiScales {
			if s > cur+0.001 {
				a.setUIScale(s)
				return
			}
		}
		return
	}
	for i := len(uiScales) - 1; i >= 0; i-- {
		if uiScales[i] < cur-0.001 {
			a.setUIScale(uiScales[i])
			return
		}
	}
}

// toggleTheme switches dark/light and persists the choice.
func (a *App) toggleTheme() {
	if a.prefs.Theme == "light" {
		a.prefs.Theme = "dark"
	} else {
		a.prefs.Theme = "light"
	}
	setTheme(a.th, a.prefs.Theme)
	if err := a.prefs.Save(); err != nil {
		a.flash("save preferences: "+err.Error(), true)
	}
	a.invalidate()
}
