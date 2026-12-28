package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestScrollingSwapAnimatesBetweenUnequalSlots(t *testing.T) {
	m := modeOS(t, LayoutModeScrolling, false, 2, 2, 160, 48)
	sl := m.GetOrCreateScrollingLayout()
	sl.Columns[0].FixedWidth = 46
	sl.Columns[1].FixedWidth = 74
	m.scrollingSetPositionsInstant()
	a, b := m.Windows[0], m.Windows[1]
	left, right := a.X, b.X
	m.Settings.Motion = config.MotionFull
	if err := m.SwapWindowsByID(a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	first, second := m.snapInFlight(a), m.snapInFlight(b)
	if first == nil || second == nil || first.StartX != left || first.EndX != right ||
		second.StartX != right || second.EndX != left || first.StartWidth != 46 || first.EndWidth != 74 {
		t.Fatalf("wrong swap animations: %+v and %+v", first, second)
	}
	first.UpdateAt(first.StartTime.Add(first.Duration / 4))
	second.UpdateAt(second.StartTime.Add(second.Duration / 4))
	if a.X <= left || a.X >= right || b.X <= left || b.X >= right {
		t.Fatalf("no intermediate position between %d and %d: %d, %d", left, right, a.X, b.X)
	}
	m.CompleteAllAnimations()
	m.TileAllWindows()
	m.CompleteAllAnimations()
	if a.X != right || b.X != left || a.Width != 74 || b.Width != 46 || m.GetFocusedWindow() != a || sl.FocusedCol != 1 {
		t.Fatalf("after retile: x=%d,%d widths=%d,%d focus=%d", a.X, b.X, a.Width, b.Width, sl.FocusedCol)
	}
}

func TestScrollingSwapRevealsFocusedPane(t *testing.T) {
	for _, zoom := range []int{0, 95, 100} {
		m := modeOS(t, LayoutModeScrolling, false, 0, 4, 120, 40)
		a, b := m.Windows[0], m.Windows[3]
		if b.X < m.PaneWidth() {
			t.Fatal("the last pane must start out of view")
		}
		if zoom != 0 {
			m.Settings.ZoomSize = zoom
			zoomAndSettle(m, 0)
		}
		if err := m.SwapWindowsByID(b.ID, a.ID); err != nil {
			t.Fatal(err)
		}
		m.CompleteAllAnimations()
		if a.Zoomed != (zoom != 0) || m.GetFocusedWindow() != a || a.X < m.PaneLeft() || a.X+a.Width > m.PaneLeft()+m.PaneWidth() {
			t.Fatalf("zoom %d: focused pane at %d, width %d, zoomed %v", zoom, a.X, a.Width, a.Zoomed)
		}
		if zoom != 0 {
			m.ToggleZoom()
		}
		m.TileAllWindows()
		m.CompleteAllAnimations()
		if b.X >= 0 || a.X <= m.Windows[2].X || a.X+a.Width > m.PaneWidth() {
			t.Fatalf("zoom %d: swapped panes at %d and %d after retile", zoom, a.X, b.X)
		}
	}
}

func TestScrollingSwapRefusesInactiveStrip(t *testing.T) {
	for _, mode := range []string{LayoutModeBSP, LayoutModeMasterStack} {
		m := modeOS(t, mode, false, 0, 3, 120, 40)
		focused, a, b := m.Windows[0], m.Windows[1], m.Windows[2]
		a.Workspace, b.Workspace = 2, 2
		m.WorkspaceLayoutMode = map[int]string{1: mode, 2: LayoutModeScrolling}
		if err := m.SwapWindowsByID(a.ID, b.ID); err == nil {
			t.Errorf("%s accepted a swap on an inactive strip", mode)
		}
		if m.CurrentWorkspace != 1 || m.GetFocusedWindow() != focused || m.Windows[1] != a || m.Windows[2] != b {
			t.Errorf("%s changed the workspace, focus or pane order", mode)
		}
	}
}
