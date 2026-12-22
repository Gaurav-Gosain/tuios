package app

import (
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

// TestA11yTreeSaysEachMessageOnce: a new message goes to the screen reader
// in the next tree and not again. Negative control: drop the a11yHeard
// update from a11yNewMessages.
func TestA11yTreeSaysEachMessageOnce(t *testing.T) {
	m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
	m.ShowNotification("The build failed.", "error", time.Minute)
	if got := m.a11yTree().Say; !slices.Equal(got, []string{"The build failed."}) {
		t.Fatalf("first tree says %q", got)
	}
	if got := m.a11yTree().Say; len(got) != 0 {
		t.Fatalf("second tree says %q again", got)
	}
}

// TestA11yTreeNamesPaneState: the focused pane carries the focused state and
// its agent state word in its name. Negative control: drop the state word
// from a11yPaneName.
func TestA11yTreeNamesPaneState(t *testing.T) {
	w := newTestWindow(t, "probe-0001", 40, 10)
	w.CustomName = "build"
	w.AgentState = "working"
	m := newTestOS(w)
	tr := m.a11yTree()
	n, _, ok := tr.Find(tr.Focus)
	if !ok {
		t.Fatalf("the tree has no focus: %+v", tr)
	}
	if n.Role != a11y.RoleTerminal || n.Name != "build, working" || !n.States.Has(a11y.Focused) {
		t.Fatalf("focused node is %+v", n)
	}
}

// TestA11yTreeTellsSamePanesApart: two panes with the same title carry their
// position, so a reader can tell which one has the focus. Negative control:
// drop the Pos line from a11yChrome.
func TestA11yTreeTellsSamePanesApart(t *testing.T) {
	a := newTestWindow(t, "probe-0001", 40, 10)
	b := newTestWindow(t, "probe-0002", 40, 10)
	a.CustomName, b.CustomName = "shell", "shell"
	m := newTestOS(a)
	m.Windows = append(m.Windows, b)
	tr := m.a11yTree()
	frame := tr.Root.Kids[0]
	var pos []string
	for _, k := range frame.Kids {
		pos = append(pos, k.Pos)
	}
	if !slices.Equal(pos, []string{"Pane 1 of 2", "Pane 2 of 2"}) {
		t.Fatalf("pane positions are %q", pos)
	}
}

// TestA11yWordsDropsIconGlyphs: icon font glyphs and the arrows around a
// choice are not spoken. Negative control: drop the unicode.Co check from
// a11yWords.
func TestA11yWordsDropsIconGlyphs(t *testing.T) {
	if got := a11yWords("Agent features \ue0b6 on \ue0b4"); got != "Agent features on" {
		t.Fatalf("toggle row reads %q", got)
	}
	if got := a11yWords("Theme ‹ none ›"); got != "Theme none" {
		t.Fatalf("choice row reads %q", got)
	}
}

// TestA11yPaneNameIsShort: a pane is named by its program and the last part
// of its path, and the full path is the description. Negative control:
// return paneName from a11yPaneName.
func TestA11yPaneNameIsShort(t *testing.T) {
	w := newTestWindow(t, "probe-0001", 40, 10)
	w.ForegroundCmd = "zsh"
	w.SetTitle("me@box:/home/me/src/tuios")
	m := newTestOS(w)
	tr := m.a11yTree()
	n, _, _ := tr.Find(tr.Focus)
	if n.Name != "zsh in tuios" || n.Desc != "/home/me/src/tuios" {
		t.Fatalf("pane name %q, description %q", n.Name, n.Desc)
	}
	w.ForegroundCmd = ""
	m.a11yShell = "fish"
	if n, _ := m.a11yPaneName(w); n != "fish in tuios" {
		t.Fatalf("with the shell in front the name is %q", n)
	}
}

// TestA11yRowKeyHintIsDescription: a key hint at the end of a row is the
// row's description, "shortcut S", and not part of its name. A choice
// value stays in the name. Negative control: return a11yWords(raw), "" at
// the top of a11yRowParts.
func TestA11yRowKeyHintIsDescription(t *testing.T) {
	cases := []struct{ raw, name, key string }{
		{"▎ › Run a program                      alt+space   ", "Run a program", "alt+space"},
		{"▎ › Start the screen saver                     S   ", "Start the screen saver", "S"},
		{"  Run a tuios command               prefix+:", "Run a tuios command", "prefix+:"},
		{"▎› Theme                          ‹ none ›   ", "Theme none", ""},
		{"  Tab width                              4", "Tab width 4", ""},
		{"  Open the help                        F1", "Open the help", "F1"},
		{"  Agent features   \ue0b6 on \ue0b4", "Agent features on", ""},
	}
	for _, c := range cases {
		if name, key := a11yRowParts(c.raw); name != c.name || key != c.key {
			t.Errorf("%q: name %q key %q, want %q %q", c.raw, name, key, c.name, c.key)
		}
	}
}

// TestA11yTreeOwnsTheFocus: the tree owns the focus while keys go to a pane
// it reports. It gives the focus up when the rail has the keyboard and when
// the terminal loses the focus. Negative control: return true from
// a11yOwnsFocus.
func TestA11yTreeOwnsTheFocus(t *testing.T) {
	m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
	if tr := m.a11yTree(); !tr.Own || tr.Away {
		t.Fatalf("on a pane: own %v, away %v", tr.Own, tr.Away)
	}
	m.SidebarFocused = true
	if tr := m.a11yTree(); tr.Own || tr.Away {
		t.Fatalf("on the rail: own %v, away %v", tr.Own, tr.Away)
	}
	m.SidebarFocused = false
	m.hostFocus = hostFocusOut
	if tr := m.a11yTree(); tr.Own || !tr.Away {
		t.Fatalf("in the background: own %v, away %v", tr.Own, tr.Away)
	}
}

// TestA11yTreeOwnsTheFocusWithNoPane: with no pane open the tuios window
// holds the focus, so the reader does not read the dock from the terminal
// when the pane count changes. Negative control: drop the frame focus from
// a11yChrome.
func TestA11yTreeOwnsTheFocusWithNoPane(t *testing.T) {
	m := newTestOS(newTestWindow(t, "probe-0001", 40, 10))
	m.Windows, m.FocusedWindow = nil, -1
	tr := m.a11yTree()
	n, _, ok := tr.Find(tr.Focus)
	if !ok || !tr.Own || n.Role != a11y.RoleFrame || n.Desc != "No pane is open" || !n.States.Has(a11y.Focused) {
		t.Fatalf("own %v, the focus is on %+v", tr.Own, n)
	}
}
