//go:build dev && integration

package ui

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/twoojoo/kubeon/internal/backend"
	"github.com/twoojoo/kubeon/internal/safety"
)

// harness renders the real App offscreen against the disposable kind
// cluster and lets tests inject input and capture PNG screenshots.
type harness struct {
	t    *testing.T
	a    *session // the cluster on screen at start (App through it)
	win  *headless.Window
	r    input.Router
	ops  op.Ops
	size image.Point
	dir  string
	// pixels per dp, 0 = 1 (setWindow)
	scale float32
}

func newHarness(t *testing.T, opts Options) *harness {
	t.Helper()
	kc, err := safety.ResolveKubeconfig(filepath.Join("..", "..", ".dev", "kubeconfig"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(kc); err != nil {
		t.Skip("dev cluster not running: scripts/dev-cluster.sh up")
	}
	names, _, err := backend.Contexts(kc)
	if err != nil || len(safety.FilterContexts(names)) != len(names) {
		t.Fatalf("refusing kubeconfig %s (contexts %v)", kc, names)
	}
	safety.IsolateCaches(kc)
	opts.Kubeconfig = kc

	size := image.Pt(1440, 900)
	win, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skipf("headless gpu unavailable: %v", err)
	}
	h := harness{t: t, win: win, size: size, dir: filepath.Join("..", "..", ".dev", "shots")}
	_ = os.MkdirAll(h.dir, 0o755)
	if os.Getenv("KUBEON_CONFIG_DIR") == "" { // never the user's settings
		t.Setenv("KUBEON_CONFIG_DIR", t.TempDir())
	}
	h.a = newApp(opts, nil).cur
	h.a.start()
	t.Cleanup(func() {
		h.a.shutdown()
		h.win.Release()
	})
	return &h
}

// setWindow resizes the window to w×ht dp rendered at k pixels per dp (sharp
// screenshots for the website).
func (h *harness) setWindow(w, ht, k int) {
	h.t.Helper()
	size := image.Pt(w, ht).Mul(k)
	h.win.Release() // before the new window: it closes the shared EGL display
	win, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		h.t.Fatalf("headless window at %dx: %v", k, err)
	}
	h.win, h.size, h.scale = win, size, float32(k)
}

func (h *harness) pxPerDp() float32 {
	if h.scale == 0 {
		return 1
	}
	return h.scale
}

