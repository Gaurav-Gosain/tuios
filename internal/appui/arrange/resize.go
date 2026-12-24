package arrange

const (
	gripBefore = 30
	gripAfter  = 6
)

// Grip is the border between the two sides of a split.
type Grip struct {
	Split *Tree
	Box   Rect
	// Line is the space between the panes, and Touch the area that takes a
	// finger. Touch goes further into the pane before the border, because the
	// title with its buttons begins after it.
	Line, Touch Rect
}

// Grips are the borders of t when it fills box.
func (t *Tree) Grips(box Rect) []Grip {
	if t == nil || t.leaf() {
		return nil
	}
	a, b := t.parts(box)
	g := Grip{Split: t, Box: box}
	if t.Row {
		g.Line = Rect{X: a.X + a.W, Y: box.Y, W: Gap, H: box.H}
		g.Touch = Rect{X: g.Line.X - gripBefore, Y: box.Y, W: gripBefore + Gap + gripAfter, H: box.H}
	} else {
		g.Line = Rect{X: box.X, Y: a.Y + a.H, W: box.W, H: Gap}
		g.Touch = Rect{X: box.X, Y: g.Line.Y - gripBefore, W: box.W, H: gripBefore + Gap + gripAfter}
	}
	return append(append([]Grip{g}, t.A.Grips(a)...), t.B.Grips(b)...)
}

func (g Grip) along(p Point) float32 {
	if g.Split.Row {
		return p.X - g.Line.X
	}
	return p.Y - g.Line.Y
}

// GripAt is the border that a touch takes: the nearest one, when more than
// one is under the finger.
func GripAt(grips []Grip, p Point) (Grip, bool) {
	var best Grip
	found, near := false, float32(0)
	for _, g := range grips {
		if !g.Touch.has(p) {
			continue
		}
		d := g.along(p) - Gap/2
		if d *= d; !found || d < near {
			best, found, near = g, true, d
		}
	}
	return best, found
}

// Pull is one drag of a border.
type Pull struct {
	Grip Grip
	off  float32
}

// Pull starts a drag of the border at the place of the first touch.
func (g Grip) Pull(at Point) Pull { return Pull{Grip: g, off: g.along(at)} }

// Move is the ratio that puts the border under the finger. It stops where a
// pane would become too small, and does not jump when the drag starts.
func (p Pull) Move(at Point) float64 {
	t, box := p.Grip.Split, p.Grip.Box
	aw, ah := t.A.least()
	bw, bh := t.B.least()
	pos, room, least, most := at.X-p.off-box.X, box.W-Gap, aw, bw
	if !t.Row {
		pos, room, least, most = at.Y-p.off-box.Y, box.H-Gap, ah, bh
	}
	most = room - most
	if room <= 0 || least > most {
		return float64(t.share())
	}
	return min(max(float64(min(max(pos, least), most)/room), 0.1), 0.9)
}
