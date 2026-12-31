package app

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func scrollingWorkspacesOS(t *testing.T, panes ...int) *OS {
	t.Helper()
	m := sidebarTestOS(t, 200, 40, "left")
	m.AutoTiling = true
	m.UseScrollingLayout = true
	m.sessionLayoutMode = LayoutModeScrolling
	m.NumWorkspaces = 9
	m.Windows = nil
	for i, ws := range panes {
		m.Windows = append(m.Windows, &terminal.Window{
			ID: fmt.Sprintf("p%d", i+1), Width: 80, Height: 30, Workspace: ws,
		})
	}
	m.FocusedWindow = 0
	m.TileAllWindows()
	m.CompleteAllAnimations()
	return m
}

// TestAPaneMovedToAnotherWorkspaceLeavesItsStrip is issue #3179: five panes
// on a scrolling workspace, the second moved to workspace 2 and the fourth to
// workspace 3. Focus right from the first pane went to the second on
// workspace 2, and the strip kept an empty slot where each moved pane was.
//
// Negative control: dropping the scrollingMoveWindow calls from the two move
// functions in workspace.go makes both subtests fail.
func TestAPaneMovedToAnotherWorkspaceLeavesItsStrip(t *testing.T) {
	for _, follow := range []bool{false, true} {
		t.Run(fmt.Sprintf("follow=%v", follow), func(t *testing.T) {
			m := scrollingWorkspacesOS(t, 1, 1, 1, 1, 1)
			slotX := []int{m.Windows[0].X, m.Windows[1].X, m.Windows[2].X}
			for _, mv := range []struct{ pane, ws int }{{1, 2}, {3, 3}} {
				m.FocusWindow(mv.pane)
				if follow {
					m.MoveWindowToWorkspaceAndFollow(mv.pane, mv.ws)
					m.SwitchToWorkspace(1)
				} else {
					m.MoveWindowToWorkspace(mv.pane, mv.ws)
				}
			}
			m.CompleteAllAnimations()

			sl := m.GetOrCreateScrollingLayout()
			for _, gone := range []int{1, 3} {
				if sl.HasWindow(m.GetWindowIntID(m.Windows[gone].ID)) {
					t.Errorf("workspace 1's strip still holds %s, which moved to workspace %d", m.Windows[gone].ID, m.Windows[gone].Workspace)
				}
			}
			for slot, pane := range []int{0, 2, 4} {
				if got := m.Windows[pane].X; got != slotX[slot] {
					t.Errorf("%s sits at x=%d, want x=%d: the strip did not close the gap", m.Windows[pane].ID, got, slotX[slot])
				}
			}

			m.FocusWindow(0)
			for _, want := range []int{2, 4} {
				m.ScrollingFocusRight()
				if m.CurrentWorkspace != 1 || m.FocusedWindow != want {
					t.Fatalf("focus right went to pane %d on workspace %d, want %s on workspace 1", m.FocusedWindow, m.CurrentWorkspace, m.Windows[want].ID)
				}
			}
		})
	}
}

// TestAPaneMovedIntoAWorkspaceJoinsItsStrip is the other side of #3179: a
// pane moved onto a workspace whose strip is already built is laid out there
// and can be walked to.
//
// Negative control: dropping the scrollingMoveWindow calls from the two move
// functions in workspace.go makes it fail.
func TestAPaneMovedIntoAWorkspaceJoinsItsStrip(t *testing.T) {
	m := scrollingWorkspacesOS(t, 1, 1, 2)
	m.SwitchToWorkspace(2)
	m.SwitchToWorkspace(1)
	m.CompleteAllAnimations()

	m.MoveWindowToWorkspace(1, 2)
	m.SwitchToWorkspace(2)
	m.CompleteAllAnimations()

	moved := m.Windows[1]
	rect, ok := m.GetOrCreateScrollingLayout().ComputePositions(m.ScrollingViewWidth(), m.PaneHeight(), m.PaneTop())[m.GetWindowIntID(moved.ID)]
	if !ok {
		t.Fatalf("workspace 2's strip has no column for %s", moved.ID)
	}
	if want := rect.X + m.PaneLeft(); moved.X != want {
		t.Errorf("%s sits at x=%d, want its column at x=%d", moved.ID, moved.X, want)
	}

	m.FocusWindow(2)
	m.ScrollingFocusRight()
	if m.CurrentWorkspace != 2 || m.FocusedWindow != 1 {
		t.Errorf("focus right went to pane %d on workspace %d, want %s on workspace 2", m.FocusedWindow, m.CurrentWorkspace, moved.ID)
	}
}

func TestSendFirstTileSizesItBeforeSwitch(t *testing.T) {
	for _, mode := range []string{LayoutModeBSP, LayoutModeMasterStack, LayoutModeScrolling} {
		t.Run(mode, func(t *testing.T) {
			m := scrollingWorkspacesOS(t, 1, 1)
			w := newTestWindow(t, "sent", 42, 11)
			var cols, rows int
			w.DaemonResizeFunc = func(c, r int) error {
				cols, rows = c, r
				return nil
			}
			w.Workspace = 1
			m.Windows[1] = w
			m.WorkspaceLayoutMode = map[int]string{2: mode}
			m.MoveWindowToWorkspace(1, 2)
			before := [4]int{w.X, w.Y, w.Width, w.Height}
			if c, r := terminal.ContentSize(w.Width, w.Height, w.Tiled); c != cols || r != rows {
				t.Errorf("guest got %dx%d, want %dx%d", cols, rows, c, r)
			}
			if m.CurrentWorkspace != 1 || w.Workspace != 2 || w.Height != m.PaneHeight() || w.Width <= 42 {
				t.Fatalf("sent pane on workspace %d has bounds %v", w.Workspace, before)
			}
			m.SwitchToWorkspace(2)
			m.CompleteAllAnimations()
			if after := [4]int{w.X, w.Y, w.Width, w.Height}; after != before {
				t.Errorf("bounds changed from %v to %v on switch", before, after)
			}
		})
	}
}
