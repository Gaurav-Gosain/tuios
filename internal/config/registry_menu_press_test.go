package config

import (
	"slices"
	"strings"
	"testing"
)

// TestPressesSkipAMenuNoKeyOpens: the shipped start menu opens only from the
// dock, so its scope has no chord. Its rows must not reach the help as
// "open_menu:start z", which is no key a person can press.
//
// Negative control, run and confirmed failing: without the OpenMenuPrefix
// test in buildPressesByAction, toggle_zoom lists "open_menu:start z".
func TestPressesSkipAMenuNoKeyOpens(t *testing.T) {
	cfg := DefaultConfig()
	cfg.foldMenus()
	presses := PressesByAction(NewKeybindRegistry(cfg))["toggle_zoom"]
	if len(presses) == 0 {
		t.Fatal("toggle_zoom has no press at all")
	}
	if i := slices.IndexFunc(presses, func(p string) bool { return strings.HasPrefix(p, OpenMenuPrefix) }); i >= 0 {
		t.Errorf("toggle_zoom lists %q, an action name, as a key", presses[i])
	}
}
