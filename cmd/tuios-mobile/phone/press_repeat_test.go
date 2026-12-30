package phone

import (
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestSecondPressKeepsItsFeedback(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		tt := ui.NewTesterWith(func() {
			tap("Again", func() {}).Style(s.Size(s.Px(64)))
		}, 160, 160, ui.TesterOptions{ReduceMotion: reduced})
		tt.Advance(time.Second)
		bounds := func() ui.Rect {
			i, ok := tt.AccessNamed("Again")
			if !ok {
				t.Fatal("The test button is missing.")
			}
			return i.Bounds
		}
		before := bounds()
		pt := before.Center()
		tt.FingerDown(pt)
		tt.FingerUp(pt)
		tt.Advance(32 * time.Millisecond)
		tt.FingerDown(pt)
		tt.Advance(120 * time.Millisecond)
		down := bounds()
		if reduced && down != before || !reduced && down.W > before.W-3 {
			t.Errorf("reduced motion %t, button changed from %v to %v", reduced, before, down)
		}
		tt.FingerUp(pt)
		tt.Advance(time.Second)
		if after := bounds(); after != before {
			t.Errorf("button stayed at %v instead of %v", after, before)
		}
		tt.Close()
	}
}
