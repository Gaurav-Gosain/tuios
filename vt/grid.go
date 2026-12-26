package vt

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

type grid struct {
	rows    []gridRow
	width   int
	ext     []int
	wrap    []rowFlag
	tail    []uv.Line
	prot    [][]bool
	rowsWin rowWindow[gridRow]
	extWin  rowWindow[int]
	wrapWin rowWindow[rowFlag]
	tailWin rowWindow[uv.Line]
	protWin rowWindow[[]bool]

	slab       []cell
	epoch      uint64
	tab        cellTables
	tabGen     uint32
	styleCap   int
	clusterCap int
	pens       *[penCacheLen]penCache
	scratch    uv.Line

	readMu *sync.Mutex
}

type gridRow struct {
	cells  []cell
	mirror uv.Line
	ver    uint64
	lo, hi int32
	live   bool
	plain  bool
	ready  uint32
}

func (r *gridRow) touch(lo, hi int) {
	if lo >= hi {
		return
	}
	r.ver++
	r.plain = false
	if r.mirror == nil {
		return
	}
	r.ready = 0
	if r.lo >= r.hi {
		r.lo, r.hi = int32(lo), int32(hi)
		return
	}
	r.lo = min(r.lo, int32(lo))
	r.hi = max(r.hi, int32(hi))
}

type penCache struct {
	fg, bg, ul       uint32
	gen              uint32
	underline, attrs uint8
	id               uint16
}

const (
	minStyleCap   = 4096
	minClusterCap = 1 << 16
	penCacheLen   = 256
)

type rowWindow[T any] struct {
	base []T
	off  int
}

func (w *rowWindow[T]) scroll(cur []T, n int) []T {
	h := len(cur)
	if n <= 0 || n >= h {
		return cur
	}
	if w.off+h > len(w.base) || &w.base[w.off] != &cur[0] {
		w.base = make([]T, 2*h)
		copy(w.base, cur)
		w.off = 0
	} else if n == 1 && w.off+h < len(w.base) {
		var zero T
		w.base[w.off+h] = w.base[w.off]
		w.base[w.off] = zero
		w.off++
		return w.base[w.off : w.off+h : w.off+h]
	} else if w.off+h+n > len(w.base) {
		copy(w.base, w.base[w.off:w.off+h])
		clear(w.base[h:])
		w.off = 0
	}
	copy(w.base[w.off+h:w.off+h+n], w.base[w.off:w.off+n])
	clear(w.base[w.off : w.off+n])
	w.off += n
	return w.base[w.off : w.off+h : w.off+h]
}

func (g *grid) scrollWindow(n int) {
	g.epoch = gridEpochs.Add(1)
	g.rows = g.rowsWin.scroll(g.rows, n)
	g.ext = g.extWin.scroll(g.ext, n)
	g.wrap = g.wrapWin.scroll(g.wrap, n)
	if g.tail != nil {
		g.tail = g.tailWin.scroll(g.tail, n)
	}
	if g.prot != nil {
		g.prot = g.protWin.scroll(g.prot, n)
	}
}

func (g *grid) Protected(x, y int) bool {
	if y < 0 || y >= len(g.prot) || x < 0 {
		return false
	}
	row := g.prot[y]
	return x < len(row) && row[x]
}

func (g *grid) setProtected(x, y, n int, on bool) {
	if y < 0 || y >= len(g.rows) {
		return
	}
	x0, x1 := max(x, 0), min(x+n, g.width)
	if x0 >= x1 {
		return
	}
	if !on {
		g.clearProtected(y, x0, x1)
		return
	}
	if g.prot == nil {
		g.prot = make([][]bool, len(g.rows))
	}
	if g.prot[y] == nil {
		g.prot[y] = make([]bool, g.width)
	}
	for i := x0; i < x1; i++ {
		g.prot[y][i] = true
	}
}

func (g *grid) clearProtected(y, x0, x1 int) {
	if y < 0 || y >= len(g.prot) || g.prot[y] == nil {
		return
	}
	row := g.prot[y]
	for i := max(x0, 0); i < x1 && i < len(row); i++ {
		row[i] = false
	}
}

func (g *grid) clearProtectedRows(y, end int) {
	if g.prot == nil {
		return
	}
	clear(g.prot[max(y, 0):min(end, len(g.prot))])
}

func (g *grid) shiftProtected(y, dst, src, n int) {
	if y < 0 || y >= len(g.prot) || g.prot[y] == nil || n <= 0 {
		return
	}
	copy(g.prot[y][dst:dst+n], g.prot[y][src:src+n])
}

func (g *grid) protectedRuns() []CellRun {
	var runs []CellRun
	for y, row := range g.prot {
		for x := 0; x < len(row); {
			if !row[x] {
				x++
				continue
			}
			start := x
			for x < len(row) && row[x] {
				x++
			}
			runs = append(runs, CellRun{X: start, Y: y, N: x - start})
		}
	}
	return runs
}

func (g *grid) restoreProtected(runs []CellRun) {
	g.prot = nil
	for _, r := range runs {
		if r.N > 0 {
			g.setProtected(r.X, r.Y, min(r.N, g.width), true)
		}
	}
}

