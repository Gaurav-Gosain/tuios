package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func paletteTestApp() *App {
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.st.Sessions = []proto.Session{{ID: "s1", Panes: []proto.Pane{{ID: "p1"}}}}
	a.selected = "s1"
	return a
}

// TestPaletteListsEachCommandOnce: the palette showed "New window",
// "Rotate split", "Rename window", "Toggle cache statistics", "Toggle log
// viewer" and "Add a machine" twice each. Two rows with one name and no
// detail give the person no way to choose. Each command row must have a
// title and detail that no other command row has.
//
// How this could pass wrongly: the list could be empty or cut short. It
// must hold the rows that were doubled.
func TestPaletteListsEachCommandOnce(t *testing.T) {
	a := paletteTestApp()
	items := a.commandItems()
	seen := map[string]int{}
	for _, it := range items {
		seen[strings.ToLower(it.title)+"\x00"+it.detail]++
	}
	for key, n := range seen {
		if n > 1 {
			t.Errorf("ASSERTION: %d command rows read %q", n, strings.ReplaceAll(key, "\x00", " | "))
		}
	}
	if len(items) < 100 {
		t.Fatalf("only %d command rows: the list proves nothing", len(items))
	}
}
