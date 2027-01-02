package ui

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/backend"
	"github.com/twoojoo/kubeon/internal/prefs"
)

// unitApp is an app without a cluster, for tests of single widgets.
func unitApp(t *testing.T) *session {
	t.Helper()
	t.Setenv("KUBEON_CONFIG_DIR", t.TempDir())
	return newApp(Options{}, nil).cur
}

// widgetTester draws one widget and feeds it events.
type widgetTester struct {
	r    input.Router
	ops  op.Ops
	size image.Point
	w    layout.Widget
}

func (d *widgetTester) gtx() C {
	return layout.Context{Ops: &d.ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: d.size}, Source: d.r.Source()}
}

func (d *widgetTester) frame() D {
	d.ops.Reset()
	dims := d.w(d.gtx())
	d.r.Frame(&d.ops)
	return dims
}

func (d *widgetTester) send(ee ...event.Event) {
	d.frame()
	d.r.Queue(ee...)
	d.frame()
	d.frame()
}

func (d *widgetTester) press(n key.Name, m key.Modifiers) {
	d.send(key.Event{Name: n, Modifiers: m, State: key.Press}, key.Event{Name: n, Modifiers: m, State: key.Release})
}

// Enter presses the focused button; the dialog starts on its main one.
func TestConfirmEnterFollowsFocus(t *testing.T) {
	a := unitApp(t)
	for _, c := range []struct {
		name  string
		tabs  []key.Modifiers
		ran   bool
		force bool
	}{
		{"enter alone", nil, true, false},
		{"cancel focused", []key.Modifiers{key.ModShift}, false, false},
	} {
		ran := false
		cf := newConfirm(a, "Delete", "Delete it?", true, func(bool) { ran = true })
		d := widgetTester{size: image.Pt(800, 600), w: cf.Layout}
		d.frame()
		for _, m := range c.tabs {
			d.press(key.NameTab, m)
		}
		d.press(key.NameReturn, 0)
		if ran != c.ran || !cf.Done() {
			t.Errorf("%s: ran=%v done=%v", c.name, ran, cf.Done())
		}
	}
	// on the "force" option Enter flips it and runs nothing
	ran := false
	cf := newConfirm(a, "Delete", "Delete it?", true, func(bool) { ran = true })
	d := widgetTester{size: image.Pt(800, 600), w: cf.Layout}
	d.frame()
	d.press(key.NameTab, 0) // ok → option
	d.press(key.NameReturn, 0)
	if ran || !cf.opts[0] || cf.Done() {
		t.Errorf("option: ran=%v force=%v done=%v", ran, cf.opts[0], cf.Done())
	}
}

func TestPickerPrefillIsReplacedByTyping(t *testing.T) {
	a := unitApp(t)
	got := ""
	p := newPicker(a, "Scale", nil, true, func(s string) { got = s })
	p.prefill("3")
	p.editor.Filter = "0123456789"
	d := widgetTester{size: image.Pt(800, 600), w: p.Layout}
	d.frame()
	d.frame()
	d.send(key.EditEvent{Range: d.r.EditorState().Selection.Range, Text: "5"}) // as the window does
	d.press(key.NameReturn, 0)
	if got != "5" {
		t.Errorf("typed 5 over 3, got %q", got)
	}
}

// Enter always runs what is highlighted.
func TestPickerRunsWhatIsHighlighted(t *testing.T) {
	a := unitApp(t)
	items := []string{"Pods  ·  v1/pods", "PodTemplate  ·  v1/podtemplates", "ns demo", "ns kube-system"}
	exact := func(s string) bool { return s == "po" || s == "ns" || s == "ns demo" }
	for _, c := range []struct {
		text string
		down int
		want string
	}{
		{"po", 0, "po"}, // a command of its own
		{"po", 2, "PodTemplate  ·  v1/podtemplates"}, // … unless an entry is chosen
		{"ns kube", 0, "ns kube-system"},             // partial name
		{"ns", 1, "ns demo"},
		{"ns", 0, "ns"},
		{"nothing", 0, "nothing"},
	} {
		got := ""
		p := newPicker(a, "t", items, true, func(s string) { got = s })
		p.exact = exact
		p.editor.SetText(c.text)
		d := widgetTester{size: image.Pt(800, 600), w: p.Layout}
		d.frame()
		for range c.down {
			d.press(key.NameDownArrow, 0)
		}
		d.press(key.NameReturn, 0)
		if got != c.want {
			t.Errorf("%q + %d down: ran %q, want %q", c.text, c.down, got, c.want)
		}
	}
}