func (h *harness) frame() {
	h.a.drain()
	h.ops.Reset()
	gtx := layout.Context{
		Ops:         &h.ops,
		Now:         time.Now(),
		Metric:      unit.Metric{PxPerDp: h.pxPerDp(), PxPerSp: h.pxPerDp()},
		Constraints: layout.Exact(h.size),
		Source:      h.r.Source(),
	}
	h.a.layout(gtx)
	h.r.Frame(&h.ops)
	if err := h.win.Frame(&h.ops); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) waitFor(what string, cond func() bool) {
	h.t.Helper()
	deadline := time.Now().Add(40 * time.Second)
	for time.Now().Before(deadline) {
		h.frame()
		if cond() {
			h.frame()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	h.shot("timeout-" + strings.ReplaceAll(what, " ", "_"))
	h.t.Fatalf("timeout waiting for %s", what)
}

func (h *harness) settle(d time.Duration) {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		h.frame()
		time.Sleep(30 * time.Millisecond)
	}
}

func (h *harness) events(ee ...event.Event) {
	h.frame()
	h.r.Queue(ee...)
	h.frame()
	h.frame()
}

func (h *harness) press(name key.Name, mods ...key.Modifiers) {
	var m key.Modifiers
	for _, x := range mods {
		m |= x
	}
	h.events(key.Event{Name: name, Modifiers: m, State: key.Press}, key.Event{Name: name, Modifiers: m, State: key.Release})
}

func (h *harness) typeText(s string) {
	h.frame()
	// as the window does: typed text replaces the selection
	h.events(key.EditEvent{Range: h.r.EditorState().Selection.Range, Text: s})
}

func (h *harness) shot(name string) {
	img := image.NewRGBA(image.Rectangle{Max: h.size})
	if err := h.win.Screenshot(img); err != nil {
		h.t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(h.dir, name+".png"))
	if err != nil {
		h.t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		h.t.Fatal(err)
	}
}

func TestUIFlow(t *testing.T) {
	h := newHarness(t, Options{Namespace: "demo", Resource: "po"})
	a := h.a
	h.waitFor("pods", func() bool { return a.view.snap != nil && len(a.view.snap.Rows) >= 4 })
	h.shot("01-pods")

	// select a running web pod
	for i, r := range a.view.snap.Rows {
		if strings.HasPrefix(r.ID, "demo/web-") {
			a.view.setSel(i)
			break
		}
	}
	h.press("D")
	h.waitFor("describe", func() bool { return a.drawer.open && !a.drawer.loading })
	h.shot("02-describe")
	h.press("Y")
	h.settle(200 * time.Millisecond)
	h.shot("03-yaml")
	h.press(key.NameEscape)
	if a.drawer.open {
		t.Fatal("esc should close drawer")
	}

	h.press("L")
	h.waitFor("logs", func() bool {
		lv, ok := a.dock.tabs[len(a.dock.tabs)-1].(*LogView)
		return ok && lv.count() > 3
	})
	h.shot("04-logs")

	h.press("S")
	h.waitFor("shell picker", func() bool { _, ok := a.overlay.(*Picker); return ok })
	h.shot("05-container-picker")
	h.press(key.NameReturn)
	h.waitFor("shell", func() bool {
		tm, ok := a.dock.tabs[len(a.dock.tabs)-1].(*Terminal)
		return ok && tm.sess != nil
	})
	h.settle(time.Second)
	h.typeText("echo hello-from-kubeon && uname -a")
	h.press(key.NameReturn)
	h.settle(1500 * time.Millisecond)
	h.shot("06-shell")
	tm := a.dock.tabs[len(a.dock.tabs)-1].(*Terminal)
	screen := tm.vt.String()
	if !strings.Contains(screen, "hello-from-kubeon") {
		t.Fatalf("shell output missing:\n%s", screen)
	}

	// command palette → deployments
	h.r.Source().Execute(key.FocusCmd{})
	h.frame()
	h.press(":", key.ModShift)
	h.waitFor("palette", func() bool { _, ok := a.overlay.(*Picker); return ok })
	h.typeText("deploy")
	h.settle(100 * time.Millisecond)
	h.shot("07-palette")
	h.press(key.NameReturn)
	h.waitFor("deployments", func() bool {
		return a.view.gvr == "apps/v1/deployments" && a.view.snap != nil && len(a.view.snap.Rows) >= 2
	})
	h.shot("08-deployments")

	// filter
	h.press("/")
	h.typeText("crash")
	h.waitFor("filtered", func() bool { return a.view.snap != nil && len(a.view.snap.Rows) == 1 })
	h.shot("09-filter")
}

func TestUIOverviewAndStress(t *testing.T) {
	h := newHarness(t, Options{})
	a := h.a
	h.waitFor("overview", func() bool { return a.ovw.data != nil })
	h.shot("10-overview")

	// large table: all configmaps (2000+ with STRESS=1 fixtures)
	a.openResource("v1/configmaps")
	h.waitFor("configmaps", func() bool { return a.view.snap != nil && !a.view.snap.Loading && len(a.view.snap.Rows) > 0 })
	n := len(a.view.snap.Rows)
	start := time.Now()
	frames := 0
	for time.Since(start) < 2*time.Second {
		a.view.move(7)
		h.frame()
		frames++
	}
	el := time.Since(start)
	t.Logf("%d rows: %d frames in %v (%.1f ms/frame incl. GPU readback-free render)", n, frames, el, float64(el.Milliseconds())/float64(frames))
	h.shot("11-configmaps")
}

func f32pt(x, y float32) f32.Point { return f32.Pt(x, y) }

// gtxForTest returns a context usable for direct widget calls.
func (h *harness) gtxForTest() layout.Context {
	h.ops.Reset()
	return layout.Context{Ops: &h.ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: h.pxPerDp(), PxPerSp: h.pxPerDp()}, Constraints: layout.Exact(h.size), Source: h.r.Source()}
}
