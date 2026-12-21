package app

import (
	"strings"
	"testing"

	"tuios.dev/ui/uitest"
)

// TestBoardFootReadsClean draws the board page at a few widths. The key
// hints end before the note on the right, so no hint letter runs into it.
func TestBoardFootReadsClean(t *testing.T) {
	for _, w := range []int{132, 110, 96} {
		ti := ThemeIndex("tokyonight")
		m := New(w, 40)
		m.Show(PageIndex("board"), ti, 0)
		h := uitest.New(m.UI(), w, 40, Fitted(ti, 0))
		h.Now = ShotTime
		h.Draw()
		x, y, ok := h.Find("Drag a card")
		if !ok {
			t.Fatalf("width %d: the board note is missing:\n%s", w, h.Text())
		}
		row := []rune(h.Screen()[y])
		if x > 0 && row[x-1] != ' ' {
			t.Errorf("width %d: the foot reads %q", w, strings.TrimSpace(string(row)))
		}
	}
}
