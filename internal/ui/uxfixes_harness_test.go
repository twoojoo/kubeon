//go:build dev && integration

package ui

import (
	"context"
	"errors"
	"image"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/twoojoo/kubeon/internal/backend"
)

// uxHarness opens a resource of the demo namespace in a window of that size.
func uxHarness(t *testing.T, ns, res string, w, hh int) *harness {
	t.Helper()
	h := newHarness(t, Options{Namespace: ns, Resource: res})
	if w > 0 {
		win, err := headless.NewWindow(w, hh)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(win.Release)
		h.win, h.size = win, image.Pt(w, hh)
	}
	h.waitFor("rows", func() bool { return h.rowCount() > 0 })
	return h
}

// rowCount is the number of rows on screen, -1 while loading.
func (h *harness) rowCount() int {
	s := h.a.view.snap
	if s == nil || s.Loading {
		return -1
	}
	return len(s.Rows)
}

func (h *harness) clickMods(x, y float32, m key.Modifiers) {
	p := f32.Pt(x, y)
	h.events(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: p, Modifiers: m},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: p, Modifiers: m})
}

func (h *harness) focus(tag any) {
	h.r.Source().Execute(key.FocusCmd{Tag: tag})
	h.frame()
	h.frame()
}

func (h *harness) dyn() dynamic.Interface {
	h.t.Helper()
	d, err := h.a.cluster.Conn().DynDial()
	if err != nil {
		h.t.Fatal(err)
	}
	return d
}

var cmGVR = schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}

// tempConfigMap creates a configmap in demo, removed at the end.
func (h *harness) tempConfigMap(name, val string) dynamic.ResourceInterface {
	h.t.Helper()
	cms := h.dyn().Resource(cmGVR).Namespace("demo")
	_ = cms.Delete(context.Background(), name, metav1.DeleteOptions{})
	_, err := cms.Create(context.Background(), &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap", "metadata": map[string]any{"name": name}, "data": map[string]any{"v": val},
	}}, metav1.CreateOptions{})
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { _ = cms.Delete(context.Background(), name, metav1.DeleteOptions{}) })
	return cms
}

