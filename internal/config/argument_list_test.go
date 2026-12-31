package config

import (
	"slices"
	"testing"
)

func TestEditingOneFileArgumentPreservesTheOthers(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Files.Open = []FileOpenRule{{Match: "*.pdf", Command: []string{"viewer", "--title", "", "  note  ", "{path}"}}}
	const key = "files.open.0.command"
	items := FileKeyItems(cfg, key)
	items[0] = "reader"
	if err := SetFileKeyItems(cfg, key, items); err != nil {
		t.Fatal(err)
	}
	want := []string{"reader", "--title", "", "  note  ", "guide.pdf"}
	if got := cfg.Files.OpenArgv("guide.pdf", false); !slices.Equal(got, want) {
		t.Fatalf("Got %q, want %q", got, want)
	}
}
