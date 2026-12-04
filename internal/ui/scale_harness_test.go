//go:build dev && integration

package ui

import (
	"strings"
	"testing"
)

// Scale must open the replicas picker for built-in workloads: k9s' Deployment
// DAO scales but does not implement dao.ReplicasGetter.
func TestUIScaleOpensPicker(t *testing.T) {
	isolatedPrefs(t)
	h := newHarness(t, Options{Namespace: "demo", Resource: "deploy"})
	a := h.a
	selectRow(t, h, "demo/web")
	a.view.scale()
	h.waitFor("scale picker", func() bool { _, ok := a.overlay.(*Picker); return ok })
	p := a.overlay.(*Picker)
	if p.editor.Text() != "3" || !strings.Contains(p.title, "current 3") {
		t.Fatalf("picker without current replicas: %q %q", p.title, p.editor.Text())
	}
	h.shot("60-scale-picker")
}
