package look

import (
	"math"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

const rowsOverscan = 8

func rows(st *ui.ScrollState, count func() int64, h float32, row func(i int64)) ui.Element {
	win := ui.Current().Size()
	shown := ui.NewMemoFunc(func() []int64 {
		n := count()
		if n <= 0 {
			return nil
		}
		first := max(int64(st.Y()/h)-rowsOverscan, 0)
		last := min(first+int64(math.Ceil(float64(win.Get().Height/h)))+2*rowsOverscan, n)
		out := make([]int64, 0, last-first)
		for i := first; i < last; i++ {
			out = append(out, i)
		}
		return out
	}, func(a, b []int64) bool {
		return len(a) == len(b) && (len(a) == 0 || a[0] == b[0])
	})
	box := ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0))
	box.TrackScroll(st).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Height(func() s.Length { return s.Px(float32(count()) * h) })).Children(func() {
			ui.For(shown, func(i int64) int64 { return i }, func(i int64) {
				ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(float32(i)*h), s.Height(h)).Children(func() {
					row(i)
				})
			})
		})
	})
	return box
}
