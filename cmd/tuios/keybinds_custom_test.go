package main

import (
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"testing"
)

func TestCustomBindingsIncludeModesAndNewActions(t *testing.T) {
	base, err := config.ParseUserConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseUserConfig([]byte(`[keybindings]
leader_key = "ctrl+f9"
[keybindings.prefix_mode]
"enter_mode:resize" = ["f11"]
[keybindings.modes.resize.keys]
resize_pane_left_5 = ["h"]
`))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, row := range findCustomizations(cfg, base) {
		seen[row.Action] = row.CustomKeys
	}
	for action, key := range map[string]string{"leader_key": "ctrl+f9", "prefix_mode.enter_mode:resize": "f11", "modes.resize.resize_pane_left_5": "h"} {
		if seen[action] != key {
			t.Errorf("%s: got %q, want %q", action, seen[action], key)
		}
	}
	if _, ok := seen["menus.start.new_window"]; ok {
		t.Fatal("the shipped menu is not a customization")
	}
}
