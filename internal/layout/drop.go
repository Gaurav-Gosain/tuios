package layout

// DropEdge is the side of the tiled pane r that a pane dropped at (x, y) goes
// to, and PreselectionNone in the middle, where the two panes swap. The outer
// quarter of each side counts, when both halves of a split of ratio hold the
// smallest pane.
func DropEdge(r Rect, x, y, gap int, ratio float64) PreselectionDir {
	edge, depth := PreselectionNone, 1.0
	consider := func(dir PreselectionDir, from, zone int) {
		if d := float64(from) / float64(zone); d < depth {
			edge, depth = dir, d
		}
	}
	if splitHolds(r.W, gap, ratio, DefaultWindowWidth) {
		zone := max(1, r.W/4)
		consider(PreselectionLeft, x-r.X, zone)
		consider(PreselectionRight, r.X+r.W-1-x, zone)
	}
	if splitHolds(r.H, gap, ratio, DefaultWindowHeight) {
		zone := max(1, r.H/4)
		consider(PreselectionUp, y-r.Y, zone)
		consider(PreselectionDown, r.Y+r.H-1-y, zone)
	}
	return edge
}

func splitHolds(length, gap int, ratio float64, least int) bool {
	near := int(float64(length) * ratio)
	return near >= least && length-near-gap >= least
}
