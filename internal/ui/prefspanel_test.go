package ui

import (
	"image"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/pointer"

	"github.com/twoojoo/kubeon/internal/backend"
)

func TestPrefsSections(t *testing.T) {
	a := unitApp(t)
	// without a cluster its sections are missing: the first one is shown
	p := newPrefsPanel(a, prefsUsage)
	wt := widgetTester{size: image.Pt(1000, 600), w: p.Layout}
	wt.frame()
	if p.d.sel != prefsAppearance {
		t.Errorf("section %d without a cluster", p.d.sel)
	}

	a.cluster = &backend.Cluster{Context: "prod"}
	defer func() { a.cluster = nil }()
	p = newPrefsPanel(a, prefsUsage)
	wt = widgetTester{size: image.Pt(1000, 600), w: p.Layout}
	size := wt.frame().Size
	if p.d.sel != prefsUsage {
		t.Errorf("opened section %d, want %d", p.d.sel, prefsUsage)
	}
	click := func(x, y float32) {
		at := f32.Pt(x, y)
		wt.send(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
	}
	click(90, 207)
	if p.d.sel != prefsSafety {
		t.Fatalf("section %d after a click on Safety", p.d.sel)
	}
	if got := wt.frame().Size; got != size {
		t.Errorf("the dialog went from %v to %v", size, got)
	}
	was := a.prefs.Protected("prod")
	click(667, 83)
	if a.prefs.Protected("prod") == was {
		t.Error("the switch didn't change the protection")
	}
}
