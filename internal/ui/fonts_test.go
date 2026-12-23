package ui

import (
	"image"
	"testing"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/text"
)

// System fonts only fill the gaps: text that the Go fonts cover looks the same
// whatever is installed.
func TestSystemFontsAreOnlyAFallback(t *testing.T) {
	a := unitApp(t)
	w := widgetTester{size: image.Pt(4000, 100)}
	only := newTheme()
	only.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()), text.NoSystemFonts())
	const s = "Pods web-74888794c9 è à € → ● 0/1 ─┬─ The quick brown fox"
	for _, f := range []font.Font{fontSans, fontMono, fontBold} {
		got := lbl(w.gtx(), a.th, f, 13, pal.Text, s)
		want := lbl(w.gtx(), only, f, 13, pal.Text, s)
		if got != want {
			t.Errorf("%s: %+v, want %+v", f.Typeface, got, want)
		}
	}
}
