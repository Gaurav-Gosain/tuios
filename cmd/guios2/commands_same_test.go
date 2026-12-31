package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/palette"
	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// Each command of the terminal's palette runs in guios or stands in
// actions.Left, which keeps it out of the palette.
func TestEveryTerminalCommandRunsOrIsLeft(t *testing.T) {
	a := newApp(appOptions{Prefs: testPrefs(), Config: config.DefaultConfig(), LocalName: "This Mac", Quit: func() {}})
	t.Cleanup(a.Detach)
	for _, e := range actions.Catalog() {
		if e.Desktop {
			continue
		}
		c := commands.Lookup(e.Names()[0])
		if c == nil {
			t.Fatalf("no command for %q", e.ID)
		}
		why, runs := actions.Left[c.ID], a.ch.reg.Runs(e)
		if !runs && why == "" {
			t.Errorf("%-32s %q runs nothing and is not in Left", c.ID, c.Name)
		}
	}
	for id := range actions.Left {
		if commands.Lookup(id) == nil {
			t.Errorf("Left names %q, which is no command", id)
		}
	}
}

// The same words give the same first command in the terminal and in guios.
func TestPaletteFirstResultMatchesTheTerminal(t *testing.T) {
	a := newApp(appOptions{Prefs: testPrefs(), Config: config.DefaultConfig(), LocalName: "This Mac", Quit: func() {}})
	t.Cleanup(a.Detach)
	facts := commands.Facts{Agents: true, Local: true, LocalDaemon: true, Multifocus: true}
	a.ch.palette.Facts = func() commands.Facts { return facts }
	var names, also, groups []string
	for i := range commands.All() {
		c := &commands.All()[i]
		if c.Applies(facts) && actions.Left[c.ID] == "" {
			names, also, groups = append(names, c.Name), append(also, c.Also), append(groups, c.Group)
		}
	}
	rows := commands.Rows{Len: len(names), Name: func(i int) string { return names[i] }, Also: func(i int) string { return also[i] }, Group: func(i int) string { return groups[i] }}
	queries := []string{"split", "new window", "zoom", "float", "tiling", "scroll", "scratch", "rename", "kill", "close", "workspace", "theme", "help", "settings", "session", "layout", "equal", "rotate", "restore", "minimize", "agents", "copy", "find", "master", "focus", "swap", "resize", "detach", "quit", "keys"}
	for _, n := range names {
		queries = append(queries, strings.ToLower(n))
	}
	for _, q := range queries {
		hits := commands.Rank(q, rows)
		if len(hits) == 0 {
			continue
		}
		want := names[hits[0].Index]
		got, desktop := "", false
		for _, it := range a.ch.palette.Results(q) {
			if it.Kind == palette.KindCommand {
				got, desktop = it.Title, it.Desktop
				break
			}
		}
		if desktop && !commands.Holds(q, want, also[hits[0].Index]) {
			continue
		}
		if got != want {
			t.Errorf("%q: guios shows %q first, the terminal %q", q, got, want)
		}
	}
}
