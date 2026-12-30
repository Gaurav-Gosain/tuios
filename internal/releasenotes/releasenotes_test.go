package releasenotes

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// TestArchiveMatchesNewestNotes holds notes.md.gz to the newest file in
// docs/release-notes. A release commit that adds a notes file and forgets
// `go generate ./internal/releasenotes` ships the old notes under the new
// version, and the client would never show them, so this fails instead.
//
// Negative control: add a docs/release-notes/v99.0.0.md, or edit the newest
// file, without regenerating, and this fails.
func TestArchiveMatchesNewestNotes(t *testing.T) {
	dir := filepath.Join("..", "..", "docs", "release-notes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	name := regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)\.md$`)
	var best string
	var bestV [3]int
	for _, e := range entries {
		m := name.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		if best == "" || v[0] > bestV[0] || v[0] == bestV[0] && (v[1] > bestV[1] || v[1] == bestV[1] && v[2] > bestV[2]) {
			best, bestV = e.Name(), v
		}
	}
	want, err := os.ReadFile(filepath.Join(dir, best))
	if err != nil {
		t.Fatal(err)
	}
	version, text := Current()
	if version+".md" != best || text != Plain(string(want)) {
		t.Fatalf("notes.md.gz holds %s.md, and the newest notes are %s: run go generate ./internal/releasenotes", version, best)
	}
	if _, ok := For(version[1:]); !ok {
		t.Fatalf("For(%q) does not match the embedded %s", version[1:], version)
	}
}

// TestPlainDropsThePictures keeps the text of a folded part and drops the
// tags and the pictures around it.
func TestPlainDropsThePictures(t *testing.T) {
	md := "<p align=\"center\">\n<img src=\"https://x/hero.webp\" alt=\"a > b\">\n</p>\n\n### <img src=\"x\" alt=\"\"> Files\n\nHello.\n\n![a map](https://x/map.webp)\n\n<details>\n<summary>More</summary>\n\n- Press `<` here.\n\n</details>\n\n```html\n<b>\n```\n"
	want := "### Files\n\nHello.\n\n- Press `<` here.\n\n```html\n<b>\n```\n"
	if got := Plain(md); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