func TestPickerSetItemsKeepsChoice(t *testing.T) {
	p := newPicker(unitApp(t), "t", []string{"All", "b", "c"}, false, nil)
	p.refilter()
	p.sel = 2
	p.setItems([]string{"All", "a", "b", "c"})
	if p.items[p.matches[p.sel]] != "c" {
		t.Errorf("selection moved to %s", p.items[p.matches[p.sel]])
	}
}

func rowsOf(ids ...string) *backend.Snapshot {
	s := &backend.Snapshot{Columns: []backend.Column{{Name: "NAME"}}, Total: len(ids)}
	for _, id := range ids {
		s.Rows = append(s.Rows, backend.Row{ID: id, Cells: []string{id}})
	}
	return s
}

func TestSelectionWhenRowDisappears(t *testing.T) {
	v := unitApp(t).view
	v.gvr, v.watch = "v1/pods", new(backend.TableWatch)
	defer func() { v.watch = nil }()
	v.onSnapshot(rowsOf("a", "b", "c", "d"))
	v.setSel(2)
	v.onSnapshot(rowsOf("a", "b", "d"))
	if v.selID != "d" || v.sel != 2 {
		t.Errorf("cursor on %s (%d), want the row that took its place", v.selID, v.sel)
	}
	v.onSnapshot(rowsOf("a", "b"))
	if v.selID != "b" {
		t.Errorf("cursor on %s, want the last row", v.selID)
	}

	// its details are on screen: no shortcut may hit another object
	d := v.app.drawer
	d.open, d.gvr, d.path = true, "v1/pods", "b"
	v.onSnapshot(rowsOf("a", "c"))
	if _, ok := v.selected(); ok || !d.gone {
		t.Errorf("selected %q while the drawer shows a deleted object (gone=%v)", v.selID, d.gone)
	}
	v.onSnapshot(rowsOf("a", "b", "c")) // back (e.g. first list was partial)
	if v.selID != "b" || v.sel != 1 || d.gone {
		t.Errorf("sel %q %d gone=%v", v.selID, v.sel, d.gone)
	}
	v.onSnapshot(&backend.Snapshot{Err: errors.New("no answer")})
	if d.gone || v.selID != "b" {
		t.Error("a failed list is not an empty one")
	}
	v.onSnapshot(rowsOf("a", "b", "c"))
	if v.selID != "b" || v.sel != 1 {
		t.Errorf("after the error: %q %d", v.selID, v.sel)
	}
	// a new filter starts from the top
	d.open = false
	v.setSel(2)
	v.filter.SetText("x")
	w := v.watch
	v.watch = nil // no cluster to send it to
	v.applyFilter()
	v.watch = w
	v.onSnapshot(rowsOf("x1", "x2", "x3"))
	if v.sel != 0 {
		t.Errorf("filtered: row %d", v.sel)
	}
}

func TestDockReusesLogsAndRevealsTab(t *testing.T) {
	a := unitApp(t)
	d := a.dock
	for range 12 {
		d.add(fakeDockTab{})
	}
	lv := &LogView{app: a, gvr: "v1/pods", path: "demo/web"}
	d.tabs[0] = lv
	d.openLogs("v1/pods", "demo/web", false)
	if len(d.tabs) != 12 || d.active != 0 {
		t.Errorf("%d tabs, active %d: logs opened twice", len(d.tabs), d.active)
	}
	d.tabs[0] = fakeDockTab{}
	w := widgetTester{size: image.Pt(400, 800), w: d.Layout}
	visible := func() bool {
		p := d.bar.Position
		return d.active >= p.First && d.active < p.First+p.Count
	}
	for _, i := range []int{11, 0, 6} {
		d.active, d.reveal = i, true
		w.frame()
		w.frame()
		if !visible() {
			t.Errorf("tab %d is not in view: %+v", i, d.bar.Position)
		}
	}
	d.active, d.reveal = 0, true
	w.frame()
	w.send(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(100, 16), Scroll: f32.Pt(0, 150)})
	if p := d.bar.Position; p.First == 0 && p.Offset == 0 {
		t.Error("the wheel does not scroll the tabs")
	}
}

