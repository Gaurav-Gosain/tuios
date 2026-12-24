//go:build mygo0

package phone

import (
	"testing"
	"time"
)

// TestKeyBarKeepsTheKeyboard: no part of a touch on the key bar tells the
// system that typing ended, which is what hides the keyboard. Only the
// keyboard key ends it.
func TestKeyBarKeepsTheKeyboard(t *testing.T) {
	for _, size := range [][2]int{{393, 852}, {1280, 800}} {
		f := shell(t, 20, 50)
		f.tt.SetSize(size[0], size[1])
		f.rest()
		typing := func(when, key string, want bool) {
			t.Helper()
			if on, _ := f.tt.TextInputActive(); on != want {
				t.Fatalf("%d wide, %s, %s: the pane takes text %v", size[0], key, when, on)
			}
		}
		touch := func(key string, want bool) {
			t.Helper()
			at, ok := f.tt.Access(key)
			if !ok {
				t.Fatalf("no key %s: %q", key, f.tt.Texts())
			}
			f.x, f.y = at.Bounds.X+at.Bounds.W/2, at.Bounds.Y+at.Bounds.H/2
			f.tt.FingerDown(f.x, f.y)
			if want {
				typing("the finger is down", key, true)
			}
			for range 6 {
				f.tt.Advance(16 * time.Millisecond)
				f.tt.Frame()
				if want {
					typing("the finger holds", key, true)
				}
			}
			f.tt.FingerUp(f.x, f.y)
			for range 6 {
				f.tt.Frame()
				if want {
					typing("the finger lifted", key, true)
				}
			}
			typing("at the end", key, want)
		}
		f.x, f.y = float32(size[0])/2, 300
		f.tap()
		typing("a tap on the pane", "", true)
		f.tt.SetInsets(24, 0, 300, 0)
		f.rest()
		keys := []string{"esc", "tab", "ctrl", "ctrl", "alt", "alt", "Actions", "Paste", "Actions", "Prefix", "Back to the actions", "Prefix", "Zoom", "Actions", "Actions"}
		if size[0] < barMiddle {
			keys = append(keys, "Arrows")
		}
		for _, key := range append(keys, "left", "right", "up", "down") {
			touch(key, true)
		}
		touch("Keyboard", false)
		f.tt.SetInsets(24, 0, 16, 0)
		f.rest()
		touch("esc", false)
		click(t, f.tt, "Keyboard")
		typing("the key opens it again", "Keyboard", true)
	}
}
