package app

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

func historyContent() string {
	var b strings.Builder
	b.WriteString("\x1b[2J\x1b[H")
	for i := range 120 {
		switch i % 6 {
		case 0:
			fmt.Fprintf(&b, "line %d plain text\r\n", i)
		case 1:
			fmt.Fprintf(&b, "\x1b[38;2;200;100;50;48;2;20;40;60mline %d colour\x1b[m tail\r\n", i)
		case 2:
			fmt.Fprintf(&b, "line %d see https://example.com/%d here\r\n", i, i)
		case 3:
			fmt.Fprintf(&b, "line %d \xe6\xbc\xa2\xe5\xad\x97 wide\r\n", i)
		case 4:
			fmt.Fprintf(&b, "\x1b]8;;https://osc.example/%d\x07osc %d\x1b]8;;\x07\r\n", i, i)
		default:
			fmt.Fprintf(&b, "\x1b[1mbold %d\x1b[m\r\n", i)
		}
	}
	b.WriteString("last line")
	return b.String()
}

// TestHistoryPaneMatchesItsText checks that a pane scrolled into its
// history, and a pane in copy mode, drawn from cells, leave the canvas with
// the cells its text from renderTerminal parses to: history rows above
// screen rows, the copy cursor, char, line and block selections across both,
// and search matches.
func TestHistoryPaneMatchesItsText(t *testing.T) {
	for _, name := range []string{"lone", "tiled", "dimmed"} {
		t.Run(name, func(t *testing.T) {
			m, win := fastPathOS(t, "bottom")
			switch name {
			case "tiled":
				m = keyPaneOS(t, io.Discard)
				win = m.Windows[0]
			case "dimmed":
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
			win.WriteOutput([]byte(historyContent()))
			win.MarkContentDirty()
			sb := win.ScrollbackLen()
			if sb < 20 {
				t.Fatalf("the pane kept %d history lines, want at least 20", sb)
			}
			const off = 7
			top := sb - off
			steps := []struct {
				name string
				set  func()
			}{
				{"scrolled", func() { win.ScrollbackOffset = off }},
				{"copy cursor", func() {
					win.EnterCopyMode()
					win.ScrollbackOffset, win.CopyMode.ScrollOffset = off, off
					win.CopyMode.CursorX, win.CopyMode.CursorY = 3, 2
				}},
				{"visual char", func() {
					win.CopyMode.State = terminal.CopyModeVisualChar
					win.CopyMode.VisualStart = terminal.Position{X: 2, Y: top + 1}
					win.CopyMode.VisualEnd = terminal.Position{X: 10, Y: top + off + 2}
				}},
				{"visual line", func() { win.CopyMode.State = terminal.CopyModeVisualLine }},
				{"visual block", func() { win.CopyMode.State = terminal.CopyModeVisualBlock }},
				{"search", func() {
					win.CopyMode.State = terminal.CopyModeNormal
					win.CopyMode.SearchMatches = []terminal.SearchMatch{
						{Line: top + 2, StartX: 0, EndX: 4},
						{Line: top + 3, StartX: 5, EndX: 9},
						{Line: sb + 1, StartX: 1, EndX: 6},
					}
					win.CopyMode.CurrentMatch = 1
				}},
				{"bottom", func() {
					win.CopyMode.SearchMatches = nil
					win.ScrollbackOffset, win.CopyMode.ScrollOffset = 0, 0
					win.CopyMode.State = terminal.CopyModeVisualChar
					win.CopyMode.VisualStart = terminal.Position{X: 1, Y: sb + 1}
					win.CopyMode.VisualEnd = terminal.Position{X: 3, Y: sb + 3}
				}},
				{"left", func() { win.ExitCopyMode(); win.ScrollbackOffset = 0 }},
			}
			for _, st := range steps {
				st.set()
				win.MarkContentDirty()
				if win.InCopyMode() {
					if name == "lone" {
						d := m.chooseDirectPane()
						if d.w == nil || !d.view {
							t.Fatalf("%s: the pane was not drawn from its cells as a history view (drawn %v)", st.name, d.w != nil)
						}
						d.release()
					}
				}
				c, _ := m.composeFrameParts()
				direct := c.testLines()
				if pd := m.paneDrawFor(win.ID); win.InCopyMode() && (!pd.viewed || pd.gen != m.direct.gen || (name == "dimmed") != (pd.dimmed > 0)) {
					t.Fatalf("%s: the frame did not draw the pane from its cells as a history view (viewed %v, dim %d)", st.name, pd.viewed, pd.dimmed)
				}

				fastPathDisabled = true
				win.MarkContentDirty()
				ref, _ := m.composeFrameParts()
				fastPathDisabled = false
				refLines := ref.testLines()
				for y := range refLines {
					for x := range refLines[y] {
						a, b := &direct[y][x], &refLines[y][x]
						if !a.Equal(b) || a.Link != b.Link {
							t.Fatalf("%s: cell %d,%d: from the cells %q %+v %+v, from the text %q %+v %+v", st.name, x, y, a.Content, a.Style, a.Link, b.Content, b.Style, b.Link)
						}
					}
				}
				win.MarkContentDirty()
				_, _ = m.composeFrameParts()
			}
		})
	}
}
