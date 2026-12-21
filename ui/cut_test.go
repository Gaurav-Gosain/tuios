package ui

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

func TestCutKeepsRealSpills(t *testing.T) {
	f := NewFrame(20, 10, fitted(t, token.TrueColor))
	f.Begin(time.Now())
	view := cell.Rect{X: 2, Y: 2, W: 10, H: 4}
	prev := f.Cut(view)
	card := cell.Rect{X: 2, Y: 0, W: 6, H: 8}
	in := f.Clip(card)
	f.Fill(card, 0)
	f.Text(2, 1, "above", 0, 6)
	f.Text(2, 7, "below", 0, 6)
	f.Restore(in)
	if _, n := f.Spills(); n != 0 {
		t.Fatalf("a card cut by a scrolled view spilled %d cells", n)
	}
	in = f.Clip(cell.Rect{X: 2, Y: 3, W: 3, H: 1})
	f.Text(2, 3, "too long", 0, 8)
	f.Restore(in)
	f.Restore(prev)
	if _, n := f.Spills(); n == 0 {
		t.Fatal("text that left its box inside the view did not count as a spill")
	}
	_, before := f.Spills()
	in = f.Clip(cell.Rect{X: 14, Y: 8, W: 2, H: 1})
	f.Text(14, 8, "long", 0, 4)
	f.Restore(in)
	if _, n := f.Spills(); n == before {
		t.Fatal("the cut stayed after Restore")
	}
}

// TestCutOffScreenIsNoSpill nests a scroll view whose view is below the
// screen inside a page that scrolls. Nothing under it shows, so what it
// draws is no spill.
//
// NEGATIVE CONTROL: with Cut keeping the empty clip as the cut, the empty
// cut reads as no cut, and the test fails at "a view off screen spilled".
func TestCutOffScreenIsNoSpill(t *testing.T) {
	f := NewFrame(20, 10, fitted(t, token.TrueColor))
	f.Begin(time.Now())
	page := f.Cut(cell.Rect{W: 20, H: 10})
	inner := f.Cut(cell.Rect{Y: 12, W: 20, H: 4})
	f.Fill(cell.Rect{Y: 12, W: 20, H: 4}, 0)
	f.Set(3, 13, 'x', 0)
	f.Restore(inner)
	if _, n := f.Spills(); n != 0 {
		t.Fatalf("ASSERTION: a view off screen spilled %d cells", n)
	}
	f.Set(3, 9, 'y', 0)
	f.Restore(page)
	if got := f.Buf.String(); !strings.Contains(got, "y") || strings.Contains(got, "x") {
		t.Fatalf("the page clip moved:\n%s", got)
	}
}
