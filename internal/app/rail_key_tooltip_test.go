package app

import "testing"

// TestRailTooltipFollowsTheKeyboard: the rail's tooltip for a cut name shows
// for the row the keyboard cursor is on, as it does for the row under the
// pointer, and goes away when the keyboard leaves the rail. Negative
// control: drop the defer of sidebarKeyTooltip from sidebarSetCursor.
func TestRailTooltipFollowsTheKeyboard(t *testing.T) {
	m, tree := sectionsTestOS(t, 120, 30)
	m.Settings.Tooltips = true
	railPlain(t, m, tree)
	m.EnterSidebarFocus()
	target := -1
	for i := range m.SidebarHits {
		h := &m.SidebarHits[i]
		for j, r := range m.SidebarNav {
			if sidebarNavRowsEqual(navRowOf(*h), r) && r.Kind == sidebarRowWindow {
				h.Cut = "the full name of the window"
				target = j
				break
			}
		}
		if target >= 0 {
			break
		}
	}
	if target < 0 {
		t.Fatal("the rail has no window row")
	}
	m.sidebarSetCursor(target)
	if m.Tooltip.Source != tooltipRailName {
		t.Fatalf("the cursor is on a cut name, the tooltip is %+v", m.Tooltip)
	}
	m.ExitSidebarFocus()
	if m.Tooltip.Source != tooltipNone {
		t.Fatalf("the keyboard left the rail, the tooltip is %+v", m.Tooltip)
	}
}
