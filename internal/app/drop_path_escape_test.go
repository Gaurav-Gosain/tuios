package app

import "testing"

func TestDropPreservesEscapedFinalSpace(t *testing.T) {
	paths, ok := parseDroppedPaths("/tmp/report\\ ")
	if !ok || len(paths) != 1 || paths[0] != "/tmp/report " {
		t.Errorf("got %q", paths)
	}
	if paths, ok := parseDroppedPaths("/tmp/report\\"); ok {
		t.Errorf("dangling escape became %q", paths)
	}
}