type rowFlag uint8

const (
	rowWrapped rowFlag = 1 << iota
	rowPadded
)

func wrapFlag(wrapped bool) rowFlag {
	if wrapped {
		return rowWrapped
	}
	return 0
}

func (g *grid) rowTail(y int) uv.Line {
	if g.tail == nil || y < 0 || y >= len(g.tail) {
		return nil
	}
	return g.tail[y]
}

func (g *grid) setTail(y int, t uv.Line) {
	if g.tail == nil {
		g.tail = make([]uv.Line, len(g.rows))
	}
	g.tail[y] = t
}

func (g *grid) dropTail(y int) {
	if g.tail != nil && y >= 0 && y < len(g.tail) {
		g.tail[y] = nil
	}
}

func (g *grid) hasTail() bool {
	for _, t := range g.tail {
		if t != nil {
			return true
		}
	}
	return false
}

func (g *grid) withTail(y int, row uv.Line) uv.Line {
	t := g.rowTail(y)
	if len(t) == 0 {
		return row
	}
	return append(row[:len(row):len(row)], t...)
}

var gridBlank = uv.EmptyCell

var zeroWidthCell = cell{w: 1, flags: cellNoText}

func newGrid(width, height int) *grid {
	g := &grid{rows: make([]gridRow, height), ext: make([]int, height), wrap: make([]rowFlag, height), width: width, readMu: new(sync.Mutex)}
	g.epoch = gridEpochs.Add(1)
	g.setCaps()
	return g
}

var gridEpochs atomic.Uint64

// RowStamp names one state of one row of a screen. Two stamps read for the
// same row are equal only when no cell of that row changed in between, on
// the same screen. A stamp read for another row or another screen means
// nothing.
type RowStamp struct{ epoch, ver uint64 }

func (g *grid) rowStamp(y int) RowStamp {
	if y < 0 || y >= len(g.rows) {
		return RowStamp{}
	}
	return RowStamp{g.epoch, g.rows[y].ver}
}

func (g *grid) rowCells(y int) uv.Line {
	if y < 0 || y >= len(g.rows) {
		return nil
	}
	r := &g.rows[y]
	if !r.live {
		return nil
	}
	if atomic.LoadUint32(&r.ready) == 0 {
		g.readMu.Lock()
		if r.ready == 0 {
			g.line(y)
		}
		g.readMu.Unlock()
	}
	return r.mirror
}

func (g *grid) raiseExt(y, end int) {
	if end > g.ext[y] {
		g.ext[y] = min(end, g.width)
	}
}

func (g *grid) Width() int { return g.width }

func (g *grid) Height() int { return len(g.rows) }

func (g *grid) Bounds() uv.Rectangle { return uv.Rect(0, 0, g.width, len(g.rows)) }

func (g *grid) CellAt(x, y int) *uv.Cell {
	if y < 0 || y >= len(g.rows) || x < 0 || x >= g.width {
		return nil
	}
	r := &g.rows[y]
	if !r.live {
		return &gridBlank
	}
	c := r.cells[x]
	if c.blank() {
		return &gridBlank
	}
	if c.plainASCII() {
		return &asciiCells[c.r^runeBias]
	}
	g.readMu.Lock()
	decoded := g.tab.decode(c)
	g.readMu.Unlock()
	return &decoded
}

func (g *grid) cellInto(x, y int, dst *uv.Cell) bool {
	if y < 0 || y >= len(g.rows) || x < 0 || x >= g.width {
		return false
	}
	r := &g.rows[y]
	if !r.live {
		*dst = gridBlank
		return true
	}
	c := r.cells[x]
	if c.blank() {
		*dst = gridBlank
		return true
	}
	if c.plainASCII() {
		*dst = asciiCells[c.r^runeBias]
		return true
	}
	g.readMu.Lock()
	*dst = g.tab.decode(c)
	g.readMu.Unlock()
	return true
}

func (g *grid) fillsEveryRow(w, h int) bool {
	if w <= 0 || h <= 0 || h > len(g.rows) || w > g.width {
		return false
	}
	for y := range h {
		r := &g.rows[y]
		if !r.live {
			continue
		}
		cells := r.cells[:w]
		total := 0
		for i := 0; i < w && total <= w; i++ {
			total += cells[i].width()
		}
		if total != w {
			return false
		}
	}
	return true
}

func (g *grid) at(x, y int) (cell, bool) {
	if y < 0 || y >= len(g.rows) || x < 0 || x >= g.width {
		return cell{}, false
	}
	if cells := g.rows[y].cells; cells != nil {
		return cells[x], true
	}
	return cell{}, true
}

func (g *grid) line(y int) uv.Line {
	r := &g.rows[y]
	if r.mirror == nil {
		r.mirror = make(uv.Line, g.width)
		g.decodeInto(r.mirror, r.cells)
		r.lo, r.hi = 0, 0
		atomic.StoreUint32(&r.ready, 1)
		return r.mirror
	}
	if r.lo < r.hi {
		g.decodeInto(r.mirror[r.lo:r.hi], r.cells[r.lo:r.hi])
		r.lo, r.hi = 0, 0
	}
	atomic.StoreUint32(&r.ready, 1)
	return r.mirror
}

