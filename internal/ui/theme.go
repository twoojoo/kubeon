package ui

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/twoojoo/kubeon/internal/backend"
)

type (
	C = layout.Context
	D = layout.Dimensions
)

// Palette holds the theme colors. pal is swapped at runtime by setTheme.
type Palette struct {
	Bg, Sidebar, Panel, Header, Border, Hover, Selected    color.NRGBA
	Text, TextDim, TextBright, Accent, Ok, Warn, Err, Info color.NRGBA
	Primary, OnPrimary                                     color.NRGBA // filled buttons and badges, and their text
	OnAccent                                               color.NRGBA // text on accent/state-colored surfaces
	CodeBg, TermBg                                         color.NRGBA
	Backdrop                                               color.NRGBA // modal dimming
	Light                                                  bool
}

// The accent is the Kubernetes blue (#326ce5), lightened for icons and lines on
// dark surfaces. Full color belongs to the resource states: bars and selections
// are neutral, and the state colors share one lightness so none shouts.
var darkPal = Palette{
	Bg:         rgb(0x161a1f),
	Sidebar:    rgb(0x0f1217),
	Panel:      rgb(0x202329),
	Header:     rgb(0x161a1f),
	Border:     rgb(0x2d3037),
	Hover:      rgb(0x272a30),
	Selected:   rgb(0x2f343e),
	Text:       rgb(0xc3c7cf),
	TextDim:    rgb(0x8f96a1),
	TextBright: rgb(0xeff4fc),
	Accent:     rgb(0x7aa7f9),
	Primary:    rgb(0x326ce5),
	Ok:         rgb(0x71d29d),
	Warn:       rgb(0xedbb64),
	Err:        rgb(0xf38183),
	Info:       rgb(0x8bc2e9),
	OnAccent:   rgb(0x0f1217),
	OnPrimary:  rgb(0xffffff),
	CodeBg:     rgb(0x0e1116),
	TermBg:     rgb(0x0a0d13),
	Backdrop:   color.NRGBA{A: 0x90},
}

var lightPal = Palette{
	Bg:         rgb(0xfbfcfe),
	Sidebar:    rgb(0xf0f2f6),
	Panel:      rgb(0xffffff),
	Header:     rgb(0xfbfcfe),
	Border:     rgb(0xdcdee2),
	Hover:      rgb(0xe9ebef),
	Selected:   rgb(0xdfe3e9),
	Text:       rgb(0x36383b),
	TextDim:    rgb(0x63666b),
	TextBright: rgb(0x151619),
	Accent:     rgb(0x326ce5),
	Primary:    rgb(0x326ce5),
	Ok:         rgb(0x227c45),
	Warn:       rgb(0xa46311),
	Err:        rgb(0xbe2e34),
	Info:       rgb(0x266ea4),
	OnAccent:   rgb(0xffffff),
	OnPrimary:  rgb(0xffffff),
	CodeBg:     rgb(0xf1f3f8),
	TermBg:     rgb(0xf9fafc),
	Backdrop:   color.NRGBA{R: 0x20, G: 0x26, B: 0x2e, A: 0x55},
	Light:      true,
}

var pal = darkPal

// setTheme switches the palette ("dark" | "light").
func setTheme(th *material.Theme, name string) {
	pal = darkPal
	fontSans = font.Font{Typeface: "Go" + fallbackFonts}
	if name == "light" {
		pal = lightPal
		// Gio blends text in linear space without stem darkening: dark
		// glyphs on a light background come out thin and grey. Go Medium
		// (its own family in the Go fonts) compensates; light text on dark
		// backgrounds doesn't need it.
		fontSans = font.Font{Typeface: "Go Medium" + fallbackFonts, Weight: font.Medium}
	}
	if th != nil {
		th.Palette = material.Palette{Bg: pal.Bg, Fg: pal.Text, ContrastBg: pal.Primary, ContrastFg: pal.OnPrimary}
	}
}

// onColor picks readable text for a filled surface.
func onColor(bg, fallback color.NRGBA) color.NRGBA {
	switch bg {
	case pal.Primary:
		return pal.OnPrimary
	case pal.Accent, pal.Err, pal.Warn, pal.Ok, pal.Info:
		return pal.OnAccent
	}
	return fallback
}

func rgb(c uint32) color.NRGBA {
	return color.NRGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 0xff}
}

func stateColor(s backend.RowState) color.NRGBA {
	switch s {
	case backend.StateAdd:
		return pal.Info
	case backend.StateMod:
		return pal.Text
	case backend.StatePending:
		return pal.Warn
	case backend.StateErr:
		return pal.Err
	case backend.StateKill:
		return pal.TextDim
	case backend.StateCompleted:
		return pal.TextDim
	case backend.StateHighlight:
		return pal.Accent
	default:
		return pal.Text
	}
}

