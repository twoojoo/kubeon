package ui

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func TestSearchBoxSpan(t *testing.T) {
	for _, c := range []struct {
		name         string
		win, lo, hi  int
		wantX, wantW int
	}{
		{"centered", 1440, 280, 1100, 510, 420},
		{"moved left of the buttons", 1100, 280, 750, 330, 420},
		{"moved right of a wide sidebar", 1440, 600, 1100, 600, 420},
		{"narrowed", 950, 280, 600, 280, 320},
		{"icon", 860, 440, 520, 440, 36},
		{"no room", 860, 440, 470, 440, 0},
		{"overlapping sides", 860, 440, 400, 440, 0},
	} {
		x, w := searchBoxSpan(c.win, c.lo, c.hi, 420, 90, 36)
		if x != c.wantX || w != c.wantW {
			t.Errorf("%s: got %d+%d, want %d+%d", c.name, x, w, c.wantX, c.wantW)
		}
		if w > 0 && (x < c.lo || x+w > c.hi) {
			t.Errorf("%s: %d+%d is outside %d-%d", c.name, x, w, c.lo, c.hi)
		}
	}
}

func TestGithubButtonOpensRepository(t *testing.T) {
	t.Setenv("KUBEON_CONFIG_DIR", t.TempDir())
	var opened []string
	openURL = func(u string) error { opened = append(opened, u); return nil }
	t.Cleanup(func() { openURL = openBrowser })

	a := newApp(Options{}, nil)
	var r input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1440, 40)), Source: r.Source()}
		a.updatePanels(gtx)
		a.title.Layout(gtx)
		r.Frame(&ops)
	}
	frame()
	brandW := float32(a.panels.sidePx) + float32(clusterBarWidth)
	at := f32.Pt(brandW-18, 20)
	r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: at},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: at})
	frame()
	if len(opened) != 1 || opened[0] != repoURL {
		t.Errorf("opened %v, want %s", opened, repoURL)
	}
}