func (g *grid) readLine(y, n int) uv.Line {
	if g.rows[y].mirror != nil {
		return g.line(y)[:n]
	}
	if cap(g.scratch) < g.width {
		g.scratch = make(uv.Line, g.width)
	}
	line := g.scratch[:n]
	g.decodeInto(line, g.rows[y].cells[:n])
	return line
}

func (g *grid) decodeInto(dst uv.Line, src []cell) {
	dst = dst[:len(src)]
	for i, c := range src {
		switch d := &dst[i]; {
		case c.blank():
			*d = uv.EmptyCell
		case c.plainASCII():
			*d = uv.Cell{Content: asciiStr[c.r^runeBias], Width: 1}
		default:
			*d = g.tab.decode(c)
		}
	}
}

func (g *grid) makeLive(y int) []cell {
	r := &g.rows[y]
	if r.cells == nil {
		g.allocSlab()
	}
	r.live = true
	return r.cells
}

func (g *grid) allocSlab() {
	g.slab = make([]cell, g.width*len(g.rows))
	for y := range g.rows {
		g.rows[y].cells = g.slab[y*g.width : (y+1)*g.width : (y+1)*g.width]
	}
}

func (g *grid) row(y int) []cell {
	g.dropTail(y)
	g.ext[y] = g.width
	return g.makeLive(y)
}

func isBlankFill(c *uv.Cell) bool {
	return c == nil || isBlankCell(c)
}

func (g *grid) enc(c *uv.Cell) cell {
	out, _ := g.encExact(c)
	return out
}

func (g *grid) encExact(c *uv.Cell) (cell, bool) {
	if c == nil {
		return cell{}, true
	}
	out, ok := g.tryEnc(c)
	if ok && len(g.tab.styles) <= g.styleCap && len(g.tab.clusters) <= g.clusterCap {
		return out, c.Width >= 0 && c.Width <= 0xff
	}
	g.compactTables()
	if out, ok = g.tryEnc(c); ok {
		return out, c.Width >= 0 && c.Width <= 0xff
	}
	r, _ := utf8.DecodeRuneInString(c.Content)
	return cell{r: uint32(r) ^ runeBias, w: uint8(max(0, min(c.Width, 0xff))) ^ 1}, false
}

func (g *grid) tryEnc(c *uv.Cell) (cell, bool) {
	out := cell{w: uint8(max(0, min(c.Width, 0xff))) ^ 1}
	switch s := c.Content; {
	case len(s) == 1 && s[0] < utf8.RuneSelf:
		out.r = uint32(s[0]) ^ runeBias
	case s == "":
		out.flags = cellNoText
	default:
		if r, size := utf8.DecodeRuneInString(s); size == len(s) && (r != utf8.RuneError || size > 1) {
			out.r = uint32(r) ^ runeBias
		} else {
			id, ok := g.tab.clusterID(s)
			if !ok {
				return cell{}, false
			}
			out.r, out.flags = id, cellGrapheme
		}
	}
	id, ok := g.styleID(&c.Style, &c.Link)
	out.style = id
	return out, ok
}

func (g *grid) styleID(st *uv.Style, l *uv.Link) (uint16, bool) {
	if plainStyle(st, l) {
		return 0, true
	}
	fg, ok1 := packFixedColor(st.Fg)
	bg, ok2 := packFixedColor(st.Bg)
	ul, ok3 := packFixedColor(st.UnderlineColor)
	fixed := ok1 && ok2 && ok3
	if !fixed || l.URL != "" || l.Params != "" {
		return g.tab.styleID(st, l)
	}
	if g.pens == nil {
		g.pens = new([penCacheLen]penCache)
	}
	key := penCache{fg: fg, bg: bg, ul: ul, gen: g.tabGen + 1, underline: uint8(st.Underline), attrs: st.Attrs}
	h := (uint64(fg)<<32 | uint64(bg)) ^ uint64(ul)<<7 ^ uint64(st.Attrs)<<40 ^ uint64(st.Underline)<<48
	set := g.pens[(h*0x9E3779B97F4A7C15>>57)*2:][:2]
	for i := range set {
		if p := set[i]; p.fg == key.fg && p.bg == key.bg && p.ul == key.ul && p.gen == key.gen &&
			p.underline == key.underline && p.attrs == key.attrs {
			return p.id, true
		}
	}
	id, ok := g.tab.styleID(st, l)
	if ok {
		key.id = id
		set[1], set[0] = set[0], key
	}
	return id, ok
}

func (g *grid) penStyleID(st *uv.Style, l *uv.Link) (uint16, bool) {
	id, ok := g.styleID(st, l)
	if ok && len(g.tab.styles) <= g.styleCap {
		return id, true
	}
	g.compactTables()
	return g.styleID(st, l)
}

func (g *grid) compactTables() {
	rows := make([][]cell, 0, len(g.rows))
	for y := range g.rows {
		if g.rows[y].live {
			rows = append(rows, g.rows[y].cells[:g.ext[y]])
		}
	}
	g.tab.compact(rows)
	g.tabGen++
	g.setCaps()
}