func TestUXShell(t *testing.T) {
	h := uxHarness(t, "demo", "po", 0, 0)
	a := h.a
	selectRow(t, h, "demo/web-")
	a.dock.openShell(a.view.selID, "web")
	a.newTab()
	tm := a.dock.tabs[0].(*Terminal)
	h.waitFor("shell", func() bool { return tm.sess != nil })
	h.settle(700 * time.Millisecond)
	screen := func() string {
		tm.vt.Lock()
		defer tm.vt.Unlock()
		return tm.sb.text(termPos{tm.sb.first(), 0}, termPos{tm.sb.top() + tm.sb.rows - 1, tm.sb.cols - 1})
	}
	focused := func() bool { return tm.Focused(h.gtxForTest()) }

	// keys that programs need stay in the shell
	h.focus(&tm.tag)
	for _, k := range []key.Name{"W", "K", "T", "P", "B"} {
		h.press(k, key.ModCtrl)
		if a.overlay != nil || len(a.tabs) != 2 || !focused() || a.prefs.SidebarHidden {
			t.Fatalf("ctrl+%s left the shell: overlay %T, %d tabs", k, a.overlay, len(a.tabs))
		}
	}
	h.press(key.NameEscape)
	if !focused() {
		t.Error("Esc left the shell")
	}
	h.settle(300 * time.Millisecond) // or the program takes Esc as part of the next key
	h.press("C", key.ModCtrl)        // a clean prompt
	h.settle(300 * time.Millisecond)
	h.press("P", key.ModCtrl, key.ModShift)
	if _, ok := a.overlay.(*Picker); !ok {
		t.Errorf("ctrl+shift+p opened %T", a.overlay)
	}
	a.overlay = nil
	h.frame()

	// output longer than the screen can be read, selected and copied
	h.focus(&tm.tag)
	h.typeText("i=0; while [ $i -lt 200 ]; do echo row-$i; i=$((i+1)); done\r")
	h.waitFor("output", func() bool { return strings.Contains(screen(), "\nrow-199\n") })
	if !strings.Contains(screen(), "\nrow-0\nrow-1\n") {
		t.Error("the first lines are lost")
	}
	dockY := float32(h.size.Y - 26 - a.dock.curH) // above the status bar
	at := f32.Pt(400, dockY+90)
	h.events(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: at, Scroll: f32.Pt(0, -400)})
	if tm.off == 0 {
		t.Error("the wheel does not scroll back")
	}
	off := tm.off
	h.press(key.NamePageUp, key.ModShift)
	if tm.off <= off {
		t.Error("shift+pgup does not scroll back")
	}
	// double click selects a word
	y := dockY + float32(32+6+2*tm.cellH+tm.cellH/2)
	x := float32(53+240+8) + 5
	h.clickMods(x, y, 0)
	h.clickMods(x, y, 0)
	if s := tm.selection(); !strings.HasPrefix(s, "row-") || strings.ContainsAny(s, " \n") {
		t.Errorf("double click selected %q", s)
	}
	h.shot("ux-shell-scrollback")
	h.press("C", key.ModCtrl, key.ModShift)
	if a.status != "Copied to clipboard" {
		t.Errorf("status %q", a.status)
	}
	h.typeText("x")
	if tm.off != 0 {
		t.Error("typing does not go back to the prompt")
	}
	h.press("U", key.ModCtrl)

	// zoom: the cells follow
	was := tm.cellW
	a.setUIScale(1.6)
	h.settle(300 * time.Millisecond)
	if tm.cellW <= was {
		t.Errorf("cell %v px, %v at 160%%", was, tm.cellW)
	}
	h.shot("ux-shell-zoom")
	a.setUIScale(1)
	h.frame()

	// shift+esc leaves; a click on the dock tab comes back
	h.press(key.NameEscape, key.ModShift)
	if focused() {
		t.Error("shift+esc does not leave the shell")
	}
	h.click(350, float32(h.size.Y-26-a.dock.curH+16))
	h.frame()
	if !focused() {
		t.Error("a click on the tab of a shell does not focus it")
	}

	// closing the window asks
	a.runCommand("q")
	if c, ok := a.overlay.(*Confirm); a.closing || !ok || !strings.Contains(c.msg, "1 open shell(s)") {
		t.Errorf("closing=%v overlay %T", a.closing, a.overlay)
	}
	a.overlay = nil
}

func TestUXScaleAndPalette(t *testing.T) {
	h := uxHarness(t, "demo", "deploy", 0, 0)
	a := h.a
	selectRow(t, h, "demo/web")
	a.view.scale()
	h.waitFor("scale", func() bool { _, ok := a.overlay.(*Picker); return ok })
	h.settle(200 * time.Millisecond)
	h.shot("ux-scale")
	h.typeText("5")
	if got := a.overlay.(*Picker).editor.Text(); got != "5" {
		t.Errorf("typed 5 over the current count: %q", got)
	}
	a.overlay = nil
	h.frame()

	run := func(text string, down int) {
		a.openPalette("")
		h.frame()
		h.frame()
		h.typeText(text)
		h.settle(100 * time.Millisecond)
		for range down {
			h.press(key.NameDownArrow)
		}
		h.press(key.NameReturn)
		h.settle(200 * time.Millisecond)
	}
	run("ns kube-sys", 0) // completed, not taken as a name
	if a.ns != "kube-system" {
		t.Errorf("namespace %q", a.ns)
	}
	run("help", 0)
	if _, ok := a.overlay.(*HelpPanel); !ok {
		t.Errorf("help opened %T", a.overlay)
	}
	h.shot("ux-help")
	h.press(key.NameEscape)
	h.press("?", key.ModShift)
	if _, ok := a.overlay.(*HelpPanel); !ok {
		t.Errorf("? opened %T", a.overlay)
	}
	h.press(key.NameEscape)
	if a.overlay != nil {
		t.Error("Esc does not close the help")
	}
}

