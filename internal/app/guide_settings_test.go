package app

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestGuideSettingsKeys(t *testing.T) {
	data, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, tail, ok := strings.Cut(string(data), "| Open Settings |")
	if !ok {
		t.Fatal("the shortcut table has no row for Settings")
	}
	line, _, _ := strings.Cut(tail, "\n")
	columns := strings.Split(line, "|")
	if len(columns) != 3 {
		t.Fatalf("check the shortcut columns for Settings: %q", line)
	}
	for i, preset := range []string{"", "tmux"} {
		cfg := config.DefaultConfig()
		if preset != "" {
			cfg.Keybindings = config.DefaultKeybindingsFor(preset)
		}
		keys := config.PressesByAction(config.NewKeybindRegistry(cfg))["open_settings"]
		key := strings.TrimPrefix(strings.TrimSpace(columns[i]), "Prefix then <kbd>")
		key = strings.TrimPrefix(key, "Shift</kbd>+<kbd>")
		key = strings.TrimSuffix(key, "</kbd>")
		if !slices.Contains(keys, "ctrl+b "+key) {
			t.Errorf("column %d shows %q for Settings, available keys are %v", i+1, columns[i], keys)
		}
	}
}