func (g *grid) setCaps() {
	g.styleCap = min(maxCellStyles-1, max(minStyleCap, g.width*len(g.rows), 2*len(g.tab.styles)))
	g.clusterCap = min(maxCellClusters-1, max(minClusterCap, 2*len(g.tab.clusters)))
}

func (g *grid) resetTables() {
	g.tab = cellTables{runes: g.tab.runes}
	g.tabGen++
	g.setCaps()
}

func lineSet(l []cell, x int, c cell) (lo, hi int) {
	n := len(l)
	if x < 0 || x >= n {
		return 0, 0
	}
	lo, hi = x, x+1
	prev := l[x]
	if pw := prev.width(); pw > 1 {
		e := prev.emptied()
		for j := 0; j < pw && x+j < n; j++ {
			l[x+j] = e
			hi = max(hi, x+j+1)
		}
	} else if pw == 0 {
		for j := 1; x-j >= 0; j++ {
			if ww := l[x-j].width(); ww > 1 && j < ww {
				e := l[x-j].emptied()
				for k := 0; k < ww && x-j+k < n; k++ {
					l[x-j+k] = e
				}
				lo = min(lo, x-j)
				hi = max(hi, min(x-j+ww, n))
				break
			}
		}
	}
	l[x] = c
	cw := c.width()
	if x+cw > n {
		e := c.emptied()
		for i := 0; i < cw && x+i < n; i++ {
			l[x+i] = e
		}
		return lo, max(hi, n)
	}
	for j := 1; j < cw && x+j < n; j++ {
		l[x+j] = zeroWidthCell
		hi = max(hi, x+j+1)
	}
	return lo, hi
}

func (c cell) emptied() cell { return cell{style: c.style} }

func (g *grid) SetCell(x, y int, c *uv.Cell) {
	if y < 0 || y >= len(g.rows) {
		return
	}
	g.dropTail(y)
	if !g.rows[y].live {
		if isBlankFill(c) || x < 0 || x >= g.width {
			return
		}
		g.makeLive(y)
	}
	cc, exact := g.encExact(c)
	r := &g.rows[y]
	lo, hi := lineSet(r.cells, x, cc)
	if r.mirror != nil && exact && c != nil && c.Width <= 1 && lo == x && hi == x+1 {
		r.mirror[x] = *c
		r.ver++
		r.plain = false
	} else {
		r.touch(lo, hi)
	}
	if g.prot != nil {
		w := 1
		if c != nil {
			w = max(c.Width, 1)
		}
		g.clearProtected(y, x, x+w)
	}
	if !isBlankFill(c) && x >= 0 {
		g.raiseExt(y, x+max(c.Width, 1))
	}
}

func (g *grid) Resize(width, height int) {
	if width == g.width && height == len(g.rows) {
		return
	}
	if width != g.width {
		for y := range g.ext {
			g.ext[y] = min(g.ext[y], width)
		}
		clear(g.wrap)
		g.tail = nil
		for y, row := range g.prot {
			if row == nil {
				continue
			}
			if width > len(row) {
				g.prot[y] = append(row, make([]bool, width-len(row))...)
			} else {
				g.prot[y] = row[:width]
			}
		}
	}
	if height > len(g.rows) {
		g.ext = append(g.ext, make([]int, height-len(g.rows))...)
		g.wrap = append(g.wrap, make([]rowFlag, height-len(g.rows))...)
		if g.tail != nil {
			g.tail = append(g.tail, make([]uv.Line, height-len(g.rows))...)
		}
		if g.prot != nil {
			g.prot = append(g.prot, make([][]bool, height-len(g.rows))...)
		}
	} else if height < len(g.rows) {
		g.ext = g.ext[:height]
		g.wrap = g.wrap[:height]
		if g.tail != nil {
			clear(g.tail[height:])
			g.tail = g.tail[:height]
		}
		if g.prot != nil {
			clear(g.prot[height:])
			g.prot = g.prot[:height]
		}
	}
	g.epoch = gridEpochs.Add(1)
	old, oldWidth := g.rows, g.width
	live := false
	for y := range min(height, len(old)) {
		live = live || old[y].live
	}
	g.rows = make([]gridRow, height)
	g.width = width
	g.slab = nil
	if live {
		g.allocSlab()
	}
	for y := range min(height, len(old)) {
		o := &old[y]
		if !o.live {
			continue
		}
		r := &g.rows[y]
		r.live, r.plain = true, o.plain
		n := copy(r.cells, o.cells)
		if g.ext[y] > n {
			g.ext[y] = n
		}
		if width == oldWidth && o.mirror != nil {
			r.mirror, r.lo, r.hi, r.ready = o.mirror, o.lo, o.hi, o.ready
		}
	}
	g.setCaps()
}

func (g *grid) Clear() {
	for y := range g.rows {
		r := &g.rows[y]
		clear(r.cells[:g.ext[y]])
		r.touch(0, g.ext[y])
		r.plain = true
		g.ext[y] = 0
	}
	clear(g.wrap)
	clear(g.tail)
	g.prot = nil
	g.resetTables()
}

func (g *grid) SoftWrapped(y int) bool {
	return y >= 0 && y < len(g.wrap) && g.wrap[y]&rowWrapped != 0
}

