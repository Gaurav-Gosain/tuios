package app

import (
	"slices"
	"testing"
)

func TestDropURIApostrophesAreFilenameText(t *testing.T) {
	for _, name := range []string{"O'Brien", "a'b'c"} {
		p, ok := dndURIPaths("# files\r\nfile:///tmp/" + name + "%20notes\r\n")
		if !ok || len(p) != 1 || p[0] != "/tmp/"+name+" notes" {
			t.Errorf("file %q became %q", name, p)
		}
	}
}

func TestDropURILineWithARawSpaceIsTwoPaths(t *testing.T) {
	p, ok := dndURIPaths("file:///t/a\n \nfile:///t/b /t/c")
	if want := []string{"/t/a", "/t/b", "/t/c"}; !ok || !slices.Equal(p, want) {
		t.Errorf("paths %q, want %q", p, want)
	}
}
