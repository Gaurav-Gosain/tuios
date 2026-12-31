package input

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestMultiCopyCanLeaveSelectionAfterMiss(t *testing.T) {
	o, panes := multiCopyOS(t)
	o.EnterCopyModeFocused()
	mcPress(o, "V")
	typeSearch(o, "missing-text")
	if !o.MultiCopyAllParked() || !panes[0].HasSelection() {
		t.Fatal("Expected no matches and an active selection.")
	}
	mcPress(o, "esc")
	if panes[0].HasSelection() || !panes[0].InCopyMode() {
		t.Fatal("Esc did not end the selection.")
	}
	typeSearch(o, "done")
	mcPress(o, "V")
	typeSearch(o, "missing-text")
	typeSearch(o, "done")
	if matched, total := o.MultiCopyMatched(); matched != total || total != 3 {
		t.Fatalf("The next search reached %d of %d panes.", matched, total)
	}
	typeSearch(o, "missing-text")
	mcPress(o, "esc")
	for _, w := range panes[:3] {
		if !w.InCopyMode() || w.HasSelection() {
			t.Fatal("Esc did not end the selection.")
		}
	}
	mcPress(o, "esc")
	if o.MultiCopy != nil {
		t.Fatal("The second Esc did not leave multi copy mode.")
	}
	o.EnterCopyModeFocused()
	mcPress(o, "V")
	typeSearch(o, "missing-text")
	HandleCopyModeKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}, o, panes[0])
	if o.MultiCopy != nil {
		t.Fatal("Ctrl+C did not leave multi copy mode.")
	}
}
