package app

import (
	"image/color"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/charmbracelet/x/ansi"
)

// TestTheTextUnderAListIsNotCut: the text under a list wraps at the width that
// it is drawn in, so no word loses its end, on a narrow and on a wide screen.
//
// Negative control: with cfg.Width in place of cfg.Width-2, the words at the
// end of a full row lose two letters.
func TestTheTextUnderAListIsNotCut(t *testing.T) {
	const text = "What you let agents and other machines do, and what you refused. Press enter to see it or remove it."
	for _, width := range []int{50, 60, 70, 80, 120} {
		m := inboxOS(t, zeroSettle())
		m.Width, m.Height = width, 24
		out, _, _ := m.renderListOverlay(listOverlay{
			Kind: "settings", Title: "Settings", Width: 80, MaxVisible: 3, Count: 1,
			RenderRow: func(int, bool, color.Color, chromekit.Palette, int) string { return "row" },
			DetailFor: func(width int) []string { return wrapPlain(text, width) },
		})
		if got := strings.Join(strings.Fields(ansi.Strip(out)), " "); !strings.Contains(got, text) {
			t.Errorf("at %d columns the text is cut:\n%s", width, ansi.Strip(out))
		}
	}
}
