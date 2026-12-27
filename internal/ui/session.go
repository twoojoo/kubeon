package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"gioui.org/widget"

	"github.com/twoojoo/kubeon/internal/backend"
	"github.com/twoojoo/kubeon/internal/safety"
)

// session is one open cluster: its connection and everything shown about it.
// Several sessions live side by side; App.cur is the one on screen, the
// others keep their shells, logs, tunnels, caches and health checks running
// with their views paused.
//
// Views, dialogs and background callbacks hold the session they were created
// for and must never go through App.cur: the user may switch cluster at any
// moment. App deliberately has no cluster of its own, so code that forgets
// to name its session does not compile.
type session struct {
	*App

	ctx        string // kube context ("" = nothing opened yet)
	cluster    *backend.Cluster
	connecting string
	connErr    error
	connSeq    int  // newer connects make older ones stale
	closed     bool // removed by the user: late results are dropped

	firstNS, firstRes string // --namespace / --resource, used by the first connect

	namespaces []string
	ns         string // "" = all namespaces

	pfStates     map[string]string // last state seen per tunnel id (onForwardChange)
	unread       int
	healthCancel context.CancelFunc
	lost         error     // the API server stopped answering (nil = it answers)
	lastSeen     time.Time // its last answer before that
	reconnectBtn widget.Clickable

	sidebar   *Sidebar
	ai        *AIPanel
	tabs      []*tabState
	tabIdx    int
	newTabBtn widget.Clickable
	view      *ResourceView
	sorts     map[string]sortOrder // chosen by the user, per resource
	ovw       *OverviewView
	xray      *XRayView
	san       *SanitizerView
	rbac      *RBACView
	page      string // current gvr, overviewGVR or xrayPage
	navStack  []navState
	drawer    *Drawer
	dock      *Dock

	ctxBtn, retryBtn widget.Clickable
	bar              barItem
}

func newSession(app *App, kctx string) *session {
	s := &session{App: app, ctx: kctx, sorts: map[string]sortOrder{}}
	s.sidebar = newSidebar(s)
	s.ai = newAIPanel(s)
	s.view = newResourceView(s)
	s.ovw = newOverview(s)
	s.xray = newXRay(s)
	s.san = newSanitizer(s)
	s.rbac = newRBACView(s)
	s.drawer = newDrawer(s)
	s.dock = newDock(s)
	return s
}

// active reports whether the session is the one on screen.
func (s *session) active() bool { return s.App.cur == s }

// post schedules f on the UI goroutine; it is dropped if the cluster was
// closed in the meantime.
func (s *session) post(f func()) {
	s.App.post(func() {
		if !s.closed {
			f()
		}
	})
}

// flash shows a status message, naming the cluster when it is not on screen.
func (s *session) flash(msg string, isErr bool) {
	if !s.active() && s.ctx != "" && !strings.Contains(msg, s.ctx) {
		msg = s.ctx + ": " + msg
	}
	s.App.flash(msg, isErr)
}

// do runs fn in background and flashes its outcome (also when the cluster
// was closed meanwhile: the action did run).
func (s *session) do(desc string, fn func() error) {
	s.flash(desc+"…", false)
	go func() {
		err := fn()
		s.App.post(func() {
			if err != nil {
				s.flash(fmt.Sprintf("%s failed: %v", desc, err), true)
				return
			}
			s.flash(desc+" — done", false)
		})
	}()
}

// openOverlay shows a dialog about this cluster. A background result never
// pops a dialog over another cluster: its action is cancelled instead.
func (s *session) openOverlay(o overlay) {
	if !s.active() {
		s.flash("action cancelled: you switched to another cluster", true)
		return
	}
	s.App.overlay = o
}

// texts of two clusters never share selection or tooltip state.
func (s *session) key(k string) string { return k + "\x00" + s.ctx }

