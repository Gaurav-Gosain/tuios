package kit

import (
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func benchDraw(b *testing.B, draw func(f *ui.Frame, now time.Time)) {
	f := overlayFrame(token.TrueColor)
	now := t0.Add(time.Second)
	for range 3 {
		f.Begin(now)
		draw(f, now)
		f.End()
	}
	b.ReportAllocs()
	for b.Loop() {
		f.Begin(now)
		draw(f, now)
		f.End()
	}
}

func BenchmarkDialogDraw(b *testing.B) {
	d := newDialog()
	benchDraw(b, func(f *ui.Frame, _ time.Time) { d.Draw(f, f.Rect()) })
}

func BenchmarkDialogOpening(b *testing.B) {
	d := newDialog()
	benchDraw(b, func(f *ui.Frame, now time.Time) {
		d.Open(now.Add(-40 * time.Millisecond))
		d.Draw(f, f.Rect())
	})
}

func BenchmarkMenuDraw(b *testing.B) {
	m := newMenu()
	m.Cursor = 1
	m.Update(ui.Key("right"))
	benchDraw(b, func(f *ui.Frame, _ time.Time) { m.Draw(f, f.Rect()) })
}

func BenchmarkSelectDraw(b *testing.B) {
	s := &Select{ID: 40, Options: []string{"opus", "sonnet", "haiku"}}
	r := cell.Rect{X: 2, Y: 2, W: 30, H: 1}
	benchDraw(b, func(f *ui.Frame, _ time.Time) {
		s.Draw(f, r)
		if !s.IsOpen() {
			s.Open()
		}
		s.DrawMenu(f, f.Rect())
	})
}

func BenchmarkPaletteDraw(b *testing.B) {
	p := newPalette()
	p.Recent = []int{3}
	p.SetQuery("the")
	benchDraw(b, func(f *ui.Frame, _ time.Time) { p.Draw(f, f.Rect()) })
}

func BenchmarkToastsDraw(b *testing.B) {
	var ts Toasts
	for i := range 3 {
		ts.Push(t0, Toast{Title: "note", Body: "the build is done", Action: "Open", ActionKey: "o", ID: i, For: -1})
	}
	benchDraw(b, func(f *ui.Frame, _ time.Time) { ts.Draw(f, f.Rect()) })
}

func BenchmarkTipDraw(b *testing.B) {
	var tip Tip
	tip.Point(t0, 5, 20, 10)
	at := cell.Rect{X: 18, Y: 10, W: 6, H: 1}
	benchDraw(b, func(f *ui.Frame, _ time.Time) { tip.Draw(f, at, "Close the window and end its process") })
}
