package actions

import (
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestChordForUsesTargetOS(t *testing.T) {
	if got := ChordFor("mod+t", "darwin"); got != "⌘T" {
		t.Errorf("darwin mod+t = %q, want ⌘T", got)
	}
	if got := ChordFor("mod+shift+p", "darwin"); got != "⇧⌘P" {
		t.Errorf("darwin mod+shift+p = %q, want ⇧⌘P", got)
	}
	if got := ChordFor("ctrl+b", "darwin"); got != "⌃B" {
		t.Errorf("darwin ctrl+b = %q, want ⌃B", got)
	}
	if got := ChordFor("mod+t", "linux"); got != "Ctrl+T" {
		t.Errorf("linux mod+t = %q, want Ctrl+T", got)
	}
	if got := ChordFor("mod+shift+p", "linux"); got != "Ctrl+Shift+P" {
		t.Errorf("linux mod+shift+p = %q, want Ctrl+Shift+P", got)
	}
}

func TestKeysForFormatsMacShortcutsOnAnyHost(t *testing.T) {
	cfg := config.DefaultConfig()
	reg := config.NewKeybindRegistry(cfg)
	var split Entry
	for _, e := range Catalog() {
		if e.ID == "pane.split.right" {
			split = e
			break
		}
	}
	win, lead := KeysFor(reg, cfg, split, "darwin")
	if win == "" || win[0] == 'C' {
		t.Errorf("darwin split window key = %q, want Mac symbols", win)
	}
	if lead == "" || lead[0] == 'C' {
		t.Errorf("darwin split leader key = %q, want Mac symbols", lead)
	}
}
