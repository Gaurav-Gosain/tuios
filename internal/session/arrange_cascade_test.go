package session

import "testing"

func TestFloatingCascadeAcrossPlacements(t *testing.T) {
	ti := ArrangeTree{LS: ArrangeLayout{Mode: ArrangeModeFloating}}
	ti.Grid.W, ti.Grid.H = 100, 32
	var wins []WindowRow
	last := -2
	for _, id := range []string{"a", "b", "c", "d"} {
		ti.LS.Unplaced = []string{id}
		wins = append(wins, WindowRow{ID: id})
		v := ti.Arrange(wins, id)
		r := v.Rects[id]
		if r.Y < last+2 || r.Y+r.H > ti.Grid.H {
			t.Fatalf("pane %s covers a title or leaves the grid: %+v", id, v.Rects)
		}
		if id == "a" {
			r.Y++
		}
		last = r.Y
		w := &wins[len(wins)-1]
		w.X, w.Y, w.Width, w.Height = r.X, r.Y, r.W, r.H
	}
}
