package config

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFirstRunBranchExample(t *testing.T) {
	data := FirstRunConfig(filepath.Join(t.TempDir(), "config.toml"), "")
	_, dock, found := strings.Cut(string(data), "# DOCK COMPONENTS\n")
	if !found {
		t.Fatal("The dock example is missing.")
	}
	var lines []string
	for line := range strings.SplitSeq(dock, "\n") {
		if text, ok := strings.CutPrefix(line, "#   "); ok {
			lines = append(lines, text)
		}
	}
	cfg, err := ParseUserConfig([]byte(strings.Join(lines, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Dock.DockList("right"), DefaultDockRight()) {
		t.Errorf("Right list %v, want %v", cfg.Dock.DockList("right"), DefaultDockRight())
	}
	if !slices.Equal(cfg.Dock.DockList("left"), DefaultDockLeft()) ||
		!slices.Equal(cfg.Dock.DockList("center"), append(DefaultDockCenter(), "custom/branch")) ||
		cfg.Dock.Custom["branch"].Command == "" {
		t.Error("Keep the default components and add the branch in the center.")
	}
}
