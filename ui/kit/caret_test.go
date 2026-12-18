package kit

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func TestCaretModes(t *testing.T) {
	r := cell.Rect{X: 1, Y: 1, W: 20, H: 1}
	draw := func(in *Input, host bool) *ui.Frame {
		f := textFrame(30, 3, token.TrueColor)
		f.HostCursor = host
		in.Draw(f, r, token.Focused)
		return f
	}
	in := Input{}
	in.SetValue("abc")
	f := draw(&in, false)
	if _, _, ok := f.CursorAt(); ok {
		t.Fatal("auto with no host cursor asked for the terminal cursor")
	}
	if got := f.Buf.At(5, 1).Rune; got != uint32(f.Glyph.Caret) {
		t.Fatalf("auto with no host cursor drew %q after the text, want the caret", rune(got))
	}
	f = draw(&in, true)
	if x, y, ok := f.CursorAt(); !ok || x != 5 || y != 1 {
		t.Fatalf("auto with a host cursor: %d,%d %v", x, y, ok)
	}
	if got := f.Buf.At(5, 1).Rune; got == uint32(f.Glyph.Caret) {
		t.Fatal("auto with a host cursor also drew a caret")
	}
	in.Cursor = ui.CursorDrawn
	if _, _, ok := draw(&in, true).CursorAt(); ok {
		t.Fatal("drawn mode asked for the terminal cursor")
	}
	in.Cursor = ui.CursorTerminal
	in.CursorStyle = ui.CursorStyle{Shape: ui.ShapeBar, Blink: ui.BlinkOff}
	f = draw(&in, false)
	if _, _, ok := f.CursorAt(); !ok || f.CursorStyleAt() != in.CursorStyle {
		t.Fatalf("terminal mode: ok %v style %+v", ok, f.CursorStyleAt())
	}
	f = textFrame(30, 3, token.TrueColor)
	f.HostCursor = true
	in.Draw(f, r, 0)
	if _, _, ok := f.CursorAt(); ok {
		t.Fatal("a field without focus asked for the cursor")
	}
}

func TestCaretShapes(t *testing.T) {
	r := cell.Rect{X: 1, Y: 1, W: 20, H: 1}
	const bar, block, line = 0, 1, 2
	for _, tc := range []struct {
		shape ui.CursorShape
		caret int
		want  int
	}{
		{ui.ShapeDefault, 3, bar},
		{ui.ShapeBar, 3, bar},
		{ui.ShapeBlock, 3, block},
		{ui.ShapeUnderline, 3, line},
		{ui.ShapeDefault, 1, block},
		{ui.ShapeBlock, 1, block},
		{ui.ShapeBar, 1, line},
		{ui.ShapeUnderline, 1, line},
	} {
		in := Input{Cursor: ui.CursorDrawn, CursorStyle: ui.CursorStyle{Shape: tc.shape}}
		in.SetValue("abc")
		in.SetCaret(tc.caret)
		f := textFrame(30, 3, token.TrueColor)
		in.Draw(f, r, token.Focused)
		c := f.Buf.At(2+tc.caret, 1)
		st, plain := f.Buf.Tab.StyleOf(c.Style), f.Buf.Tab.StyleOf(f.Buf.At(2, 1).Style)
		var got int
		switch {
		case rune(c.Rune) == f.Glyph.Caret:
			got = bar
		case st.Underline == cell.SingleUnderline:
			got = line
		case st.Bg != plain.Bg:
			got = block
		default:
			got = -1
		}
		if got != tc.want {
			t.Errorf("shape %d, caret %d: drew kind %d, want %d", tc.shape, tc.caret, got, tc.want)
		}
	}
}

