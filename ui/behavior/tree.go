package behavior

// TreeSource gives a tree's shape. Keys must stay stable across rebuilds:
// the open set and the cursor are kept by key.
type TreeSource[K comparable] interface {
	// Roots appends the top-level keys to out and returns it.
	Roots(out []K) []K
	// Children appends the children of k to out and returns it. It is only
	// asked for open branches.
	Children(k K, out []K) []K
	// Branch reports whether k can hold children, so a closed folder shows
	// a chevron without being read.
	Branch(k K) bool
}

// TreeRow is one visible row of a tree.
type TreeRow[K comparable] struct {
	Key K
	// Depth is 0 for a root.
	Depth int
	// Parent is the row index of the parent, -1 for a root.
	Parent int
	// Branch is a row that can hold children. Open is a branch shown open.
	Branch, Open bool
	// Last is the last child of its parent.
	Last bool
}

// Tree is the state of a tree view: the set of open branches, the flat list
// of visible rows and a cursor. It holds no drawing. Build it again after
// the source or the open set changes; methods that change the open set mark
// it stale and the next Build reads the source again.
type Tree[K comparable] struct {
	// Cursor is the row index under the cursor.
	Cursor int

	open   map[K]struct{}
	rows   []TreeRow[K]
	levels [][]K
	stale  bool
	built  bool
}

// Build reads the visible rows from src. The cursor stays on the key it was
// on, or on the nearest row when that key is gone.
func (t *Tree[K]) Build(src TreeSource[K]) {
	var cur K
	had := t.Cursor >= 0 && t.Cursor < len(t.rows)
	if had {
		cur = t.rows[t.Cursor].Key
	}
	t.rows = t.rows[:0]
	t.walk(src, 0, -1)
	t.stale, t.built = false, true
	if had {
		for i := range t.rows {
			if t.rows[i].Key == cur {
				t.Cursor = i
				return
			}
		}
	}
	t.clamp()
}

func (t *Tree[K]) walk(src TreeSource[K], depth, parent int) {
	for len(t.levels) <= depth {
		t.levels = append(t.levels, nil)
	}
	kids := t.levels[depth][:0]
	if parent < 0 {
		kids = src.Roots(kids)
	} else {
		kids = src.Children(t.rows[parent].Key, kids)
	}
	t.levels[depth] = kids
	for i := range kids {
		k := t.levels[depth][i]
		br := src.Branch(k)
		_, op := t.open[k]
		op = op && br
		t.rows = append(t.rows, TreeRow[K]{Key: k, Depth: depth, Parent: parent, Branch: br, Open: op, Last: i == len(kids)-1})
		if op {
			t.walk(src, depth+1, len(t.rows)-1)
		}
	}
}

// Stale reports whether the open set changed since the last Build.
func (t *Tree[K]) Stale() bool { return t.stale || !t.built }

// Rows are the visible rows, valid until the next Build.
func (t *Tree[K]) Rows() []TreeRow[K] { return t.rows }

// Len is the number of visible rows.
func (t *Tree[K]) Len() int { return len(t.rows) }

// Current is the row under the cursor.
func (t *Tree[K]) Current() (TreeRow[K], bool) {
	if t.Cursor < 0 || t.Cursor >= len(t.rows) {
		return TreeRow[K]{}, false
	}
	return t.rows[t.Cursor], true
}

// IsOpen reports whether the branch k is open.
func (t *Tree[K]) IsOpen(k K) bool {
	_, ok := t.open[k]
	return ok
}

// SetOpen opens or closes the branch k.
func (t *Tree[K]) SetOpen(k K, open bool) {
	if open == t.IsOpen(k) {
		return
	}
	if open {
		if t.open == nil {
			t.open = make(map[K]struct{})
		}
		t.open[k] = struct{}{}
	} else {
		delete(t.open, k)
	}
	t.stale = true
}

// Toggle opens a closed branch and closes an open one.
func (t *Tree[K]) Toggle(k K) { t.SetOpen(k, !t.IsOpen(k)) }

// Move moves the cursor n rows, down for a positive n, and stops at the ends.
func (t *Tree[K]) Move(n int) {
	t.Cursor += n
	t.clamp()
}

// Home moves the cursor to the first row, End to the last.
func (t *Tree[K]) Home() { t.Cursor = 0 }
func (t *Tree[K]) End()  { t.Cursor = max(len(t.rows)-1, 0) }

// Select moves the cursor to the row of k. It reports false when k is not
// visible.
func (t *Tree[K]) Select(k K) bool {
	for i := range t.rows {
		if t.rows[i].Key == k {
			t.Cursor = i
			return true
		}
	}
	return false
}

// Left folds: it closes the open branch under the cursor, or moves the
// cursor to the parent. It reports whether anything changed.
func (t *Tree[K]) Left() bool {
	r, ok := t.Current()
	if !ok {
		return false
	}
	if r.Open {
		t.SetOpen(r.Key, false)
		return true
	}
	if r.Parent >= 0 {
		t.Cursor = r.Parent
		return true
	}
	return false
}

// Right unfolds: it opens the closed branch under the cursor, or moves the
// cursor to the first child of an open one. It reports whether anything
// changed.
func (t *Tree[K]) Right() bool {
	r, ok := t.Current()
	if !ok || !r.Branch {
		return false
	}
	if !r.Open {
		t.SetOpen(r.Key, true)
		return true
	}
	if t.Cursor+1 < len(t.rows) && t.rows[t.Cursor+1].Parent == t.Cursor {
		t.Cursor++
		return true
	}
	return false
}

// Under reports whether row i sits inside the subtree of row anc.
func (t *Tree[K]) Under(i, anc int) bool {
	for i >= 0 && i < len(t.rows) {
		i = t.rows[i].Parent
		if i == anc {
			return true
		}
	}
	return false
}

func (t *Tree[K]) clamp() { t.Cursor = min(max(t.Cursor, 0), max(len(t.rows)-1, 0)) }
