package ui

import (
	"image"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gioui.org/f32"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
	"gioui.org/widget"
	"github.com/hinshun/vt10x"

	"github.com/twoojoo/kubeon/internal/backend"
)

const (
	termText = unit.Sp(13)
	termPadX = unit.Dp(8)
	termPadY = unit.Dp(6)
)

// Terminal is a pod shell: k8s exec stream rendered by a vt10x emulator.
type Terminal struct {
	app             *session
	path, container string

	vt   vt10x.Terminal
	sb   *scrollback
	sess *backend.ExecSession
	in   *lazyWriter

	mx     sync.Mutex
	exited string

	tag        int
	cols, rows int
	cellW      float32 // not a whole number of pixels: see colX
	cellH      int
	ascent     int         // from the top of a line to its baseline
	metric     unit.Metric // the cell was measured with
	started    bool

	off      int // lines scrolled back (0 = live screen)
	lastTop  int // scrollback.top at the last frame
	scrollPx float32

	// selection, in line numbers
	selA, selB termPos
	selected   bool
	selecting  bool
	lastClick  time.Time
	clickAt    termPos
	copyNow    bool // asked from the menu: need a frame
	pasteNow   bool
}

// lazyWriter lets vt10x answer terminal queries before the session exists.
type lazyWriter struct {
	mx sync.Mutex
	w  io.Writer
}

func (l *lazyWriter) Write(p []byte) (int, error) {
	l.mx.Lock()
	defer l.mx.Unlock()
	if l.w == nil {
		return len(p), nil
	}
	return l.w.Write(p)
}

func newTerminal(a *session, path, container string) *Terminal {
	t := Terminal{app: a, path: path, container: container, in: &lazyWriter{}}
	t.vt = vt10x.New(vt10x.WithWriter(t.in), vt10x.WithSize(80, 24))
	t.sb = &scrollback{vt: t.vt, cols: 80, rows: 24}
	return &t
}

func (t *Terminal) Title() string {
	return "Shell " + shortName(t.path) + "/" + t.container
}

func (t *Terminal) Icon() *widget.Icon { return icTerminal }

func (t *Terminal) Focused(gtx C) bool { return gtx.Focused(&t.tag) }

func (t *Terminal) Close() {
	if t.sess != nil {
		t.sess.Close()
	}
}

// Write receives exec output.
func (t *Terminal) Write(p []byte) (int, error) {
	n, err := t.sb.Write(p)
	t.app.invalidate()
	return n, err
}

func (t *Terminal) start(cols, rows int) {
	t.started = true
	sess, err := t.app.cluster.Exec(t.path, t.container, nil,
		backend.TermSize{Cols: uint16(cols), Rows: uint16(rows)}, t,
		func(err error) {
			msg := "[session closed]"
			if err != nil {
				msg = "[session closed: " + err.Error() + "]"
			}
			t.mx.Lock()
			t.exited = msg
			t.mx.Unlock()
			t.app.invalidate()
		})
	if err != nil {
		t.exited = "exec failed: " + err.Error()
		return
	}
	t.sess = sess
	t.in.mx.Lock()
	t.in.w = sess.Stdin
	t.in.mx.Unlock()
}

// running reports whether the shell is still alive.
func (t *Terminal) running() bool {
	t.mx.Lock()
	defer t.mx.Unlock()
	return t.sess != nil && t.exited == ""
}

func (t *Terminal) send(s string) {
	if t.sess != nil && s != "" {
		t.off, t.selected = 0, false // back to the prompt
		_, _ = io.WriteString(t.sess.Stdin, s)
	}
}

var termKeys = []key.Name{
	key.NameReturn, key.NameEnter, key.NameDeleteBackward, key.NameDeleteForward,
	key.NameEscape, key.NameTab, key.NameUpArrow, key.NameDownArrow,
	key.NameLeftArrow, key.NameRightArrow, key.NameHome, key.NameEnd,
	key.NamePageUp, key.NamePageDown,
	key.NameF1, key.NameF2, key.NameF3, key.NameF4, key.NameF5, key.NameF6,
	key.NameF7, key.NameF8, key.NameF9, key.NameF10, key.NameF11, key.NameF12,
}

