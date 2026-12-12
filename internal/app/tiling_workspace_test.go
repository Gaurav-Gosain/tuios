package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// TestRestoreWorkspaceLayoutRoundTripKeepsRetiling simulates two workspace-switch
// saves followed by a restore and confirms auto-retiling stays enabled (the
// workspace is not stuck as custom), which is what previously broke.
func TestRestoreWorkspaceLayoutRoundTripKeepsRetiling(t *testing.T) {
	m := &OS{
		Settings:             config.Global,
		SharedBorders:        config.Global.SharedBorders,
		PaneGap:              config.Global.PaneGap,
		AutoTiling:           true,
		WorkspaceLayouts:     map[int][]WindowLayout{},
		WorkspaceMasterRatio: map[int]float64{},
		WorkspaceHasCustom:   map[int]bool{},
		CurrentWorkspace:     1,
	}

	m.SaveCurrentLayout()
	m.RestoreWorkspaceLayout(1)

	if m.WorkspaceHasCustom[1] {
		t.Error("auto-retiling permanently disabled: workspace 1 marked custom after a plain save/restore round-trip")
	}
}

func twoWorkspaceOS(t *testing.T, shared bool) *OS {
	t.Helper()
	origShared, origAnim := config.Global.SharedBorders, config.Global.Motion
	origStyle, origASCII, origSidebar := config.Global.BorderStyle, config.Global.UseASCIIOnly, config.Global.SidebarEnabled
	config.Global.SharedBorders = shared
	config.Global.Motion = config.MotionNone
	config.Global.BorderStyle = "rounded"
	config.Global.UseASCIIOnly = false
	config.Global.SidebarEnabled = false
	t.Cleanup(func() {
		config.Global.SharedBorders, config.Global.Motion = origShared, origAnim
		config.Global.BorderStyle, config.Global.UseASCIIOnly = origStyle, origASCII
		config.Global.SidebarEnabled = origSidebar
	})

	m := &OS{
		Settings:             config.Global,
		SharedBorders:        config.Global.SharedBorders,
		PaneGap:              config.Global.PaneGap,
		NumWorkspaces:        9,
		CurrentWorkspace:     1,
		WorkspaceFocus:       make(map[int]int),
		WorkspaceLayouts:     make(map[int][]WindowLayout),
		WorkspaceHasCustom:   make(map[int]bool),
		WorkspaceMasterRatio: make(map[int]float64),
		Width:                120,
		Height:               40,
		AutoTiling:           true,
		UseBSPLayout:         true,
		FocusedWindow:        0,
	}
	for i := range 2 {
		w := benchWindow(t, fmt.Sprintf("ws1-%d", i), 120, 40)
		w.Workspace, w.Width, w.Height = 1, 120, 40
		m.Windows = append(m.Windows, w)
	}
	other := benchWindow(t, "ws2-0", 120, 40)
	other.Workspace, other.Width, other.Height = 2, 120, 40
	m.Windows = append(m.Windows, other)

	m.TileAllWindows()
	return m
}

func separatorCarriesFocusColor(t *testing.T, m *OS) bool {
	t.Helper()
	focusColor := theme.BorderFocusedWindow()
	if m.Mode == TerminalMode {
		focusColor = theme.BorderFocusedTerminal()
	}
	want := sgrForeground(focusColor)
	for _, l := range m.renderSeparatorOverlay() {
		if strings.Contains(l.GetContent(), want) {
			return true
		}
	}
	return false
}

// TestTilingToggleOnAnotherWorkspaceKeepsRestingBorders is the reported fault:
// two tiled panes came back from a workspace round-trip with the divider between
// them in the unfocused color while a pane beside it drew a border of its own.
//
// Disabling tiling clears Tiled on every window in the session; enabling it again
// only tiles the workspace that is current. A workspace holding a custom layout
// skips the retile that would otherwise have settled the flag on the way back in,
// so its panes drew boxes inside rectangles whose separator gaps were already
// reserved, and the overlay filled those gaps as well. A pane that is not Tiled
// also contributes no focus perimeter, which is what left the divider in the
// unfocused red beside a focused green pane.
func TestTilingToggleOnAnotherWorkspaceKeepsRestingBorders(t *testing.T) {
	for _, shared := range []bool{true, false} {
		t.Run(fmt.Sprintf("shared-%t", shared), func(t *testing.T) {
			m := twoWorkspaceOS(t, shared)

			m.MarkLayoutCustom()

			m.SwitchToWorkspace(2)
			m.ToggleAutoTiling()
			m.ToggleAutoTiling()
			m.SwitchToWorkspace(1)

			ownBoxes, strayRules, _ := borderAudit(t, m)
			if ownBoxes > 0 && strayRules > 0 {
				t.Errorf("both border systems drew: %d panes boxed and %d separator cells outside every pane",
					ownBoxes, strayRules)
			}

			if shared {
				if ownBoxes != 0 {
					t.Errorf("shared borders on: %d panes drew a box of their own", ownBoxes)
				}
				if strayRules == 0 {
					t.Error("shared borders on: no separator drawn between the two panes")
				}
				if !separatorCarriesFocusColor(t, m) {
					t.Error("every separator run is drawn in the unfocused color, so the divider reads red beside a focused pane")
				}
			} else {
				if ownBoxes != 2 {
					t.Errorf("shared borders off: %d panes drew a box, want 2", ownBoxes)
				}
				if strayRules != 0 {
					t.Errorf("shared borders off: %d separator cells drawn outside every pane", strayRules)
				}
			}
		})
	}
}

