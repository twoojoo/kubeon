//go:build dev && integration

package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
)

// demoRecorder writes the frames of the README animation and an ffmpeg concat
// list with how long each one stays on screen.
type demoRecorder struct {
	h    *harness
	n    int
	list strings.Builder
}

func (d *demoRecorder) hold(t time.Duration) {
	name := fmt.Sprintf("demo-%04d", d.n)
	d.n++
	d.h.frame()
	d.h.shot(name)
	fmt.Fprintf(&d.list, "file '%s.png'\nduration %.3f\n", name, t.Seconds())
}

// TestUISiteDemo records the animation of the README (docs/img/demo.gif): a
// crashing pod found, explained by its previous logs and fixed by an edit
// reviewed as a diff. It changes the checkout deployment of
// testdata/showcase.yaml: scripts/site-shots.sh puts it back. It runs only with
// KUBEON_SITE_SHOTS=<dir>.
func TestUISiteDemo(t *testing.T) {
	out := os.Getenv("KUBEON_SITE_SHOTS")
	if out == "" {
		t.Skip("KUBEON_SITE_SHOTS not set (make site-shots)")
	}
	out, _ = filepath.Abs(out)
	old, _ := filepath.Glob(filepath.Join(out, "demo-*.png"))
	for _, f := range old {
		os.Remove(f)
	}
	isolatedPrefs(t)
	h := newHarness(t, Options{Namespace: "shop", Resource: "po"})
	h.dir = out
	h.setWindow(1240, 760, 1)
	a := h.a
	h.connected(a)
	h.settle(9 * time.Second)
	selectRow(t, h, "shop/web-")
	d := &demoRecorder{h: h}
	d.hold(900 * time.Millisecond)

	// down to the crashing pod, with the keyboard
	for range 20 {
		r, ok := a.view.selected()
		if ok && strings.HasPrefix(r.ID, "shop/checkout-") {
			break
		}
		h.press("K")
		d.hold(160 * time.Millisecond)
	}
	if r, _ := a.view.selected(); !strings.HasPrefix(r.ID, "shop/checkout-") {
		t.Fatalf("on %s", r.ID)
	}
	d.hold(900 * time.Millisecond)

	// its previous logs say why
	h.press("P")
	h.waitFor("previous logs", func() bool {
		if len(a.dock.tabs) == 0 {
			return false
		}
		lv, _ := a.dock.tabs[len(a.dock.tabs)-1].(*LogView)
		return lv != nil && lv.count() >= 4
	})
	h.settle(300 * time.Millisecond)
	d.hold(2600 * time.Millisecond)
	a.dock.closeAll()

	// fix the deployment
	a.openResource("apps/v1/deployments")
	selectRow(t, h, "shop/checkout")
	d.hold(700 * time.Millisecond)
	a.view.details(tabYAML)
	h.waitFor("yaml", func() bool { return a.drawer.open && !a.drawer.loading && len(a.drawer.yamlV.lines) > 5 })
	a.view.edit()
	h.frame()
	ed := &a.drawer.yaml
	h.gtxForTest().Execute(key.FocusCmd{Tag: ed})
	h.frame()
	at := strings.Index(ed.Text(), "value: postgre.shop.svc")
	if at < 0 {
		t.Fatal("checkout is already fixed: apply testdata/showcase.yaml again")
	}
	at = len([]rune(ed.Text()[:at])) + len("value: postgre")
	ed.SetCaret(at, at)
	h.settle(150 * time.Millisecond)
	d.hold(1100 * time.Millisecond)
	ed.Insert("s")
	h.settle(100 * time.Millisecond)
	d.hold(1000 * time.Millisecond)
	r := reviewEdit(t, h)
	h.settle(200 * time.Millisecond)
	d.hold(2400 * time.Millisecond)

	// apply, and watch the pods
	r.applyBtn.Click()
	h.waitFor("applied", func() bool { return a.overlay == nil && !a.drawer.editing })
	a.drawer.close()
	a.openResource("v1/pods")
	h.waitFor("pods", func() bool { return a.view.snap != nil && len(a.view.snap.Rows) > 5 })
	selectRow(t, h, "shop/checkout-")
	end := time.Now().Add(20 * time.Second)
	for time.Now().Before(end) {
		d.hold(120 * time.Millisecond)
		n, ok := 0, true
		for _, row := range a.view.snap.Rows {
			if strings.HasPrefix(row.ID, "shop/checkout-") {
				n++
				ok = ok && strings.Contains(strings.Join(row.Cells, " "), "Running")
			}
		}
		if n == 1 && ok {
			break
		}
		h.settle(250 * time.Millisecond)
	}
	selectRow(t, h, "shop/checkout-")
	h.settle(200 * time.Millisecond)
	d.hold(2400 * time.Millisecond)

	// the concat demuxer needs the last file twice to honor its duration
	fmt.Fprintf(&d.list, "file 'demo-%04d.png'\n", d.n-1)
	if err := os.WriteFile(filepath.Join(out, "demo.txt"), []byte(d.list.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
