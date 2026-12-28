package input

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestScrollingSwapByKeyAndDrop(t *testing.T) {
	o := scrollingColumn(t)
	a, b := o.Windows[0], o.Windows[1]
	top, bottom := a.Y, b.Y
	pressWM(o, "J")
	o.CompleteAllAnimations()
	o.TileAllWindows()
	o.CompleteAllAnimations()
	sl := o.GetOrCreateScrollingLayout()
	if a.Y != bottom || b.Y != top || sl.Columns[0].Active != 1 || o.GetFocusedWindow() != a {
		t.Fatalf("after J: y=%d,%d column=%+v", a.Y, b.Y, sl.Columns[0])
	}

	o.Dragging, a.IsBeingManipulated = true, true
	o.DraggedWindowIndex = o.FocusedWindow
	o.DragStartX, o.DragStartY = a.X, a.Y
	o.TiledX, o.TiledY, o.TiledWidth, o.TiledHeight = a.X, a.Y, a.Width, a.Height
	a.Y = top + 1
	handleMouseRelease(releaseMsg(b.X+b.Width/2, b.Y+b.Height/2), o)
	o.CompleteAllAnimations()
	if a.Y != top || b.Y != bottom || sl.Columns[0].Active != 0 || o.GetFocusedWindow() != a {
		t.Fatalf("after drop: y=%d,%d column=%+v", a.Y, b.Y, sl.Columns[0])
	}
}

func TestScrollingSwapKeyLeavesColumnWidthsInPlace(t *testing.T) {
	o := sideBySide(t, true)
	o.ApplyLayoutModeName(config.LayoutModeScrolling)
	sl := o.GetOrCreateScrollingLayout()
	sl.Columns[0].FixedWidth, sl.Columns[1].FixedWidth = 35, 55
	o.TileAllWindows()
	o.CompleteAllAnimations()
	a, b := o.Windows[0], o.Windows[1]
	pressWM(o, "L")
	o.CompleteAllAnimations()
	if a.X <= b.X || a.Width != 55 || b.Width != 35 || o.GetFocusedWindow() != a {
		t.Fatalf("after L: x=%d,%d widths=%d,%d", a.X, b.X, a.Width, b.Width)
	}
}
