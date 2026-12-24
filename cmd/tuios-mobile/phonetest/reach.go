package phonetest

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// Reach swipes the key bar until the key with this name is in sight.
func Reach(tt *ui.Tester, name string, pass func(time.Duration)) {
	for range 6 {
		key, ok := tt.AccessNamed(name)
		board, on := tt.AccessNamed("Keyboard")
		if !ok || !on {
			return
		}
		k, b := key.Bounds, board.Bounds
		if k.Y < b.Y || k.Y > b.Y+b.H || name == "Keyboard" || k.W > 38 {
			return
		}
		from := float32(0)
		if mode, ok := tt.AccessNamed("Mode"); ok && name != "Stop" && name != "Mode" {
			from = mode.Bounds.X + mode.Bounds.W
		}
		by := (from - b.X) * 0.6
		if k.X < (from+b.X)/2 {
			by = -by
		}
		at := ui.Point{X: b.X - 20, Y: b.Y + b.H/2}
		if by > 0 {
			at.X = from + 20
		}
		tt.Touch(1, ui.TouchBegan, at)
		tt.FingerDown(at)
		for range 10 {
			at.X += by / 10
			pass(16 * time.Millisecond)
			tt.Touch(1, ui.TouchMoved, at)
			tt.FingerMove(at)
		}
		pass(200 * time.Millisecond)
		tt.Touch(1, ui.TouchEnded, at)
		tt.FingerUp(at)
		pass(300 * time.Millisecond)
	}
}
