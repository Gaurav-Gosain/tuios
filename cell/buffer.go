package cell

import (
	"math/bits"
	"sync"
	"unsafe"

	"tuios.dev/cellstr"
)

// Buffer is a grid of cells with a dirty bit per row.
type Buffer struct {
	W, H  int
	Cells []Cell
	// Dirty has one bit per row. Every write through a Buffer method sets
	// it. An Encoder clears it once it has written the row.
	Dirty []uint64
	Tab   *Table
}

// NewBuffer returns a w by h buffer of blanks, all rows dirty.
func NewBuffer(w, h int, tab *Table) *Buffer {
	if tab == nil {
		tab = NewTable()
	}
	b := &Buffer{Tab: tab}
	b.Resize(w, h)
	return b
}

// Resize changes the size. The content is kept from the top left, new cells
// are blanks, and every row is dirty.
func (b *Buffer) Resize(w, h int) {
	w, h = max(w, 0), max(h, 0)
	if w == b.W && h == b.H && b.Cells != nil {
		return
	}
	cells := make([]Cell, w*h)
	for i := range cells {
		cells[i] = Blank
	}
	for y := range min(h, b.H) {
		copy(cells[y*w:y*w+min(w, b.W)], b.Cells[y*b.W:y*b.W+min(w, b.W)])
		if w < b.W && w > 0 && cells[y*w+w-1].Width == 2 {
			cells[y*w+w-1] = BlankStyle(cells[y*w+w-1].Style)
		}
	}
	b.W, b.H, b.Cells = w, h, cells
	b.Dirty = make([]uint64, (h+63)/64)
	b.TouchAll()
}

// Row returns row y. Writing to it directly does not mark it dirty: call
// Touch.
func (b *Buffer) Row(y int) []Cell { return b.Cells[y*b.W : (y+1)*b.W] }

// At returns the cell at x, y, or Blank outside the buffer.
func (b *Buffer) At(x, y int) Cell {
	if x < 0 || y < 0 || x >= b.W || y >= b.H {
		return Blank
	}
	return b.Cells[y*b.W+x]
}

// Touch marks row y dirty.
func (b *Buffer) Touch(y int) {
	if y >= 0 && y < b.H {
		b.Dirty[y>>6] |= 1 << (y & 63)
	}
}

// TouchAll marks every row dirty.
func (b *Buffer) TouchAll() {
	for i := range b.Dirty {
		b.Dirty[i] = ^uint64(0)
	}
	if r := b.H & 63; r != 0 && len(b.Dirty) > 0 {
		b.Dirty[len(b.Dirty)-1] = 1<<r - 1
	}
}

// IsDirty reports whether row y is dirty.
func (b *Buffer) IsDirty(y int) bool { return b.Dirty[y>>6]&(1<<(y&63)) != 0 }

// DirtyRows returns how many rows are dirty.
func (b *Buffer) DirtyRows() int {
	n := 0
	for _, w := range b.Dirty {
		n += bits.OnesCount64(w)
	}
	return n
}

// ClearDirty marks every row clean.
func (b *Buffer) ClearDirty() { clear(b.Dirty) }

func repairLeft(row []Cell, x int) {
	if x > 0 && x < len(row) && row[x].Width == 0 {
		row[x-1] = BlankStyle(row[x-1].Style)
	}
}

func repairRight(row []Cell, x int) {
	if x > 0 && x < len(row) && row[x].Width == 0 {
		row[x] = BlankStyle(row[x].Style)
	}
}