func (g *grid) setSoftWrapped(y int, wrapped bool) {
	if y >= 0 && y < len(g.wrap) {
		g.wrap[y] = wrapFlag(wrapped)
	}
}

func (g *grid) endWrap(y int) {
	if y >= 0 && y < len(g.wrap) {
		g.wrap[y] = 0
	}
}

func (g *grid) setPadded(y int) {
	if y >= 0 && y < len(g.wrap) {
		g.wrap[y] |= rowPadded
	}
}

func (g *grid) ClearArea(area uv.Rectangle) {
	g.FillArea(nil, area)
}

func (g *grid) FillArea(c *uv.Cell, area uv.Rectangle) {
	if area.Max.X >= g.width && area.Min.X < g.width {
		for y := max(area.Min.Y, 0); y < area.Max.Y && y < len(g.wrap); y++ {
			g.wrap[y] = 0
		}
	}
	for y := max(area.Min.Y, 0); y < area.Max.Y && y < len(g.tail); y++ {
		g.tail[y] = nil
	}
	for y := max(area.Min.Y, 0); y < area.Max.Y && y < len(g.prot); y++ {
		g.clearProtected(y, area.Min.X, area.Max.X)
	}
	blank := isBlankFill(c)
	if c != nil && c.Width > 1 {
		for y := max(area.Min.Y, 0); y < area.Max.Y && y < len(g.rows); y++ {
			if !g.rows[y].live && blank {
				continue
			}
			for x := area.Min.X; x < area.Max.X; x += c.Width {
				g.SetCell(x, y, c)
			}
		}
		return
	}
	var fill cell
	encoded := blank
	x0 := max(area.Min.X, 0)
	for y := max(area.Min.Y, 0); y < area.Max.Y && y < len(g.rows); y++ {
		x1 := min(area.Max.X, g.width)
		if blank {
			x1 = min(x1, g.ext[y])
		}
		if x0 >= x1 {
			continue
		}
		if !encoded {
			fill, encoded = g.enc(c), true
		}
		row := g.makeLive(y)
		r := &g.rows[y]
		if blank {
			if x0 > 0 {
				r.touch(lineSet(row, x0, fill))
			}
			if x1 < g.ext[y] {
				r.touch(lineSet(row, x1-1, fill))
			}
			clear(row[x0:x1])
		} else {
			r.touch(lineSet(row, x0, fill))
			r.touch(lineSet(row, x1-1, fill))
			for x := x0; x < x1; x++ {
				row[x] = fill
			}
		}
		r.touch(x0, x1)
		switch {
		case !blank:
			g.raiseExt(y, x1)
		case x1 == g.ext[y]:
			g.ext[y] = x0
		}
	}
}

func (g *grid) fullWidth(area uv.Rectangle) bool {
	return area.Min.X <= 0 && area.Max.X >= g.width
}

func (g *grid) blankRows(y, end int, c *uv.Cell) {
	clear(g.wrap[y:end])
	if g.tail != nil {
		clear(g.tail[y:end])
	}
	g.clearProtectedRows(y, end)
	if isBlankFill(c) {
		for i := y; i < end; i++ {
			r := &g.rows[i]
			clear(r.cells[:g.ext[i]])
			r.touch(0, g.ext[i])
			r.plain = true
			g.ext[i] = 0
		}
		return
	}
	if c.Width > 1 {
		for i := y; i < end; i++ {
			for x := 0; x < g.width; x++ {
				g.SetCell(x, i, c)
			}
		}
		return
	}
	fill := g.enc(c)
	for i := y; i < end; i++ {
		row := g.row(i)
		for x := range row {
			row[x] = fill
		}
		g.rows[i].touch(0, len(row))
	}
}

func (g *grid) InsertLineArea(y, n int, c *uv.Cell, area uv.Rectangle) {
	if n <= 0 || y < area.Min.Y || y >= area.Max.Y || y >= len(g.rows) {
		return
	}
	if y+n > area.Max.Y {
		n = area.Max.Y - y
	}
	end := min(area.Max.Y, len(g.rows))
	if y+n > end {
		n = end - y
	}

	if g.fullWidth(area) {
		g.epoch = gridEpochs.Add(1)
		rotateLeft(g.rows[y:end], end-n-y)
		g.rotateExt(y, end, end-n)
		g.blankRows(y, y+n, c)
		g.endWrap(y - 1)
		g.endWrap(end - 1)
		return
	}

	if !g.anyRow(y, end) && isBlankFill(c) {
		return
	}
	for i := y; i < end; i++ {
		g.row(i)
	}
	for i := end - 1; i >= y+n; i-- {
		copy(g.rows[i].cells[area.Min.X:area.Max.X], g.rows[i-n].cells[area.Min.X:area.Max.X])
		g.rows[i].touch(area.Min.X, area.Max.X)
		g.moveProtected(i, i-n, area.Min.X, area.Max.X)
	}
	for i := y; i < y+n; i++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			g.SetCell(x, i, c)
		}
	}
}

