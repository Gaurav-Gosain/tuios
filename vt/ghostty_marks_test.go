//go:build ghostty

package vt

import (
	"strings"
	"testing"
)

func TestGhosttyReflowDenseMarks(t *testing.T) {
	g := newGhosttyTerminal(83, 6, 500)
	defer g.Close()
	_, _ = g.Write([]byte(strings.Repeat("\x1b]133;C\x07abcde", 80)))
	for _, width := range []int{19, 91, 9, 83} {
		g.Resize(width, 6)
		marks := g.SemanticMarkers().All()
		if len(marks) != 80 {
			t.Fatalf("width %d: got %d marks", width, len(marks))
		}
		for i, m := range marks {
			if m.AbsLine*width+m.Col != 5*i {
				t.Fatalf("width %d: mark %d moved to %d,%d", width, i, m.Col, m.AbsLine)
			}
		}
	}
}
