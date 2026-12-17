package uitest

import (
	"fmt"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

// Problem is one fault in a frame's layout.
type Problem struct {
	// Kind is "overlap" or "spill".
	Kind string
	// A and B are the boxes that overlap. For a spill, A is the clip.
	A, B cell.Rect
	// X and Y are the first cell that spilled.
	X, Y int
}

func (p Problem) String() string {
	if p.Kind == "overlap" {
		return fmt.Sprintf("overlap: box %v and box %v", p.A, p.B)
	}
	return fmt.Sprintf("spill: cell %d,%d leaves box %v", p.X, p.Y, p.A)
}

// Check finds the layout faults of the last frame: boxes on one layer in
// one parent that overlap, counting their lips or frame, and cells drawn
// outside their clip, one per clip. A box that does not fit its parent is
// a spill.
func (h *Host) Check() []Problem { return Check(h.Frame) }

// Check is Host.Check for a frame drawn by other means.
func Check(f *ui.Frame) []Problem {
	var out []Problem
	boxes := f.Boxes()
	for i := range boxes {
		for j := i + 1; j < len(boxes); j++ {
			a, b := boxes[i], boxes[j]
			if a.Parent != b.Parent || a.Layer != b.Layer {
				continue
			}
			if !edge(f, a.Rect).Intersect(edge(f, b.Rect)).Empty() {
				out = append(out, Problem{Kind: "overlap", A: a.Rect, B: b.Rect})
			}
		}
	}
	spills, _ := f.Spills()
	seen := map[int]bool{}
	for _, s := range spills {
		if seen[s.Box] {
			continue
		}
		seen[s.Box] = true
		p := Problem{Kind: "spill", X: s.X, Y: s.Y, A: f.Rect()}
		if s.Box >= 0 && s.Box < len(boxes) {
			p.A = boxes[s.Box].Rect
		}
		out = append(out, p)
	}
	return out
}

func edge(f *ui.Frame, r cell.Rect) cell.Rect {
	if f.Flat() {
		return cell.Rect{X: r.X - 1, Y: r.Y - 1, W: r.W + 2, H: r.H + 2}
	}
	return cell.Rect{X: r.X, Y: r.Y - 1, W: r.W, H: r.H + 2}
}
