package phone

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

func tabletPane(t *testing.T, cols int) (*App, *typedPane, *ui.Tester) {
	t.Helper()
	p := &typedPane{artPane: artPane{termview.New(cols, 24, TermPalette(true), nil)}}
	a, tt := openWith(t, &artBackend{}, onePane("one"), p, 1280, 800, 1)
	return a, p, tt
}

func fromMenu(t *testing.T, tt *ui.Tester, path ...string) {
	t.Helper()
	button := "Pane menu"
	if _, ok := tt.AccessNamed("Menu of one"); ok {
		button = "Menu of one"
	}
	press(t, tt, button)
	for _, name := range path {
		press(t, tt, name)
	}
	tt.Advance(time.Second)
}

// TestTextGrowsToFillATablet: the text of a pane gets larger to use the width,
// and the pane keeps its size.
func TestTextGrowsToFillATablet(t *testing.T) {
	a, p, tt := tabletPane(t, 80)
	v := a.viewOf(t, onePane("one"))
	if v.ps.grown <= 1.1 {
		t.Fatalf("the text grew %v times", v.ps.grown)
	}
	if f := p.t.Frame(); f.Cols != 80 || f.Rows != 24 {
		t.Fatalf("the pane is %dx%d", f.Cols, f.Rows)
	}
	p.t.Resize(200, 24)
	a.openOf(onePane("one")).repaint()
	frames(tt)
	if v.ps.grown != 1 {
		t.Fatalf("a pane wider than the screen grew %v times", v.ps.grown)
	}
}

// TestMenuSizesTheText: the menu makes the text of the pane larger and
// smaller, and Automatic gives the first size back.
func TestMenuSizesTheText(t *testing.T) {
	a, _, tt := tabletPane(t, 80)
	size := a.term.scale.Peek
	fromMenu(t, tt, "View", "Larger text")
	fromMenu(t, tt, "View", "Larger text")
	large := size()
	if large <= 1.1 {
		t.Fatalf("the text is %v times as large", large)
	}
	fromMenu(t, tt, "View", "Smaller text")
	if size() >= large {
		t.Fatalf("the text stays %v times as large", size())
	}
	fromMenu(t, tt, "View", "Automatic text size")
	if size() != 1 {
		t.Fatalf("the text is %v times as large", size())
	}
}

// TestTheMenuClosesAlone: Back closes the menu and sends nothing to the pane.
func TestTheMenuClosesAlone(t *testing.T) {
	a, p, tt := tabletPane(t, 80)
	press(t, tt, "Menu of one")
	tt.Advance(time.Second)
	if !tt.HasText("Find in pane") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	top, _ := a.peekTop()
	if tt.HasText("Find in pane") || top.Kind != routePane || p.got != "" {
		t.Fatalf("the menu shows %v, the pane got %q", tt.HasText("Find in pane"), p.got)
	}
}

type sizingPane struct {
	artPane
	cols, rows, uses int
}

func (p *sizingPane) Fit(cols, rows int) { p.cols, p.rows = cols, rows }

func (p *sizingPane) Used() { p.uses++ }

// TestPhoneKeepsAWidePaneUntilAsked: a pane keeps its size until the person
// asks for the size of the device in the menu, and gets it back there.
func TestPhoneKeepsAWidePaneUntilAsked(t *testing.T) {
	p := &sizingPane{artPane: artPane{termview.New(160, 40, TermPalette(true), nil)}}
	_, tt := openWith(t, &artBackend{}, onePane("one"), p, 390, 844, 1)
	if p.cols != 0 || p.rows != 0 {
		t.Fatalf("the pane got %dx%d without a question", p.cols, p.rows)
	}
	fromMenu(t, tt, "View", "Fit the pane to this device")
	if p.cols < 35 || p.cols > 50 || p.rows < 6 {
		t.Fatalf("the pane got %dx%d", p.cols, p.rows)
	}
	press(t, tt, "Close")
	fromMenu(t, tt, "View", "Fit the pane to this device")
	if p.cols != 0 || p.rows != 0 {
		t.Fatalf("the pane keeps %dx%d", p.cols, p.rows)
	}
}

// TestPaneFitsThisDevice: with the setting on, a pane asks for the size of its
// room, less with the keyboard open. It says that it is used at a
// touch, and not when it only shows. A pane that no longer shows asks for
// nothing.
func TestPaneFitsThisDevice(t *testing.T) {
	p := &sizingPane{artPane: artPane{termview.New(160, 40, TermPalette(true), nil)}}
	a, tt := openWith(t, &artBackend{}, onePane("one"), p, 1280, 800, 1)
	a.setSettings(func(s *Settings) { s.FitPanes = true })
	frames(tt)
	cols, rows, uses := p.cols, p.rows, p.uses
	if cols < 100 || rows < 25 {
		t.Fatalf("opened: %d by %d, used %d times", cols, rows, uses)
	}
	p.t.Resize(cols, rows)
	tt.SetInsets(0, 0, 300, 0)
	tt.Advance(time.Second)
	if p.cols != cols || rows-p.rows < 14 || p.uses != uses {
		t.Fatalf("the keyboard: %d by %d, used %d times", p.cols, p.rows, p.uses)
	}
	tt.SetInsets(0, 0, 0, 0)
	tt.Advance(time.Second)
	tapAt(tt, 800, 300)
	if p.cols != cols || p.rows != rows || p.uses <= uses {
		t.Fatalf("a touch: %d by %d, used %d times, opened %d by %d", p.cols, p.rows, p.uses, cols, rows)
	}
	a.back()
	tt.Advance(time.Second)
	if p.cols != 0 || p.rows != 0 {
		t.Fatalf("hidden: %d by %d", p.cols, p.rows)
	}
}
