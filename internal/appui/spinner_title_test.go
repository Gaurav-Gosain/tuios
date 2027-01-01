package appui

import (
	"testing"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestSpinnerFramesReadNothing: an agent that draws a spinner in its title makes
// the app read its lists for the title, and not for each frame.
func TestSpinnerFramesReadNothing(t *testing.T) {
	changed := 0
	mobile := NewMobileModel(nil, func() { changed++ })
	plain := NewModel(nil, nil)
	step := func(typ, title string, reads bool) {
		t.Helper()
		ev := dc.Event{Type: typ, Session: "s", Window: "w", Title: title}
		mark, drew := mobile.State().PanesMark("s"), changed
		if got := mobile.Apply(ev) != 0; got != reads {
			t.Errorf("%s %q: the phone reads: %v", typ, title, got)
		}
		if got := mobile.State().PanesMark("s") != mark; got != reads {
			t.Errorf("%s %q: the phone reads the panes: %v", typ, title, got)
		}
		if got := changed != drew; got != reads {
			t.Errorf("%s %q: the phone draws: %v", typ, title, got)
		}
		if got := plain.Apply(ev); got != reads {
			t.Errorf("%s %q: the model reads: %v", typ, title, got)
		}
	}
	step(dc.EventWindowRetitled, "⠂ Fix it", true)
	step(dc.EventWindowRetitled, "⠐ Fix it", false)
	step(dc.EventWindowRetitled, "✳ Fix it", true)
	step(dc.EventWindowRetitled, "⠐ Fix it", true)
	step(dc.WatchUp, "", true)
	step(dc.EventWindowRetitled, "⠂ Fix it", true)
	step(dc.EventWindowClosed, "", true)
	step(dc.EventWindowRetitled, "⠂ Fix it", true)
}