// TestSharedBordersChangedOnAnotherWorkspaceRetilesACustomLayout pins the
// switch back to a workspace whose panes a person resized, after shared
// borders changed while it was off screen. The switch skipped the retile of a
// custom workspace whose panes still filled the box, so the panes kept the
// separator gap of the old border mode, and settleBorderMode only flipped
// their borders. With shared borders turned on, the divider landed in the
// first column of the right-hand pane.
func TestSharedBordersChangedOnAnotherWorkspaceRetilesACustomLayout(t *testing.T) {
	for _, layoutName := range []string{"bsp", "master-stack"} {
		for _, shared := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/shared-%t-to-%t", layoutName, shared, !shared), func(t *testing.T) {
				m := twoWorkspaceOS(t, shared)
				if layoutName == "master-stack" {
					m.EnableMasterStackLayout()
				}
				left, right := m.Windows[0], m.Windows[1]
				m.AdjustTilingNeighbors(left, left.X, left.Y, 40, left.Height)
				if !m.WorkspaceHasCustom[1] || left.Width != 40 {
					t.Fatalf("the resize left custom=%v and a %d-column left pane, want true and 40", m.WorkspaceHasCustom[1], left.Width)
				}

				m.SwitchToWorkspace(2)
				m.SetSharedBordersSetting(!shared)
				m.SwitchToWorkspace(1)

				if left.Width < 39 || left.Width > 41 {
					t.Errorf("left pane %d columns wide, want the custom 40 give or take the divider", left.Width)
				}
				gap := right.X - (left.X + left.Width)
				if gap != m.separatorGap() {
					t.Errorf("panes %d columns apart, want the separator gap %d (left %d+%d, right at %d)",
						gap, m.separatorGap(), left.X, left.Width, right.X)
				}
				for _, w := range []*terminal.Window{left, right} {
					if w.Tiled != !shared {
						t.Errorf("%s Tiled=%v with shared borders %v", w.ID, w.Tiled, !shared)
					}
				}
			})
		}
	}
}

// TestAbandonedGestureLeavesNoWindowFlagged pins the other way a pane can be
// reached carrying state from a gesture that is over. IsBeingManipulated freezes
// a pane at its cached frame, and the release that clears it is exactly what goes
// missing when the user leaves the pane by some other route.
func TestAbandonedGestureLeavesNoWindowFlagged(t *testing.T) {
	abandon := map[string]func(m *OS){
		"workspace-switch": func(m *OS) { m.SwitchToWorkspace(2) },
		"zoom":             func(m *OS) { m.ToggleZoom() },
	}
	for name, leave := range abandon {
		t.Run(name, func(t *testing.T) {
			m := twoWorkspaceOS(t, true)

			m.Resizing = true
			m.InteractionMode = true
			m.DraggedWindowIndex = 0
			m.Windows[0].IsBeingManipulated = true

			leave(m)
			m.pointerDown = false
			m.endGestureWithoutButton()
			m.clearStaleManipulation()

			for _, w := range m.Windows {
				if w.IsBeingManipulated {
					t.Errorf("window %s still flagged as being manipulated after the gesture was abandoned by a %s", w.ID, name)
				}
			}
			if m.Resizing || m.InteractionMode {
				t.Errorf("gesture state survived a %s: Resizing=%v InteractionMode=%v", name, m.Resizing, m.InteractionMode)
			}
		})
	}
}

// TestRestoreWorkspaceLayoutDoesNotForceCustom verifies that restoring a saved
// layout does not mark the workspace as custom. SaveCurrentLayout runs on every
// workspace switch, so a saved layout always exists after the first switch;
// forcing the custom flag here previously suppressed the retile-if-not-custom
// check permanently, disabling auto-retiling after a single round-trip.
func TestRestoreWorkspaceLayoutDoesNotForceCustom(t *testing.T) {
	m := &OS{
		Settings:      config.Global,
		SharedBorders: config.Global.SharedBorders,
		PaneGap:       config.Global.PaneGap,
		AutoTiling:    true,
		WorkspaceLayouts: map[int][]WindowLayout{
			2: {{WindowID: "nonexistent", X: 0, Y: 0, Width: 10, Height: 10}},
		},
		WorkspaceMasterRatio: map[int]float64{},
		WorkspaceHasCustom:   map[int]bool{},
	}

	m.RestoreWorkspaceLayout(2)

	if m.WorkspaceHasCustom[2] {
		t.Error("RestoreWorkspaceLayout must not mark a workspace custom; only MarkLayoutCustom (a real user resize) may")
	}
}
