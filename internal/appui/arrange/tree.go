package arrange

// Tree is a session's tiled layout: a leaf names a pane, a split two
// children.
type Tree struct {
	Pane string
	// Row is a split with A on the left of B. Without it A is above B.
	Row bool
	// Ratio is the share of A.
	Ratio float64
	A, B  *Tree
}

func (t *Tree) leaf() bool { return t.A == nil && t.B == nil }

// Leaves are the panes of t in order.
func (t *Tree) Leaves() []string {
	if t == nil {
		return nil
	}
	if t.leaf() {
		return []string{t.Pane}
	}
	return append(t.A.Leaves(), t.B.Leaves()...)
}

// Without is t after pane left it. The other side of its split takes the room.
func (t *Tree) Without(pane string) *Tree {
	switch {
	case t == nil:
		return nil
	case t.leaf():
		if t.Pane == pane {
			return nil
		}
		return t
	}
	left, right := t.A.Without(pane), t.B.Without(pane)
	switch {
	case left == nil:
		return right
	case right == nil:
		return left
	case left == t.A && right == t.B:
		return t
	}
	return &Tree{Row: t.Row, Ratio: t.Ratio, A: left, B: right}
}

// Beside is t after pane went to a side of target and took half of its room.
func (t *Tree) Beside(pane, target string, side Side) *Tree {
	moved := &Tree{Pane: pane}
	return t.Without(pane).edit(func(n *Tree) *Tree {
		if n.Pane != target {
			return n
		}
		split := &Tree{Row: side == Left || side == Right, Ratio: 0.5, A: n, B: moved}
		if side == Left || side == Up {
			split.A, split.B = moved, n
		}
		return split
	})
}

// Swap is t after two panes changed places.
func (t *Tree) Swap(a, b string) *Tree {
	return t.edit(func(n *Tree) *Tree {
		switch n.Pane {
		case a:
			return &Tree{Pane: b}
		case b:
			return &Tree{Pane: a}
		}
		return n
	})
}

func (t *Tree) edit(leaf func(*Tree) *Tree) *Tree {
	switch {
	case t == nil:
		return nil
	case t.leaf():
		return leaf(t)
	}
	return &Tree{Row: t.Row, Ratio: t.Ratio, A: t.A.edit(leaf), B: t.B.edit(leaf)}
}

func (t *Tree) sameShape(o *Tree) bool {
	if t == nil || o == nil {
		return t == o
	}
	if t.leaf() || o.leaf() {
		return t.leaf() && o.leaf() && t.Pane == o.Pane
	}
	return t.Row == o.Row && t.A.sameShape(o.A) && t.B.sameShape(o.B)
}

func (t *Tree) share() float32 {
	if t.Ratio <= 0.05 || t.Ratio >= 0.95 {
		return 0.5
	}
	return float32(t.Ratio)
}

func (t *Tree) parts(box Rect) (a, b Rect) {
	a, b = box, box
	if t.Row {
		room := max(0, box.W-Gap)
		a.W = room * t.share()
		b.X, b.W = box.X+a.W+Gap, room-a.W
		return a, b
	}
	room := max(0, box.H-Gap)
	a.H = room * t.share()
	b.Y, b.H = box.Y+a.H+Gap, room-a.H
	return a, b
}

// Frames is where each pane of t shows when t fills box.
func (t *Tree) Frames(box Rect) map[string]Rect {
	out := map[string]Rect{}
	t.frames(box, out)
	return out
}

func (t *Tree) frames(box Rect, out map[string]Rect) {
	switch {
	case t == nil:
	case t.leaf():
		out[t.Pane] = box
	default:
		a, b := t.parts(box)
		t.A.frames(a, out)
		t.B.frames(b, out)
	}
}

func (t *Tree) least() (w, h float32) {
	if t.leaf() {
		return MinW, MinH
	}
	aw, ah := t.A.least()
	bw, bh := t.B.least()
	s := t.share()
	if t.Row {
		return max(aw/s, bw/(1-s)) + Gap, max(ah, bh)
	}
	return max(aw, bw), max(ah/s, bh/(1-s)) + Gap
}
