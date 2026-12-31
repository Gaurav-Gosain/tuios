package editor

import (
	"strings"
	"testing"
)

func TestEmptyHintKeepsBothBorders(t *testing.T) {
	for _, w := range []int{40, 48, 59, 60, 64, 72, 80, 100} {
		e, h := host(t, Options{Source: idea2(t, "empty")}, w, 20)
		h.Draw()
		_, y := at(t, h, "Click here")
		r := e.geo.pane
		line := []rune(strings.Split(h.Text(), "\n")[y+1])
		if len(line) < r.X+r.W || line[r.X+1] != ' ' || line[r.X+r.W-2] != ' ' || line[r.X+r.W-1] != '│' {
			t.Fatalf("width %d:\n%s", w, h.Text())
		}
	}
}
