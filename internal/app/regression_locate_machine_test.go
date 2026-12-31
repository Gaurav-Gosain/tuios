package app

import "testing"

func TestLocateRequiresALocalPaneForAPaletteCommand(t *testing.T) {
	m, _ := sectionsTestOS(t, 120, 40)
	m.AttachedHost = "build"
	m.OpenLocateAsk()
	if m.LocateOpen() {
		t.Fatal("The command can run locally in an attached session.")
	}
	m.AttachedHost = ""
	w := m.GetFocusedWindow()
	w.Host = "build"
	m.OpenLocateAsk()
	if m.LocateOpen() {
		t.Fatal("The command can use a folder from a linked pane.")
	}
	w.Host = ""
	w.Cwd = t.TempDir()
	m.OpenLocateAsk()
	if !m.LocateAsking() {
		t.Fatal("The picker did not open for a local pane.")
	}
	before := len(m.LogMessages)
	m.AttachedHost = "build"
	m.LocateAccept()
	if len(m.LogMessages) <= before || !m.LocateAsking() {
		t.Fatal("Expected a warning after changing machines.")
	}
}
