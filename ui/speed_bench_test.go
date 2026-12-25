package ui

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/token"
)

func benchFrame(w, h int) *Frame {
	th := token.MustDerive(token.Seeds{Ground: token.Hex("#1a1b26"), Ink: token.Hex("#c0caf5"), Accent: token.Hex("#bb9af7")}).Fit(token.TrueColor)
	f := NewFrame(w, h, th)
	f.Begin(time.Unix(1000, 0))
	return f
}

// BenchmarkFrameTextASCII measures drawing an 80-byte ASCII line with Frame.Text.
func BenchmarkFrameTextASCII(b *testing.B) {
	f := benchFrame(200, 50)
	st := f.Style(TextInk, 0)
	line := "The quick brown fox jumps over the lazy dog while drawing terminal cells fast!!"
	b.ReportAllocs()
	for b.Loop() {
		f.Text(10, 10, line, st, 80)
	}
}

// BenchmarkFrameTextCutASCII measures drawing an 80-byte ASCII line with Frame.TextCut.
func BenchmarkFrameTextCutASCII(b *testing.B) {
	f := benchFrame(200, 50)
	st := f.Style(TextInk, 0)
	line := "The quick brown fox jumps over the lazy dog while drawing terminal cells fast!!"
	b.ReportAllocs()
	for b.Loop() {
		f.TextCut(10, 10, line, st, 80)
	}
}

// BenchmarkFrameLips measures drawing top and bottom card lips.
func BenchmarkFrameLips(b *testing.B) {
	f := benchFrame(200, 50)
	r := cell.Rect{X: 10, Y: 5, W: 80, H: 20}
	b.ReportAllocs()
	for b.Loop() {
		f.Lips(r, token.Surface)
	}
}

// BenchmarkFrameScrim measures dimming a 200x50 frame with Frame.Scrim.
func BenchmarkFrameScrim(b *testing.B) {
	f := benchFrame(200, 50)
	f.FillSlot(f.Rect(), Surface, 0)
	f.Scrim(f.Rect())
	b.ReportAllocs()
	for b.Loop() {
		f.FillSlot(f.Rect(), Surface, 0)
		f.Scrim(f.Rect())
	}
}

// BenchmarkFrameBeginRegions measures Begin and adding 40 hit regions at 200x50.
func BenchmarkFrameBeginRegions(b *testing.B) {
	f := benchFrame(200, 50)
	now := time.Unix(1000, 0)
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(now)
		f.Region(hit.Region{ID: 1, Rect: f.Rect(), Kind: hit.Area})
		for i := range 40 {
			f.Region(hit.Region{ID: hit.ID(i + 2), Rect: cell.Rect{X: 2, Y: i, W: 196, H: 1}, Kind: hit.Row})
		}
		f.End()
	}
}