func (g *grid) DeleteLineArea(y, n int, c *uv.Cell, area uv.Rectangle) {
	if n <= 0 || y < area.Min.Y || y >= area.Max.Y || y >= len(g.rows) {
		return
	}
	end := min(area.Max.Y, len(g.rows))
	if n > end-y {
		n = end - y
	}

	if g.fullWidth(area) {
		g.epoch = gridEpochs.Add(1)
		rotateLeft(g.rows[y:end], n)
		g.rotateExt(y, end, y+n)
		g.blankRows(end-n, end, c)
		g.endWrap(y - 1)
		g.endWrap(end - n - 1)
		return
	}

	if !g.anyRow(y, end) && isBlankFill(c) {
		return
	}
	for i := y; i < end; i++ {
		g.row(i)
	}
	for dst := y; dst < end-n; dst++ {
		src := dst + n
		copy(g.rows[dst].cells[area.Min.X:area.Max.X], g.rows[src].cells[area.Min.X:area.Max.X])
		g.rows[dst].touch(area.Min.X, area.Max.X)
		g.moveProtected(dst, src, area.Min.X, area.Max.X)
	}
	for i := end - n; i < end; i++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			g.SetCell(x, i, c)
		}
	}
}

func (g *grid) rotateExt(y, end, mid int) {
	rotateLeft(g.ext[y:end], mid-y)
	rotateLeft(g.wrap[y:end], mid-y)
	if g.tail != nil {
		rotateLeft(g.tail[y:end], mid-y)
	}
	if g.prot != nil {
		rotateLeft(g.prot[y:end], mid-y)
	}
}

func (g *grid) moveProtected(dst, src, x0, x1 int) {
	if g.prot == nil {
		return
	}
	if g.prot[src] == nil {
		g.clearProtected(dst, x0, x1)
		return
	}
	if g.prot[dst] == nil {
		g.prot[dst] = make([]bool, g.width)
	}
	copy(g.prot[dst][x0:x1], g.prot[src][x0:x1])
}

func rotateLeft[T any](s []T, k int) {
	n := len(s)
	if k <= 0 || k >= n {
		return
	}
	var buf [16]T
	switch {
	case k <= len(buf):
		copy(buf[:k], s[:k])
		copy(s, s[k:])
		copy(s[n-k:], buf[:k])
	case n-k <= len(buf):
		m := n - k
		copy(buf[:m], s[k:])
		copy(s[m:], s[:k])
		copy(s, buf[:m])
	default:
		slices.Reverse(s[:k])
		slices.Reverse(s[k:])
		slices.Reverse(s)
	}
}

func (g *grid) anyRow(y, end int) bool {
	for i := y; i < end; i++ {
		if g.rows[i].live {
			return true
		}
	}
	return false
}

func (g *grid) String() string {
	g.readMu.Lock()
	defer g.readMu.Unlock()
	var b strings.Builder
	for y := range g.rows {
		if y > 0 {
			b.WriteByte('\n')
		}
		if r := &g.rows[y]; r.live {
			g.writeText(&b, r.cells[:min(g.ext[y], len(r.cells))])
		}
	}
	return b.String()
}

func (g *grid) writeText(b *strings.Builder, cells []cell) {
	pending := 0
	for _, c := range cells {
		switch {
		case c == zeroWidthCell:
			continue
		case c.blank():
			pending++
			continue
		}
		for ; pending > 0; pending-- {
			b.WriteByte(' ')
		}
		switch {
		case c.flags&cellNoText != 0:
		case c.flags&cellGrapheme != 0:
			b.WriteString(g.tab.clusters[c.r])
		default:
			if r := rune(c.r ^ runeBias); r < utf8.RuneSelf {
				b.WriteByte(byte(r))
			} else {
				b.WriteString(g.tab.runeString(r))
			}
		}
	}
}

func (g *grid) releaseMirrors() {
	g.readMu.Lock()
	for i := range g.rows {
		g.rows[i].mirror = nil
		atomic.StoreUint32(&g.rows[i].ready, 0)
	}
	g.scratch = nil
	g.pens = nil
	g.readMu.Unlock()
}

func (g *grid) Render() string {
	g.readMu.Lock()
	defer g.readMu.Unlock()
	var b strings.Builder
	if len(g.rows) > 0 && g.width > 0 {
		b.Grow(len(g.rows) * (g.width + 1))
	}
	for y := range g.rows {
		if y > 0 {
			b.WriteByte('\n')
		}
		if !g.rows[y].live {
			for range g.width {
				b.WriteByte(' ')
			}
			continue
		}
		g.renderRow(&b, g.rows[y].cells[:g.width])
	}
	return b.String()
}

var asciiByteStrings = func() [utf8.RuneSelf]string {
	var out [utf8.RuneSelf]string
	for i := range utf8.RuneSelf {
		out[i] = string(byte(i))
	}
	return out
}()

