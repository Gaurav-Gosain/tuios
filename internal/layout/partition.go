package layout

// Partitions reports whether rects cover region with no hole and no overlap,
// each one gap cells from the next.
//
// Every rect grown by the gap on its right and bottom side fills the region
// grown the same way, whatever the shape of the split, so the areas add up
// exactly when nothing is missing and nothing overlaps.
func Partitions(rects []Rect, region Rect, gap int) bool {
	area := 0
	for i, r := range rects {
		if r.W <= 0 || r.H <= 0 || r.X < region.X || r.Y < region.Y ||
			r.X+r.W > region.X+region.W || r.Y+r.H > region.Y+region.H {
			return false
		}
		area += (r.W + gap) * (r.H + gap)
		for _, o := range rects[:i] {
			if r.X < o.X+o.W+gap && o.X < r.X+r.W+gap && r.Y < o.Y+o.H+gap && o.Y < r.Y+r.H+gap {
				return false
			}
		}
	}
	return area == (region.W+gap)*(region.H+gap)
}
