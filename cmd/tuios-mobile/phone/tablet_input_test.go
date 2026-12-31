package phone

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func TestTabletInput(t *testing.T) {
	p := &typedPane{artPane: artPane{termview.New(60, 24, TermPalette(true), nil)}}
	_, _ = p.t.Write([]byte("hello world\r\n$ "))
	a, tt := openWith(t, &artBackend{}, onePane("one"), p, 1024, 768, 1)
	v := a.viewOf(t, onePane("one"))
	cell := func(x, y int) ui.Point {
		b := v.box.Bounds()
		return ui.Point{X: b.X + v.ps.offX + (float32(x)+.5)*v.ps.cellW, Y: b.Y + v.ps.offY + (float32(y)+.5)*v.ps.cellH}
	}
	tt.Drag(cell(0, 0), cell(4, 0))
	tt.MoveTo(cell(8, 1))
	frames(tt)
	if got := p.t.SelectedText(); got != "hello" {
		t.Errorf("mouse selected %q", got)
	}
	tt.RightClickAt(cell(8, 1))
	frames(tt)
	if _, ok := tt.Find("Copy the selection"); !ok {
		t.Error("right click lost the selection")
	} else {
		press(t, tt, "Copy the selection")
		if tt.Clipboard() != "hello" {
			t.Errorf("clipboard %q", tt.Clipboard())
		}
	}
	v.focus()
	for _, k := range []struct {
		mods ui.Modifiers
		key  ui.Key
		want string
	}{
		{ui.Ctrl, ui.KeySpace, "\x00"}, {ui.Alt, ui.KeyX, "\x1bx"}, {0, ui.KeyEscape, "\x1b"},
		{0, ui.KeyF1, "\x1bOP"}, {0, ui.KeyF2, "\x1bOQ"}, {0, ui.KeyF3, "\x1bOR"}, {0, ui.KeyF4, "\x1bOS"},
		{0, ui.KeyF5, "\x1b[15~"}, {0, ui.KeyF6, "\x1b[17~"}, {0, ui.KeyF7, "\x1b[18~"}, {0, ui.KeyF8, "\x1b[19~"},
		{0, ui.KeyF9, "\x1b[20~"}, {0, ui.KeyF10, "\x1b[21~"}, {0, ui.KeyF11, "\x1b[23~"}, {0, ui.KeyF12, "\x1b[24~"},
	} {
		p.got = ""
		tt.Key(k.mods, k.key)
		frames(tt)
		if p.got != k.want {
			t.Errorf("%v %v sent %q, want %q", k.mods, k.key, p.got, k.want)
		}
	}
	_, _ = p.t.Write([]byte("\x1b[?1006h\x1b[?1002h"))
	p.got = ""
	tt.MoveTo(cell(3, 4))
	if p.got != "" {
		t.Errorf("hover during button tracking sent %q", p.got)
	}
	tt.Drag(cell(1, 3), cell(8, 4))
	if !strings.Contains(p.got, "\x1b[<32;9;5M") {
		t.Errorf("drag sent %q", p.got)
	}
	_, _ = p.t.Write([]byte("\x1b[?1002l\x1b[?1003h"))
	p.got = ""
	tt.MoveTo(cell(5, 6))
	if !strings.Contains(p.got, "\x1b[<35;6;7M") {
		t.Errorf("hover sent %q", p.got)
	}
	p.got = ""
	for range 6 {
		tt.Scroll(cell(5, 6), 0, -3)
	}
	if !strings.Contains(p.got, "\x1b[<64;6;7M") {
		t.Errorf("wheel sent %q", p.got)
	}
}