// Set writes c at x, y. A wide cell writes its continuation too, or a blank
// when it does not fit. Half of a wide character it overwrites becomes a
// blank.
func (b *Buffer) Set(x, y int, c Cell) {
	if uint(x) >= uint(b.W) || uint(y) >= uint(b.H) || c.Width == 0 {
		return
	}
	base := y * b.W
	row := b.Cells[base : base+b.W]
	b.Dirty[y>>6] |= 1 << (uint(y) & 63)
	if x > 0 && row[x].Width == 0 {
		row[x-1] = BlankStyle(row[x-1].Style)
	}
	if c.Width != 2 {
		row[x] = c
		if x+1 < b.W && row[x+1].Width == 0 {
			row[x+1] = BlankStyle(row[x+1].Style)
		}
		return
	}
	if x+1 >= b.W {
		row[x] = BlankStyle(c.Style)
		return
	}
	row[x] = c
	row[x+1] = Cell{Style: c.Style}
	if x+2 < b.W && row[x+2].Width == 0 {
		row[x+2] = BlankStyle(row[x+2].Style)
	}
}

// Fill writes c in every cell of r. c must be one cell wide.
func (b *Buffer) Fill(r Rect, c Cell) {
	r = r.Intersect(Rect{0, 0, b.W, b.H})
	if r.Empty() || c.Width != 1 {
		return
	}
	if r.W == b.W {
		seg := b.Cells[r.Y*b.W : (r.Y+r.H)*b.W]
		seed := min(len(seg), 16)
		for i := range seed {
			seg[i] = c
		}
		for k := seed; k < len(seg); k *= 2 {
			copy(seg[k:], seg[:k])
		}
		for y := r.Y; y < r.Y+r.H; y++ {
			b.Dirty[y>>6] |= 1 << (uint(y) & 63)
		}
		return
	}
	row0 := b.Row(r.Y)
	repairLeft(row0, r.X)
	first := row0[r.X : r.X+r.W]
	seed := min(len(first), 16)
	for i := range seed {
		first[i] = c
	}
	for k := seed; k < len(first); k *= 2 {
		copy(first[k:], first[:k])
	}
	repairRight(row0, r.X+r.W)
	b.Dirty[r.Y>>6] |= 1 << (uint(r.Y) & 63)
	for y := r.Y + 1; y < r.Y+r.H; y++ {
		row := b.Row(y)
		repairLeft(row, r.X)
		copy(row[r.X:r.X+r.W], first)
		repairRight(row, r.X+r.W)
		b.Dirty[y>>6] |= 1 << (uint(y) & 63)
	}
}

// Clear fills the buffer with blanks.
func (b *Buffer) Clear() { b.Fill(Rect{0, 0, b.W, b.H}, Blank) }

// SetString writes the text of s from x, y in style st and returns the
// column after the last cell written. Escape sequences and control bytes in
// s are skipped: use Parse for styled strings. The text stops at the right
// edge, and a wide character that does not fit is not written. A zero-width
// cluster at the start of s is dropped.
func (b *Buffer) SetString(x, y int, s string, st uint16) int {
	if y < 0 || y >= b.H || x >= b.W {
		return x
	}
	row := b.Row(y)
	b.Dirty[y>>6] |= 1 << (y & 63)
	for len(s) > 0 && x < b.W {
		if n := cellstr.PrintableASCII(s); n > 0 {
			if x < 0 {
				skip := min(-x, n)
				x += skip
				s = s[skip:]
				if n -= skip; n == 0 {
					continue
				}
			}
			n = min(n, b.W-x)
			repairLeft(row, x)
			seg := row[x : x+n]
			for i := range seg {
				seg[i] = Cell{Rune: uint32(s[i]), Style: st, Width: 1}
			}
			repairRight(row, x+n)
			x += n
			s = s[n:]
			continue
		}
		size, w, kind := cellstr.Next(s)
		g := s[:size]
		s = s[size:]
		if kind != cellstr.Text || w == 0 {
			continue
		}
		if x < 0 {
			x += w
			continue
		}
		if x+w > b.W {
			break
		}
		b.Set(x, y, b.textCell(g, w, st))
		x += w
	}
	return x
}

func (b *Buffer) textCell(g string, w int, st uint16) Cell {
	return b.Tab.TextCell(g, w, st)
}

