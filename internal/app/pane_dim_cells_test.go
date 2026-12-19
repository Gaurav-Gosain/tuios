package app

import (
	"fmt"
	"io"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

// TestDimmedPaneMatchesItsText checks that an unfocused pane dimmed by
// DimUnfocused, drawn from its emulator's cells, leaves the canvas with the
// cells its dimmed text from renderTerminal parses to, with and without the
// foreground dimmed, and with links on the dimmed pane.
func TestDimmedPaneMatchesItsText(t *testing.T) {
	for _, tc := range []struct {
		name  string
		fg    bool
		links bool
	}{{"bg", false, false}, {"fg", true, false}, {"links", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			orig := config.Global
			config.Global.Motion = config.MotionNone
			t.Cleanup(func() { config.Global = orig })
			m := tiledKeystrokeOS(t, 2, keyCols, keyRows)
			m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
			t.Cleanup(m.CloseScreen)
			m.Settings.DimUnfocused = 40
			m.Settings.DimForeground = tc.fg
			content := fastPathContent
			if tc.links {
				content += "\r\n" + linkedPaneContent
			}
			for _, w := range m.Windows {
				w.WriteOutput([]byte("\x1b[2J\x1b[H" + content))
				w.MarkContentDirty()
			}
			m.chooseDirectPanes()
			dimmed := false
			for _, d := range m.direct.list {
				if d.dim > 0 && d.links == tc.links {
					dimmed = true
				}
			}
			got := ""
			for _, d := range m.direct.list {
				got += fmt.Sprintf(" %s dim=%d links=%v;", d.w.ID, d.dim, d.links)
			}
			m.direct.release()
			if !dimmed {
				t.Fatalf("the unfocused pane was not drawn from its cells with dim:%s", got)
			}
			for step, write := range []string{"", "\x1b[2;1Hchanged row", "\x1b[3;3H\x1b[42mgreen\x1b[m"} {
				for _, w := range m.Windows {
					w.WriteOutput([]byte(write))
					w.MarkContentDirty()
				}
				c, _ := m.composeFrameParts()
				direct := c.testLines()

				fastPathDisabled = true
				for _, w := range m.Windows {
					w.MarkContentDirty()
				}
				ref, _ := m.composeFrameParts()
				fastPathDisabled = false
				refLines := ref.testLines()
				for y := range refLines {
					for x := range refLines[y] {
						a, b := &direct[y][x], &refLines[y][x]
						if !a.Equal(b) || a.Link != b.Link {
							t.Fatalf("step %d cell %d,%d: from the emulator %q %+v %+v, from the text %q %+v %+v", step, x, y, a.Content, a.Style, a.Link, b.Content, b.Style, b.Link)
						}
					}
				}
				for _, w := range m.Windows {
					w.MarkContentDirty()
				}
				_, _ = m.composeFrameParts()
			}
		})
	}
}
