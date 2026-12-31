package phone_test

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

func TestFinishFromReview(t *testing.T) {
	r := theBoard(t, smallPages[0].device)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	r.in("Review", "Keep the theme after a reload")
	changes := r.starts("See changes: Keep the theme").UnclippedBounds
	if changes.Y+changes.H > r.box("Home").Y-8 {
		t.Errorf("See changes at %v touches the tabs.", changes)
	}
	if err := r.Click("Finish: Keep the theme after a reload"); err != nil {
		t.Fatal(err)
	}
	r.shows("Moved to Finished")
	r.tap("Undo")
	r.until("the card returns", func() bool { return r.did("set-task-stage") })
}