func TestXRayKeyboardScrolls(t *testing.T) {
	x := unitApp(t).xray
	root := &backend.XNode{Kind: "deployments", ID: "root"}
	for i := range 40 {
		root.Children = append(root.Children, &backend.XNode{Kind: "pods", ID: itoa(i), Name: itoa(i)})
	}
	x.gvr, x.raw = "apps/v1/deployments", root
	x.rebuild()
	w := widgetTester{size: image.Pt(600, 300), w: x.Layout}
	w.frame()
	for i := range 40 {
		x.onKey(key.Event{Name: key.NameDownArrow})
		w.frame()
		if p := x.list.Position; x.sel < p.First || x.sel >= p.First+p.Count {
			t.Fatalf("step %d: row %d out of [%d,%d)", i, x.sel, p.First, p.First+p.Count)
		}
	}
	x.mode = xrayGraph
	w.frame()
	for range 39 {
		x.onKey(key.Event{Name: key.NameUpArrow})
		w.frame()
	}
	for _, b := range x.boxes {
		if r := x.boxPx(b.r); b.key == x.selKey && !r.In(image.Rectangle{Max: x.viewSize}) {
			t.Errorf("selected box at %v, view %v", r, x.viewSize)
		}
	}
}

// Cursor and selection sit on the text all along the line.
func TestTerminalColumnsMatchText(t *testing.T) {
	tm := &Terminal{app: unitApp(t)}
	w := widgetTester{size: image.Pt(4000, 300)}
	g := w.gtx()
	tm.measure(g)
	for _, n := range []int{7, 80, 200} {
		d := lbl(g, tm.app.th, fontMono, termText, pal.Text, strings.Repeat("x", n))
		if x := tm.colX(n); x < d.Size.X-2 || x > d.Size.X+2 {
			t.Errorf("column %d at %d px, the text ends at %d", n, x, d.Size.X)
		}
	}
}

func TestZoomMeasuresTerminalAgain(t *testing.T) {
	tm := &Terminal{app: unitApp(t)}
	w := widgetTester{size: image.Pt(600, 300)}
	g := w.gtx()
	tm.measure(g)
	was := tm.cellW
	g.Metric = unit.Metric{PxPerDp: 1.6, PxPerSp: 1.6}
	tm.measure(g)
	if tm.cellW <= was {
		t.Errorf("cell %v px at 100%%, %v px at 160%%", was, tm.cellW)
	}
}

// Dialogs taller than the window scroll; their buttons stay in it.
func TestDialogsFitSmallWindow(t *testing.T) {
	a := unitApp(t)
	for name, w := range map[string]layout.Widget{
		"preferences": newPrefsPanel(a, prefsAppearance).Layout,
		"assistant":   newAISettings(a, a.ai).Layout,
		"shortcuts":   newHelpPanel(a).Layout,
		"error":       newTextDialog(a, "Error", strings.Repeat("a very long error\n", 100)).Layout,
	} {
		wt := widgetTester{size: image.Pt(800, 400), w: w}
		if d := wt.frame(); d.Size.Y > 400 {
			t.Errorf("%s is %d px tall in 400", name, d.Size.Y)
		}
	}
	p := newPrefsPanel(a, prefsAppearance)
	wt := widgetTester{size: image.Pt(800, 250), w: p.Layout}
	wt.frame()
	if p.d.list.Position.Length <= 0 || !p.d.list.Position.BeforeEnd {
		t.Errorf("preferences don't scroll: %+v", p.d.list.Position)
	}
	s := newAISettings(a, a.ai)
	wt = widgetTester{size: image.Pt(800, 400), w: s.Layout}
	d := wt.frame()
	// the Save button is the bottom-right one
	at := f32.Pt(float32(d.Size.X-50), float32(d.Size.Y-34))
	wt.send(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: at})
	if !s.saveBtn.Hovered() {
		t.Error("the Save button is out of reach")
	}
}

