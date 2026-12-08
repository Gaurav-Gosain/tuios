package main

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// TestPaletteLeavesOutPrefixMenus: the palette listed "Enter layout
// prefix", "Enter minimize prefix", "Enter window prefix" and "Enter
// workspace prefix". Picked from the palette, each
// went to the daemon, which cannot run it, and only showed "Open this
// session in the tuios TUI to use this key." A prefix menu is a key
// sequence: a row in the palette cannot start it.
//
// How this could pass wrongly: the rows could have other titles. The test
// looks for the descriptions the TUI gives these actions, and checks that
// the list is not empty and still has other keymap rows.
func TestPaletteLeavesOutPrefixMenus(t *testing.T) {
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.st.Sessions = []proto.Session{{ID: "s1", Panes: []proto.Pane{{ID: "p1"}}}}
	a.selected = "s1"
	titles := map[string]bool{}
	for _, it := range a.commandItems() {
		titles[it.title] = true
	}
	for action := range subMenus {
		desc := config.ActionDescriptions[action]
		if desc == "" {
			t.Fatalf("%s has no description: the test proves nothing", action)
		}
		if titles[desc] {
			t.Errorf("ASSERTION: the palette lists %q (%s), which guios cannot run from a row", desc, action)
		}
	}
	if !titles[config.ActionDescriptions["toggle_tiling"]] {
		t.Fatalf("the palette has no %q row: the list proves nothing", config.ActionDescriptions["toggle_tiling"])
	}
}
