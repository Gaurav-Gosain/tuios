package editor

import (
	"strings"
	"testing"

	"tuios.dev/ui"
)

func TestSmallMenuKeepsTheLastPart(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "empty")}, 40, 12)
	click(t, h, "Click here")
	h.Press("up")
	has(t, h, "Level", "Esc")
	x, y := at(t, h, "Level")
	if y >= e.geo.hint {
		t.Fatal(h.Text())
	}
	mouse(h, ui.Press, x, y)
	if !strings.Contains(string(e.Source()), "<gauge") {
		t.Fatal(h.Text())
	}
}
