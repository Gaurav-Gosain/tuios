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
	if version+".md" != best || text != string(want) {
		t.Fatalf("notes.md.gz holds %s.md, and the newest notes are %s: run go generate ./internal/releasenotes", version, best)
	}
	if _, ok := For(version[1:]); !ok {
		t.Fatalf("For(%q) does not match the embedded %s", version[1:], version)
	}
}