func TestStatusMessages(t *testing.T) {
	a := unitApp(t)
	a.flash("it failed", true)
	ev := []backend.HealthEvent{{Severity: backend.SevErr, Title: "Pod CrashLoopBackOff", At: time.Now()}}
	a.onHealth(ev)
	if a.status != "it failed" {
		t.Errorf("a cluster event hid the error of an action: %q", a.status)
	}
	if len(a.events) != 1 {
		t.Error("event not listed")
	}
	a.statusAt = time.Now().Add(-2 * errStatusFor)
	if a.statusLeft() > 0 {
		t.Error("errors never go away")
	}
	a.onHealth(ev)
	a.onHealth([]backend.HealthEvent{{Title: "Pod recovered"}})
	if !strings.HasPrefix(a.status, "Pod recovered") {
		t.Errorf("status %q: a newer event replaces an older one", a.status)
	}

	a.flash("a long error", true)
	w := widgetTester{size: image.Pt(600, 26), w: a.layoutStatusMsg}
	d := w.frame()
	click := func(x int) {
		at := f32.Pt(float32(x), float32(d.Size.Y/2))
		w.send(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
	}
	click(20)
	if td, ok := a.overlay.(*TextDialog); !ok || td.text != "a long error" {
		t.Fatalf("click on the error opened %T", a.overlay)
	}
	a.overlay = nil
	for x := d.Size.X - 1; x > 0 && a.status != ""; x -= 6 {
		click(x)
		if a.overlay != nil {
			t.Fatal("no dismiss button")
		}
	}
}

func TestNotificationsPreference(t *testing.T) {
	a := unitApp(t)
	if !a.prefs.NotifyDesktop() {
		t.Fatal("on by default")
	}
	p := newNotifPanel(a)
	p.toggleBtn.Click()
	(&widgetTester{size: image.Pt(700, 500), w: p.Layout}).frame()
	if prefs.Load().NotifyDesktop() {
		t.Error("choice not saved")
	}
	a.onHealth([]backend.HealthEvent{{Title: "Node Ready", Body: "n1"}})
	if !strings.HasPrefix(a.status, "Node Ready") {
		t.Error("turning desktop notifications off silenced the app too")
	}
}

func TestPanelSizes(t *testing.T) {
	a := unitApp(t)
	at := func(w int, ai, drawer bool) (side, aiW int) {
		a.ai.open, a.drawer.open = ai, drawer
		wt := widgetTester{size: image.Pt(w, 800), w: func(gtx C) D { a.updatePanels(gtx); return D{} }}
		wt.frame()
		return a.panels.sidePx, a.panels.aiPx
	}
	if s, ai := at(1440, true, false); s != 240 || ai != 420 {
		t.Errorf("wide: sidebar %d assistant %d", s, ai)
	}
	if s, _ := at(1280, false, true); s != 240 {
		t.Errorf("drawer alone at 1280 hid the sidebar (%d)", s)
	}
	s, ai := at(1280, true, true)
	if s != 0 {
		t.Errorf("1280 with drawer and assistant: sidebar still %d", s)
	}
	if main := 1280 - 53 - ai; main < 780 {
		t.Errorf("main area %d px", main)
	}
	// asked for: it stays, until there is room again
	a.toggleSidebar()
	if s, _ := at(1280, true, true); s != 240 || a.prefs.SidebarHidden {
		t.Errorf("forced sidebar %d hidden=%v", s, a.prefs.SidebarHidden)
	}
	at(1440, false, false)
	a.toggleSidebar()
	if s, _ := at(1440, false, false); s != 0 || !prefs.Load().SidebarHidden {
		t.Errorf("hidden sidebar %d", s)
	}
}

func TestSplitterDrag(t *testing.T) {
	a := unitApp(t)
	a.drawer.open, a.drawer.gvr, a.drawer.path = true, "v1/pods", "demo/x"
	page := func(gtx C) D { return D{Size: gtx.Constraints.Max} }
	wt := widgetTester{size: image.Pt(1000, 400), w: func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return a.withDrawer(gtx, page)
	}}
	ev := func(k pointer.Kind, x int) {
		a.pointer.X = x // the root handler does it in the app
		b := pointer.ButtonPrimary
		if k == pointer.Release {
			b = 0
		}
		wt.r.Queue(pointer.Event{Kind: k, Source: pointer.Mouse, Buttons: b, Position: f32.Pt(float32(x), 200)})
		wt.frame()
	}
	wt.frame()
	ev(pointer.Press, 547) // drawer 450 wide, 5px edge
	ev(pointer.Move, 500)
	ev(pointer.Move, 447)
	ev(pointer.Release, 447)
	if f := prefs.Load().DrawerFraction; f < 0.549 || f > 0.551 {
		t.Errorf("saved fraction %v, want 0.55", f)
	}
	ev(pointer.Press, 447)
	ev(pointer.Move, 990)
	ev(pointer.Release, 990)
	if f := a.prefs.DrawerFraction; f != 0.3 {
		t.Errorf("dragged past the minimum: %v", f)
	}
}