func TestUXNavigation(t *testing.T) {
	h := uxHarness(t, "", "ns", 0, 0)
	a := h.a
	// a filter belongs to its page, and Back restores both page and namespace
	h.press("/")
	h.typeText("dem")
	h.waitFor("filtered", func() bool { return h.rowCount() == 1 })
	h.press(key.NameReturn)
	h.press(key.NameReturn)
	h.waitFor("pods of demo", func() bool { return a.view.gvr == "v1/pods" && h.rowCount() >= 4 })
	if a.ns != "demo" || a.view.filter.Text() != "" {
		t.Errorf("ns %q filter %q", a.ns, a.view.filter.Text())
	}
	a.back()
	h.waitFor("namespaces again", func() bool { return a.view.gvr == "v1/namespaces" && h.rowCount() == 1 })
	if a.ns != "" || a.view.filter.Text() != "dem" {
		t.Errorf("back: ns %q filter %q", a.ns, a.view.filter.Text())
	}

	a.setNamespace("")
	a.openResource("v1/pods")
	h.waitFor("all pods", func() bool { return h.rowCount() > 8 })
	a.followLink(&backend.Link{GVR: "v1/services", Path: "demo/web"})
	h.waitFor("service", func() bool { return a.drawer.path == "demo/web" && h.rowCount() > 0 })
	a.drawer.close()
	a.back()
	h.waitFor("all pods again", func() bool { return a.view.gvr == "v1/pods" && h.rowCount() > 8 })
	if a.ns != "" {
		t.Errorf("back from a link: ns %q", a.ns)
	}

	// the sort order of a resource is remembered
	a.view.sortBy("AGE")
	h.waitFor("sorted", func() bool { return a.view.snap.SortCol == "AGE" })
	asc := a.view.snap.SortAsc
	a.openResource("v1/services")
	h.waitFor("services", func() bool { return a.view.gvr == "v1/services" && h.rowCount() > 0 })
	a.openResource("v1/pods")
	h.waitFor("pods sorted again", func() bool {
		return a.view.gvr == "v1/pods" && h.rowCount() > 8 && a.view.snap.SortCol == "AGE" && a.view.snap.SortAsc == asc
	})

	// each tab keeps its drawer, history and selection
	a.setNamespace("demo")
	a.drill(navState{page: "apps/v1/deployments", gvr: "apps/v1/deployments"})
	selectRow(t, h, "demo/web")
	a.view.details(tabYAML)
	h.waitFor("drawer", func() bool { return !a.drawer.loading })
	a.newTab()
	h.settle(200 * time.Millisecond)
	a.openResource("v1/services")
	h.waitFor("services in the tab", func() bool { return a.view.gvr == "v1/services" && h.rowCount() > 0 })
	a.switchTab(0)
	h.waitFor("first tab", func() bool { return a.view.gvr == "apps/v1/deployments" && h.rowCount() > 0 })
	if !a.drawer.open || a.drawer.path != "demo/web" || a.drawer.tab != tabYAML {
		t.Errorf("drawer open=%v %s tab %d", a.drawer.open, a.drawer.path, a.drawer.tab)
	}
	a.drawer.close()
	a.back()
	if a.view.gvr != "v1/pods" {
		t.Errorf("history of the tab lost: back to %s", a.view.gvr)
	}
}

func TestUXSelection(t *testing.T) {
	h := uxHarness(t, "demo", "deploy", 0, 0)
	a := h.a
	h.waitFor("deployments", func() bool { return h.rowCount() >= 3 })
	a.view.setSel(0)
	h.frame()
	first := a.view.snap.Rows[0].ID
	top := float32(40 + 53 + 34 + 32)
	for y := top + 45; y < top+130 && len(a.view.markedIDs()) == 0; y += 30 {
		h.clickMods(700, y, key.ModCtrl)
	}
	ids := a.view.markedIDs()
	if len(ids) != 2 || !slices.Contains(ids, first) {
		t.Errorf("click then ctrl+click selected %v", ids)
	}
	h.shot("ux-selection")
	h.press(key.NameEscape)

	// a shortcut that does not apply says so
	a.flash("", false)
	h.press("U")
	if a.status == "" {
		t.Error("no feedback for a shortcut that does not apply")
	}
}

