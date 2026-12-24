//go:build mygo0

package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// TestPaneMenuOpensOnTap taps the pane menu's button, as a finger does: a
// touch screen has no secondary button and no menu key, so the menu must
// open on a plain tap.
func TestPaneMenuOpensOnTap(t *testing.T) {
	term := termview.New(24, 12, termview.Palette{}, nil)
	a := New(&artBackend{t: term}, Hooks{}, Settings{})
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "w", Title: "art"}, false)
	tt := ui.NewTesterWith(a.View, 420, 820, ui.TesterOptions{Dark: true})
	tt.Frame()
	if err := tt.Click("Pane menu"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Larger text") {
		t.Fatalf("a tap on the pane menu shows no menu: %q", tt.Texts())
	}
	before := a.fontScale
	if err := tt.Click("Larger text"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.fontScale <= before {
		t.Fatalf("Larger text left the text size at %v", a.fontScale)
	}
}

func tabletPane(t *testing.T, cols, h int) (*App, *typedPane, *ui.Tester) {
	t.Helper()
	b := &tilesBackend{panes: map[string]*typedPane{}}
	a := New(b, Hooks{}, Settings{})
	at := time.Unix(1700000000, 0)
	a.Now = func() time.Time { return at }
	a.Open(Route{Kind: routePane, Machine: "m", Session: "s", Window: "one", Title: "one"}, false)
	tt := ui.NewTesterWith(a.View, 1280, h, ui.TesterOptions{Dark: true})
	frames(tt)
	p := b.panes["one"]
	p.t.Resize(cols, 24)
	frames(tt)
	return a, p, tt
}

// TestTextGrowsToFillATablet: the text of a pane gets larger to use the width,
// and the pane keeps its size.
func TestTextGrowsToFillATablet(t *testing.T) {
	a, p, tt := tabletPane(t, 80, 800)
	if a.grown <= 1.1 {
		t.Fatalf("the text grew %v times", a.grown)
	}
	if f := p.t.Frame(); f.Cols != 80 || f.Rows != 24 {
		t.Fatalf("the pane is %dx%d", f.Cols, f.Rows)
	}
	p.t.Resize(200, 24)
	frames(tt)
	if a.grown != 1 {
		t.Fatalf("a pane wider than the screen grew %v times", a.grown)
	}
}

// TestHoldChangesTheTextSizeAgain: a finger that stays on a button repeats it,
// and Auto gives the first size back.
func TestHoldChangesTheTextSizeAgain(t *testing.T) {
	a, _, tt := tabletPane(t, 80, 800)
	click(t, tt, "Pane menu")
	n, ok := tt.Access("Larger text")
	if !ok {
		t.Fatal(tt.Texts())
	}
	x, y := n.Bounds.X+n.Bounds.W/2, n.Bounds.Y+n.Bounds.H/2
	start := a.Now()
	tt.FingerDown(x, y)
	for i := range 10 {
		a.Now = func() time.Time { return start.Add(time.Duration(i) * 150 * time.Millisecond) }
		tt.Advance(150 * time.Millisecond)
		tt.Frame()
	}
	tt.FingerUp(x, y)
	frames(tt)
	if a.fontScale < 1.12*1.12*1.12 {
		t.Fatalf("a hold left the text at %v", a.fontScale)
	}
	held := a.fontScale
	click(t, tt, "Smaller text")
	if a.fontScale >= held {
		t.Fatalf("a tap after the hold left the text at %v", a.fontScale)
	}
	click(t, tt, "Automatic text size")
	if a.fontScale != 1 {
		t.Fatalf("Auto left the text at %v", a.fontScale)
	}
}

// TestCloseThePaneIsInReach: the last row of the menu stays above the keyboard.
func TestCloseThePaneIsInReach(t *testing.T) {
	for _, low := range []float32{0, 330} {
		a, _, tt := tabletPane(t, 80, 752)
		tt.SetInsets(24, 0, low, 0)
		frames(tt)
		click(t, tt, "Pane menu")
		n, _ := tt.Access("Text size")
		tt.Scroll(n.Bounds.X+60, 300, 0, 4000)
		if n.Bounds.W == 0 {
			tt.Scroll(1100, 300, 0, 4000)
		}
		tt.Advance(time.Second)
		frames(tt)
		last, ok := tt.Access("Close the pane")
		if !ok || last.Bounds.H < 44 || last.Bounds.Y+last.Bounds.H > 752-low {
			t.Fatalf("with a keyboard of %v, the last row is at %v", low, last.Bounds)
		}
		click(t, tt, "Close the pane")
		frames(tt)
		if a.closing == nil || a.menu != "" {
			t.Fatal(tt.Texts())
		}
	}
}

// TestBackAndATapOutsideCloseTheMenu: both leave the page as it was.
func TestBackAndATapOutsideCloseTheMenu(t *testing.T) {
	a, p, tt := tabletPane(t, 80, 800)
	click(t, tt, "Pane menu")
	tt.Key(0, ui.KeyBack)
	frames(tt)
	if a.menu != "" || a.top() == nil {
		t.Fatalf("Back left the menu %q and the page %v", a.menu, a.top())
	}
	click(t, tt, "Pane menu")
	if a.menu == "" {
		t.Fatal(tt.Texts())
	}
	tt.FingerDown(700, 500)
	tt.FingerUp(700, 500)
	frames(tt)
	if a.menu != "" || p.got != "" {
		t.Fatalf("a tap outside left the menu %q and sent %q", a.menu, p.got)
	}
}
