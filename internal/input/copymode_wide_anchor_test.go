package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"tuios.dev/vt"
)

func TestWideSelectionAfterVerticalMotion(t *testing.T) {
	for _, tc := range []struct {
		name, text, want string
		reverse          bool
	}{
		{"start", "界z", "界", false},
		{"last", "界", "界", false},
		{"history", "界", "界", false},
		{"reverse", "界", "界\nab", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := vt.NewWithScrollback(4, 2, 10)
			defer v.Close()
			text := tc.text + "\r\nab"
			if tc.name == "history" {
				text += "\r\ncd"
			}
			if _, err := v.Write([]byte(text)); err != nil {
				t.Fatal(err)
			}
			w := &terminal.Window{Terminal: v, Tiled: true, Width: 4, Height: 2}
			w.EnterCopyMode()
			cm := w.CopyMode
			cm.CursorX, cm.CursorY = 1, 1-w.ScrollbackLen()
			if tc.reverse {
				enterVisualChar(cm, w)
			}
			moveUp(cm, w)
			if tc.reverse {
				updateVisualEnd(cm, w)
			} else {
				enterVisualChar(cm, w)
			}
			w.RecordScrollAnchor()
			if cm.VisualEnd != (terminal.Position{}) || !tc.reverse && cm.VisualStart != (terminal.Position{}) {
				t.Errorf("selection %v..%v misses the leading cell of 界", cm.VisualStart, cm.VisualEnd)
			}
			if got, read := windowSelection(w); read != nil || got != tc.want {
				t.Errorf("selected %q, want %q", got, tc.want)
			}
		})
	}
}
