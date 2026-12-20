package app_test

import (
	"testing"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/apptest"
)

// TestFocusedTitleIsBold: the focused pane's title differs from the others by
// attribute, not only by colour, at truecolor and at 16 colours (what NO_COLOR
// falls back to). Negative control: return st unchanged from focusMark.
func TestFocusedTitleIsBold(t *testing.T) {
	for name, opts := range map[string][]apptest.Option{
		"truecolor": {apptest.Panes(2)},
		"16 colors": {apptest.Panes(2), apptest.Colors16()},
	} {
		t.Run(name, func(t *testing.T) {
			f := apptest.New(t, opts...)
			focused := f.M.GetFocusedWindow()
			if focused == nil {
				t.Fatal("no focused pane")
			}
			bold := map[bool]int{}
			for _, w := range f.M.Windows {
				x, y, ok := f.Find(w.Title())
				if !ok {
					t.Fatalf("title %q is not on screen:\n%s", w.Title(), f.Text())
				}
				isBold := f.Cell(x, y).Attrs&uv.AttrBold != 0
				if isBold != (w == focused) {
					t.Errorf("title %q: bold=%v, focused=%v", w.Title(), isBold, w == focused)
				}
				if isBold {
					bold[true]++
				}
			}
			if bold[true] != 1 {
				t.Errorf("%d titles are bold, want exactly the focused one", bold[true])
			}
		})
	}
}
