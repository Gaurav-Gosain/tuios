package phonetest

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

var barKeys = []string{"Stop", "Mode", "Esc", "Tab", "Ctrl", "Left", "Up", "Down", "Right", "Alt", "^C", "Home", "End", "PgUp", "PgDn", "Inbox"}

// Reach swipes the pages of the key bar until the key with this name is in sight.
func Reach(tt *ui.Tester, name string, pass func(time.Duration)) {
	if !slices.Contains(barKeys, name) || name == "Mode" || name == "Stop" {
		return
	}
	for i := range 6 {
		actions, on := tt.AccessNamed("Actions")
		key, ok := tt.AccessNamed(name)
		end, k := actions.Bounds, key.UnclippedBounds
		for _, pinned := range []string{"Mode", "Stop"} {
			if button, found := tt.AccessNamed(pinned); found && button.Bounds.Y >= end.Y && button.Bounds.W > 0 {
				end.X = min(end.X, button.Bounds.X)
			}
		}
		mid := end.Y + end.H/2
		bottom := end.Y + end.H
		if keyboard, found := tt.AccessNamed("Keyboard"); found {
			bottom = max(bottom, keyboard.Bounds.Y+keyboard.Bounds.H)
		}
		if !on || ok && (bottom <= k.Y || end.Y >= k.Y+k.H || k.X >= 0 && k.X+k.W <= end.X+1) {
			return
		}
		at, by := ui.Point{X: end.X * 0.8, Y: mid}, -end.X*0.06
		if ok && k.X < 0 || !ok && i > 2 {
			at.X, by = end.X*0.2, -by
		}
		tt.Touch(1, ui.TouchBegan, at)
		tt.FingerDown(at)
		for range 10 {
			at.X += by
			pass(16 * time.Millisecond)
			tt.Touch(1, ui.TouchMoved, at)
			tt.FingerMove(at)
		}
		pass(200 * time.Millisecond)
		tt.Touch(1, ui.TouchEnded, at)
		tt.FingerUp(at)
		pass(600 * time.Millisecond)
	}
}
