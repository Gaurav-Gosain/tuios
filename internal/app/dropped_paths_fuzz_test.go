package app

import (
	"path"
	"slices"
	"strings"
	"testing"
)

func FuzzDroppedPaths(f *testing.F) {
	for _, s := range []string{"/tmp/a\\ b", "'/tmp/a' '/tmp/界'", "file://localhost/a%20b", "/tmp/x'", "\"/tmp/a\\\\b\"", "/a/../b", "/tmp/a\\'b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			return
		}
		paths, ok := parseDroppedPaths(s)
		if !ok {
			return
		}
		if len(paths) == 0 || len(paths) > 64 {
			t.Fatalf("path count %d", len(paths))
		}
		var quoted []string
		for _, p := range paths {
			if !path.IsAbs(p) || path.Clean(p) != p || strings.ContainsAny(p, "\r\n") {
				t.Fatalf("invalid path %q", p)
			}
			quoted = append(quoted, "'"+strings.ReplaceAll(p, "'", "'\\''")+"'")
		}
		joined := strings.Join(quoted, " ")
		if strings.ContainsRune(joined, 0) {
			t.Fatalf("decoded NUL in %q", paths)
		}
		again, ok := parseDroppedPaths(joined)
		if !ok || !slices.Equal(again, paths) {
			t.Fatalf("quoted paths changed from %q to %q", paths, again)
		}
	})
}
