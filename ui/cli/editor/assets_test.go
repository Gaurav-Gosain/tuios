package editor

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestAssetsArchiveMatchesFiles(t *testing.T) {
	packed := loadAssets()
	paths := []string{"wish.txt"}
	ideas, err := filepath.Glob(filepath.Join("ideas", "*.tml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ideas {
		paths = append(paths, filepath.ToSlash(p))
	}
	if len(packed) != len(paths) {
		t.Fatalf("archive holds %d files, want %d", len(packed), len(paths))
	}
	for _, p := range paths {
		want, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(packed[p], want) {
			t.Errorf("%s differs from archive; run go generate ./ui/cli/editor", p)
		}
	}
}
