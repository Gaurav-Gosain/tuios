//go:build ghostty

package vt

import (
	"fmt"
	"strings"
	"testing"
)

// TestGhosttyLaysOutAKittyImage: a kitty image takes the same rows and leaves
// the cursor in the same place on both emulators. The daemon draws no pixels,
// so without this its text lands on top of the image after an attach.
func TestGhosttyLaysOutAKittyImage(t *testing.T) {
	const cols, rows = 20, 8
	place := func(w, h int) *KittyCommand {
		return &KittyCommand{Action: KittyActionTransmitPlace, Width: w, Height: h}
	}
	still, virtual, cells := place(30, 60), place(30, 60), place(30, 60)
	still.CursorMove, virtual.Virtual = 1, true
	cells.Columns, cells.Rows = 4, 2
	text := strings.Repeat("line\r\n", 5)
	for _, tc := range []struct {
		name, before string
		cmd          *KittyCommand
	}{
		{"at the top", "", place(30, 60)},
		{"after text", "abc", place(30, 60)},
		{"scrolls", text, place(30, 100)},
		{"taller than the screen", text, place(30, 700)},
		{"to the last column", text, place(200, 60)},
		{"to the last column at the bottom", text + "\r\n\r\n", place(200, 60)},
		{"wider than the screen", "ab", place(900, 40)},
		{"with a colour in the pen", "\x1b[41m" + text, place(30, 100)},
		{"in the origin mode", text + "\x1b[?6h\x1b[3;2H", place(30, 60)},
		{"in insert mode", "abcdef\r\x1b[4h", place(30, 20)},
		{"on the alternate screen", "\x1b[?1049h" + text, place(30, 100)},
		{"by its cells", "abc", cells},
		{"keeps the cursor", "abc", still},
		{"virtual", "abc", virtual},
		{"with no size", "abc", place(0, 0)},
	} {
		for _, mark := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/mark=%v", tc.name, mark), func(t *testing.T) {
				p := newDiffPair(t, cols, rows)
				p.pure.SetCellSize(10, 20)
				p.gh.SetCellSize(10, 20)
				p.write(t, []byte(tc.before))
				if mark {
					p.pure.ReserveKittyPlacement(tc.cmd)
					p.gh.ReserveKittyPlacement(tc.cmd)
				} else {
					h, w := KittyPlacementCells(tc.cmd, 10, 20)
					p.pure.ReserveKittyImageSpace(h, w)
					p.gh.ReserveKittyImageSpace(h, w)
				}
				if d := diffFull(p.pure, p.gh); d.found() {
					t.Fatalf("after the image: %s", d)
				}
				p.write(t, []byte("WORD\r\nnext"))
				if d := diffFull(p.pure, p.gh); d.found() {
					t.Errorf("after the text: %s", d)
				}
			})
		}
	}
}
