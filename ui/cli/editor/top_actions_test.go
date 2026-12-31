package editor

import "testing"

func TestNarrowTopActionsStaySeparate(t *testing.T) {
	_, empty := host(t, Options{Source: idea2(t, "empty"), Make: &workshop{}}, 40, 12)
	empty.Draw()
	has(t, empty, "My app", "saved", "Build", "Try", "Make")
	for _, w := range []int{40, 44, 48, 52, 56, 60, 80, 100, 130} {
		e, h := host(t, Options{Source: idea2(t, "shop"), Make: &workshop{}}, w, 24)
		h.Draw()
		has(t, h, "Build", "Try", "Make")
		var right int
		for _, a := range e.targets {
			if a.id == "mode" {
				right = max(right, a.r.X+a.r.W)
			}
		}
		for _, a := range e.targets {
			if a.id == "make" && a.r.X <= right {
				t.Fatalf("actions overlap at %d:\n%s", w, h.Text())
			}
		}
		click(t, h, "Try")
		if e.mode != trying {
			t.Fatalf("Try at %d", w)
		}
		click(t, h, "Build")
		if e.mode != building {
			t.Fatalf("Build at %d", w)
		}
	}
}
