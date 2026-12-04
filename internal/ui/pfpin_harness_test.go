//go:build dev && integration

package ui

import (
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"

	"github.com/twoojoo/kubeon/internal/prefs"
)

// Pinning a tunnel opened on a pod asks what to pin it to; a tunnel saved on
// a pod that no longer exists is re-attached to its workload on restore.
func TestUIPinPodForwardTarget(t *testing.T) {
	isolatedPrefs(t)
	const ctx = "kind-kubeon-dev"
	h := newHarness(t, Options{Namespace: "demo", Resource: "po"})
	a := h.a
	h.waitFor("connected", func() bool { return a.cluster != nil })
	c := a.cluster
	t.Cleanup(func() {
		for _, f := range c.PortForwards() {
			c.StopPortForward(f.ID)
		}
	})
	pod, err := c.PodFor("apps/v1/deployments", "demo/web")
	if err != nil {
		t.Fatal(err)
	}
	pf, err := c.PortForward(podGVR, pod, 0, 8080)
	if err != nil {
		t.Fatal(err)
	}

	pinFirstRow := func() *Picker {
		t.Helper()
		panel := newPortForwardPanel(a)
		a.overlay = panel
		h.settle(80 * time.Millisecond)
		for _, r := range panel.rows {
			if r.active != nil && r.active.GVR == podGVR {
				r.pin.Click()
				break
			}
		}
		h.waitFor("pin target picker", func() bool { _, ok := a.overlay.(*Picker); return ok })
		return a.overlay.(*Picker)
	}

	// workload (recommended), service, only this pod
	pk := pinFirstRow()
	if len(pk.items) != 3 || !strings.HasPrefix(pk.items[0], "Deployment demo/web") ||
		!strings.HasPrefix(pk.items[1], "Service demo/web") || !strings.HasPrefix(pk.items[2], "Only this pod") {
		t.Fatalf("choices: %q", pk.items)
	}
	h.shot("66-pf-pin-target")
	h.press(key.NameReturn)
	dep := forwardRef(ctx, "apps/v1/deployments", "demo/web", pf.Local, 8080)
	h.waitFor("saved on the deployment, tunnel retargeted", func() bool {
		s, ok := prefs.Load().FindPortForward(dep)
		fs := c.PortForwards()
		return ok && s.AutoStart && !s.Exact && s.Local == pf.Local &&
			len(fs) == 1 && fs[0].GVR == "apps/v1/deployments" && fs[0].Pod == pod
	})
	if _, ok := a.overlay.(*PortForwardPanel); !ok {
		t.Fatalf("back to the panel, got %T", a.overlay)
	}
	h.settle(80 * time.Millisecond)
	if n := len(a.overlay.(*PortForwardPanel).rows); n != 1 {
		t.Fatalf("one row for the retargeted tunnel, got %d", n)
	}
	h.shot("67-pf-pinned-on-workload")

	// "only this pod" on a second tunnel
	pf2, err := c.PortForward(podGVR, pod, 0, 8080)
	if err != nil {
		t.Fatal(err)
	}
	pinFirstRow()
	h.press(key.NameDownArrow)
	h.press(key.NameDownArrow)
	h.press(key.NameReturn)
	exact := forwardRef(ctx, podGVR, pod, pf2.Local, 8080)
	h.waitFor("saved on the pod only", func() bool {
		s, ok := prefs.Load().FindPortForward(exact)
		return ok && s.AutoStart && s.Exact
	})
	a.overlay = nil

	// a tunnel pinned on a pod that is gone (saved by an older version)
	isolatedPrefs(t)
	p := prefs.Load()
	gone := "demo/web-0123456789-gone0"
	p.SavePortForward(prefs.PortForward{Context: ctx, GVR: podGVR, Path: gone, Remote: 8080, AutoStart: true, Name: "Old web"})
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	h2 := newHarness(t, Options{Namespace: "demo", Resource: "deploy"})
	h2.waitFor("connected", func() bool { return h2.a.cluster != nil })
	c2 := h2.a.cluster
	t.Cleanup(func() {
		for _, f := range c2.PortForwards() {
			c2.StopPortForward(f.ID)
		}
	})
	h2.waitFor("legacy tunnel restored on the deployment", func() bool {
		fs := c2.PortForwards()
		return len(fs) == 1 && fs[0].GVR == "apps/v1/deployments" && fs[0].Target == "demo/web"
	})
	h2.waitFor("re-attach message", func() bool { return strings.Contains(h2.a.status, "re-attached") })
	ss := prefs.Load().SavedForwards(ctx)
	if len(ss) != 1 || ss[0].GVR != "apps/v1/deployments" || ss[0].Path != "demo/web" || ss[0].Name != "Old web" || !ss[0].AutoStart {
		t.Fatalf("saved after re-attach: %+v", ss)
	}
	h2.a.overlay = newPortForwardPanel(h2.a)
	h2.settle(80 * time.Millisecond)
	h2.shot("68-pf-reattached")
}