// connect (re)connects the session to its context.
func (s *session) connect() {
	if err := safety.CheckContext(s.ctx); err != nil {
		s.connErr = err
		return
	}
	s.disconnect()
	s.connSeq++
	seq, kctx := s.connSeq, s.ctx
	s.connecting, s.connErr = kctx, nil
	// on start the cluster on screen never waits for the others
	queue, kubeconfig := s.restoring && !s.active(), s.opts.Kubeconfig
	promAddr := s.prefs.Prometheus(kctx)
	go func() {
		if queue {
			s.App.connSlots <- struct{}{}
		}
		c, err := backend.Connect(kubeconfig, kctx)
		if queue {
			<-s.App.connSlots
		}
		var nss []string
		if err == nil {
			c.SetPrometheus(promAddr)
			nss, _ = c.Namespaces()
		}
		s.App.post(func() {
			if s.closed || seq != s.connSeq {
				if c != nil {
					go c.Close()
				}
				return
			}
			s.connecting = ""
			if err != nil {
				s.connErr = err
				if !s.active() {
					s.flash("connection failed: "+err.Error(), true)
				}
				return
			}
			s.onConnected(c, nss)
		})
	}()
}

func (s *session) onConnected(c *backend.Cluster, nss []string) {
	s.cluster, s.namespaces = c, nss
	s.pfStates, s.unread = nil, 0
	c.OnForwardChange(func(f backend.PortForward) { s.post(func() { s.onForwardChange(c, f) }) })
	s.tabs, s.tabIdx = nil, 0
	s.startSavedForwards(c)
	s.startHealth(c)
	s.sidebar.reload(c)
	s.ns = s.prefs.LastNamespace(c.Context)
	if s.firstNS != "" {
		s.ns, s.firstNS = s.firstNS, ""
	}
	if s.ns != "" && len(nss) > 0 && !slices.Contains(nss, s.ns) {
		s.ns = "" // deleted since (an empty list = no list permission: keep it)
	}
	res := overviewGVR
	if s.firstRes != "" {
		res, s.firstRes = s.firstRes, ""
		if g, ok := c.LookupAlias(res); ok {
			res = g
		}
	}
	s.openResource(res)
	s.flash(fmt.Sprintf("Connected to %s (%s)", c.Context, c.Version()), false)
}

// disconnect stops everything that uses the connection.
func (s *session) disconnect() {
	s.view.close()
	s.ovw.close()
	s.xray.close()
	s.dock.closeAll()
	s.drawer.close()
	s.ai.reset()
	if s.healthCancel != nil {
		s.healthCancel()
		s.healthCancel = nil
	}
	s.lost = nil
	if s.cluster != nil {
		s.cluster.Close()
		s.cluster = nil
	}
}

// release closes the session for good.
func (s *session) release() {
	s.disconnect()
	s.closed = true
}

// pause stops refreshing the views (the cluster left the screen); what they
// show, their selection and scroll position are kept.
func (s *session) pause() {
	s.view.pause()
	s.ovw.close()
	s.xray.pause()
}

// resume restarts the view on screen from the (still warm) caches.
func (s *session) resume() {
	if s.cluster == nil {
		return
	}
	switch s.page {
	case overviewGVR:
		s.ovw.open(s.ns)
	case xrayPage:
		s.xray.resume()
	case rbacPage, sanitizerPage, "":
	default:
		s.view.resume()
	}
}

// ---- the set of open clusters ----

// session returns the open session of a context, or nil.
func (a *App) session(kctx string) *session {
	for _, s := range a.sessions {
		if s.ctx == kctx {
			return s
		}
	}
	return nil
}

// addSession opens a context without bringing it on screen.
func (a *App) addSession(kctx string) *session {
	s := a.cur
	if s.ctx != "" { // else: reuse the empty session of a fresh window
		s = newSession(a, kctx)
	}
	s.ctx = kctx
	a.sessions = append(a.sessions, s)
	s.connect()
	return s
}