// fnSeq are the xterm sequences of the function keys.
var fnSeq = map[key.Name]string{
	key.NameF1: "\x1bOP", key.NameF2: "\x1bOQ", key.NameF3: "\x1bOR", key.NameF4: "\x1bOS",
	key.NameF5: "\x1b[15~", key.NameF6: "\x1b[17~", key.NameF7: "\x1b[18~", key.NameF8: "\x1b[19~",
	key.NameF9: "\x1b[20~", key.NameF10: "\x1b[21~", key.NameF11: "\x1b[23~", key.NameF12: "\x1b[24~",
}

func (t *Terminal) handleInput(gtx C) {
	filters := []event.Filter{
		key.FocusFilter{Target: &t.tag},
		transfer.TargetFilter{Target: &t.tag, Type: "application/text"},
		pointer.Filter{Target: &t.tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel | pointer.Scroll,
			ScrollY: pointer.ScrollRange{Min: -1e6, Max: 1e6}},
		key.Filter{Focus: &t.tag, Name: "V", Required: key.ModCtrl | key.ModShift},
		key.Filter{Focus: &t.tag, Name: "C", Required: key.ModCtrl | key.ModShift},
	}
	if key.ModShortcut != key.ModCtrl { // macOS
		filters = append(filters, key.Filter{Focus: &t.tag, Name: "V", Required: key.ModShortcut}, key.Filter{Focus: &t.tag, Name: "C", Required: key.ModShortcut})
	}
	if t.copyNow {
		t.copySel(gtx)
	}
	if t.pasteNow {
		gtx.Execute(key.FocusCmd{Tag: &t.tag})
		gtx.Execute(clipboard.ReadCmd{Tag: &t.tag})
	}
	t.copyNow, t.pasteNow = false, false
	for _, n := range termKeys {
		filters = append(filters, key.Filter{Focus: &t.tag, Name: n, Optional: key.ModShift})
	}
	for c := 'A'; c <= 'Z'; c++ {
		filters = append(filters, key.Filter{Focus: &t.tag, Name: key.Name(string(c)), Required: key.ModCtrl})
	}
	t.vt.Lock() // the output goroutine updates the state under this lock
	appCursor := t.vt.Mode()&vt10x.ModeAppCursor != 0
	alt := t.vt.Mode()&vt10x.ModeAltScreen != 0
	t.vt.Unlock()
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		switch e := ev.(type) {
		case pointer.Event:
			t.onPointer(gtx, e, alt, appCursor)
		case key.EditEvent:
			t.send(e.Text)
		case transfer.DataEvent:
			if r := e.Open(); r != nil {
				b, _ := io.ReadAll(r)
				_ = r.Close()
				t.send(string(b))
			}
		case key.Event:
			if e.State != key.Press {
				continue
			}
			shift := e.Modifiers.Contain(key.ModShift)
			clip := shift || key.ModShortcut != key.ModCtrl && e.Modifiers.Contain(key.ModShortcut)
			switch {
			case e.Name == "V" && clip:
				gtx.Execute(clipboard.ReadCmd{Tag: &t.tag})
				continue
			case e.Name == "C" && clip:
				t.copySel(gtx)
				continue
			case e.Name == key.NameEscape && shift: // Esc alone is for the program
				gtx.Execute(key.FocusCmd{})
				continue
			case e.Name == key.NamePageUp && shift:
				t.scrollBy(t.rows - 1)
				continue
			case e.Name == key.NamePageDown && shift:
				t.scrollBy(1 - t.rows)
				continue
			}
			t.send(keySeq(e, appCursor))
		}
	}
}

// scrollBy moves n lines back in the output (negative: towards the prompt).
func (t *Terminal) scrollBy(n int) {
	t.vt.Lock()
	t.off = max(0, min(t.off+n, len(t.sb.hist)))
	t.vt.Unlock()
}

// cellAt is the cell under a pointer position.
func (t *Terminal) cellAt(gtx C, p f32.Point) termPos {
	x := int((p.X - float32(gtx.Dp(termPadX))) / t.cellW)
	y := (int(p.Y) - gtx.Dp(termPadY)) / t.cellH
	t.vt.Lock()
	defer t.vt.Unlock()
	return termPos{line: t.sb.top() - t.off + max(0, min(y, t.rows-1)), col: max(0, min(x, t.cols-1))}
}

