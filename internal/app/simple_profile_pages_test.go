package app

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"
)

func TestSimpleProfileShowsAllKeysBeforeRemoval(t *testing.T) {
	useTempConfig(t)
	m := newNarrowOS(t, 60, 10)
	keys := []config.ProfileOverride{
		{Path: []string{"keybindings", "window_mode"}, Label: "Window mode"},
		{Path: []string{"appearance", "dockbar_position"}, Label: "The position of the dock"},
		{Path: []string{"appearance", "focus_follows_mouse"}, Label: "Focus follows the mouse"},
		{Path: []string{"startup", "tiled"}, Label: "Tiled windows at start"},
	}
	m.handleSimpleOverrides(simpleOverridesMsg{overrides: keys})
	read := func() string {
		content, _, _ := m.renderSimpleAsk()
		return ansi.Strip(content)
	}
	seen := read()
	if !strings.Contains(seen, "PgDn") || strings.Contains(seen, "startup.tiled") {
		t.Fatalf("Expected a partial list. Got %q.", seen)
	}
	if cmd := m.SimpleAskActivate(simpleAskRowUse); cmd != nil || !m.SimpleAskOpen() {
		t.Fatal("A click removed a setting before the dialog showed it.")
	}
	for range 12 {
		seen += read()
		m.SimpleAskKey("pgdown")
	}
	for _, key := range keys {
		if !strings.Contains(seen, key.Key()) {
			t.Fatalf("The dialog did not show %s.", key.Key())
		}
	}
	if !strings.Contains(seen, "remove") {
		t.Fatal("The dialog omitted the removal warning.")
	}
	m.SimpleAskKey("pgup")
	m.SimpleAskKey("up")
	if cmd := m.SimpleAskKey("enter"); cmd == nil || m.SimpleAskOpen() {
		t.Fatal("The dialog refused removal after showing every row.")
	}
}
