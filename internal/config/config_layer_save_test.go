package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLayerSaveStagesAllFilesBeforeReplacingAny(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.toml")
	main := filepath.Join(dir, strings.Repeat("m", 245)+".toml")
	old := []byte("one = 1\n")
	if err := os.WriteFile(first, old, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main, []byte("include = [\"first.toml\"]\ntwo = 2\n"), 0600); err != nil {
		t.Skip(err)
	}
	lc, err := LoadLayered(main)
	if err != nil {
		t.Fatal(err)
	}
	w := newLayerWriter(lc)
	w.add(0, configChange{path: []string{"one"}, value: int64(3)})
	w.add(1, configChange{path: []string{"two"}, value: int64(4)})
	if err := w.flush(&WriteNote{}); err == nil {
		t.Skip("filesystem accepts the long temporary name")
	}
	got, err := os.ReadFile(first)
	if err != nil || string(got) != string(old) {
		t.Errorf("part of a failed save reached disk: %q error %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("temporary files remain: %v error %v", entries, err)
	}
}