func (t *Terminal) onPointer(gtx C, e pointer.Event, alt, appCursor bool) {
	switch e.Kind {
	case pointer.Scroll:
		t.scrollPx += e.Scroll.Y
		n := int(t.scrollPx) / t.cellH
		t.scrollPx -= float32(n * t.cellH)
		if !alt {
			t.scrollBy(-n)
			return
		}
		// full-screen programs (less, vim) have no scrollback: send arrows
		k := key.NameDownArrow
		if n < 0 {
			k, n = key.NameUpArrow, -n
		}
		t.send(strings.Repeat(keySeq(key.Event{Name: k}, appCursor), min(n, 50)))
	case pointer.Press:
		gtx.Execute(key.FocusCmd{Tag: &t.tag})
		if e.Buttons == pointer.ButtonSecondary {
			t.openMenu()
			return
		}
		at := t.cellAt(gtx, e.Position)
		if at == t.clickAt && time.Since(t.lastClick) < 400*time.Millisecond {
			t.vt.Lock()
			t.selA, t.selB = t.sb.word(at)
			t.vt.Unlock()
			t.selected = true
			return
		}
		t.lastClick, t.clickAt = time.Now(), at
		t.selA, t.selB, t.selected, t.selecting = at, at, false, true
	case pointer.Drag:
		if !t.selecting {
			return
		}
		switch y := int(e.Position.Y); { // past an edge: scroll along
		case y < 0:
			t.scrollBy(1)
		case y > t.rows*t.cellH+2*gtx.Dp(termPadY):
			t.scrollBy(-1)
		}
		t.selB = t.cellAt(gtx, e.Position)
		t.selected = t.selected || t.selB != t.selA
	case pointer.Release, pointer.Cancel:
		t.selecting = false
	}
}

// selection returns the selected text.
func (t *Terminal) selection() string {
	if !t.selected {
		return ""
	}
	t.vt.Lock()
	defer t.vt.Unlock()
	return t.sb.text(t.selA, t.selB)
}

func (t *Terminal) copySel(gtx C) {
	if s := t.selection(); s != "" {
		copyText(gtx, s)
		t.app.flash("Copied to clipboard", false)
	}
}

func (t *Terminal) openMenu() {
	a := t.app
	items := []*menuItem{}
	if t.selected {
		items = append(items, &menuItem{icon: icCopyText, label: "Copy", hint: "ctrl+shift+c", action: func() { t.copyNow = true }})
	}
	items = append(items, &menuItem{icon: icDescribe, label: "Paste", hint: "ctrl+shift+v", action: func() { t.pasteNow = true }})
	a.openOverlay(&ContextMenu{app: a, at: a.pointer, title: t.Title(), items: items, sel: -1})
}

func keySeq(e key.Event, appCursor bool) string {
	if e.Modifiers.Contain(key.ModCtrl) && len(e.Name) == 1 {
		c := e.Name[0]
		if c >= 'A' && c <= 'Z' {
			return string(rune(c - 'A' + 1))
		}
	}
	arrow := func(c string) string {
		if appCursor {
			return "\x1bO" + c
		}
		return "\x1b[" + c
	}
	if s, ok := fnSeq[e.Name]; ok {
		return s
	}
	switch e.Name {
	case key.NameReturn, key.NameEnter:
		return "\r"
	case key.NameDeleteBackward:
		return "\x7f"
	case key.NameDeleteForward:
		return "\x1b[3~"
	case key.NameEscape:
		return "\x1b"
	case key.NameTab:
		if e.Modifiers.Contain(key.ModShift) {
			return "\x1b[Z"
		}
		return "\t"
	case key.NameUpArrow:
		return arrow("A")
	case key.NameDownArrow:
		return arrow("B")
	case key.NameRightArrow:
		return arrow("C")
	case key.NameLeftArrow:
		return arrow("D")
	case key.NameHome:
		return "\x1b[H"
	case key.NameEnd:
		return "\x1b[F"
	case key.NamePageUp:
		return "\x1b[5~"
	case key.NamePageDown:
		return "\x1b[6~"
	}
	return ""
}

