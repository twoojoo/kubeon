package ui

// navState identifies what the main area shows.
type navState struct {
	page  string // overviewGVR, xrayPage or a gvr (resource table)
	gvr   string
	path  string // owner scope (helm history) or xray focus
	selID string

	ns     string // namespace it was opened in (back and tabs restore it)
	filter string // table filter
}

const xrayPage = "xray"

func (a *session) current() navState {
	st := navState{page: a.page, ns: a.ns}
	switch a.page {
	case xrayPage:
		st.gvr, st.path = a.xray.gvr, a.xray.focus
	case overviewGVR, sanitizerPage, rbacPage:
	default:
		st.gvr, st.path, st.selID, st.filter = a.view.gvr, a.view.path, a.view.selID, a.view.filter.Text()
	}
	return st
}

// show opens a page in the session's namespace, with the filter of st (none
// for a page opened anew), without touching the history stack.
func (a *session) show(st navState) {
	if a.cluster == nil {
		return
	}
	if a.prefs.SetLastNamespace(a.cluster.Context, a.ns) {
		if err := a.prefs.Save(); err != nil {
			a.flash("Cannot save settings: "+err.Error(), true)
		}
	}
	a.drawer.close()
	a.page = st.page
	a.view.presetFilter(st.filter)
	switch st.page {
	case overviewGVR:
		a.view.close()
		a.view.gvr = ""
		a.xray.close()
		a.ovw.open(a.ns)
		a.sidebar.active = overviewGVR
	case xrayPage:
		a.view.close()
		a.view.gvr = ""
		a.ovw.close()
		a.xray.open(st.gvr, a.ns, st.path)
	case rbacPage:
		a.view.close()
		a.view.gvr = ""
		a.ovw.close()
		a.xray.close()
		a.rbac.open(a.ns)
		a.sidebar.active = rbacPage
	case sanitizerPage:
		a.view.close()
		a.view.gvr = ""
		a.ovw.close()
		a.xray.close()
		a.san.open(a.ns)
		a.sidebar.active = sanitizerPage
	default:
		a.ovw.close()
		a.xray.close()
		a.view.openPath(st.gvr, a.ns, st.path)
		a.view.selID = st.selID
		if st.path == "" {
			a.sidebar.active = st.gvr
		}
	}
	if !a.active() {
		a.pause() // connected in the background
	}
}

// drill opens st and remembers where we came from (Esc / back goes back).
func (a *session) drill(st navState) { a.drillIn(a.ns, st) }

// drillIn is drill into another namespace.
func (a *session) drillIn(ns string, st navState) {
	a.navStack = append(a.navStack, a.current())
	if len(a.navStack) > 32 {
		a.navStack = a.navStack[1:]
	}
	a.ns = ns
	a.show(st)
}

// back returns to the previous page; false when there is none.
func (a *session) back() bool {
	n := len(a.navStack)
	if n == 0 {
		return false
	}
	st := a.navStack[n-1]
	a.navStack = a.navStack[:n-1]
	a.ns = st.ns
	a.show(st)
	return true
}
