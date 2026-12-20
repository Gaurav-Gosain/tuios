package ui

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

// TestBlendFadesFills fades a filled card over a canvas. Its fill mixes
// with what was under it, so half way the ground sits between the two, and
// alpha 0 puts the old cells back. Fade, by contrast, leaves fills alone.
func TestBlendFadesFills(t *testing.T) {
	f := NewFrame(20, 4, fitted(t, token.TrueColor))
	f.Begin(time.Now())
	f.FillSlot(f.Rect(), Surface, 0)
	f.Text(1, 1, "under", f.Style(TextInk, 0), 10)
	before := append([]cell.Cell(nil), f.Buf.Row(1)...)
	canvas := f.Theme.Shown(token.Color(f.Buf.Tab.StyleOf(before[10].Style).Bg))

	card := cell.Rect{X: 8, Y: 0, W: 10, H: 3}
	l := f.Layer(card)
	prev := f.On(token.Overlay, 0)
	f.FillSlot(card, Surface, 0)
	f.Text(9, 1, "card", f.Style(TextStrong, 0), 8)
	f.Restore(prev)
	fill := f.Theme.Shown(token.Color(f.Buf.Tab.StyleOf(f.Buf.At(16, 1).Style).Bg))
	f.Blend(l, 0.5)

	mid := f.Theme.Shown(token.Color(f.Buf.Tab.StyleOf(f.Buf.At(16, 1).Style).Bg))
	if d := mid.Lab().L - (canvas.Lab().L+fill.Lab().L)/2; d > 0.01 || d < -0.01 {
		t.Errorf("half way the fill is L %.3f, want between %.3f and %.3f", mid.Lab().L, canvas.Lab().L, fill.Lab().L)
	}

	f.Begin(time.Now())
	f.FillSlot(f.Rect(), Surface, 0)
	f.Text(1, 1, "under", f.Style(TextInk, 0), 10)
	l = f.Layer(card)
	f.FillSlot(card, Surface, token.Selected)
	f.Blend(l, 0)
	for x, c := range f.Buf.Row(1) {
		if c != before[x] {
			t.Fatalf("alpha 0 left cell %d as %+v, want %+v", x, c, before[x])
		}
	}
}

// TestBlendFlatCuts shows the new cells from alpha one half at 16 colours,
// where nothing can mix, and keeps a wide character whole at every alpha.
func TestBlendFlatCuts(t *testing.T) {
	for _, d := range []token.Depth{token.TrueColor, token.Color16} {
		for _, a := range []float64{0.2, 0.45, 0.55, 0.8} {
			f := NewFrame(10, 1, fitted(t, d))
			f.Begin(time.Now())
			f.Text(0, 0, "ab日cd", f.Style(TextInk, 0), 10)
			l := f.Layer(f.Rect())
			f.Text(0, 0, "x日yzw", f.Style(TextStrong, 0), 10)
			f.Blend(l, a)
			row := f.Buf.Row(0)
			for x, c := range row {
				if c.Width == 2 && (x+1 >= len(row) || row[x+1].Width != 0) {
					t.Fatalf("%v at %.2f: wide cell %d lost its right half", d, a, x)
				}
				if c.Width == 0 && (x == 0 || row[x-1].Width != 2) {
					t.Fatalf("%v at %.2f: right half %d has no wide cell", d, a, x)
				}
			}
			if d == token.Color16 {
				want := "ab"
				if a > 0.5 {
					want = "x日"
				}
				if got := f.Buf.String()[:len(want)]; got != want {
					t.Errorf("16 colours at %.2f shows %q, want %q", a, got, want)
				}
			}
		}
	}
}
