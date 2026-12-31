package phone

import (
	"fmt"
	"strings"
	"testing"
	"unsafe"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func TestShapeKeysReleaseTerminalRows(t *testing.T) {
	var f faces
	spaces := strings.Repeat(" ", 4093)
	tt := ui.NewTesterWith(func() {
		ui.Box().Style(s.Grow(1)).Draw(func(pt *ui.Painter, _ ui.Rect) {
			f.set(pt, 12)
			for i := range 512 {
				row := fmt.Sprintf("%03d", i) + spaces
				text := row[:3]
				run := termview.Run{Text: text, Cells: 3}
				l := f.shape(pt, run, rune(text[0]))
				if unsafe.StringData(l.Params.Text) == unsafe.StringData(text) {
					t.Fatal("The layout keeps the source row.")
				}
				if l.Params.Text != text || l != f.shape(pt, run, rune(text[0])) {
					t.Fatal("The layout changed for the same text.")
				}
			}
		})
	}, 180, 40, ui.TesterOptions{})
	defer tt.Close()
	if len(f.shaped) != 512 {
		t.Fatalf("Got %d layouts. The cache must hold 512.", len(f.shaped))
	}
	retained := 0
	for k, l := range f.shaped {
		if unsafe.StringData(k.text) != unsafe.StringData(l.Params.Text) {
			retained++
		}
	}
	if retained > 0 {
		t.Fatalf("%d keys keep the source row.", retained)
	}
}

func TestTerminalArabic(t *testing.T) {
	const phrase = "مرحبا بالعالم"
	term := termview.New(24, 2, panePalette(true, tone.Pane), func() {})
	_, _ = term.Write([]byte("OK " + phrase + " 123"))
	frame := term.Frame()
	frame.Cursor = nil
	v := &paneView{}
	tt := ui.NewTesterWith(func() {
		ui.Box().Style(s.Grow(1)).Draw(func(pt *ui.Painter, rect ui.Rect) {
			v.faces.set(pt, 18)
			v.ps.cellW, v.ps.cellH, v.ps.cols, v.ps.rows = v.faces.cellW, v.faces.cellH, frame.Cols, frame.Rows
			v.drawFrame(pt, rect, 0, 0, frame)
		})
	}, 300, 60, ui.TesterOptions{})
	defer tt.Close()
	tt.Frame()
	if v.faces.shaped[shapeKey{text: phrase}] == nil {
		t.Error("the terminal shapes Arabic letters separately")
	}
	for _, p := range []struct {
		x   float32
		col int
	}{{1.5, 1}, {3.1, 15}, {15.9, 3}, {17.5, 17}} {
		if col, _ := v.ps.cellAt(p.x*v.ps.cellW, 5); col != p.col {
			t.Errorf("touch at %.1f gave column %d, want %d", p.x, col, p.col)
		}
	}
	if got := frameText(frame, 0, 1); got != "OK "+phrase+" 123" {
		t.Errorf("the terminal changed the logical text to %q", got)
	}
}