func (g *grid) renderRow(b *strings.Builder, cells []cell) {
	var pen uv.Style
	var link uv.Link
	var penID uint16
	blanks := 0
	prevNonASCII := ""
	var prevASCII byte
	applyStyle := func(id uint16) {
		if id == penID {
			return
		}
		penID = id
		if id == 0 {
			if !pen.IsZero() {
				b.WriteString(ansi.ResetStyle)
				pen = uv.Style{}
			}
			if link.URL != "" {
				b.WriteString(ansi.ResetHyperlink())
				link = uv.Link{}
			}
			return
		}
		st := &g.tab.styles[id]
		if st.style.IsZero() && !pen.IsZero() {
			b.WriteString(ansi.ResetStyle)
			pen = uv.Style{}
		}
		if !penStyleEqual(&st.style, &pen) {
			b.WriteString(penDiff(&pen, &st.style))
			pen = st.style
		}
		if st.link != link && link.URL != "" {
			b.WriteString(ansi.ResetHyperlink())
			link = uv.Link{}
		}
		if st.link != link {
			b.WriteString(ansi.SetHyperlink(st.link.URL, st.link.Params))
			link = st.link
		}
	}
	for _, c := range cells {
		if c == zeroWidthCell {
			continue
		}
		if c.blank() {
			applyStyle(0)
			blanks++
			prevNonASCII = ""
			prevASCII = ' '
			continue
		}
		if c.flags == 0 && c.r < utf8.RuneSelf {
			for ; blanks > 0; blanks-- {
				b.WriteByte(' ')
			}
			ch := byte(c.r ^ runeBias)
			if prevNonASCII != "" && clustersJoin(prevNonASCII, asciiByteStrings[ch]) {
				b.WriteString(clusterBreak)
			}
			if c.style != penID {
				applyStyle(c.style)
			}
			b.WriteByte(ch)
			prevNonASCII = ""
			prevASCII = ch
			continue
		}
		var content string
		switch {
		case c.flags&cellNoText != 0:
		case c.flags&cellGrapheme != 0:
			content = g.tab.clusters[c.r]
		default:
			content = g.tab.runeString(rune(c.r ^ runeBias))
		}
		if c.style == 0 && c.width() == 1 && content == " " {
			applyStyle(0)
			blanks++
			prevNonASCII = ""
			prevASCII = ' '
			continue
		}
		for ; blanks > 0; blanks-- {
			b.WriteByte(' ')
		}
		prev := prevNonASCII
		if prev == "" && prevASCII != 0 {
			prev = asciiByteStrings[prevASCII]
		}
		if clustersJoin(prev, content) {
			b.WriteString(clusterBreak)
		}
		if c.style != penID {
			applyStyle(c.style)
		}
		b.WriteString(content)
		prevNonASCII = content
		prevASCII = 0
	}
	for ; blanks > 0; blanks-- {
		b.WriteByte(' ')
	}
	if link.URL != "" {
		b.WriteString(ansi.ResetHyperlink())
	}
	if !pen.IsZero() {
		b.WriteString(ansi.ResetStyle)
	}
}

func (g *grid) hasRow(y int) bool {
	return y >= 0 && y < len(g.rows) && g.rows[y].live
}

func (g *grid) truncateRows(h int) {
	g.rows = g.rows[:h]
	g.ext = g.ext[:h]
	g.wrap = g.wrap[:h]
	if g.tail != nil {
		g.tail = g.tail[:h]
	}
	if g.prot != nil {
		clear(g.prot[h:])
		g.prot = g.prot[:h]
	}
}

func (g *grid) holdsText(y int) bool {
	if len(g.rowTail(y)) > 0 {
		return true
	}
	cells := g.rows[y].cells
	for _, c := range cells[:min(g.ext[y], len(cells))] {
		if !c.blank() {
			return true
		}
	}
	return false
}

func (g *grid) textExtent(y int) int {
	cells := g.rows[y].cells
	n := min(g.ext[y], len(cells))
	for n > 0 && cells[n-1].blank() {
		n--
	}
	return n
}

func (g *grid) insertCells(x, y, n, right int, blank *uv.Cell) {
	b := g.enc(blank)
	line := g.row(y)
	copy(line[x+n:right], line[x:right-n])
	for i := x; i < x+n; i++ {
		line[i] = b
	}
	r := &g.rows[y]
	r.touch(x, right)
	r.touch(repairWide(line))
	g.shiftProtected(y, x+n, x, right-x-n)
	g.clearProtected(y, x, x+n)
}

func (g *grid) deleteCells(x, y, n, right int, blank *uv.Cell) {
	b := g.enc(blank)
	line := g.row(y)
	copy(line[x:right-n], line[x+n:right])
	for i := right - n; i < right; i++ {
		line[i] = b
	}
	r := &g.rows[y]
	r.touch(x, right)
	r.touch(repairWide(line))
	g.shiftProtected(y, x, x+n, right-x-n)
	g.clearProtected(y, right-n, right)
	g.setSoftWrapped(y, false)
}

func repairWide(line []cell) (lo, hi int) {
	lo, hi = len(line), 0
	for i := 0; i < len(line); i++ {
		w := line[i].width()
		switch {
		case w > 1:
			whole := true
			for j := 1; j < w; j++ {
				if i+j >= len(line) || line[i+j].width() != 0 {
					whole = false
					break
				}
			}
			if !whole {
				line[i] = line[i].emptied()
				lo, hi = min(lo, i), max(hi, i+1)
				continue
			}
			i += w - 1
		case w == 0:
			line[i] = line[i].emptied()
			lo, hi = min(lo, i), max(hi, i+1)
		}
	}
	return lo, hi
}

