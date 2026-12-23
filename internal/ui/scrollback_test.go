package ui

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/hinshun/vt10x"
)

func newSB(cols, rows int) *scrollback {
	return &scrollback{vt: vt10x.New(vt10x.WithSize(cols, rows)), cols: cols, rows: rows}
}

func (s *scrollback) line(n int) string {
	return s.text(termPos{n, 0}, termPos{n, s.cols - 1})
}

func TestScrollbackKeepsLines(t *testing.T) {
	s := newSB(20, 4)
	for i := range 10 {
		fmt.Fprintf(s, "line %d\r\n", i)
	}
	// 10 lines and the prompt line, 4 on screen
	if got := s.top(); got != 7 {
		t.Fatalf("kept %d lines, want 7", got)
	}
	for i := range 10 {
		if got := s.line(i); got != fmt.Sprintf("line %d", i) {
			t.Errorf("line %d = %q", i, got)
		}
	}
	if got := s.text(termPos{2, 5}, termPos{4, 3}); got != "2\nline 3\nline" {
		t.Errorf("text %q", got)
	}
	if got := s.text(termPos{4, 3}, termPos{2, 5}); got != "2\nline 3\nline" {
		t.Errorf("backwards %q", got)
	}
}

func TestScrollbackWrappedAndSplitWrites(t *testing.T) {
	s := newSB(5, 2)
	in := "aaaaabbbbbcccccdé€d"
	for i := range len(in) { // one byte at a time: runes are cut
		if n, err := s.Write([]byte{in[i]}); n != 1 || err != nil {
			t.Fatal(n, err)
		}
	}
	var got []string
	for n := range s.top() + 2 {
		got = append(got, s.line(n))
	}
	if j := strings.Join(got, "|"); j != "aaaaa|bbbbb|ccccc|dé€d" {
		t.Errorf("got %s", j)
	}
}

func TestScrollbackIgnoresFullScreenPrograms(t *testing.T) {
	s := newSB(10, 3)
	fmt.Fprint(s, "shell\r\n\x1b[?1049h")
	for i := range 20 {
		fmt.Fprintf(s, "vim %d\r\n", i)
	}
	fmt.Fprint(s, "\x1b[?1049l")
	if s.top() != 0 {
		t.Errorf("%d lines of the alternate screen kept", s.top())
	}
	// a scroll region that ends above the last line: nothing leaves the top
	fmt.Fprint(s, "\x1b[2;3r\x1b[3;1H\n\n\n")
	if s.top() != 0 {
		t.Errorf("%d lines kept from a region below the top", s.top())
	}
}

func TestScrollbackBoundsAndResize(t *testing.T) {
	s := newSB(10, 5)
	for i := range maxScrollback * 2 {
		fmt.Fprintf(s, "%d\r\n", i)
	}
	if n := len(s.hist); n < maxScrollback || n > maxScrollback*12/10 {
		t.Errorf("%d lines kept", n)
	}
	if got := s.line(s.first()); got != fmt.Sprint(s.first()) {
		t.Errorf("line %d = %q after trimming", s.first(), got)
	}
	last := s.top()
	s.resize(6, 2) // the lines pushed out stay readable, numbers don't change
	if s.top() != last+3 || s.line(last) != fmt.Sprint(last) {
		t.Errorf("top %d → %d, line %q", last, s.top(), s.line(last))
	}
	s.resize(12, 6)
	fmt.Fprint(s, "ok")
	_ = s.cell(100, 1<<30) // out of range: blank
}

func TestScrollbackWord(t *testing.T) {
	s := newSB(30, 2)
	fmt.Fprint(s, "get pod/web-1 now")
	a, b := s.word(termPos{0, 6})
	if got := s.text(a, b); got != "pod/web-1" {
		t.Errorf("word %q", got)
	}
}

// Keeping the lines must cost a small multiple of the emulator alone (about
// 3x), whatever the machine is doing.
func TestScrollbackSpeed(t *testing.T) {
	chunk := []byte(strings.Repeat(strings.Repeat("x", 99)+"\n", 40))
	run := func(w io.Writer) time.Duration {
		start := time.Now()
		for range 100 {
			_, _ = w.Write(chunk)
		}
		return time.Since(start)
	}
	raw := run(vt10x.New(vt10x.WithSize(120, 40)))
	kept := run(newSB(120, 40))
	t.Logf("400 kB: %v, %v with the scrollback", raw, kept)
	if kept > 20*raw {
		t.Errorf("too slow: %v against %v", kept, raw)
	}
}

func TestOwnCell(t *testing.T) {
	for r, want := range map[rune]bool{'a': false, 'è': false, '─': false, '█': false, '你': true, '\ue0b0': true, '🚀': true} {
		if ownCell(r) != want {
			t.Errorf("%q: %v", r, !want)
		}
	}
}