// fallbackFonts are system fonts for the characters that the built-in Go fonts
// lack, by platform; those not installed are skipped. Letters of other scripts
// are found without a name, symbols and emoji are not.
const fallbackFonts = ", DejaVu Sans Mono, Symbols Nerd Font Mono, Symbols Nerd Font, PowerlineSymbols" +
	", Menlo, Apple Symbols, Apple Color Emoji" +
	", Cascadia Mono, Segoe UI Symbol, Segoe UI Emoji" +
	", Noto Color Emoji, Noto Sans Symbols, Noto Sans Symbols2, Symbola"

var (
	fontSans = font.Font{Typeface: "Go" + fallbackFonts} // "Go Medium" in the light theme (setTheme)
	fontMono = font.Font{Typeface: "Go Mono" + fallbackFonts}
	fontBold = font.Font{Typeface: "Go" + fallbackFonts, Weight: font.SemiBold} // the Go fonts' bold face
)

func newTheme() *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	th.Palette = material.Palette{
		Bg:         pal.Bg,
		Fg:         pal.Text,
		ContrastBg: pal.Primary,
		ContrastFg: pal.OnPrimary,
	}
	th.TextSize = 13
	th.Face = "Go" + fallbackFonts
	return th
}

func fill(gtx C, c color.NRGBA) D {
	sz := gtx.Constraints.Min
	paint.FillShape(gtx.Ops, c, clip.Rect{Max: sz}.Op())
	return D{Size: sz}
}

func fillRect(gtx C, c color.NRGBA, r image.Rectangle) {
	paint.FillShape(gtx.Ops, c, clip.Rect(r).Op())
}

// bg paints c behind w, sized to w.
func bg(gtx C, c color.NRGBA, w layout.Widget) D {
	m := op.Record(gtx.Ops)
	d := w(gtx)
	call := m.Stop()
	fillRect(gtx, c, image.Rectangle{Max: d.Size})
	call.Add(gtx.Ops)
	return d
}

func hline(gtx C, c color.NRGBA) D {
	h := gtx.Dp(1)
	fillRect(gtx, c, image.Rect(0, 0, gtx.Constraints.Max.X, h))
	return D{Size: image.Pt(gtx.Constraints.Max.X, h)}
}

func vline(gtx C, c color.NRGBA) D {
	w := gtx.Dp(1)
	fillRect(gtx, c, image.Rect(0, 0, w, gtx.Constraints.Max.Y))
	return D{Size: image.Pt(w, gtx.Constraints.Max.Y)}
}

var textOps = map[color.NRGBA]op.CallOp{}

// colorMat returns a cached paint material for text.
func colorMat(gtx C, c color.NRGBA) op.CallOp {
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: c}.Add(gtx.Ops)
	return m.Stop()
}

// lbl draws a single-line truncated label.
func lbl(gtx C, th *material.Theme, f font.Font, size unit.Sp, c color.NRGBA, s string) D {
	gtx.Constraints.Min.Y = 0 // let W/E directions center the line vertically
	l := widget.Label{MaxLines: 1, Truncator: "…", LineHeightScale: 1.05}
	return l.Layout(gtx, th.Shaper, f, size, s, colorMat(gtx, c))
}

func lblAlign(gtx C, th *material.Theme, f font.Font, size unit.Sp, c color.NRGBA, s string, a text.Alignment) D {
	gtx.Constraints.Min.Y = 0
	l := widget.Label{MaxLines: 1, Truncator: "…", Alignment: a, LineHeightScale: 1.05}
	return l.Layout(gtx, th.Shaper, f, size, s, colorMat(gtx, c))
}

func inset(v unit.Dp) layout.Inset { return layout.UniformInset(v) }

func insetHV(h, v unit.Dp) layout.Inset {
	return layout.Inset{Left: h, Right: h, Top: v, Bottom: v}
}

// button draws a flat button.
func button(gtx C, th *material.Theme, cl *widget.Clickable, txt string, c color.NRGBA) D {
	return cl.Layout(gtx, func(gtx C) D {
		bgc := c
		if cl.Hovered() {
			bgc = lighten(c, 0.12)
		}
		return rbg(gtx, bgc, 6, func(gtx C) D {
			return insetHV(12, 6).Layout(gtx, func(gtx C) D {
				return lbl(gtx, th, fontSans, 13, onColor(c, pal.TextBright), txt)
			})
		})
	})
}

// flatButton is a text-only button.
func flatButton(gtx C, th *material.Theme, cl *widget.Clickable, txt string, active bool) D {
	return cl.Layout(gtx, func(gtx C) D {
		c := pal.TextDim
		if active || cl.Hovered() {
			c = pal.TextBright
		}
		return insetHV(8, 4).Layout(gtx, func(gtx C) D {
			return lbl(gtx, th, fontSans, 13, c, txt)
		})
	})
}

func lighten(c color.NRGBA, f float32) color.NRGBA {
	l := func(v uint8) uint8 { return uint8(float32(v) + (255-float32(v))*f) }
	return color.NRGBA{R: l(c.R), G: l(c.G), B: l(c.B), A: c.A}
}

func withAlpha(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

func rect(x0, y0, x1, y1 int) image.Rectangle { return image.Rect(x0, y0, x1, y1) }

type colorNRGBA = color.NRGBA

type fontT = font.Font

func unitDp(v int) unit.Dp { return unit.Dp(v) }
