package editor

import (
	"strings"
	"testing"
)

func TestButtonToolsLeaveTheBordersIntact(t *testing.T) {
	e, h := host(t, Options{Source: []byte(`<tml version="1"><col gap="1" pad="1 3"><button>Wake up</button></col></tml>`)}, 64, 18)
	click(t, h, "Wake up")
	for _, line := range h.Screen() {
		if strings.Contains(line, "More") && strings.Contains(line, "╌") {
			t.Fatal(h.Text())
		}
	}
	click(t, h, "When pressed")
	for _, w := range []int{60, 64, 70, 80} {
		h.Resize(w, 18)
		r := e.geo.pane
		for y := r.Y + 1; y < r.Y+r.H-1; y++ {
			if c := h.Frame.Buf.At(r.X+r.W-1, y); c.Rune != '│' {
				t.Fatal(h.Text())
			}
		}
		if w < 80 {
			has(t, h, "More")
		} else {
			has(t, h, "Copy", "Remove")
		}
	}
}
