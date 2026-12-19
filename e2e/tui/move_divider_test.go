package tuie2e

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestMoveDividerFollowsTheKey is #2004: move_divider_left and
// move_divider_right move the divider between two panes the way of the key,
// whichever pane has the focus, as tmux's resize-pane -L and -R do. The keys
// are pressed on the right pane, then on the left one, and each press is read
// back as the column where the left pane ends.
//
// Negative control: with the actions bound to resize_pane_left_5 and
// resize_pane_right_5, the first press on the right pane narrows it, and the
// divider goes right, so the test fails at "left on the right pane".
func TestMoveDividerFollowsTheKey(t *testing.T) {
	base := t.TempDir()
	const name = "divider"
	term := masterSession(t, base, name, "\n[keybindings.window_management]\nmove_divider_left_5 = [\"f7\"]\nmove_divider_right_5 = [\"f8\"]\n", 2)
	dir := artifactDir(t)

	divider := func(rects []winRect) (int, error) {
		if len(rects) != 2 {
			return 0, fmt.Errorf("%d panes, want 2", len(rects))
		}
		l, r := rects[0], rects[1]
		if r.X < l.X {
			l, r = r, l
		}
		if r.X <= l.X+l.Width-1 || r.X > l.X+l.Width+3 {
			return 0, fmt.Errorf("the panes are not side by side")
		}
		return l.X + l.Width, nil
	}
	at, err := divider(waitForSettledGeometryIn(t, base, name, 2))
	if err != nil {
		t.Fatalf("the opening layout: %v", err)
	}
	saveArtifact(t, term, dir, "before")

	press := func(what string, keys []any, left bool) {
		t.Helper()
		sendKeys(t, term, keys...)
		was := at
		waitForShape(t, base, name, 2, what, func(rects []winRect) error {
			d, err := divider(rects)
			if err != nil {
				return err
			}
			if left && d >= was || !left && d <= was {
				return fmt.Errorf("the divider went from column %d to %d", was, d)
			}
			at = d
			return nil
		})
	}
	press("left on the right pane", []any{"l", tuitest.F7}, true)
	press("right on the right pane", []any{tuitest.F8}, false)
	press("left on the left pane", []any{"h", tuitest.F7}, true)
	press("right on the left pane", []any{tuitest.F8}, false)
	saveArtifact(t, term, dir, "after")
}
