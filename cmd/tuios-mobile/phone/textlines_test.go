//go:build mygo0

package phone

import (
	"image"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// TestPaneDrawsLinesAndCursor draws each line under text in a color of its
// own, and a bar cursor. The pixels of each one are there and in the right
// amount: a curly line is taller than a single one, and dots cover less.
func TestPaneDrawsLinesAndCursor(t *testing.T) {
	area := func(text string) (r image.Rectangle, n int) {
		term := termview.New(30, 6, TermPalette(NewStyle(true)), nil)
		_, _ = term.Write([]byte(text))
		a := New(&artBackend{t: term}, Hooks{}, Settings{})
		a.SystemDark = true
		a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
		tt := ui.NewTesterWith(a.View, 390, 700, ui.TesterOptions{Dark: true})
		tt.SetScale(2)
		for range 4 {
			tt.Frame()
		}
		img := tt.Image()
		for y := range img.Bounds().Dy() {
			for x := range img.Bounds().Dx() {
				if c := img.RGBAAt(x, y); c.R > 200 && c.G < 60 && c.B < 60 {
					r, n = r.Union(image.Rect(x, y, x+1, y+1)), n+1
				}
			}
		}
		return r, n
	}
	line := func(style string) (image.Rectangle, int) {
		return area("\x1b[" + style + ";58:2::255:0:0m          \x1b[0m")
	}
	single, all := line("4")
	if single.Dx() < 100 || single.Dy() > 4 {
		t.Fatalf("the single line covers %v", single)
	}
	if double, n := line("4:2"); double.Dy() <= single.Dy() || n != 2*all {
		t.Errorf("the double line covers %v in %d pixels, and the single one %d", double, n, all)
	}
	if curly, _ := line("4:3"); curly.Dy() <= single.Dy() || curly.Dx() < 100 {
		t.Errorf("the curly line covers %v", curly)
	}
	for _, style := range []string{"4:4", "4:5"} {
		if r, n := line(style); n == 0 || n >= all || r.Dx() < 100 {
			t.Errorf("%s covers %v in %d pixels, want gaps in it", style, r, n)
		}
	}
	bar, _ := area("\x1b]12;#ff0000\x1b\\\x1b[6 q")
	under, _ := area("\x1b]12;#ff0000\x1b\\\x1b[4 q")
	if bar.Dy() < 3*bar.Dx() || under.Dx() < 2*under.Dy() {
		t.Errorf("the bar covers %v and the underline cursor %v", bar, under)
	}
}
