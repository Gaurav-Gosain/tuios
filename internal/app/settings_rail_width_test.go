package app

import "testing"

func TestSettingsChangesWidthAfterDraggingSecondRail(t *testing.T) {
	m := searchOS(t)
	m.Width = 200
	m.Settings.SidebarEnabled = true
	m.Settings.SidebarPosition = "right"
	m.Settings.SidebarWidth = 24
	m.editableSidebarEdge(sidebarLeft).Enabled = new(true)
	m.editableSidebarEdge(sidebarLeft).Width = 24
	m.secondaryRailView.edge.Active = true
	if !m.SidebarEdgeMotion(29, 10) || !m.SidebarEdgeRelease(29, 10) || m.secondarySidebarOwnWidth() != 30 {
		t.Fatal("The drag did not set a width of 30.")
	}
	item := focusSetting(t, m, "Sidebar", "Left width")
	if got := item.value(m); got != "30" {
		t.Errorf("Settings shows %q after the drag.", got)
	}
	m.SettingsAdjust(1)
	if w := m.secondarySidebarOwnWidth(); w != 31 || m.UserConfig.Appearance.Sidebar.Left.Width != 31 {
		t.Fatalf("The rail has %d columns and the setting has %d.", w, m.UserConfig.Appearance.Sidebar.Left.Width)
	}
}