func TestDrawerTextKeepsScroll(t *testing.T) {
	a := unitApp(t)
	ed := new(widget.Editor)
	ed.ReadOnly = true
	text := func(tail string) string {
		return strings.Repeat("some line of the description\n", 200) + tail
	}
	w := widgetTester{size: image.Pt(400, 300), w: func(gtx C) D {
		gtx.Constraints.Min = gtx.Constraints.Max
		return editorFor(a, ed)(gtx)
	}}
	setText(ed, text("a"))
	w.frame()
	top := func() float32 { // y of the first line, scrolled
		s, e := ed.Selection()
		ed.SetCaret(0, 0)
		y := ed.CaretCoords().Y
		ed.SetCaret(s, e)
		return y
	}
	w.send(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(50, 50), Scroll: f32.Pt(0, 900)})
	was := top()
	if was > -500 {
		t.Fatalf("not scrolled: %v", was)
	}
	setText(ed, text("b"))
	w.frame()
	w.frame()
	if got := top(); got != was {
		t.Errorf("a refresh scrolled the text from %v to %v", was, got)
	}
}

func TestDrawerQuietRefresh(t *testing.T) {
	a := unitApp(t)
	d := a.drawer
	d.open, d.gvr, d.path = true, "v1/configmaps", "demo/x"
	d.refreshed("desc 1", nil, &backend.Details{}, nil, "a: 1", "", nil, nil, nil)
	if d.describe.Text() != "desc 1" || d.yaml.Text() != "a: 1" || d.original != "a: 1" {
		t.Fatal("not refreshed")
	}
	// unsaved edits stay, compared with what they started from
	d.setEditing(true)
	d.yaml.SetText("a: 2")
	d.dirty = true
	d.refreshed("desc 2", nil, nil, errors.New("timeout"), "a: 9", "", nil, nil, nil)
	if d.yaml.Text() != "a: 2" || d.original != "a: 1" || d.describe.Text() != "desc 2" || d.details == nil {
		t.Errorf("yaml %q original %q", d.yaml.Text(), d.original)
	}
	d.refreshed("", errors.New(`configmaps "x" not found`), nil, nil, "", "", nil, nil, nil)
	if !d.gone || d.describe.Text() != "desc 2" {
		t.Error("a deleted object must keep its last state, and say so")
	}
}

func TestKubeconfigIsReadAgain(t *testing.T) {
	a := unitApp(t)
	cfg := filepath.Join(t.TempDir(), "config")
	write := func(names ...string) {
		s := "apiVersion: v1\nkind: Config\nclusters: [{name: c, cluster: {server: 'https://127.0.0.1:1'}}]\ncontexts:\n"
		for _, n := range names {
			s += "- {name: " + n + ", context: {cluster: c}}\n"
		}
		if err := os.WriteFile(cfg, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	a.opts.Kubeconfig = cfg
	write("kind-kubeon-a")
	a.reloadContexts()
	write("kind-kubeon-a", "kind-kubeon-new")
	a.pickContext()
	if p, ok := a.overlay.(*Picker); !ok || !slices.Contains(p.items, "kind-kubeon-new") {
		t.Error("a context added after the start is not offered")
	}
	_ = os.Remove(cfg)
	a.reloadContexts()
	if len(a.contexts) != 2 {
		t.Error("an unreadable file must not empty the list")
	}
}

func TestRequestClose(t *testing.T) {
	a := unitApp(t)
	a.requestClose()
	if !a.closing || a.overlay != nil {
		t.Fatal("nothing to lose: close at once")
	}
	a.closing = false
	a.drafts["ctx|v1/configmaps|demo/x"] = "a: 1"
	a.requestClose()
	cf, ok := a.overlay.(*Confirm)
	if a.closing || !ok || !strings.Contains(cf.msg, "1 unsaved YAML edit(s)") {
		t.Fatalf("closing=%v overlay=%#v", a.closing, a.overlay)
	}
	cf.accept()
	if !a.closing {
		t.Error("confirmed but not closed")
	}
}

func TestLogContainerMenu(t *testing.T) {
	a := unitApp(t)
	l := &LogView{app: a, path: "demo/web", allContainers: true}
	m := l.containerMenu([]string{"web", "sidecar"}, image.Point{})
	var labels []string
	for _, it := range m.items {
		labels = append(labels, it.label)
	}
	if got := strings.Join(labels, "|"); got != "All containers|web|sidecar||Previous run" {
		t.Errorf("menu %s", got)
	}
}

func editorFor(a *session, ed *widget.Editor) layout.Widget {
	e := material.Editor(a.th, ed, "")
	e.Font, e.TextSize = fontMono, 12
	return e.Layout
}
