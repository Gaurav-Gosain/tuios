package tea

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func speedTheme() *token.Fitted {
	return token.MustDerive(token.Seeds{Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7")}).Fit(token.TrueColor)
}

func fillRichHost(h *Host) {
	now := time.Unix(1000, 0)
	h.Draw(now, func(f *ui.Frame) {
		f.FillSlot(f.Rect(), ui.Surface, 0)
		s1 := f.Style(ui.TextInk, 0)
		s2 := f.Style(ui.TextMuted, 0)
		s3 := f.Style(ui.TextTone, 0)
		for y := range f.Buf.H {
			f.Text(2, y, "row label", s1, 20)
			f.Text(24, y, "some secondary description text for this row", s2, 60)
			f.Text(90, y, "status ok", s3, 20)
		}
	})
}

// BenchmarkHostEncodeNoChange measures Host.encode on an unchanged 200x50 buffer.
func BenchmarkHostEncodeNoChange(b *testing.B) {
	h := NewHost(200, 50, speedTheme())
	fillRichHost(h)
	b.ReportAllocs()
	for b.Loop() {
		h.Frame.Buf.TouchAll()
		h.encode(h.Frame.Buf)
		h.Frame.Buf.ClearDirty()
	}
}

// BenchmarkHostEncodeOneCell measures Host.encode when a single cell changes.
func BenchmarkHostEncodeOneCell(b *testing.B) {
	h := NewHost(200, 50, speedTheme())
	fillRichHost(h)
	st := h.Frame.Style(ui.TextInk, 0)
	flip := false
	b.ReportAllocs()
	for b.Loop() {
		r := uint32('A')
		if flip {
			r = 'B'
		}
		flip = !flip
		h.Frame.Buf.Set(10, 10, cell.Cell{Rune: r, Style: st, Width: 1})
		h.encode(h.Frame.Buf)
		h.Frame.Buf.ClearDirty()
	}
}

// BenchmarkHostEncodeFull measures a full 200x50 encode after table reset.
func BenchmarkHostEncodeFull(b *testing.B) {
	h := NewHost(200, 50, speedTheme())
	fillRichHost(h)
	b.ReportAllocs()
	for b.Loop() {
		h.drawn = false
		h.encode(h.Frame.Buf)
	}
}