func TestCaretBlink(t *testing.T) {
	r := cell.Rect{X: 1, Y: 1, W: 20, H: 3}
	ta := NewTextarea()
	ta.Cursor = ui.CursorDrawn
	ta.CursorStyle.Blink = ui.BlinkOn
	ta.SetValue("abc")
	at := func(d time.Duration) (bool, time.Time) {
		f := textFrame(30, 5, token.TrueColor)
		f.Begin(time.Unix(0, 0).Add(d))
		ta.Draw(f, r, token.Focused)
		wake, _, ok := f.End()
		if !ok {
			t.Fatalf("a blinking caret at %v asked for no frame", d)
		}
		_, col := ta.CaretRow()
		return f.Buf.At(2+col, 1).Rune == uint32(f.Glyph.Caret), wake
	}
	if on, wake := at(0); !on || wake != time.Unix(0, 0).Add(blinkHalf) {
		t.Fatalf("at 0: on %v, wake %v", on, wake)
	}
	if on, _ := at(blinkHalf + time.Millisecond); on {
		t.Fatal("the caret shows in the second half of a blink")
	}
	ta.Key("x", "x")
	if on, _ := at(blinkHalf + 2*time.Millisecond); !on {
		t.Fatal("an edit does not show the caret again")
	}
	ta.CursorStyle.Blink = ui.BlinkDefault
	f := textFrame(30, 5, token.TrueColor)
	ta.Draw(f, r, token.Focused)
	if _, _, ok := f.End(); ok {
		t.Fatal("a steady caret asked for a frame")
	}
}

func TestPasteKey(t *testing.T) {
	var in Input
	if a := typeKeys(&in, "ctrl+v"); a.Kind != ui.Paste {
		t.Fatalf("input ctrl+v: %+v", a)
	}
	ta := NewTextarea()
	if a := typeKeys(ta, "super+v"); a.Kind != ui.Paste {
		t.Fatalf("textarea super+v: %+v", a)
	}
	ta.Update(ui.Event{Kind: ui.PasteEvent, Text: "pasted"})
	if ta.Value() != "pasted" {
		t.Fatalf("paste event: %q", ta.Value())
	}
	if a := typeKeys(ta, "ctrl+a", "ctrl+x"); a.Kind != ui.Cut || a.Text != "pasted" || ta.Value() != "" {
		t.Fatalf("ctrl+a then ctrl+x: %+v %q", a, ta.Value())
	}
}

// TestPaletteEdits edits the search field with the keys of an Input, and
// keeps the list keys for the list.
func TestPaletteEdits(t *testing.T) {
	p := newPalette()
	typeText(p, "them")
	p.Update(ui.Key("left"))
	p.Update(ui.Key("left"))
	typeText(p, "X")
	if p.Query() != "thXem" {
		t.Fatalf("typing at the caret: %q", p.Query())
	}
	if a := p.Update(ui.Key("ctrl+z")); a.Kind != ui.Change || p.Query() != "them" {
		t.Fatalf("ctrl+z: %+v %q", a, p.Query())
	}
	p.Update(ui.Key("ctrl+a"))
	if a := p.Update(ui.Key("ctrl+c")); a.Kind != ui.Copy || a.Text != "them" {
		t.Fatalf("ctrl+a then ctrl+c: %+v", a)
	}
	typeText(p, "new")
	if p.Query() != "new" {
		t.Fatalf("typing over a selection: %q", p.Query())
	}
	if a := p.Update(ui.Key("ctrl+v")); a.Kind != ui.Paste {
		t.Fatalf("ctrl+v: %+v", a)
	}
	p.Update(ui.Event{Kind: ui.PasteEvent, Text: " win"})
	if p.Query() != "new win" {
		t.Fatalf("paste: %q", p.Query())
	}
	p.Update(ui.Key("ctrl+a"))
	p.Update(ui.Key("backspace"))
	if p.Query() != "" {
		t.Fatalf("select all and backspace: %q", p.Query())
	}
	p.Update(ui.Key("end"))
	if p.Current() != 2 {
		t.Fatalf("end with an empty query moves the list: current %d", p.Current())
	}
	p.Update(ui.Key("home"))
	if p.Current() != 0 {
		t.Fatalf("home with an empty query moves the list: current %d", p.Current())
	}

	f := overlayFrame(token.TrueColor)
	f.HostCursor = true
	typeText(p, "theme")
	p.Update(ui.Key("shift+left"))
	p.Draw(f, f.Rect())
	if _, _, ok := f.CursorAt(); !ok {
		t.Fatal("the palette did not ask for the terminal cursor")
	}
	p.Cursor = ui.CursorDrawn
	f.Begin(t0)
	p.Draw(f, f.Rect())
	if _, _, ok := f.CursorAt(); ok {
		t.Fatal("a drawn palette caret asked for the terminal cursor")
	}
}
