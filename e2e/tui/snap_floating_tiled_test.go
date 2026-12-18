package tuie2e

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSnapCornerMovesAFloatingPaneWithTilingOn is #2647: a pane floated out
// of a tiled workspace snaps to a corner. The tiler does not own its
// rectangle, so the corner keys move it. Before, they only said that corner
// snapping needs tiling off.
//
// Negative control: with the snap handlers refusing whenever tiling is on, the
// floating pane keeps the rectangle it had when it floated, and the test fails
// at "after the corner key".
func TestSnapCornerMovesAFloatingPaneWithTilingOn(t *testing.T) {
	base := t.TempDir()
	const name = "snapfloat"
	term := masterSession(t, base, name, "", 2)
	dir := artifactDir(t)

	sendKeys(t, term, tuitest.Ctrl('b'), "t", "f")
	var tiled winRect
	floated := waitForShape(t, base, name, 2, "after floating the focused pane", func(rects []winRect) error {
		for _, r := range rects {
			if r.Width > tiled.Width {
				tiled = r
			}
		}
		for _, r := range rects {
			if r.ID != tiled.ID && geomOverlap(r, tiled) {
				return nil
			}
		}
		return fmt.Errorf("no pane floats over the tiled pane yet")
	})
	saveArtifact(t, term, dir, "floated")
	var float winRect
	for _, r := range floated {
		if r.ID != tiled.ID {
			float = r
		}
	}

	sendKeys(t, term, tuitest.Ctrl('b'), "L", "4")
	waitForShape(t, base, name, 2, "after the corner key", func(rects []winRect) error {
		for _, r := range rects {
			if r.ID != float.ID {
				continue
			}
			if r.X+r.Width != tiled.X+tiled.Width || r.Y+r.Height != tiled.Y+tiled.Height {
				return fmt.Errorf("the floating pane is at (%d,%d) %dx%d, not in the bottom-right corner of (%d,%d) %dx%d",
					r.X, r.Y, r.Width, r.Height, tiled.X, tiled.Y, tiled.Width, tiled.Height)
			}
			if r.Width*3 > tiled.Width*2 || r.Height*3 > tiled.Height*2 {
				return fmt.Errorf("the floating pane is %dx%d, not a quarter of %dx%d", r.Width, r.Height, tiled.Width, tiled.Height)
			}
			return nil
		}
		return fmt.Errorf("the floating pane %s is gone", float.ID)
	})
	saveArtifact(t, term, dir, "snapped")
}
