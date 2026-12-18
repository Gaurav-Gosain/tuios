package ui

import (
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