// openCluster brings a context on screen, connecting to it if needed.
func (a *App) openCluster(kctx string) {
	s := a.session(kctx)
	if s == nil {
		if err := safety.CheckContext(kctx); err != nil {
			a.flash(err.Error(), true)
			return
		}
		s = a.addSession(kctx)
	}
	a.switchTo(s)
	a.saveOpen()
}

// switchTo brings an open session on screen.
func (a *App) switchTo(s *session) {
	if s == a.cur {
		return
	}
	a.cur.pause()
	a.cur = s
	a.dropFocus = true // keys must not reach an editor or shell of the old one
	a.tip = tooltip{}
	s.resume()
	a.saveOpen()
	a.invalidate()
}

// closeCluster closes a session and shows its neighbour.
func (a *App) closeCluster(s *session) {
	i := slices.Index(a.sessions, s)
	if i < 0 {
		return
	}
	a.sessions = slices.Delete(a.sessions, i, i+1)
	if a.cur == s {
		next := newSession(a, "")
		if n := len(a.sessions); n > 0 {
			next = a.sessions[min(i, n-1)]
		}
		a.switchTo(next)
	}
	s.release()
	a.saveOpen()
	a.invalidate()
}

// confirmClose closes a cluster, asking first when shells or tunnels would
// be cut.
func (a *App) confirmClose(s *session) {
	var what []string
	if shells := s.openShells(); shells > 0 {
		what = append(what, fmt.Sprintf("%d open shell(s)", shells))
	}
	if s.cluster != nil {
		if n := len(s.cluster.PortForwards()); n > 0 {
			what = append(what, fmt.Sprintf("%d port-forward(s)", n))
		}
	}
	if len(what) == 0 {
		a.closeCluster(s)
		return
	}
	a.overlay = newConfirm(s, "Close cluster",
		fmt.Sprintf("Close %s?\n\nThis ends %s.", s.ctx, strings.Join(what, " and ")), false,
		func(bool) { a.closeCluster(s) })
}

// switchIndex shows the i-th open cluster (Ctrl+1…9).
func (a *App) switchIndex(i int) {
	if i >= 0 && i < len(a.sessions) {
		a.switchTo(a.sessions[i])
	}
}

// saveOpen remembers the open clusters for the next start. A run started
// for one --context leaves the saved set alone.
func (a *App) saveOpen() {
	if a.opts.Context != "" || a.restoring {
		return
	}
	var open []string
	for _, s := range a.sessions {
		open = append(open, s.ctx)
	}
	if !a.prefs.SetOpenContexts(open, a.cur.ctx) {
		return
	}
	if err := a.prefs.Save(); err != nil {
		a.flash("save preferences: "+err.Error(), true)
	}
}

// restore re-opens the clusters of the last run; false when there are none.
// The one that was on screen connects first.
func (a *App) restore() bool {
	open, active := a.prefs.RestoreContexts(a.contexts)
	if len(open) == 0 {
		return false
	}
	a.restoring = true
	a.addSession(active) // reuses the empty session on screen
	for _, c := range open {
		if c != active {
			a.addSession(c)
		}
	}
	// keep the order of the bar
	slices.SortFunc(a.sessions, func(x, y *session) int {
		return slices.Index(open, x.ctx) - slices.Index(open, y.ctx)
	})
	a.restoring = false
	return true
}

// forwardError explains a failed tunnel; a local port held by a tunnel of
// another open cluster is named.
func (s *session) forwardError(local int, err error) string {
	if e := s.portTaken(local); e != nil {
		return e.Error()
	}
	return err.Error()
}

// portTaken refuses a local port that belongs to a tunnel of another open
// cluster. It is checked before opening too: while that tunnel reconnects
// its port is free, and taking it would silently send the traffic meant for
// one cluster to the other.
func (s *session) portTaken(local int) error {
	if local > 0 {
		for _, o := range s.sessions {
			if o == s || o.cluster == nil {
				continue
			}
			for _, f := range o.cluster.PortForwards() {
				if f.Local == local {
					return fmt.Errorf("local port %d is used by a tunnel on %s", local, o.ctx)
				}
			}
		}
	}
	return nil
}
