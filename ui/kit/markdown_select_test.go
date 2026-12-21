package kit

import (
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

func TestMarkdownDrawsAtTheHeightItAsks(t *testing.T) {
	f := frame(t, 16, 4, token.TrueColor)
	m := &Markdown{Source: "alpha beta gamma"}
	h := m.Height(f, 16)
	m.Draw(f, cell.Rect{W: 16, H: h})
	if got := rowText(f, 0); h != 1 || got != "alpha beta gamma" {
		t.Fatalf("Height said %d rows and the first row is %q, want 1 row with the whole text", h, got)
	}
}

func TestMarkdownOutsideTheCutSpillsNothing(t *testing.T) {
	f := frame(t, 30, 10, token.TrueColor)
	prev := f.Cut(cell.Rect{Y: 5, W: 30, H: 5})
	m := &Markdown{Source: "alpha\n\nbeta"}
	m.Draw(f, cell.Rect{Y: 1, W: 30, H: 3})
	f.Restore(prev)
	if _, n := f.Spills(); n != 0 {
		t.Fatalf("a text scrolled out of view spilled %d cells", n)
	}
}

func mouse(a ui.MouseAction, x, y int) ui.Event {
	return ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: x, Y: y, Button: ui.Left, Action: a, Count: 1}}
}

func TestMarkdownDragSelectsAndCopies(t *testing.T) {
	f := frame(t, 30, 3, token.TrueColor)
	m := &Markdown{Source: "alpha beta gamma delta"}
	r := cell.Rect{W: 30, H: 3}
	m.Draw(f, r)
	plain := f.Buf.At(6, 0).Style
	m.Update(mouse(ui.Press, 6, 0))
	m.Draw(f, r)
	m.Update(mouse(ui.Motion, 15, 0))
	m.Update(mouse(ui.Release, 15, 0))
	m.Draw(f, r)
	if f.Buf.At(6, 0).Style == plain || f.Buf.At(15, 0).Style == plain {
		t.Fatal("the dragged cells are not drawn as a selection")
	}
	if f.Buf.At(5, 0).Style != plain || f.Buf.At(16, 0).Style != plain {
		t.Fatal("cells outside the drag are drawn as a selection")
	}
	a := m.Update(ui.Key("ctrl+c"))
	if a.Kind != ui.Copy || a.Text != "beta gamma" {
		t.Fatalf("ctrl+c gave %v %q, want Copy of %q", a.Kind, a.Text, "beta gamma")
	}
	m.Update(mouse(ui.Press, 25, 2))
	if _, ok := m.Selection(); ok {
		t.Fatal("a click drops the selection, but it is still there")
	}
}

func TestScrollLeavesTheWheelWhenTheContentFits(t *testing.T) {
	f := frame(t, 20, 10, token.TrueColor)
	wheel := ui.Event{Kind: ui.MouseEvent, Mouse: ui.Mouse{X: 2, Y: 2, Button: ui.WheelDown, Action: ui.Wheel}}
	s := &Scroll{}
	s.Content = 3
	s.Draw(f, cell.Rect{W: 20, H: 10}, func(*ui.Frame, cell.Rect, int) {})
	if s.Update(wheel).Used() {
		t.Fatal("a view whose content fits took the wheel, so the view around it cannot scroll")
	}
	s.Content = 30
	s.Draw(f, cell.Rect{W: 20, H: 10}, func(*ui.Frame, cell.Rect, int) {})
	if !s.Update(wheel).Used() {
		t.Fatal("a view whose content overflows did not take the wheel")
	}
}

func TestTextareaPadMovesTheText(t *testing.T) {
	f := frame(t, 20, 3, token.TrueColor)
	ta := &Textarea{Pad: 2}
	ta.SetValue("hi")
	ta.Draw(f, cell.Rect{Y: 1, W: 20, H: 1}, 0)
	if got := rowText(f, 1); got != "   hi" {
		t.Fatalf("row is %q, want the text after one column and two of pad", got)
	}
}
