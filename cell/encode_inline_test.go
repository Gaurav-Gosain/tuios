package cell

import (
	"regexp"
	"strings"
	"testing"
)

var absoluteMove = regexp.MustCompile(`\x1b\[(\d+(;\d+)?)?[Hf]|\x1b\[2J|\x1b\[\d*;\d*r`)

func TestInlineEncoderMovesOnlyFromItsOrigin(t *testing.T) {
	b := NewBuffer(12, 3, nil)
	b.SetString(0, 0, "question", 0)
	b.SetString(2, 1, "yes  no", b.Tab.Style(Style{Attrs: Bold}))
	e := NewEncoder(DefaultCaps)
	e.Inline = true
	first := string(e.Encode(nil, b, Cursor{}))
	b.SetString(2, 1, "YES", 0)
	b.SetString(0, 2, "hint", 0)
	second := string(e.Encode(nil, b, Cursor{}))
	for i, out := range []string{first, second} {
		if m := absoluteMove.FindString(out); m != "" {
			t.Fatalf("frame %d moves the cursor by screen position with %q: %q", i+1, m, out)
		}
	}
	if !strings.Contains(first, "question") || !strings.Contains(second, "YES") || !strings.Contains(second, "hint") {
		t.Fatalf("frames %q and %q lack their text", first, second)
	}
	if x, y := e.Pos(); y < 0 || y > 2 || x > 12 {
		t.Fatalf("Pos is %d,%d, outside the frame", x, y)
	}
}
