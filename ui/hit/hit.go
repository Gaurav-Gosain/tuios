// Package hit is the hit map of one frame: the regions components drew,
// in drawing order. Mouse, hover, focus order and placement read it, so a
// click lands on what the person saw.
package hit

import "tuios.dev/cell"

// ID names a region. It is stable across frames: a component derives it
// from its key with Key, so hover and focus survive a redraw.
type ID uint32

// Key hashes a component key into an ID with FNV-1a. It never returns 0,
// which means no region.
func Key(s string) ID {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	if h == 0 {
		h = 1
	}
	return ID(h)
}

// Sub derives the ID of part i of a component, such as row i of a list.
func (id ID) Sub(i int) ID {
	h := uint32(id) ^ uint32(i+1)*0x9e3779b1 // #nosec G115 -- a hash mixes bits.
	h ^= h >> 15
	h *= 0x85ebca6b
	h ^= h >> 13
	if h == 0 {
		h = 1
	}
	return ID(h)
}

// Kind says what a region is for.
type Kind uint8

const (
	// Area is a plain region: it takes the pointer and does nothing on its own.
	Area Kind = iota
	// Button acts on click.
	Button
	// Row is one row of a list, table or tree.
	Row
	// Text is editable text: a click places the caret.
	Text
	// Handle is a drag handle: a split edge or a scroll thumb.
	Handle
	// Scope is a modal scope: a dialog. Regions under it do not take the
	// pointer, and focus stays inside it.
	Scope
)

// Cursor is the pointer shape a region asks for, as OSC 22 names it.
type Cursor uint8

const (
	CursorDefault Cursor = iota
	CursorPointer
	CursorText
	CursorResizeH
	CursorResizeV
	// CursorGrab is a picture or a surface that a drag moves.
	CursorGrab
	// CursorGrabbing is a drag that moves a picture or a surface.
	CursorGrabbing
	// CursorZoomIn is a picture that the wheel zooms.
	CursorZoomIn
)

// String is the OSC 22 name of the cursor.
func (c Cursor) String() string {
	switch c {
	case CursorPointer:
		return "pointer"
	case CursorText:
		return "text"
	case CursorResizeH:
		return "ew-resize"
	case CursorResizeV:
		return "ns-resize"
	case CursorGrab:
		return "grab"
	case CursorGrabbing:
		return "grabbing"
	case CursorZoomIn:
		return "zoom-in"
	}
	return "default"
}

// Region is one thing on screen that takes the pointer.
type Region struct {
	Rect      cell.Rect
	ID        ID
	Kind      Kind
	Cursor    Cursor
	Focusable bool
	// Index is the item a region stands for, such as the row number.
	Index int
}

// Map holds the regions of one frame. Fill it while drawing: Begin, then
// Add in drawing order. A later region is on top of an earlier one.
type Map struct {
	w, h    int
	regions []Region
	plane   []uint16
	planeOK bool
	queries int
	scope   int
}

// Begin starts a frame of w by h cells. It keeps its memory, so a warm map
// does not allocate.
func (m *Map) Begin(w, h int) {
	m.w, m.h = max(w, 0), max(h, 0)
	m.regions = m.regions[:0]
	m.scope = -1
	m.planeOK = false
	m.queries = 0
}

// Add records r on top of everything added before it. A Scope region
// covers the whole frame for the pointer: regions added before it no longer
// answer At, and focus order stays inside it.
func (m *Map) Add(r Region) {
	if len(m.regions) >= 1<<16-1 {
		return
	}
	if r.Kind == Scope {
		m.scope = len(m.regions)
	}
	m.regions = append(m.regions, r)
	m.planeOK = false
}

