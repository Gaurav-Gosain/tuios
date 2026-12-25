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
		desc := config.ActionDescriptions()[action]
		if desc == "" {
			t.Fatalf("%s has no description: the test proves nothing", action)
		}
		if titles[desc] {
			t.Errorf("ASSERTION: the palette lists %q (%s), which guios cannot run from a row", desc, action)
		}
	}
	if !titles[config.ActionDescriptions()["toggle_tiling"]] {
		t.Fatalf("the palette has no %q row: the list proves nothing", config.ActionDescriptions()["toggle_tiling"])
	}
}

func TestPaletteCopyModeTracksMultifocus(t *testing.T) {
	a := paletteTestApp()
	a.pal.query = "copy mode"
	single := actionTitle("gui_copy_mode")
	multi := tuiDesc("multi_copy_mode", config.ActionDescriptions()["multi_copy_mode"])
	check := func(want string) {
		t.Helper()
		rows := a.paletteRanked()
		if len(rows) == 0 || rows[0].title != want {
			t.Fatalf("first result should be %q, got %v", want, rows)
		}
		for _, row := range rows {
			if row.title == multi {
				return
			}
		}
		t.Error("missing multifocus command")
	}
	check(single)
	s := &a.st.Sessions[0]
	s.Panes = append(s.Panes, proto.Pane{ID: "p2"})
	a.mf = multifocus{"p1": true, "p2": true}
	check(multi)
	s.Panes[1].Surface = "plugin"
	check(single)
}
