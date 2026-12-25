package app

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

// TestAnyOverlayOpenMatchesTheGates sets each field of the client state alone.
// AnyOverlayOpen lists the open states by hand, so a new overlay must be in it
// and in eachOverlayGate.
func TestAnyOverlayOpenMatchesTheGates(t *testing.T) {
	opened := map[string]bool{}
	testutil.EachFieldSet(func(name string, m *OS) {
		kinds := m.openOverlayKinds()
		for kind := range kinds {
			opened[kind] = true
		}
		if got := m.AnyOverlayOpen(); got != (len(kinds) > 0) {
			t.Errorf("with %s set, AnyOverlayOpen is %v and the open gates are %v", name, got, kinds)
		}
	})
	(&OS{}).eachOverlayGate(func(kind string, _ bool) bool {
		if !opened[kind] {
			t.Errorf("no single field opens the overlay %q, so this test does not check it", kind)
		}
		return true
	})
}

func TestDockButtonRowHasEveryButton(t *testing.T) {
	if len(dockButtonRowAll) != len(dockButtons) {
		t.Fatalf("the row has %d buttons, want %d", len(dockButtonRowAll), len(dockButtons))
	}
	for i, b := range dockButtonRowAll {
		if b != i {
			t.Errorf("place %d of the row has button %d", i, b)
		}
	}
	if got := dockButtons[dockButtonMenu].label; got != "Menu" {
		t.Errorf("dockButtonMenu names the button %q", got)
	}
}