func (g *grid) printASCII(x, y int, run []byte, pen *uv.Cell) bool {
	id := uint16(0)
	if pen != nil && !plainStyle(&pen.Style, &pen.Link) {
		id = g.enc(pen).style
	}
	return g.printASCIIID(x, y, run, id)
}

func (g *grid) printASCIIID(x, y int, run []byte, id uint16) bool {
	r := &g.rows[y]
	if !r.live {
		g.makeLive(y)
		r.plain = true
	}
	row := r.cells
	n := len(run)
	text := min(max(g.ext[y]-x, 0), n)
	for _, c := range row[x : x+text] {
		if c.w != 0 {
			return false
		}
	}
	dst := row[x : x+n]
	for k, b := range run {
		dst[k] = cell{r: uint32(b) ^ runeBias, style: id}
	}
	plain := r.plain && id == 0
	r.touch(x, x+n)
	r.plain = plain
	g.raiseExt(y, x+n)
	g.dropTail(y)
	if g.prot != nil {
		g.clearProtected(y, x, x+n)
	}
	return true
}

func (g *grid) pushRows(sb *Scrollback, y, n int) {
	if g.width == 0 {
		return
	}
	for i := y; i < y+n; i++ {
		r := &g.rows[i]
		switch {
		case !r.live:
			sb.PushBlankLine(g.width)
		case len(g.rowTail(i)) > 0:
			sb.PushLine(g.withTail(i, g.readLine(i, g.width)))
		default:
			sb.pushCells(r.cells[:g.textExtent(i)], r.plain, &g.tab, g.width, g.wrap[i])
			continue
		}
		sb.markNewest(g.wrap[i])
	}
}

func (g *grid) appendReflowRows(rows []reflowRow, sc *reflowScratch) ([]reflowRow, bool) {
	w := g.width
	sc.grid = sc.grid[:0]
	for y := range g.rows {
		var cells []cell
		t := g.rowTail(y)
		switch {
		case g.rows[y].live:
			cells = g.rows[y].cells
		case g.wrap[y]&rowWrapped != 0 || len(t) > 0:
			if len(sc.blank) != w {
				sc.blank = make([]cell, w)
			}
			cells = sc.blank
		}
		if len(t) > 0 {
			start := len(sc.grid)
			sc.grid = append(sc.grid, cells...)
			for i := range t {
				c, ok := g.tab.encode(&t[i])
				if !ok {
					return nil, false
				}
				sc.grid = append(sc.grid, c)
			}
			cells = sc.grid[start:len(sc.grid):len(sc.grid)]
		}
		rows = append(rows, reflowRow{cells: cells, flags: g.wrap[y]})
	}
	return rows, true
}

func (g *grid) loadPlan(p *reflowPlan, top, total, width, height int) {
	rows := g.rows[:0]
	if cap(rows) < height {
		rows = make([]gridRow, height)
	}
	rows = rows[:height]
	clear(rows)
	slab := g.slab[:0]
	if cap(slab) < width*height {
		slab = make([]cell, width*height)
	}
	slab = slab[:width*height]
	clear(slab)
	for y := range rows {
		rows[y].cells = slab[y*width : (y+1)*width : (y+1)*width]
	}
	next := grid{
		epoch:   gridEpochs.Add(1),
		rows:    rows,
		ext:     grow(g.ext, height),
		wrap:    grow(g.wrap, height),
		width:   width,
		slab:    slab,
		tab:     g.tab,
		tabGen:  g.tabGen,
		pens:    g.pens,
		scratch: g.scratch,
		readMu:  g.readMu,
	}
	if g.tail != nil {
		next.tail = grow(g.tail, height)
	}
	next.setCaps()
	for y := range height {
		if top+y >= total {
			break
		}
		src := p.row(top + y)
		r := &next.rows[y]
		ext := len(src)
		for ext > 0 && src[ext-1].blank() {
			ext--
		}
		next.ext[y] = ext
		if ext > 0 || len(p.tails[top+y]) > 0 {
			copy(r.cells[:ext], src[:ext])
			plain := true
			for _, c := range src[:ext] {
				if !c.plainASCII() {
					plain = false
					break
				}
			}
			r.live, r.plain = true, plain
		}
		next.wrap[y] = p.flags[top+y]
		if t := p.tails[top+y]; len(t) > 0 {
			next.setTail(y, t)
		}
	}
	next.wrap[height-1] = 0
	if len(next.tab.styles) > next.styleCap || len(next.tab.clusters) > next.clusterCap {
		next.compactTables()
	}
	*g = next
}

func (g *grid) release() {
	g.epoch = gridEpochs.Add(1)
	for y := range g.rows {
		g.rows[y] = gridRow{}
	}
	g.slab = nil
	clear(g.ext)
	clear(g.wrap)
	g.tail = nil
	g.resetTables()
}

func (g *grid) hasProtected() bool { return g.prot != nil }

func (g *grid) padded(y int) bool {
	return y >= 0 && y < len(g.wrap) && g.wrap[y]&rowPadded != 0
}

func (g *grid) clearWrapFlags() { clear(g.wrap) }
