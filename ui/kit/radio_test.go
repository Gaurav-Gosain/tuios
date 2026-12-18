package kit

import (
	"strings"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

func TestRadioWrapsHelp(t *testing.T) {
	g := RadioGroup{Value: 0, Options: []RadioOption{
		{Label: "Team", Help: "Shared sessions for five people"},
		{Label: "Hobby"},
	}}
	h := g.Height(20)
	if h != 4 {
		t.Fatalf("the group uses %d rows in 20 cells, want 4", h)
	}
	f := testFrame(20, h, token.TrueColor)
	g.Draw(f, cell.Rect{W: 20, H: h})
	s := screen(f)
	if !strings.Contains(s, "people") || strings.Contains(s, "…") {
		t.Fatalf("the help text was cut:\n%s", s)
	}
}
