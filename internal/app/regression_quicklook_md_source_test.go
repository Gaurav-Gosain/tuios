package app

import (
	"path/filepath"
	"testing"
)

func TestQuickLookMarkdownImagePath(t *testing.T) {
	for _, host := range []string{"", "build"} {
		target := quickLookTarget{host: host, path: "docs/notes.md"}
		for src, want := range map[string]string{
			"pic.png?v=2#chart":           "docs/pic.png",
			"pic.png#chart":               "docs/pic.png",
			"a%23b.png?v=2":               "docs/a#b.png",
			"a%3Fb.png":                   "docs/a?b.png",
			"pic%2520.png":                "docs/pic%20.png",
			"pic%20one.png":               "docs/pic one.png",
			"https://example.org/pic.png": "",
		} {
			if host == "" {
				want = filepath.FromSlash(want)
			}
			if got, ok := quickLookMDSource(target, src); got != want || ok != (want != "") {
				t.Fatalf("Host %q image %q resolves to %q (%v). Expected %q.", host, src, got, ok, want)
			}
		}
	}
	target := quickLookTarget{host: "build", path: "/docs/notes.md"}
	if got, ok := quickLookMDSource(target, "file:///docs/pic%2520.png"); !ok || got != "/docs/pic%20.png" {
		t.Fatalf("File URL resolves to %q (%v). Expected a literal %%20.", got, ok)
	}
}
