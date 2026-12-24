package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/tarpack"
)

// TestPresetsArchiveMatchesFiles holds presets.tar.gz to presets/*.toml.
func TestPresetsArchiveMatchesFiles(t *testing.T) {
	packed, err := tarpack.Unpack(presetsArchive)
	if err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob("presets/*.toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(packed) != len(matches) {
		t.Errorf("the archive holds %d files and presets/ holds %d; run go generate ./internal/config", len(packed), len(matches))
	}
	for _, p := range matches {
		want, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		key := filepath.ToSlash(p)
		if !bytes.Equal(packed[key], want) {
			t.Errorf("%s differs from its copy in the archive; run go generate ./internal/config", key)
		}
	}
}