func (t *Terminal) measure(gtx C) {
	if t.cellW > 0 && t.metric == gtx.Metric { // else: first frame, or zoomed
		return
	}
	t.metric = gtx.Metric
	m := op.Record(gtx.Ops)
	g := gtx
	g.Constraints.Min = image.Point{}
	g.Constraints.Max.X = 1 << 20
	d := lbl(g, t.app.th, fontMono, termText, pal.Text, strings.Repeat("M", 100))
	m.Stop()
	t.cellW = max(1, float32(d.Size.X)/100)
	t.cellH = max(1, d.Size.Y+gtx.Dp(1))
	t.ascent = d.Size.Y - d.Baseline
}

// colX is where a column starts: the text advances by fractions of a pixel,
// and whole cells would drift away from it along the line.
func (t *Terminal) colX(col int) int { return int(float32(col)*t.cellW + 0.5) }

// drawSymbol draws a character of another font on the baseline of the line at
// pos, shrunk if it is wider than w.
func (t *Terminal) drawSymbol(gtx C, pos image.Point, w int, c colorNRGBA, s string) {
	gtx.Constraints = layout.Constraints{Max: image.Pt(1<<16, 1<<16)}
	m := op.Record(gtx.Ops)
	d := lbl(gtx, t.app.th, fontMono, termText, c, s)
	call := m.Stop()
	k := float32(1)
	if d.Size.X > w {
		k = float32(w) / float32(d.Size.X)
	}
	y := float32(t.ascent) - k*float32(d.Size.Y-d.Baseline)
	tr := f32.AffineId().Scale(f32.Point{}, f32.Pt(k, k)).Offset(f32.Pt(float32(pos.X), float32(pos.Y)+y))
	defer op.Affine(tr).Push(gtx.Ops).Pop()
	call.Add(gtx.Ops)
}

// ownCell reports whether r is drawn by itself at its column: characters that
// the terminal font lacks come from other fonts, with other widths, and would
// push the rest of the line away from the cursor.
func ownCell(r rune) bool {
	return r > 0x24f && (r < 0x2500 || r > 0x259f) // but for box drawing
}

