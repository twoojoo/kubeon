package ui

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/hinshun/vt10x"
)

// maxScrollback is how many lines that left the screen a shell keeps.
const maxScrollback = 5000

// vtCursorWrapNext is vt10x's cursorWrapNext: the next character wraps.
const vtCursorWrapNext = 2

// scrollback feeds a vt10x emulator and keeps the lines that scroll off its
// screen, which vt10x throws away. Lines are numbered from the start of the
// session: numbers stay valid while new output comes in. All methods except
// Write and resize need the emulator's lock.
type scrollback struct {
	mx         sync.Mutex // a write never sees a half-done resize
	vt         vt10x.Terminal
	cols, rows int
	hist       [][]vt10x.Glyph
	dropped    int    // lines forgotten, over maxScrollback
	partial    []byte // UTF-8 sequence cut between two writes
}

// Write feeds terminal output. It is not safe for concurrent use.
func (s *scrollback) Write(p []byte) (int, error) {
	s.mx.Lock()
	defer s.mx.Unlock()
	n := len(p)
	if len(s.partial) > 0 {
		p = append(s.partial, p...)
		s.partial = nil
	}
	from := 0
	for i := 0; i < len(p); {
		if !utf8.FullRune(p[i:]) {
			s.partial = slices.Clone(p[i:])
			p = p[:i]
			break
		}
		r, sz := utf8.DecodeRune(p[i:])
		// what came before moves the cursor: apply it before looking. Only
		// a line feed or a wrap can scroll.
		if r == '\n' || r == '\v' || r == '\f' || !unicode.IsControl(r) {
			if from < i {
				if _, err := s.vt.Write(p[from:i]); err != nil {
					return n, err
				}
				from = i
			}
			if first, second, ok := s.mayScroll(r); ok {
				if _, err := s.vt.Write(p[i : i+sz]); err != nil {
					return n, err
				}
				from = i + sz
				s.keepIfScrolled(first, second)
			}
		}
		i += sz
	}
	if from < len(p) {
		if _, err := s.vt.Write(p[from:]); err != nil {
			return n, err
		}
	}
	return n, nil
}

// mayScroll reports whether r may push the top line off the screen, and
// returns the two top lines as they are now.
func (s *scrollback) mayScroll(r rune) (first, second []vt10x.Glyph, ok bool) {
	s.vt.Lock()
	defer s.vt.Unlock()
	c := s.vt.Cursor()
	if c.Y != s.rows-1 || s.vt.Mode()&vt10x.ModeAltScreen != 0 {
		return nil, nil, false
	}
	if !unicode.IsControl(r) && c.State&vtCursorWrapNext == 0 {
		return nil, nil, false
	}
	return s.screenLine(0), s.screenLine(1), true
}

// keepIfScrolled stores first if the line below it is now on top.
func (s *scrollback) keepIfScrolled(first, second []vt10x.Glyph) {
	s.vt.Lock()
	defer s.vt.Unlock()
	same := func(a, b vt10x.Glyph) bool { // Mode apart: a wrap marks the line
		return a.Char == b.Char && a.FG == b.FG && a.BG == b.BG
	}
	if slices.EqualFunc(s.screenLine(0), second, same) {
		s.push(first)
	}
}

func (s *scrollback) push(l []vt10x.Glyph) {
	s.hist = append(s.hist, l)
	if over := len(s.hist) - maxScrollback; over > maxScrollback/10 {
		s.hist = slices.Clone(s.hist[over:])
		s.dropped += over
	}
}

func (s *scrollback) screenLine(y int) []vt10x.Glyph {
	l := make([]vt10x.Glyph, s.cols)
	for x := range l {
		l[x] = s.vt.Cell(x, y)
	}
	return l
}

// resize changes the screen size; lines pushed out by a lower screen are kept.
func (s *scrollback) resize(cols, rows int) {
	s.mx.Lock()
	defer s.mx.Unlock()
	s.vt.Lock()
	if s.vt.Mode()&vt10x.ModeAltScreen == 0 {
		for y := 0; y <= s.vt.Cursor().Y-rows; y++ {
			s.push(s.screenLine(y))
		}
	}
	s.cols, s.rows = cols, rows
	s.vt.Unlock()
	s.vt.Resize(cols, rows)
}

// first is the number of the oldest line kept, top the one of the first
// line of the live screen.
func (s *scrollback) first() int { return s.dropped }
func (s *scrollback) top() int   { return s.dropped + len(s.hist) }

// cell is the glyph at column x of line n (blank outside the content).
func (s *scrollback) cell(x, n int) vt10x.Glyph {
	blank := vt10x.Glyph{Char: ' ', FG: vt10x.DefaultFG, BG: vt10x.DefaultBG}
	switch top := s.top(); {
	case n < s.dropped || n >= top+s.rows || x < 0:
		return blank
	case n < top:
		if l := s.hist[n-s.dropped]; x < len(l) {
			return l[x]
		}
		return blank
	case x < s.cols:
		return s.vt.Cell(x, n-top)
	}
	return blank
}

// termPos is a cell: line number and column.
type termPos struct{ line, col int }

func (p termPos) before(q termPos) bool { return p.line < q.line || p.line == q.line && p.col < q.col }

// text is the content from a to b (both included), as lines without the
// trailing blanks.
func (s *scrollback) text(a, b termPos) string {
	if b.before(a) {
		a, b = b, a
	}
	var out strings.Builder
	for n := a.line; n <= b.line; n++ {
		lo, hi := 0, s.width(n)-1
		if n == a.line {
			lo = a.col
		}
		if n == b.line {
			hi = min(hi, b.col)
		}
		var l strings.Builder
		for x := lo; x <= hi; x++ {
			l.WriteRune(cellRune(s.cell(x, n)))
		}
		if n > a.line {
			out.WriteByte('\n')
		}
		out.WriteString(strings.TrimRight(l.String(), " "))
	}
	return out.String()
}

func (s *scrollback) width(n int) int {
	if n >= s.dropped && n < s.top() {
		return len(s.hist[n-s.dropped])
	}
	return s.cols
}

// word is the run of non-blank cells around p.
func (s *scrollback) word(p termPos) (a, b termPos) {
	blank := func(x int) bool { return cellRune(s.cell(x, p.line)) == ' ' }
	a, b = p, p
	if blank(p.col) {
		return a, b
	}
	for a.col > 0 && !blank(a.col-1) {
		a.col--
	}
	for b.col < s.width(p.line)-1 && !blank(b.col+1) {
		b.col++
	}
	return a, b
}

func cellRune(g vt10x.Glyph) rune {
	if g.Char == 0 || !utf8.ValidRune(g.Char) {
		return ' '
	}
	return g.Char
}
