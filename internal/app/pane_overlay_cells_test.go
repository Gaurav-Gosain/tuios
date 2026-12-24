package app

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/colorprofile"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

// TestOverlaidPaneMatchesItsText checks that a pane under a link hover, a
// copy flash, drawn from cells, leaves the canvas with
// the cells its text from renderTerminal parses to, on a lone focused pane
// and on a dimmed unfocused one. The clock is frozen: the flash moves with
// time, so the two frames must see the same moment.
func TestOverlaidPaneMatchesItsText(t *testing.T) {
	for _, name := range []string{"lone", "dimmed"} {
		t.Run(name, func(t *testing.T) {
			m, win := fastPathOS(t, "bottom")
			if name == "dimmed" {
				orig := config.Global
				config.Global.Motion = config.MotionNone
				t.Cleanup(func() { config.Global = orig })
				m = tiledKeystrokeOS(t, 2, keyCols, keyRows)
				m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
				t.Cleanup(m.CloseScreen)
				m.Settings.DimUnfocused = 40
				for i, w := range m.Windows {
					if i != m.FocusedWindow {
						win = w
					}
				}
			}
			if m.screen == nil {
				m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
			}
			m.Settings.CopyFlash = true
			m.Settings.CopyFlashMs = int(time.Hour / time.Millisecond)
			now := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
			m.clock = func() time.Time { return now }
			win.WriteOutput([]byte(historyContent() + "\r\n" + linkedPaneContent))
			win.MarkContentDirty()
			sb := win.ScrollbackLen()
			rows := win.Terminal.Height()
			row0 := rows - 6
			steps := []struct {
				name string
				set  func()
			}{
				{"bare hover", func() {
					m.linkHoverOn = true
					m.linkHover = PaneLink{WindowID: win.ID, URL: "https://example.com/a?b=1", Y0: row0, X0: 4, Y1: row0, X1: 28}
				}},
				{"marked hover", func() {
					m.linkHover = PaneLink{WindowID: win.ID, URL: "https://osc.example/p", Params: "id=x", Marked: true, Y0: row0 + 1, X0: 0, Y1: row0 + 1, X1: 7}
				}},
				{"flash", func() {
					m.linkHoverOn = false
					m.copyFlash = &copyFlash{WindowID: win.ID, Start: terminal.Position{X: 2, Y: sb + row0 - 3}, End: terminal.Position{X: 12, Y: sb + row0 + 2}, At: now.Add(-30 * time.Minute)}
				}},
				{"flash and hover", func() {
					m.linkHoverOn = true
					m.linkHover = PaneLink{WindowID: win.ID, URL: "https://example.com/a?b=1", Y0: row0, X0: 4, Y1: row0, X1: 28}
				}},
			}
			for _, st := range steps {
				st.set()
				win.MarkContentDirty()
				c, _ := m.composeFrameParts()
				direct := c.testLines()
				pd := m.paneDrawFor(win.ID)
				if !pd.viewed || pd.gen != m.direct.gen || (name == "dimmed") != (pd.dimmed > 0) {
					t.Fatalf("%s: the frame did not draw the pane from its cells with its overlay (viewed %v, dim %d)", st.name, pd.viewed, pd.dimmed)
				}

				fastPathDisabled = true
				win.MarkContentDirty()
				ref, _ := m.composeFrameParts()
				fastPathDisabled = false
				refLines := ref.testLines()
				if strings.HasPrefix(st.name, "flash") && !m.CopyFlashActive() {
					t.Fatalf("%s: the copy flash is not running on the frozen clock", st.name)
				}
				for y := range refLines {
					for x := range refLines[y] {
						a, b := &direct[y][x], &refLines[y][x]
						if !a.Equal(b) || a.Link != b.Link {
							t.Fatalf("%s: cell %d,%d: from the cells %q %+v %+v, from the text %q %+v %+v", st.name, x, y, a.Content, a.Style, a.Link, b.Content, b.Style, b.Link)
						}
					}
				}
			}
		})
	}
}
