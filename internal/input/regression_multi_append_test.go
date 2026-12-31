package input

import "testing"

func TestAppendMultiCopyIncludesAllSelectedPanes(t *testing.T) {
	o, panes := multiCopyOS(t)
	o.SaveToPasteBuffers("previous")
	o.EnterCopyModeFocused()
	typeSearch(o, "lldp")
	mcPress(o, "V")
	got := clipboardOf(t, mcPress(o, "a"))
	if want := "previous\nLLDP neighbor: swp1 rack-sw-01\nLLDP neighbor: swp2 rack-sw-01\n"; got != want {
		t.Fatalf("Got %q. Expected %q.", got, want)
	}
	for _, p := range panes[:3] {
		if p.HasSelection() {
			t.Fatal("The selection is still active.")
		}
	}
}
