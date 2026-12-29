package app

import "testing"

func TestCrewWipeAfterResize(t *testing.T) {
	p := crewPen{w: 80, h: 2, c: (*ckCanvas)(nil).reset(80, 2, nil), cells: make([]crewCell, 160)}
	p.cells[79].lock, p.cells[80].lock = true, true
	p.wipe(128, 0, 42, 1)
	if !p.cells[79].lock || !p.cells[80].lock {
		t.Fatal("An offscreen card cleared visible cells.")
	}
	p.wipe(78, 0, 20, 1)
	if p.cells[79].lock || !p.cells[80].lock {
		t.Fatal("The card cleared the wrong cells.")
	}
}
