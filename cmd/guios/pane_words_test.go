package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

var windowWord = regexp.MustCompile(`(?i)\bwindows?\b`)

var appWindowRows = map[string]bool{
	config.ActionDescriptions()["screenshot_window"]: true,
}

// TestPaneRowsSayPane is a regression test. The palette read "New
// window", "Next window", "Select window 3", "Set focused window height to
// 50%" and "Jump to window 0" next to "Close pane" and "Zoom pane", and the
// help read "Create window" and "Close window". In guios a window is the
// app window: "Close window" and "Minimize window" read as the app, while
// they act on a pane. The tuios glossary names a pane what the person types
// into, and every row that acts on one must say pane.
//
// How this could pass wrongly: the palette could lose the rows. The test
// wants the pane rows that said window to be there, with the new words.
func TestPaneRowsSayPane(t *testing.T) {
	a := &App{hosts: []*host{{conn: connConnecting}}}
	a.st.Sessions = []proto.Session{{ID: "s1", Panes: []proto.Pane{{ID: "p1"}}}}
	a.selected = "s1"
	titles := map[string]bool{}
	for _, it := range a.commandItems() {
		titles[it.title] = true
		if windowWord.MatchString(it.title) && !appWindowRows[it.title] && !strings.Contains(it.title, "window mode") {
			t.Errorf("ASSERTION: palette row %q says window for a pane", it.title)
		}
	}
	for _, want := range []string{"Next pane", "Set focused pane height to 50%", "Jump to pane 0"} {
		if !titles[want] {
			t.Errorf("ASSERTION: the palette has no %q row", want)
		}
	}
	for action, desc := range config.ActionDescriptions() {
		what := paneWords(config.Keybinding{Action: action, Description: desc})
		if windowWord.MatchString(what) && !appWindowRows[what] && !strings.Contains(what, "window mode") && !strings.Contains(what, "window management") {
			t.Errorf("ASSERTION: the help row of %s reads %q", action, what)
		}
	}
}
