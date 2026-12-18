package app

import (
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"

	"github.com/Gaurav-Gosain/tuios/internal/termio"
)

const linkedPaneContent = "see https://example.com/a?b=1 here\r\n" +
	"\x1b]8;id=x;https://osc.example/p\x07osc link\x1b]8;;\x07 and \x1b]8;;tuios://window/abcdefgh12\x07own\x1b]8;;\x07\r\n" +
	"wrap " + "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" + " https://long.example/" + "pppppppppppppppppppppppppppppppppppppppp" + "\r\n" +
	"\x1b[31mred https://red.example\x1b[m \xe6\xbc\xa2\xe5\xad\x97 http://wide.example/\xe6\xbc\xa2 end\r\n" +
	"no link: ftp:/ nope\r\n"

// TestLinkedPaneMatchesItsText checks that a pane whose text holds links,
// drawn from its emulator's cells, leaves the canvas with the cells its text
// from renderTerminal parses to: bare addresses, an address wrapped over two
// rows, OSC 8 links and a tuios: link, on the first frame and after a row
// changes.
func TestLinkedPaneMatchesItsText(t *testing.T) {
	for _, tiled := range []bool{false, true} {
		name := "lone"
		if tiled {
			name = "tiled"
		}
		t.Run(name, func(t *testing.T) {
			m, win := fastPathOS(t, "bottom")
			if tiled {
				m = keyPaneOS(t, io.Discard)
				win = m.Windows[0]
			}
			win.WriteOutput([]byte("\x1b[2J\x1b[H" + linkedPaneContent))
			win.MarkContentDirty()
			if m.screen == nil {
				m.UseScreen(io.Discard, []string{"TERM=xterm-256color"}, colorprofile.TrueColor, termio.Output{Raw: true})
			}
			d := m.chooseDirectPane()
			if d.w == nil || !d.links {
				t.Fatalf("the pane was not drawn from its cells with links (drawn %v, links %v)", d.w != nil, d.links)
			}
			d.release()
			for step, write := range []string{"", "\x1b[6;1Hgo to https://typed.example now", "\x1b[1;5Hhttps://over.example", "\x1b[3;1H\x1b[2K"} {
				win.WriteOutput([]byte(write))
				win.MarkContentDirty()
				c, _ := m.composeFrameParts()
				direct := c.testLines()

				fastPathDisabled = true
				win.MarkContentDirty()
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
				win.MarkContentDirty()
				_, _ = m.composeFrameParts()
			}
			if !strings.Contains(win.Terminal.String(), "typed.example") {
				t.Fatal("the typed text is not on the screen")
			}
		})
	}
}
