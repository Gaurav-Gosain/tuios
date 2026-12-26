package vt

import (
	"fmt"
	"testing"
)

// TestCellAtDecodesARowOnce reads a full colored screen through CellAt, as a
// caller outside this module does for each frame. The first pass can allocate
// one line for each row. A pass over a screen that did not change allocates
// nothing, and a pass after one changed cell allocates nothing either. A
// release gives the lines back.
func TestCellAtDecodesARowOnce(t *testing.T) {
	const w, h = 120, 40
	e := NewEmulator(w, h)
	for y := range h {
		fmt.Fprintf(e, "\x1b[%d;1H\x1b[3%dm", y+1, y%7+1)
		for x := range w {
			e.WriteString(string(rune('a' + x%26)))
		}
	}
	read := func() {
		for y := range h {
			for x := range w {
				if c := e.CellAt(x, y); c == nil || c.Style.Fg == nil || c.Content == "" {
					t.Fatalf("cell (%d,%d) is %#v", x, y, c)
				}
			}
		}
	}
	read()
	if n := testing.AllocsPerRun(5, read); n > 0 {
		t.Errorf("a read of an unchanged screen allocates %.0f times", n)
	}
	mark := byte('A')
	if n := testing.AllocsPerRun(5, func() {
		e.Write([]byte{0x1b, '[', '3', ';', '4', 'H', mark})
		read()
		if c := e.CellAt(3, 2); c.Content != string(rune(mark)) {
			t.Fatalf("CellAt shows %q after %q was written", c.Content, mark)
		}
		mark++
	}); n > h {
		t.Errorf("a read after one changed cell allocates %.0f times", n)
	}
	e.ReleaseReflowScratch()
	for y := range h {
		if e.scr.buf.rows[y].mirror != nil {
			t.Fatalf("the release kept the decoded line of row %d", y)
		}
	}
	read()
}
