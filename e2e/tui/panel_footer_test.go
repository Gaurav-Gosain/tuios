package tuie2e

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestPanelFooterPadding(t *testing.T) {
	for _, panel := range []struct {
		name, sign string
		keys       []any
		command    string
	}{
		{"restart", "These come back", nil, "Restart the daemon"},
		{"keybindings", "Keybindings", []any{tuitest.Ctrl('b'), "?"}, ""},
		{"quit", "Detach", []any{tuitest.Ctrl('b'), "q"}, ""},
		{"settings", "Settings", []any{","}, ""},
		{"preset", "(in use)", nil, "Keybind preset"},
		{"palette", "Command palette", []any{tuitest.Ctrl('b'), "P"}, ""},
	} {
		t.Run(panel.name, func(t *testing.T) {
			base := t.TempDir()
			writeConfig(t, base, "[appearance]\nconfirm_quit = true\n")
			term := attachClientIn(t, base, nil)
			before := readCells(term.Screen())
			if panel.command != "" {
				openPaletteRow(t, term, strings.ToLower(panel.command), panel.command)
			} else {
				sendKeys(t, term, panel.keys...)
			}
			if panel.name == "palette" {
				waitPaletteOpen(t, term, "to check the footer")
			} else if err := term.WaitForText(panel.sign, uiTimeout); err != nil {
				t.Fatalf("missing %q: %v\n%s", panel.sign, err, term.Snapshot())
			}
			s := term.Screen()
			saveCockpitFrames(t, term, panel.name)
			after := readCells(s)
			r := findOverlay(before, after, modeBg(before))
			if r.cells == 0 {
				t.Fatal("panel missing")
			}
			width := r.x1 - r.x0 + 1
			footer := span(s.Line(r.y1), r.x0, r.x1+1)
			if !strings.Contains(footer, "esc") && !strings.Contains(footer, "close") {
				t.Fatalf("missing footer in %q", footer)
			}
			edge := span(s.Line(r.y1+1), r.x0, r.x1+1)
			t.Logf("footer row %d, width %d, cells below %d", r.y1, width, strings.Count(edge, "▀"))
			if edge != strings.Repeat("▀", width) {
				t.Errorf("the row under the footer differs from the palette: %q", edge)
			}
		})
	}
}
