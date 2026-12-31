package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacBundledTuios(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Test app.app", "Contents", "MacOS")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe, helper := filepath.Join(dir, "guios"), filepath.Join(dir, "tuios")
	if err := os.WriteFile(helper, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := bundledTuios(exe); got != "" {
		t.Errorf("nonexecutable helper %q", got)
	}
	if err := os.Chmod(helper, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := bundledTuios(exe); got != helper {
		t.Errorf("helper %q", got)
	}
	t.Setenv("GUIOS_TUIOS", "override")
	if got := findTuios(); got != "override" {
		t.Errorf("ignored override %q", got)
	}
}
