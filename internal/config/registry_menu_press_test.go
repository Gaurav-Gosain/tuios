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

func TestModeHintsUseTheKeysThatEnterTheMode(t *testing.T) {
	cfg := loadTOML(t, `[keybindings.prefix_mode]
"enter_mode:resize" = ["f11"]
[keybindings.modes.resize.keys]
resize_pane_left_5 = ["h"]
"enter_mode:split" = ["s"]
[keybindings.modes.split.keys]
split_vertical = ["v"]
"enter_mode:resize" = ["r"]
[keybindings.modes.unused.keys]
new_window = ["n"]
`)
	r := NewKeybindRegistry(cfg)
	p := PressesByAction(r)
	for action, want := range map[string]string{"resize_pane_left_5": "ctrl+b f11 h", "split_vertical": "ctrl+b f11 s v"} {
		if !slices.Contains(p[action], want) {
			t.Errorf("%s: got %v, want %s", action, p[action], want)
		}
	}
	for _, presses := range p {
		for _, key := range presses {
			if strings.HasPrefix(key, EnterModePrefix) {
				t.Errorf("internal action in hint: %q", key)
			}
		}
	}
}