func TestUXDrawerFollowsCluster(t *testing.T) {
	h := uxHarness(t, "demo", "cm", 0, 0)
	a, d := h.a, h.a.drawer
	cms := h.tempConfigMap("ux-live", "one")
	selectRow(t, h, "demo/ux-live")
	a.view.details(tabYAML)
	h.waitFor("yaml", func() bool { return strings.Contains(d.yaml.Text(), "v: one") })

	patch := func(v string) {
		if _, err := cms.Patch(context.Background(), "ux-live", "application/merge-patch+json", []byte(`{"data":{"v":"`+v+`"}}`), metav1.PatchOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	patch("two")
	h.press("R", key.ModCtrl)
	h.waitFor("ctrl+r", func() bool { return strings.Contains(d.yaml.Text(), "v: two") })
	patch("three")
	h.waitFor("automatic refresh", func() bool { return strings.Contains(d.yaml.Text(), "v: three") })

	// unsaved edits survive a refresh, the same row opened again, other tabs
	h.press("E")
	h.waitFor("editing", func() bool { return d.editing && !d.loading })
	d.yaml.SetText(strings.Replace(d.yaml.Text(), "v: three", "v: mine", 1))
	h.frame()
	h.frame()
	d.dirty = true
	patch("four")
	d.reload()
	h.waitFor("reloaded", func() bool { return !d.refreshing })
	a.view.enter()
	h.settle(200 * time.Millisecond)
	if !strings.Contains(d.yaml.Text(), "v: mine") || !d.editing {
		t.Error("unsaved edits lost")
	}
	d.tab = tabDescribe
	h.settle(200 * time.Millisecond)
	h.shot("ux-edit-describe")
	d.setEditing(false)
	d.dirty = false

	if err := cms.Delete(context.Background(), "ux-live", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	h.waitFor("gone", func() bool { return d.gone })
	h.frame()
	if _, ok := a.view.selected(); ok || d.path != "demo/ux-live" {
		t.Errorf("selected %q while the drawer shows %s", a.view.selID, d.path)
	}
	h.shot("ux-gone")
}

func TestUXReadOnlyDoesNotEdit(t *testing.T) {
	h := uxHarness(t, "demo", "deploy", 0, 0)
	a := h.a
	selectRow(t, h, "demo/web")
	a.prefs.SetPolicy(a.cluster.Context, false, true)
	h.press("E")
	h.settle(300 * time.Millisecond)
	if a.drawer.editing {
		t.Error("the editor opened on a read-only context")
	}
	if a.status == "" {
		t.Error("and nothing says why")
	}
}

func TestUXLogs(t *testing.T) {
	h := uxHarness(t, "demo", "po", 0, 0)
	a := h.a
	selectRow(t, h, "demo/web-")
	id := a.view.selID
	a.dock.openLogs("v1/pods", id, false)
	a.dock.openLogs("v1/pods", id, false)
	if len(a.dock.tabs) != 1 {
		t.Errorf("%d tabs for the same logs", len(a.dock.tabs))
	}
	l := a.dock.tabs[0].(*LogView)
	l.pickContainer()
	h.waitFor("menu", func() bool { _, ok := a.overlay.(*ContextMenu); return ok })
	h.frame()
	h.shot("ux-log-containers")
	var pick *menuItem
	for _, it := range a.overlay.(*ContextMenu).items {
		if it.label == "web" {
			pick = it
		}
	}
	if pick == nil {
		t.Fatal("container web not in the menu")
	}
	a.overlay = nil
	pick.action()
	h.waitFor("lines", func() bool { return l.count() > 0 || l.err != "" })
	h.settle(300 * time.Millisecond)
	if l.err != "" || l.multiCo {
		t.Errorf("one container: err %q, several=%v", l.err, l.multiCo)
	}
	h.shot("ux-log-one")
}

func TestUXNewCRDShowsUp(t *testing.T) {
	h := uxHarness(t, "demo", "po", 0, 0)
	a := h.a
	crds := h.dyn().Resource(schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"})
	const name = "uxthings.test.kubeon.dev"
	_ = crds.Delete(context.Background(), name, metav1.DeleteOptions{})
	h.settle(2 * time.Second)
	known := func() bool {
		for _, r := range a.cluster.Resources() {
			if strings.Contains(r.GVR, "uxthings") {
				return true
			}
		}
		return false
	}
	h.waitFor("clean start", func() bool { return !known() })
	_, err := crds.Create(context.Background(), &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
		"metadata": map[string]any{"name": name},
		"spec": map[string]any{
			"group": "test.kubeon.dev", "scope": "Namespaced",
			"names":    map[string]any{"plural": "uxthings", "singular": "uxthing", "kind": "UXThing"},
			"versions": []any{map[string]any{"name": "v1", "served": true, "storage": true, "schema": map[string]any{"openAPIV3Schema": map[string]any{"type": "object"}}}},
		},
	}}, metav1.CreateOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = crds.Delete(context.Background(), name, metav1.DeleteOptions{}) })
	h.waitFor("the new kind, without reconnecting", known)
}

func TestUXConnectionLost(t *testing.T) {
	h := uxHarness(t, "demo", "po", 0, 0)
	a := h.a
	a.onConnection(errors.New("no answer in 5s"), time.Now().Add(-12*time.Second))
	h.settle(200 * time.Millisecond)
	if st, c := a.state(); st != "connection lost" || c != pal.Err {
		t.Errorf("state %q", st)
	}
	if !a.statusErr {
		t.Error("no message")
	}
	h.shot("ux-offline")
	a.onConnection(nil, time.Now())
	h.waitFor("back", func() bool { st, _ := a.state(); return st != "connection lost" && h.rowCount() > 0 })
}

func TestUXOverviewErrors(t *testing.T) {
	h := uxHarness(t, "demo", "po", 0, 0)
	a := h.a
	a.openResource(overviewGVR)
	h.waitFor("overview", func() bool { return a.ovw.data != nil })
	d := *a.ovw.data
	d.Nodes, d.NodesReady = 0, 0
	d.Errors = map[string]error{"nodes": errors.New(`nodes is forbidden: User "dev" cannot list resource "nodes"`)}
	a.ovw.data = &d
	h.frame()
	h.frame()
	h.shot("ux-overview-forbidden")
}

// The actions of a row and the panels stay usable in small windows.
func TestUXSmallWindows(t *testing.T) {
	h := uxHarness(t, "demo", "po", 1280, 800)
	a := h.a
	selectRow(t, h, "demo/web-")
	a.view.details(tabOverview)
	a.ai.open = true
	h.waitFor("details", func() bool { return !a.drawer.loading })
	h.settle(200 * time.Millisecond)
	h.shot("ux-1280-all")
	reach := func(what string) {
		t.Helper()
		for y := float32(60); y < 170; y += 12 {
			for x := float32(h.size.X - 5); x > 300; x -= 14 {
				h.r.Queue(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(x, y)})
				h.frame()
				if a.view.delBtn.Hovered() {
					return
				}
			}
		}
		t.Errorf("%s: the Delete button is out of reach", what)
	}
	reach("1280 with drawer and assistant")
	a.ai.open = false
	h.settle(200 * time.Millisecond)
	h.shot("ux-1280-drawer")
	a.drawer.close()
	h.settle(100 * time.Millisecond)

	small := uxHarness(t, "demo", "po", 800, 500)
	selectRow(t, small, "demo/web-")
	small.settle(200 * time.Millisecond)
	small.shot("ux-800")
	small.a.openOverlay(newPrefsPanel(small.a))
	small.settle(200 * time.Millisecond)
	small.shot("ux-800-prefs")
	small.a.overlay = nil
	small.a.openOverlay(newAISettings(small.a, small.a.ai))
	small.settle(200 * time.Millisecond)
	small.shot("ux-800-ai")
}