// TextCell returns the cell that shows the grapheme cluster g, w cells wide,
// in style st: one code point inline, a kitty image placeholder packed, any
// other cluster interned. g must not be empty.
func (t *Table) TextCell(g string, w int, st uint16) Cell {
	c := Cell{Style: st, Width: uint8(w)}
	r, n := decodeRune(g)
	switch {
	case n == len(g) && r >= 0:
		c.Rune = uint32(r)
	case r == placeholderRune:
		row, col, high := placeholderMarks(g[n:])
		c = Placeholder(row, col, high, st)
	default:
		c.Rune = t.Cluster(g)
		c.Flags = FlagCluster
	}
	return c
}

func decodeRune(g string) (rune, int) {
	c0 := g[0]
	switch {
	case c0 < 0x80:
		return rune(c0), 1
	case c0 < 0xe0 && len(g) >= 2:
		return rune(c0&0x1f)<<6 | rune(g[1]&0x3f), 2
	case c0 < 0xf0 && len(g) >= 3:
		return rune(c0&0x0f)<<12 | rune(g[1]&0x3f)<<6 | rune(g[2]&0x3f), 3
	case len(g) >= 4:
		return rune(c0&0x07)<<18 | rune(g[1]&0x3f)<<12 | rune(g[2]&0x3f)<<6 | rune(g[3]&0x3f), 4
	}
	return -1, len(g)
}

var (
	diacriticIndexOnce sync.Once
	diacriticIndexVal  map[rune]int
)

func diacriticIndex() map[rune]int {
	diacriticIndexOnce.Do(func() {

		m := make(map[rune]int, len(diacritics))
		for i, r := range diacritics {
			m[r] = i
		}
		diacriticIndexVal = m
		return
	})
	return diacriticIndexVal
}

func placeholderMarks(s string) (row, col, high int) {
	marks := [3]int{NoMark, NoMark, NoMark}
	k := 0
	for _, r := range s {
		if k == 3 {
			break
		}
		if i, ok := diacriticIndex()[r]; ok {
			marks[k] = i
		}
		k++
	}
	return marks[0], marks[1], marks[2]
}

// Blit copies the cells of src inside r to dst with r's top left at x, y.
// It clips to both buffers. Buffers that share a Table copy rows as they
// are. Between tables, style, cluster and link ids are added to dst's table.
// A wide character cut by an edge becomes a blank.
func (src *Buffer) Blit(dst *Buffer, x, y int, r Rect) {
	r = r.Intersect(Rect{0, 0, src.W, src.H})
	if x < 0 {
		r.X -= x
		r.W += x
		x = 0
	}
	if y < 0 {
		r.Y -= y
		r.H += y
		y = 0
	}
	r.W = min(r.W, dst.W-x)
	r.H = min(r.H, dst.H-y)
	if r.Empty() {
		return
	}
	var rm *remap
	if src.Tab != dst.Tab {
		rm = &remap{from: src.Tab, to: dst.Tab}
	}
	for j := range r.H {
		s := src.Row(r.Y + j)[r.X : r.X+r.W]
		drow := dst.Row(y + j)
		repairLeft(drow, x)
		d := drow[x : x+r.W]
		if rm == nil {
			copy(d, s)
		} else {
			for i, c := range s {
				d[i] = rm.cell(c)
			}
		}
		if d[0].Width == 0 {
			d[0] = BlankStyle(d[0].Style)
		}
		if last := len(d) - 1; d[last].Width == 2 {
			d[last] = BlankStyle(d[last].Style)
		}
		repairRight(drow, x+r.W)
		dst.Dirty[(y+j)>>6] |= 1 << ((y + j) & 63)
	}
}

type remap struct {
	from, to *Table
	styles   map[uint16]uint16
	clusters map[uint32]uint32
}

func (m *remap) cell(c Cell) Cell {
	if c.Style != 0 {
		if m.styles == nil {
			m.styles = make(map[uint16]uint16)
		}
		id, ok := m.styles[c.Style]
		if !ok {
			st := m.from.StyleOf(c.Style)
			if st.Link != 0 {
				l := m.from.LinkOf(st.Link)
				st.Link = m.to.Link(l.URI, l.ID)
			}
			id = m.to.Style(st)
			m.styles[c.Style] = id
		}
		c.Style = id
	}
	if c.Flags&FlagCluster != 0 {
		if m.clusters == nil {
			m.clusters = make(map[uint32]uint32)
		}
		id, ok := m.clusters[c.Rune]
		if !ok {
			id = m.to.Cluster(m.from.ClusterOf(c.Rune))
			m.clusters[c.Rune] = id
		}
		c.Rune = id
	}
	return c
}

