package kit

import (
	"slices"
	"testing"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// The sweeping bar asks for a frame only when its segment moves a cell. A
// frame later than the clock's floor never misses a move.
func TestIndeterminateWakesOnCellMoves(t *testing.T) {
	const w = 40
	f := frame(t, w+4, 1, token.TrueColor)
	start := f.Now
	row := func(at time.Time) []cell.Cell {
		f.Begin(at)
		Indeterminate(f, 2, 0, w, start, ui.Info)
		out := make([]cell.Cell, w)
		for i := range w {
			out[i] = f.Buf.At(2+i, 0)
		}
		return out
	}
	now, frames := start, 0
	var prev []cell.Cell
	for now.Before(start.Add(2 * sweep)) {
		cur := row(now)
		next, _, ok := f.End()
		if !ok {
			t.Fatal("a sweeping bar asked for no frame")
		}
		if slices.Equal(cur, prev) {
			t.Fatalf("frame %d at %v draws the same bar as the frame before", frames, now.Sub(start))
		}
		prev = cur
		frames++
		for at := now.Add(time.Millisecond); at.Before(next.Add(-time.Millisecond)); at = at.Add(time.Millisecond) {
			if !slices.Equal(row(at), cur) && next.Sub(now) > f.Clock.Interval() {
				t.Fatalf("the bar moved at %v, but its next frame is at %v", at.Sub(start), next.Sub(start))
			}
			f.End()
		}
		now = next
	}
	t.Logf("%d frames over two sweeps", frames)
}
