package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// TestSignsShareTheirPictures: the signs of agents at work come at different
// times, and the screen draws no more pictures for many than for one.
func TestSignsShareTheirPictures(t *testing.T) {
	more := ui.NewSignal(0)
	tt := ui.NewTester(func() {
		breathes(8, tone.Work)
		ui.For(func() []int { return []int{1, 2, 3, 4}[:more.Get()] }, func(n int) int { return n }, func(n int) {
			if n == 4 {
				ring(18, tone.Work)
				return
			}
			breathes(8, tone.Work)
		})
	}, 200, 200)
	defer tt.Close()
	for n, most := range []int{10, 10, 10, 10, 20} {
		more.Set(n)
		tt.Advance(time.Duration(13+7*n) * time.Millisecond)
		tt.Advance(time.Second)
		before := tt.Stats().Frames
		tt.Advance(3 * time.Second)
		if got := tt.Stats().Frames - before; got < most*3-3 || got > most*3+3 {
			t.Errorf("%d signs draw %d pictures in 3 s, not %d", n+1, got, most*3)
		}
	}
}