// DiffRows calls fn for each dirty row of b that differs from the same row
// of prev, with the first and last column that differ. The buffers must
// have the same size and share a table.
func (b *Buffer) DiffRows(prev *Buffer, fn func(y, x0, x1 int)) {
	if prev.W != b.W || prev.H != b.H {
		return
	}
	for wi, word := range b.Dirty {
		for word != 0 {
			bit := word & -word
			word ^= bit
			y := wi*64 + bits.TrailingZeros64(bit)
			if y >= b.H {
				return
			}
			nw, ow := cells64(b.Row(y)), cells64(prev.Row(y))
			x0 := 0
			for x0 < len(nw) && nw[x0] == ow[x0] {
				x0++
			}
			if x0 == len(nw) {
				continue
			}
			x1 := len(nw) - 1
			for nw[x1] == ow[x1] {
				x1--
			}
			fn(y, x0, x1)
		}
	}
}

func rowBytes(row []Cell) []byte {
	if len(row) == 0 {
		return nil
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&row[0])), len(row)*int(unsafe.Sizeof(Cell{})))
}

// String returns the text of the buffer, one line per row, with trailing
// blanks cut. It is for tests and debugging.
func (b *Buffer) String() string {
	var out []byte
	for y := range b.H {
		row := b.Row(y)
		end := len(row)
		for end > 0 && row[end-1].IsBlank() {
			end--
		}
		for _, c := range row[:end] {
			out = b.appendText(out, c)
		}
		if y < b.H-1 {
			out = append(out, '\n')
		}
	}
	return string(out)
}

func (b *Buffer) appendText(out []byte, c Cell) []byte { return b.Tab.AppendText(out, c) }

// AppendText appends the text c shows to out: nothing for the right half of
// a wide character, the cluster for a cluster cell, and the placeholder
// rune with its marks for a kitty image placeholder.
func (t *Table) AppendText(out []byte, c Cell) []byte {
	switch {
	case c.Width == 0:
		return out
	case c.Flags&FlagCluster != 0:
		return append(out, t.ClusterOf(c.Rune)...)
	case c.Flags&FlagPlaceholder != 0:
		out = appendRune(out, placeholderRune)
		row, col, high := c.PlaceholderMarks()
		for _, m := range [3]int{row, col, high} {
			if m >= len(diacritics) {
				break
			}
			out = appendRune(out, diacritics[m])
		}
		return out
	case c.Rune < 0x80:
		return append(out, byte(c.Rune))
	}
	return appendRune(out, rune(c.Rune))
}

// Text returns the text c shows, as AppendText writes it.
func (t *Table) Text(c Cell) string {
	switch {
	case c.Width == 0:
		return ""
	case c.Flags&FlagCluster != 0:
		return t.ClusterOf(c.Rune)
	case c.Flags == 0 && c.Rune < 0x80:
		return asciiText[c.Rune]
	}
	var buf [16]byte
	return string(t.AppendText(buf[:0], c))
}

var asciiText = func() (s [0x80]string) {
	for i := range s {
		s[i] = string(rune(i))
	}
	return s
}()

func appendRune(out []byte, r rune) []byte {
	switch {
	case r < 0x80:
		return append(out, byte(r))
	case r < 0x800:
		return append(out, 0xc0|byte(r>>6), 0x80|byte(r)&0x3f)
	case r < 0x10000:
		return append(out, 0xe0|byte(r>>12), 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
	}
	return append(out, 0xf0|byte(r>>18), 0x80|byte(r>>12)&0x3f, 0x80|byte(r>>6)&0x3f, 0x80|byte(r)&0x3f)
}
