package tuie2e

import (
	"strings"
	"testing"
)

func TestTitleCenteredBetweenPaneCorners(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, `[appearance]
window_button_style = "dots"
window_button_position = "left"
window_title_align = "center"
window_title_position = "top"
`)
	killDaemon(t, base)
	mustCLI(t, base, "new", "sky", "--detach")
	mustCLI(t, base, "set-window", "-s", "sky", "--name", "Galaxy")
	term := startIn(t, base, startOpts{cols: 80, rows: 16, args: []string{"attach", "sky"}})
	waitUntil(t, "the pane title and buttons", uiTimeout, func() (bool, string) {
		row := titleRowWithDots(term.Screen())
		return strings.Contains(row, "Galaxy"), row
	})
	saveCockpitFrames(t, term, "title")
	row := titleRowWithDots(term.Screen())
	first := runeCol(row, "Galaxy")
	left, right := strings.IndexAny(row, "╭┌"), strings.LastIndexAny(row, "╮┐")
	if left < 0 || right < 0 {
		t.Fatalf("missing pane corners in %q", row)
	}
	lo, hi := len([]rune(row[:left])), len([]rune(row[:right]))
	offset := 2*first + len("Galaxy") - 1 - lo - hi
	t.Logf("pane %d..%d, title %d..%d, offset %.1f cells", lo, hi, first, first+5, float64(offset)/2)
	if offset < -1 || offset > 1 {
		t.Errorf("off center: %s", row)
	}
}