func (t *Terminal) Layout(gtx C) D {
	gtx.Constraints.Min = gtx.Constraints.Max
	termBg := pal.TermBg
	fill(gtx, termBg)
	t.measure(gtx)

	size := gtx.Constraints.Max
	padX, padY := gtx.Dp(termPadX), gtx.Dp(termPadY)
	cols := max(10, int(float32(size.X-2*padX)/t.cellW))
	rows := max(4, (size.Y-2*padY)/t.cellH)
	if cols != t.cols || rows != t.rows {
		t.cols, t.rows = cols, rows
		t.sb.resize(cols, rows)
		if t.sess != nil {
			t.sess.Resize(backend.TermSize{Cols: uint16(cols), Rows: uint16(rows)})
		}
	}
	if !t.started {
		t.start(cols, rows)
		gtx.Execute(key.FocusCmd{Tag: &t.tag})
	}

	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &t.tag)
	pointer.CursorText.Add(gtx.Ops)
	t.handleInput(gtx)
	area.Pop()

	focused := gtx.Focused(&t.tag)
	th := t.app.th
	t.vt.Lock()
	cur := t.vt.Cursor()
	curVis := t.vt.CursorVisible()
	top := t.sb.top()
	if t.off > 0 { // new output must not move what is being read
		t.off = min(t.off+top-t.lastTop, len(t.sb.hist))
	}
	if t.vt.Mode()&vt10x.ModeAltScreen != 0 {
		t.off = 0
	}
	t.lastTop = top
	first := top - t.off // number of the first line shown
	off, hist := t.off, len(t.sb.hist)
	selA, selB := t.selA, t.selB
	if selB.before(selA) {
		selA, selB = selB, selA
	}
	var run strings.Builder
	for y := 0; y < rows; y++ {
		x := 0
		for x < cols {
			g := t.sb.cell(x, first+y)
			fg, bgc := g.FG, g.BG
			start := x
			run.Reset()
			for x < cols {
				c := t.sb.cell(x, first+y)
				if c.FG != fg || c.BG != bgc {
					break
				}
				alone := ownCell(cellRune(c))
				if alone && x > start {
					break
				}
				run.WriteRune(cellRune(c))
				x++
				if alone {
					break
				}
			}
			px := padX + t.colX(start)
			py := padY + y*t.cellH
			if bgc != vt10x.DefaultBG {
				fillRect(gtx, vtColor(bgc, termBg), image.Rect(px, py, padX+t.colX(x), py+t.cellH))
			}
			s := strings.TrimRight(run.String(), " ")
			if s == "" {
				continue
			}
			if r, _ := utf8.DecodeRuneInString(s); ownCell(r) {
				room := 1
				if x < cols && cellRune(t.sb.cell(x, first+y)) == ' ' {
					room = 2 // most of them are wide: use the blank that follows
				}
				t.drawSymbol(gtx, image.Pt(px, py), t.colX(room), vtColor(fg, pal.Text), s)
				continue
			}
			st := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
			g2 := gtx
			g2.Constraints = layout.Exact(image.Pt(t.colX(x-start+1), t.cellH))
			lbl(g2, th, fontMono, termText, vtColor(fg, pal.Text), s)
			st.Pop()
		}
	}
	t.vt.Unlock()
	if t.selected {
		for y := range rows {
			n := first + y
			if n < selA.line || n > selB.line {
				continue
			}
			x0, x1 := 0, cols
			if n == selA.line {
				x0 = selA.col
			}
			if n == selB.line {
				x1 = selB.col + 1
			}
			fillRect(gtx, withAlpha(pal.Accent, 0x60), image.Rect(padX+t.colX(x0), padY+y*t.cellH, padX+t.colX(x1), padY+(y+1)*t.cellH))
		}
	}
	if off > 0 { // where in the output we are
		h := max(gtx.Dp(20), size.Y*rows/(hist+rows))
		y := (size.Y - h) * (hist - off) / hist
		fillRRect(gtx, withAlpha(pal.TextDim, 0xb0), image.Rect(size.X-gtx.Dp(6), y, size.X-gtx.Dp(2), y+h), gtx.Dp(2))
	}

	if off == 0 && curVis && cur.X < cols && cur.Y < rows {
		px, py := padX+t.colX(cur.X), padY+cur.Y*t.cellH
		c := withAlpha(pal.Accent, 0xa0)
		if !focused {
			c = withAlpha(pal.TextDim, 0x60)
		}
		fillRect(gtx, c, image.Rect(px, py, padX+t.colX(cur.X+1), py+t.cellH))
	}

	t.mx.Lock()
	exited := t.exited
	t.mx.Unlock()
	if exited != "" {
		st := op.Offset(image.Pt(padX, size.Y-t.cellH-padY)).Push(gtx.Ops)
		lbl(gtx, th, fontMono, termText, pal.Warn, exited)
		st.Pop()
	}
	return D{Size: size}
}

var ansi16Light = []uint32{
	0x1d1f21, 0xc0392b, 0x2e7d32, 0x9a6700, 0x1f5fa8, 0x8e3fae, 0x0b7a8a, 0x5c6066,
	0x6b6f75, 0xd84a3a, 0x3a8f3e, 0xb07c00, 0x2a73c7, 0xa04fc2, 0x138c9c, 0x2b2e33,
}

var ansi16 = []uint32{
	0x1d1f21, 0xcc6666, 0xb5bd68, 0xf0c674, 0x81a2be, 0xb294bb, 0x8abeb7, 0xc5c8c6,
	0x666666, 0xd54e53, 0xb9ca4a, 0xe7c547, 0x7aa6da, 0xc397d8, 0x70c0b1, 0xeaeaea,
}

func vtColor(c vt10x.Color, def colorNRGBA) colorNRGBA {
	switch {
	case c == vt10x.DefaultFG || c == vt10x.DefaultBG || c == vt10x.DefaultCursor:
		return def
	case c < 16:
		if pal.Light {
			return rgb(ansi16Light[c])
		}
		return rgb(ansi16[c])
	case c < 232:
		i := uint32(c) - 16
		lv := func(v uint32) uint32 {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		return rgb(lv(i/36)<<16 | lv(i/6%6)<<8 | lv(i%6))
	case c < 256:
		v := 8 + (uint32(c)-232)*10
		return rgb(v<<16 | v<<8 | v)
	case c < 1<<24:
		return rgb(uint32(c))
	}
	return def
}
