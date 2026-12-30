package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func TestMenuTextSizeFits(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 2} {
		tt := ui.NewTester(func() {
			column().Children(func() {
				x := menuRow{name: "Text size", icon: "a-large-small", size: &sizeChoice{now: fixed("150%"), own: func() bool { return false }}}
				x.sizeRow(true, func() float32 { return touch })
			})
		}, 296, 380)
		tt.SetPreferences(ui.Preferences{TextScale: scale})
		tt.Advance(time.Second)
		var edge float32
		for _, label := range []string{"Smaller text", "Automatic text size", "Larger text"} {
			i, ok := tt.AccessNamed(label)
			b := i.Bounds
			if !ok || b.W < touch || b.H < touch || b.X < edge-0.1 || b.X+b.W > 296.1 {
				t.Errorf("scale %g, %s at %v after %g", scale, label, b, edge)
			}
			edge = b.X + b.W
		}
		tt.Close()
	}
}

func TestFoldedPaneMenuShowsView(t *testing.T) {
	p := &typedPane{artPane: artPane{termview.New(80, 24, TermPalette(true), nil)}}
	a, tt := openWith(t, &artBackend{}, onePane("one"), p, 701, 841, 2)
	tt.SetPreferences(ui.Preferences{TextScale: 2})
	tt.Advance(time.Second)
	fromMenu(t, tt, "View")
	if !a.menus.open.Peek() {
		t.Fatal("View did not open in the menu.")
	}
	for _, label := range []string{"Smaller text", "Automatic text size", "Larger text", "Back", "Close"} {
		info, ok := tt.AccessNamed(label)
		if !ok || info.Offscreen || info.Bounds.H < touch || info.Bounds.W < touch {
			t.Errorf("%s is outside the menu at %v", label, info.Bounds)
		}
	}
}

func TestPaneMenuOpensInPlaceWithReducedMotion(t *testing.T) {
	p := &typedPane{artPane: artPane{termview.New(80, 24, TermPalette(true), nil)}}
	_, tt := openWith(t, &artBackend{}, onePane("one"), p, 402, 874, 1)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetInsets(59, 0, 34, 0)
	tt.Advance(time.Second)
	menu, ok := tt.AccessNamed("Pane menu")
	if !ok {
		t.Fatal("The pane menu button is missing.")
	}
	pt := menu.Bounds.Center()
	tt.FingerDown(pt)
	tt.FingerUp(pt)
	sample := func() (ui.Rect, [4]uint32) {
		tt.Advance(0)
		info, ok := tt.AccessNamed("New pane")
		if !ok || info.Offscreen || info.Bounds.H < touch {
			t.Fatalf("New pane is missing or too small at %v.", info.Bounds)
		}
		r, g, b, a := tt.Image().At(6, int(info.Bounds.Center().Y)).RGBA()
		return info.Bounds, [4]uint32{r, g, b, a}
	}
	start, fill := sample()
	for range 12 {
		next, color := sample()
		if next != start || color != fill {
			t.Fatalf("The menu moved from %v to %v or changed color from %v to %v.", start, next, fill, color)
		}
	}
}
