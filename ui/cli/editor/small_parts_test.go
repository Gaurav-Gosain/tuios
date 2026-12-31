package editor

import (
	"strings"
	"testing"
)

func TestSmallPartsStayInView(t *testing.T) {
	for _, size := range [][2]int{{40, 12}, {48, 13}, {62, 14}, {80, 12}} {
		e, h := host(t, Options{Source: idea2(t, "empty")}, size[0], size[1])
		h.Press("tab")
		for i, p := range parts {
			if i > 0 {
				h.Press("down")
			}
			has(t, h, p.name)
			if x, y, ok := h.Find(p.name); !ok || y >= e.geo.hint || e.targetAt(x, y) == nil || e.targetAt(x, y).tile != i {
				t.Fatalf("missing %s:\n%s", p.name, h.Text())
			}
		}
		h.Press("enter", "enter")
		if !strings.Contains(string(e.Source()), "<gauge") {
			t.Fatal(h.Text())
		}
	}
}