func (m *Map) buildPlane() {
	n := m.w * m.h
	if cap(m.plane) < n {
		m.plane = make([]uint16, n)
	}
	m.plane = m.plane[:n]
	clear(m.plane)
	lo := max(m.scope, 0)
	bounds := cell.Rect{W: m.w, H: m.h}
	for i := lo; i < len(m.regions); i++ {
		idx := uint16(i + 1)
		c := m.regions[i].Rect.Intersect(bounds)
		for y := c.Y; y < c.Y+c.H; y++ {
			row := m.plane[y*m.w+c.X : y*m.w+c.X+c.W]
			for j := range row {
				row[j] = idx
			}
		}
	}
	m.planeOK = true
}

// At is the top region at x, y.
func (m *Map) At(x, y int) (Region, bool) {
	if x < 0 || y < 0 || x >= m.w || y >= m.h {
		return Region{}, false
	}
	if m.planeOK {
		i := m.plane[y*m.w+x]
		if i == 0 {
			return Region{}, false
		}
		return m.regions[i-1], true
	}
	m.queries++
	if m.queries > 16 && len(m.regions) > 16 {
		m.buildPlane()
		i := m.plane[y*m.w+x]
		if i == 0 {
			return Region{}, false
		}
		return m.regions[i-1], true
	}
	lo := max(m.scope, 0)
	for i := len(m.regions) - 1; i >= lo; i-- {
		rc := m.regions[i].Rect
		if x >= rc.X && y >= rc.Y && x < rc.X+rc.W && y < rc.Y+rc.H {
			return m.regions[i], true
		}
	}
	return Region{}, false
}

// Covered reports whether the cell at x, y has any region on it. Placement
// of floating things reads it to avoid covering what can be clicked.
func (m *Map) Covered(x, y int) bool {
	if x < 0 || y < 0 || x >= m.w || y >= m.h {
		return false
	}
	if !m.planeOK {
		m.queries++
		if m.queries > 16 && len(m.regions) > 16 {
			m.buildPlane()
		} else {
			lo := max(m.scope, 0)
			for i := len(m.regions) - 1; i >= lo; i-- {
				rc := m.regions[i].Rect
				if x >= rc.X && y >= rc.Y && x < rc.X+rc.W && y < rc.Y+rc.H {
					return true
				}
			}
			return false
		}
	}
	return m.plane[y*m.w+x] != 0
}

// Find is the region with id, the last one added when there are several.
func (m *Map) Find(id ID) (Region, bool) {
	for i := len(m.regions) - 1; i >= 0; i-- {
		if m.regions[i].ID == id {
			return m.regions[i], true
		}
	}
	return Region{}, false
}

// Regions is every region in drawing order. Do not keep the slice past the
// next Begin.
func (m *Map) Regions() []Region { return m.regions }

// Trap opens a modal scope for id over the rest of the frame. It is Add
// with a Scope region that covers nothing, so the scope cuts focus order
// without taking cells.
func (m *Map) Trap(id ID) {
	m.Add(Region{ID: id, Kind: Scope})
}

// Next is the focusable region after id in drawing order, or before it
// when dir is negative. Inside a scope it only walks the scope. It wraps.
// An id that is not on the map gives the first (or last) focusable region.
func (m *Map) Next(id ID, dir int) ID {
	lo := m.scope + 1
	first, last, at := -1, -1, -1
	for i := lo; i < len(m.regions); i++ {
		if !m.regions[i].Focusable {
			continue
		}
		if first < 0 {
			first = i
		}
		last = i
		if m.regions[i].ID == id {
			at = i
		}
	}
	switch {
	case first < 0:
		return 0
	case at < 0 && dir < 0:
		return m.regions[last].ID
	case at < 0:
		return m.regions[first].ID
	}
	step := 1
	if dir < 0 {
		step = -1
	}
	for i := at + step; ; i += step {
		switch {
		case i > last:
			i = first
		case i < first:
			i = last
		}
		if m.regions[i].Focusable {
			return m.regions[i].ID
		}
	}
}

// Pointer is the pointer state a model keeps between frames.
type Pointer struct {
	Hover, Press, Drag ID
}
