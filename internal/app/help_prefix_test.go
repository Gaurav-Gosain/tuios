package app

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestHelpPrefixUsesLiveChords(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Keybindings.LeaderKey = "ctrl+a"
	cfg.Keybindings.PrefixMode["new_window"] = []string{"u"}
	cfg.Keybindings.PrefixMode["close_window"] = nil
	reg := config.NewKeybindRegistry(cfg)
	want := config.PressesByAction(reg)
	found := false
	for _, cat := range GetHelpCategories(reg, &config.Global) {
		if cat.Name != "Prefix" {
			continue
		}
		for _, b := range cat.Bindings {
			for _, key := range b.Keys {
				if !slices.Contains(want[b.Action], key) {
					t.Fatalf("%s suggests %q, live keys are %v", b.Action, key, want[b.Action])
				}
				if b.Action == "new_window" && key == "ctrl+a u" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("missing the configured prefix for new_window")
	}
}
