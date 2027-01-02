//go:build dev && integration

package ui

import (
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
)

// requirePrometheus skips without the optional Prometheus of the dev cluster.
func requirePrometheus(t *testing.T, h *harness) {
	t.Helper()
	h.connected(h.a)
	nn, err := h.a.cluster.Namespaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nn {
		if n == "monitoring" {
			return
		}
	}
	t.Skip("no Prometheus in the dev cluster: make dev-prometheus")
}

func TestUIMetrics(t *testing.T) {
	isolatedPrefs(t)
	h := newHarness(t, Options{Namespace: "demo", Resource: "deploy"})
	requirePrometheus(t, h)
	a := h.a
	selectRow(t, h, "demo/web")
	a.view.details(tabMetrics)
	m := a.drawer.metrics
	h.waitFor("samples", func() bool { return m.hist != nil && !m.hist.Empty() })
	if m.hist.Source != "monitoring/prometheus:9090" {
		t.Errorf("read from %s", m.hist.Source)
	}
	h.settle(150 * time.Millisecond)
	h.shot("70-metrics-deployment")

	// the crosshair follows the pointer
	h.events(pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Position: f32.Pt(1390, 260)})
	h.settle(100 * time.Millisecond)
	if m.hoverTag < 0 || m.hoverAt.Before(m.hist.Start) || m.hoverAt.After(m.hist.End) {
		t.Errorf("crosshair: chart %d at %v", m.hoverTag, m.hoverAt)
	}
	h.shot("71-metrics-hover")

	// another range
	m.spanBtns[1].Click()
	h.waitFor("6h", func() bool { return m.hist.End.Sub(m.hist.Start) == 6*time.Hour })

	// a wrong address is reported; objects without usage have no tab
	a.cluster.SetPrometheus("monitoring/nothing:9090")
	m.reset()
	h.waitFor("error", func() bool { return m.err != nil })
	h.settle(100 * time.Millisecond)
	h.shot("72-metrics-error")
	if !strings.Contains(m.err.Error(), "monitoring/nothing:9090") {
		t.Errorf("error: %v", m.err)
	}
	a.cluster.SetPrometheus("")
	a.drawer.show("v1/configmaps", "demo/settings", tabMetrics, false)
	if a.drawer.tab == tabMetrics {
		t.Error("metrics tab on a config map")
	}
	a.drawer.close()

	a.toggleTheme()
	a.openResource(overviewGVR)
	h.waitFor("cluster samples", func() bool { return a.ovw.data != nil && a.ovw.usage.hist != nil && !a.ovw.usage.hist.Empty() })
	h.settle(150 * time.Millisecond)
	h.shot("73-metrics-overview-light")
	a.toggleTheme()
	h.settle(100 * time.Millisecond)
	h.shot("74-metrics-overview")
}

// The address set in the preferences is validated and used at once.
func TestUIPrometheusPreference(t *testing.T) {
	isolatedPrefs(t)
	h := newHarness(t, Options{Namespace: "demo", Resource: "deploy"})
	h.connected(h.a)
	a := h.a
	p := newPrefsPanel(a, prefsUsage)
	a.overlay = p
	h.frame()
	ctx := a.cluster.Context
	p.prom.SetText("nonsense")
	h.settle(80 * time.Millisecond)
	if p.promErr == nil || a.prefs.Prometheus(ctx) != "" {
		t.Errorf("err %v, saved %q", p.promErr, a.prefs.Prometheus(ctx))
	}
	h.shot("75-prefs-prometheus")
	p.prom.SetText("monitoring/prometheus:9090")
	h.settle(80 * time.Millisecond)
	if p.promErr != nil || a.prefs.Prometheus(ctx) != "monitoring/prometheus:9090" {
		t.Errorf("err %v, saved %q", p.promErr, a.prefs.Prometheus(ctx))
	}
}

func TestUITabMenu(t *testing.T) {
	isolatedPrefs(t)
	h := newHarness(t, Options{Namespace: "demo", Resource: "po"})
	h.connected(h.a)
	a := h.a
	for _, r := range []string{"apps/v1/deployments", "v1/configmaps", "v1/services"} {
		a.newTab()
		a.openResource(r)
		h.frame()
	}
	pages := func() string {
		a.ensureTabs()
		a.tabs[a.tabIdx] = a.snapshotTab()
		var out []string
		for _, t := range a.tabs {
			out = append(out, t.st.gvr)
		}
		return strings.Join(out, " ")
	}
	pick := func(tab int, label string) {
		t.Helper()
		for _, it := range a.tabMenu(a.tabs[tab]).items {
			if it.label == label {
				it.action()
				h.frame()
				return
			}
		}
		t.Fatalf("no %q", label)
	}
	// right click on the second tab
	h.events(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(560, 56)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(560, 56)})
	if m, ok := a.overlay.(*ContextMenu); !ok || len(m.items) != 5 {
		t.Errorf("right click shows %T", a.overlay)
	}
	h.shot("76-tab-menu")
	a.overlay = nil
	pick(2, "Close to the right")
	if got := pages(); got != "v1/pods apps/v1/deployments v1/configmaps" || a.tabIdx != 2 {
		t.Errorf("tabs %q, on %d", got, a.tabIdx)
	}
	pick(1, "Duplicate")
	if got := pages(); got != "v1/pods apps/v1/deployments v1/configmaps apps/v1/deployments" {
		t.Errorf("tabs %q", got)
	}
	pick(1, "Close others")
	if a.view.gvr != "apps/v1/deployments" || len(a.tabs) > 1 {
		t.Errorf("left on %s with %d tabs", a.view.gvr, len(a.tabs))
	}
}
