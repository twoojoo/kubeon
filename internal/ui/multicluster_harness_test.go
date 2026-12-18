//go:build dev && integration

package ui

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/twoojoo/kubeon/internal/backend"
	"github.com/twoojoo/kubeon/internal/prefs"
)

const (
	ctxA = "kind-kubeon-dev"
	ctxB = "kind-kubeon-dev-b"
)

func needB(t *testing.T, h *harness) {
	t.Helper()
	if !slices.Contains(h.a.contexts, ctxB) {
		t.Skip("second dev cluster not running: make dev-up-b")
	}
}

func (h *harness) connected(s *session) {
	h.t.Helper()
	h.waitFor("connected to "+s.ctx, func() bool {
		if s.connErr != nil {
			h.t.Fatal(s.connErr)
		}
		return s.cluster != nil
	})
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func fetch(port int) string {
	c := http.Client{Timeout: 5 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/", port))
	if err != nil {
		return err.Error()
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return strings.TrimSpace(string(b))
}

func TestUIMultiCluster(t *testing.T) {
	isolatedPrefs(t)
	h := newHarness(t, Options{Namespace: "demo", Resource: "po"})
	a := h.a
	needB(t, h)
	app := a.App
	selectRow(t, h, "demo/web-")

	// state to find again on A: filter, sort, selection, logs, shell, tunnel
	a.view.filter.SetText("web")
	a.view.applyFilter()
	h.waitFor("filtered", func() bool { return len(a.view.snap.Rows) == 3 })
	a.view.watch.SetSort("NAME")
	h.settle(400 * time.Millisecond)
	a.view.watch.SetSort("NAME")
	h.waitFor("sorted", func() bool { return a.view.snap.SortCol == "NAME" && !a.view.snap.SortAsc })
	a.view.setSel(2)
	selID := a.view.selID
	a.view.logs(false)
	lv := a.dock.tabs[0].(*LogView)
	h.waitFor("logs", func() bool { return lv.count() > 3 })
	a.dock.openShell(selID, "web")
	tm := a.dock.tabs[1].(*Terminal)
	h.waitFor("shell", tm.running)
	port := freePort(t)
	if _, err := a.cluster.PortForward("v1/services", "demo/web", port, 8080); err != nil {
		t.Fatal(err)
	}
	if got := fetch(port); got != "kubeon-ok" {
		t.Fatalf("tunnel to A answers %q", got)
	}

	// open B next to it
	app.openCluster(ctxB)
	b := app.cur
	if b == a || len(app.sessions) != 2 {
		t.Fatalf("B replaced A: %d sessions", len(app.sessions))
	}
	h.connected(b)
	if a.cluster == nil || !tm.running() || a.view.watch != nil || !a.view.paused {
		t.Fatal("A must stay connected, its shell alive, its table paused")
	}
	if b.page != overviewGVR || b.ns != "" {
		t.Errorf("B opened on %q/%q: --namespace/--resource belong to the first cluster", b.page, b.ns)
	}
	b.ns = "demo"
	b.openResource("apps/v1/deployments")
	h.waitFor("deployments of B", func() bool { return b.view.snap != nil && len(b.view.snap.Rows) == 1 })
	n := lv.count()
	h.waitFor("logs of A keep flowing", func() bool { return lv.count() > n })
	h.shot("90-multicluster-dark")
	app.toggleTheme()
	h.settle(100 * time.Millisecond)
	h.shot("91-multicluster-light")
	app.toggleTheme()

	// B can't take A's local port, and says who has it
	if _, err := b.cluster.PortForward("v1/services", "demo/web", port, 8080); err == nil {
		t.Error("same local port opened twice")
	} else if msg := b.forwardError(port, err); !strings.Contains(msg, ctxA) {
		t.Errorf("port conflict message: %q", msg)
	}

	// back to A with the keyboard: everything as it was
	h.press("1", key.ModShortcut)
	if app.cur != a {
		t.Fatal("Ctrl+1 must show A")
	}
	if a.view.selID != selID || a.view.filter.Text() != "web" || a.view.snap == nil || len(a.view.snap.Rows) != 3 {
		t.Fatalf("A's table not restored: sel %q filter %q", a.view.selID, a.view.filter.Text())
	}
	seen := a.view.snap
	h.waitFor("A refreshes again", func() bool { return a.view.snap != seen })
	if a.view.selID != selID || a.view.snap.SortCol != "NAME" || a.view.snap.SortAsc {
		t.Errorf("after resume: sel %q sort %s asc=%v", a.view.selID, a.view.snap.SortCol, a.view.snap.SortAsc)
	}
	if !tm.running() || fetch(port) != "kubeon-ok" {
		t.Error("shell or tunnel of A died")
	}

	// click on B's icon (second in the bar)
	h.events(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(26, 40+6+48+24)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(26, 40+6+48+24)})
	if app.cur != b {
		t.Fatal("a click on the bar must show B")
	}

	// closing A (shell + tunnel) asks first, then leaves B alone
	app.confirmClose(a)
	cf, ok := app.overlay.(*Confirm)
	if !ok || !strings.Contains(cf.msg, "1 open shell(s) and 1 port-forward(s)") {
		t.Fatalf("expected a confirmation, got %#v", app.overlay)
	}
	h.shot("92-close-cluster")
	h.press("1", key.ModShortcut)
	if app.cur != b {
		t.Error("switching under a dialog must be blocked")
	}
	cf.accept()
	h.settle(300 * time.Millisecond)
	if len(app.sessions) != 1 || app.cur != b || b.cluster == nil || tm.running() && a.cluster != nil {
		t.Error("closing A went wrong")
	}
	if l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err != nil {
		t.Errorf("A's tunnel still holds its port: %v", err)
	} else {
		l.Close()
	}
	if got := prefs.Load().OpenContexts; !slices.Equal(got, []string{ctxB}) {
		t.Errorf("saved clusters %v", got)
	}
}

func snapRows(s *backend.Snapshot) []backend.Row {
	if s == nil {
		return nil
	}
	return s.Rows
}

// Actions started on A never reach B, whatever the user does meanwhile.
func TestUIActionsStayOnTheirCluster(t *testing.T) {
	isolatedPrefs(t)
	h := newHarness(t, Options{Namespace: "demo", Resource: "deploy"})
	a := h.a
	needB(t, h)
	app := a.App
	h.connected(a)
	b := app.addSession(ctxB)
	h.connected(b)
	if app.cur != a {
		t.Fatal("a background connect must not change the screen")
	}
	replicas := func(s *session) int32 {
		n, err := s.cluster.Replicas("apps/v1/deployments", "demo/web")
		if err != nil {
			t.Fatal(err)
		}
		return int32(n)
	}
	wasA, wasB := replicas(a), replicas(b)
	defer func() {
		_ = a.cluster.Scale("apps/v1/deployments", "demo/web", wasA)
		// don't leave the extra pod terminating (30s): the next tests pick pods
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			snap, err := a.cluster.SnapshotOnce(ctx, "v1/pods", "demo", "demo/web-")
			cancel()
			if err == nil && len(snap.Rows) == int(wasA) {
				return
			}
			for _, r := range snapRows(snap) {
				if y, err := a.cluster.YAML("v1/pods", r.ID); err == nil && strings.Contains(y, "deletionTimestamp:") {
					_ = a.cluster.Delete("v1/pods", r.ID, true)
				}
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Error("the extra web pod is still there")
	}()

	selectRow(t, h, "demo/web")
	a.view.scale()
	h.waitFor("scale prompt", func() bool { _, ok := app.overlay.(*Picker); return ok })
	p := app.overlay.(*Picker)
	app.overlay = nil
	app.switchTo(b)
	p.onPick("4") // confirmed for A just before the switch
	h.waitFor("A scaled", func() bool { return replicas(a) == 4 })
	h.settle(500 * time.Millisecond)
	if n := replicas(b); n != wasB {
		t.Fatalf("B was scaled to %d", n)
	}

	// a dialog that becomes ready after the switch doesn't open over B
	app.switchTo(a)
	selectRow(t, h, "demo/web")
	a.view.scale()
	app.switchTo(b)
	h.settle(1500 * time.Millisecond)
	if app.overlay != nil {
		t.Fatalf("A's dialog opened over B: %#v", app.overlay)
	}

	// a confirmation names its cluster and acts there, even when another one
	// is on screen by the time it is accepted
	const cm = "v1/configmaps"
	manifest := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: kubeon-isolation, namespace: demo}\n"
	for _, s := range []*session{a, b} {
		if err := s.cluster.Apply(cm, manifest); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = s.cluster.Delete(cm, "demo/kubeon-isolation", false) }()
	}
	app.switchTo(a)
	a.openResource(cm)
	a.view.confirmDeleteID("demo/kubeon-isolation")
	del, ok := app.overlay.(*Confirm)
	if !ok || del.app != a {
		t.Fatalf("delete dialog: %#v", app.overlay)
	}
	h.settle(100 * time.Millisecond)
	h.shot("96-confirm-names-cluster")
	app.overlay = nil
	app.switchTo(b)
	del.accept()
	h.waitFor("deleted on A", func() bool { _, err := a.cluster.YAML(cm, "demo/kubeon-isolation"); return err != nil })
	h.settle(500 * time.Millisecond)
	if _, err := b.cluster.YAML(cm, "demo/kubeon-isolation"); err != nil {
		t.Fatalf("deleted on B too: %v", err)
	}

	// a local port of A's tunnel is refused before B tries to take it
	port := freePort(t)
	if _, err := a.cluster.PortForward("v1/services", "demo/web", port, 8080); err != nil {
		t.Fatal(err)
	}
	if err := b.portTaken(port); err == nil || a.portTaken(port) != nil || b.portTaken(0) != nil {
		t.Errorf("port of A's tunnel: %v", err)
	}

	// policies belong to the cluster, not to the screen
	app.prefs.SetPolicy(ctxA, true, true)
	if !a.protected() || !a.readOnly() || b.protected() || b.readOnly() {
		t.Error("policy of A applied to B")
	}
	for _, s := range []*session{a, b} { // PROD on A, whichever is on screen
		app.switchTo(s)
		h.settle(100 * time.Millisecond)
		h.shot("97-prod-label-" + s.ctx)
	}
	app.toggleTheme()
	h.settle(100 * time.Millisecond)
	h.shot("97-prod-label-light")
	app.toggleTheme()
	app.prefs.SetPolicy(ctxA, false, false)

	// one list of notifications; a click goes to the event's cluster
	a.onHealth([]backend.HealthEvent{{Severity: backend.SevErr, Title: "Pod Test", Body: "web", GVR: "v1/pods", Path: "demo/web", At: time.Now()}})
	if a.unread == 0 || b.unread != 0 || app.totalUnread() != a.unread {
		t.Errorf("unread a=%d b=%d", a.unread, b.unread)
	}
	h.settle(100 * time.Millisecond)
	h.shot("93-unread-badge")
	b.openOverlay(newNotifPanel(b))
	h.frame()
	h.shot("94-notifications")
	np := app.overlay.(*NotifPanel)
	np.open(app.events[len(app.events)-1])
	if app.cur != a || a.page != "v1/pods" || a.ns != "demo" {
		t.Errorf("notification opened %s %s/%s", app.cur.ctx, a.page, a.ns)
	}
}

func TestUIRestoreClusters(t *testing.T) {
	isolatedPrefs(t)
	p := prefs.Load()
	p.SetOpenContexts([]string{ctxB, "kind-kubeon-gone", ctxA}, ctxA)
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t, Options{})
	needB(t, h)
	app := h.a.App
	if len(app.sessions) != 2 || app.sessions[0].ctx != ctxB || app.sessions[1].ctx != ctxA || app.cur.ctx != ctxA {
		t.Fatalf("restored %d sessions, showing %s", len(app.sessions), app.cur.ctx)
	}
	h.connected(app.sessions[0])
	h.connected(app.sessions[1])
	app.switchTo(app.sessions[0])
	h.settle(100 * time.Millisecond)
	if prefs.Load().ActiveContext != ctxB {
		t.Error("cluster on screen not saved")
	}

	// an unreachable cluster stays in the bar, with its error and a retry
	s := app.sessions[0]
	good := s.opts.Kubeconfig
	app.opts.Kubeconfig = good + ".missing"
	s.connect()
	h.waitFor("connection error", func() bool { return s.connErr != nil })
	h.frame()
	h.shot("95-connection-error")
	if app.session(ctxB) == nil || app.sessions[1].cluster == nil {
		t.Error("a failed cluster must stay listed and not disturb the others")
	}
	app.opts.Kubeconfig = good
	s.connect()
	h.connected(s)

	// --context opens just that one and leaves the saved set alone
	h2 := newHarness(t, Options{Context: ctxA})
	h2.connected(h2.a)
	if len(h2.a.sessions) != 1 || len(prefs.Load().OpenContexts) != 2 {
		t.Error("--context must not restore nor overwrite the saved clusters")
	}
}
