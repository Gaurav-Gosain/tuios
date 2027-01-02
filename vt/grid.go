package vt

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode/utf8"
	"unsafe"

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
	renderHint int32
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
	wideLo int32
	wideHi int32
	live   bool
	plain  bool
	ready  uint32
}

func (r *gridRow) noteWide(x, w int) {
	lo, hi := int32(x), int32(x+max(w, 1))
	if r.wideLo >= r.wideHi {
		r.wideLo, r.wideHi = lo, hi
		return
	}
	if lo < r.wideLo {
		r.wideLo = lo
	}
	if hi > r.wideHi {
		r.wideHi = hi
	}
}

func (r *gridRow) overlapsWide(lo, hi int) bool {
	return r.wideLo < r.wideHi && int32(lo) < r.wideHi && int32(hi) > r.wideLo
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
	minStyleCap   = 768
	minClusterCap = 512
	penCacheLen   = 512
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

//go:noinline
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
	return &g.rowCells(y)[x]
}

func (g *grid) appendRowTailText(dst []byte, y int) []byte {
	if y < 0 || y >= len(g.rows) {
		return dst
	}
	r := &g.rows[y]
	if !r.live {
		return dst
	}
	end := min(g.ext[y], g.width)
	for _, c := range r.cells[:end] {
		if c.flags == 0 {
			rv := c.r ^ runeBias
			if rv < utf8.RuneSelf {
				dst = append(dst, byte(rv))
			} else {
				dst = utf8.AppendRune(dst, rune(rv))
			}
		} else if c.flags&cellGrapheme != 0 {
			dst = append(dst, CellText(g.tab.clusters[c.r])...)
		}
	}
	return dst
}

func (g *grid) appendCommandLine(dst []byte, y int, wrapped bool) []byte {
	if y < 0 || y >= len(g.rows) {
		return dst
	}
	r := &g.rows[y]
	if !r.live {
		if !wrapped {
			return dst
		}
		for range g.width {
			dst = append(dst, ' ')
		}
		return dst
	}
	cells := r.cells[:g.width]
	end := len(cells)
	if !wrapped {
		end = min(g.ext[y], len(cells))
		for end > 0 {
			c := cells[end-1]
			if c.flags&cellNoText != 0 || (c.flags == 0 && c.r == 0) {
				end--
				continue
			}
			if c.flags&cellGrapheme != 0 {
				s := g.tab.clusters[c.r]
				if s == "" || s == " " {
					end--
					continue
				}
			}
			break
		}
	} else {
		for end > 0 {
			c := cells[end-1]
			if c.flags&cellNoText != 0 {
				end--
				continue
			}
			if c.flags&cellGrapheme != 0 && g.tab.clusters[c.r] == "" {
				end--
				continue
			}
			break
		}
	}
	for _, c := range cells[:end] {
		if c.flags == 0 {
			rv := c.r ^ runeBias
			if rv < utf8.RuneSelf {
				dst = append(dst, byte(rv))
			} else {
				dst = utf8.AppendRune(dst, rune(rv))
			}
		} else if c.flags&cellNoText != 0 {
			dst = append(dst, ' ')
		} else {
			s := g.tab.clusters[c.r]
			if s == "" {
				dst = append(dst, ' ')
			} else {
				dst = append(dst, s...)
			}
		}
	}
	return dst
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
	if c.flags == 0 && (c.r^runeBias) < utf8.RuneSelf {
		*dst = uv.Cell{Content: asciiStr[c.r^runeBias], Width: c.width()}
		if c.style != 0 {
			dst.Style, dst.Link = g.tab.decodeStyle(c.style)
		}
		return true
	}
	g.readMu.Lock()
	*dst = g.tab.decode(c)
	g.readMu.Unlock()
	return true
}

func (g *grid) matchRow(m *LineMatcher, index, y int, fn func(line, startCol, endCol int) bool) bool {
	m.reset()
	if y < 0 || y >= len(g.rows) {
		return m.find(index, 0, g.width, fn)
	}
	r := &g.rows[y]
	if !r.live {
		return m.find(index, 0, g.width, fn)
	}
	cells := r.cells[:g.width]
	var rbuf [utf8.UTFMax]byte
	for x, c := range cells {
		w := c.width()
		if w == 0 {
			continue
		}
		switch {
		case c.flags == 0:
			rv := c.r ^ runeBias
			if rv < utf8.RuneSelf {
				m.add(asciiByteTable[rv:rv+1:rv+1], w, x)
			} else {
				n := utf8.EncodeRune(rbuf[:], rune(rv))
				m.add(rbuf[:n], w, x)
			}
		case c.flags&cellNoText != 0:
			m.add(nil, w, x)
		default:
			s := g.tab.clusters[c.r]
			m.add(unsafe.Slice(unsafe.StringData(s), len(s)), w, x)
		}
	}
	return m.find(index, g.width, g.width, fn)
}

func (g *grid) appendRowText(dst []byte, y int) []byte {
	if y < 0 || y >= len(g.rows) {
		return dst
	}
	r := &g.rows[y]
	if !r.live {
		return dst
	}
	start := len(dst)
	cells := r.cells[:g.width]
	pending := 0
	for x := 0; x < len(cells); x++ {
		c := cells[x]
		switch {
		case c.flags == 0 && c.r == 0 && c.w == 0:
			pending++
		case c.flags&cellNoText != 0:
			pending++
		case c.flags&cellGrapheme != 0:
			s := g.tab.clusters[c.r]
			if s == "" {
				pending++
				continue
			}
			for ; pending > 0; pending-- {
				dst = append(dst, ' ')
			}
			dst = append(dst, s...)
			if w := c.width(); w > 1 {
				x += w - 1
			}
		default:
			for ; pending > 0; pending-- {
				dst = append(dst, ' ')
			}
			rv := c.r ^ runeBias
			if rv < utf8.RuneSelf {
				dst = append(dst, byte(rv))
			} else {
				dst = utf8.AppendRune(dst, rune(rv))
			}
			if w := c.width(); w > 1 {
				x += w - 1
			}
		}
	}
	for len(dst) > start && dst[len(dst)-1] == ' ' {
		dst = dst[:len(dst)-1]
	}
	return dst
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

//go:noinline
func (g *grid) makeLive(y int) []cell {
	r := &g.rows[y]
	if r.cells == nil {
		g.allocSlab()
	}
	r.live = true
	return r.cells
}

//go:noinline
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
	if l.URL != "" || l.Params != "" {
		return g.tab.styleID(st, l)
	}
	var fg, bg, ul uint32
	if st.Fg != nil {
		var ok bool
		if fg, ok = packFixedColor(st.Fg); !ok {
			return g.tab.styleID(st, l)
		}
	}
	if st.Bg != nil {
		var ok bool
		if bg, ok = packFixedColor(st.Bg); !ok {
			return g.tab.styleID(st, l)
		}
	}
	if st.UnderlineColor != nil {
		var ok bool
		if ul, ok = packFixedColor(st.UnderlineColor); !ok {
			return g.tab.styleID(st, l)
		}
	}
	if g.pens == nil {
		g.pens = new([penCacheLen]penCache)
	}
	key := penCache{fg: fg, bg: bg, ul: ul, gen: g.tabGen + 1, underline: uint8(st.Underline), attrs: st.Attrs}
	h := (uint64(fg)<<32 | uint64(bg)) ^ uint64(ul)<<7 ^ uint64(st.Attrs)<<40 ^ uint64(st.Underline)<<48
	set := g.pens[(h*0x9E3779B97F4A7C15>>56)*2:][:2]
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
	g.styleCap = min(maxCellStyles-1, max(minStyleCap, 2*len(g.tab.styles)))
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
	if cc.w != 0 {
		r.noteWide(x, cc.width())
	}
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
		r.live, r.plain, r.wideLo, r.wideHi = true, o.plain, o.wideLo, o.wideHi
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
		r.wideLo, r.wideHi = 0, 0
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
			if fill.w != 0 {
				r.noteWide(x0, x1-x0)
			}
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
			r.wideLo, r.wideHi = 0, 0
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
		if fill.w != 0 {
			g.rows[i].wideLo, g.rows[i].wideHi = 0, int32(len(row))
		} else {
			g.rows[i].wideLo, g.rows[i].wideHi = 0, 0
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
		if g.rows[i-n].wideLo < g.rows[i-n].wideHi {
			g.rows[i].noteWide(area.Min.X, area.Max.X-area.Min.X)
		}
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
		if g.rows[src].wideLo < g.rows[src].wideHi {
			g.rows[dst].noteWide(area.Min.X, area.Max.X-area.Min.X)
		}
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

var (
	packedRGBOnce sync.Once
	packedRGBTab  [256]uint32
)

func packedRGBTable() *[256]uint32 {
	packedRGBOnce.Do(func() {
		for i := range 256 {
			r, g, b, _ := ansi.IndexedColor(i).RGBA()
			packedRGBTab[i] = 1<<24 | (r>>8)<<16 | (g>>8)<<8 | (b >> 8)
		}
	})
	return &packedRGBTab
}

func packedColorRGB(v uint32, rgb *[256]uint32) (uint32, bool) {
	p := v >> colorTagBits
	switch v & colorTagMask {
	case colorNil:
		return 0, true
	case colorBasic:
		if p < 16 {
			return rgb[p], true
		}
	case colorIndexed:
		if p < 256 {
			return rgb[p], true
		}
	case colorTrue, colorRGB:
		return 1<<24 | p, true
	}
	return 0, false
}

func packedColorEqual(a, b uint32, rgb *[256]uint32) (equal, ok bool) {
	if a == b {
		return true, true
	}
	if a == 0 || b == 0 {
		return false, true
	}
	ra, oka := packedColorRGB(a, rgb)
	rb, okb := packedColorRGB(b, rgb)
	if !oka || !okb {
		return false, false
	}
	return ra == rb, true
}

func appendPackedSingleColor(dst []byte, v uint32, reset string, table *[16 + 256]string, rgbPrefix string) ([]byte, bool) {
	p := v >> colorTagBits
	switch v & colorTagMask {
	case colorNil:
		return append(dst, reset...), true
	case colorBasic:
		if p < 16 {
			return append(dst, table[p]...), true
		}
	case colorIndexed:
		if p < 256 {
			return append(dst, table[16+p]...), true
		}
	case colorTrue, colorRGB:
		dst = append(dst, rgbPrefix...)
		dst = appendU8Dec(dst, uint8(p>>16))
		dst = append(dst, ';')
		dst = appendU8Dec(dst, uint8(p>>8))
		dst = append(dst, ';')
		dst = appendU8Dec(dst, uint8(p))
		return append(dst, 'm'), true
	}
	return dst, false
}

func appendPackedColorParam(dst []byte, v uint32, base, bright, ext int) ([]byte, bool) {
	p := v >> colorTagBits
	switch v & colorTagMask {
	case colorBasic:
		if p < 8 {
			return appendU8Dec(dst, uint8(base+int(p))), true
		}
		if p < 16 {
			return appendU8Dec(dst, uint8(bright+int(p)-8)), true
		}
	case colorIndexed:
		if p < 256 {
			dst = appendU8Dec(dst, uint8(ext))
			dst = append(dst, ';', '5', ';')
			return appendU8Dec(dst, uint8(p)), true
		}
	case colorTrue, colorRGB:
		dst = appendU8Dec(dst, uint8(ext))
		dst = append(dst, ';', '2', ';')
		dst = appendU8Dec(dst, uint8(p>>16))
		dst = append(dst, ';')
		dst = appendU8Dec(dst, uint8(p>>8))
		dst = append(dst, ';')
		return appendU8Dec(dst, uint8(p)), true
	}
	return dst, false
}

func appendPackedFastDiff(dst []byte, from, to packedStyle, fromZero bool, fgTab, bgTab *[16 + 256]string, rgb *[256]uint32) ([]byte, bool) {
	if to == (packedStyle{}) {
		if fromZero {
			return dst, true
		}
		return append(dst, ansi.ResetStyle...), true
	}
	if fromZero {
		if to.ul == 0 && to.attrs == 0 && to.underline == 0 {
			switch {
			case to.bg == 0 && to.fg != 0:
				return appendPackedSingleColor(dst, to.fg, "\x1b[39m", fgTab, "\x1b[38;2;")
			case to.fg == 0 && to.bg != 0:
				return appendPackedSingleColor(dst, to.bg, "\x1b[49m", bgTab, "\x1b[48;2;")
			case to.fg != 0 && to.bg != 0:
				mark := len(dst)
				dst = append(dst, "\x1b["...)
				var ok bool
				if dst, ok = appendPackedColorParam(dst, to.fg, 30, 90, 38); !ok {
					return dst[:mark], false
				}
				dst = append(dst, ';')
				if dst, ok = appendPackedColorParam(dst, to.bg, 40, 100, 48); !ok {
					return dst[:mark], false
				}
				return append(dst, 'm'), true
			}
		}
		return dst, false
	}
	if from.attrs != to.attrs || from.underline != to.underline {
		return dst, false
	}
	ulSame, ok := packedColorEqual(from.ul, to.ul, rgb)
	if !ok || !ulSame {
		return dst, false
	}
	fgSame, ok := packedColorEqual(from.fg, to.fg, rgb)
	if !ok {
		return dst, false
	}
	bgSame, ok := packedColorEqual(from.bg, to.bg, rgb)
	if !ok {
		return dst, false
	}
	switch {
	case fgSame && bgSame:
		return dst, true
	case bgSame:
		return appendPackedSingleColor(dst, to.fg, "\x1b[39m", fgTab, "\x1b[38;2;")
	case fgSame:
		return appendPackedSingleColor(dst, to.bg, "\x1b[49m", bgTab, "\x1b[48;2;")
	default:
		mark := len(dst)
		dst = append(dst, "\x1b["...)
		if to.fg == 0 {
			dst = append(dst, '3', '9')
		} else if dst, ok = appendPackedColorParam(dst, to.fg, 30, 90, 38); !ok {
			return dst[:mark], false
		}
		dst = append(dst, ';')
		if to.bg == 0 {
			dst = append(dst, '4', '9')
		} else if dst, ok = appendPackedColorParam(dst, to.bg, 40, 100, 48); !ok {
			return dst[:mark], false
		}
		return append(dst, 'm'), true
	}
}

func (g *grid) Render() string {
	h := len(g.rows)
	baseCap := h * (g.width + 16)
	capHint := max(baseCap, int(atomic.LoadInt32(&g.renderHint)))
	out := make([]byte, 0, capHint)
	var fgTab, bgTab *[16 + 256]string
	var rgbTab *[256]uint32
	if len(g.tab.styles) > 1 {
		fgTab, bgTab, rgbTab = fgSGR(), bgSGR(), packedRGBTable()
	}
	for y := range h {
		if y > 0 {
			out = append(out, '\n')
		}
		if !g.rows[y].live {
			out = appendSpaces(out, g.width)
			continue
		}
		out = g.renderRowCompact(out, y, fgTab, bgTab, rgbTab)
	}
	if n := len(out); n > capHint || (n*2 < capHint && capHint > h*(g.width+128)) {
		atomic.StoreInt32(&g.renderHint, int32(min(n, h*(g.width*24+128))))
	}
	if len(out) == 0 {
		return ""
	}
	return unsafe.String(unsafe.SliceData(out), len(out))
}

func (g *grid) renderRowCompact(out []byte, y int, fgTab, bgTab *[16 + 256]string, rgbTab *[256]uint32) []byte {
	cells := g.rows[y].cells
	ext := min(g.ext[y], len(cells))
	styles := g.tab.styles
	var pen uv.Style
	var link uv.Link
	var penPacked packedStyle
	penID := uint16(0)
	penZero := true
	penExtra := false
	penValid := true
	blanks := 0
	prevSafe := true
	prevStr := ""
	var prevRune rune
	var rbuf [4]byte

	for x := 0; x < ext; x++ {
		c := cells[x]
		if c == zeroWidthCell {
			continue
		}
		if c.blank() {
			if !penZero {
				out = append(out, ansi.ResetStyle...)
				pen = uv.Style{}
				penPacked = packedStyle{}
				penZero = true
				penExtra = false
				penID = 0
				penValid = true
			}
			if link.URL != "" {
				out = append(out, ansi.ResetHyperlink()...)
				link = uv.Link{}
				penID = 0
				penValid = true
			}
			blanks++
			prevSafe = true
			prevStr = " "
			prevRune = 0
			continue
		}
		if c.style == penID && c.flags == 0 && c.w == 0 && prevSafe {
			if rv := c.r ^ runeBias; rv < utf8.RuneSelf {
				if blanks > 0 {
					out = appendSpaces(out, blanks)
					blanks = 0
				}
				out = append(out, byte(rv))
				for x+1 < ext {
					nc := cells[x+1]
					if nc.style != penID || nc.flags != 0 || nc.w != 0 {
						break
					}
					nrv := nc.r ^ runeBias
					if nrv >= utf8.RuneSelf || (penID == 0 && nrv == ' ') {
						break
					}
					out = append(out, byte(nrv))
					rv = nrv
					x++
				}
				prevStr = asciiStr[rv]
				prevRune = 0
				continue
			}
		}
		if c.style != 0 && c.flags&cellNoText != 0 && c.w == 1 {
			if g.tab.styleZero(c.style) {
				continue
			}
		}
		if c.style != 0 && c.w == 0 && ((c.flags == 0 && c.r == 0) || (c.flags&cellGrapheme != 0 && g.tab.clusters[c.r] == " ")) {
			if g.tab.styleZero(c.style) {
				if !penZero {
					out = append(out, ansi.ResetStyle...)
					pen = uv.Style{}
					penPacked = packedStyle{}
					penZero = true
					penExtra = false
					penID = 0
					penValid = true
				}
				if link.URL != "" {
					out = append(out, ansi.ResetHyperlink()...)
					link = uv.Link{}
					penID = 0
					penValid = true
				}
				blanks++
				prevSafe = true
				prevStr = " "
				prevRune = 0
				continue
			}
		}
		if blanks > 0 {
			out = appendSpaces(out, blanks)
			blanks = 0
		}

		curSafe := false
		var curStr string
		var curRune rune
		isSingleByte := false
		var singleByte byte
		switch {
		case c.flags&cellNoText != 0:
			curSafe = true
		case c.flags&cellGrapheme != 0:
			curStr = g.tab.clusters[c.r]
			if len(curStr) == 1 && curStr[0] < utf8.RuneSelf {
				curSafe = true
			}
		default:
			curRune = rune(c.r ^ runeBias)
			if curRune < utf8.RuneSelf {
				curSafe = true
				isSingleByte = true
				singleByte = byte(curRune)
			} else if neverJoins(curRune) {
				curSafe = true
			}
		}
		if !(prevSafe && curSafe) {
			if curStr == "" && c.flags&cellNoText == 0 {
				if isSingleByte {
					curStr = asciiStr[singleByte]
				} else {
					rn := utf8.EncodeRune(rbuf[:], curRune)
					curStr = string(rbuf[:rn])
				}
			}
			if prevStr == "" && prevRune != 0 {
				rn := utf8.EncodeRune(rbuf[:], prevRune)
				prevStr = string(rbuf[:rn])
			}
			if prevStr != "" && curStr != "" && clustersJoin(prevStr, curStr) {
				out = append(out, clusterBreak...)
			}
		}

		if c.style != penID {
			if c.style == 0 {
				if !penZero {
					out = append(out, ansi.ResetStyle...)
					pen = uv.Style{}
					penPacked = packedStyle{}
					penZero = true
					penExtra = false
				}
				if link.URL != "" {
					out = append(out, ansi.ResetHyperlink()...)
					link = uv.Link{}
				}
				penID = 0
				penValid = true
			} else {
				cs := styles[c.style]
				if cs.extra == 0 && cs.link == 0 && !penExtra && link.URL == "" {
					if next, ok := appendPackedFastDiff(out, penPacked, cs.packed, penZero, fgTab, bgTab, rgbTab); ok {
						out = next
						penPacked = cs.packed
						penZero = cs.packed == (packedStyle{})
						penID = c.style
						penValid = false
						goto writeCell
					}
				}
				if !penValid {
					pen, link = g.tab.decodeStyle(penID)
					penValid = true
				}
				st, slink := g.tab.decodeStyle(c.style)
				if st.IsZero() && !penZero {
					out = append(out, ansi.ResetStyle...)
					pen = uv.Style{}
					penZero = true
				}
				if !penStyleEqual(&st, &pen) {
					out = appendPenDiff(out, &pen, &st)
					pen = st
					penZero = pen.IsZero()
				}
				if slink != link && link.URL != "" {
					out = append(out, ansi.ResetHyperlink()...)
					link = uv.Link{}
				}
				if slink != link {
					out = append(out, ansi.SetHyperlink(slink.URL, slink.Params)...)
					link = slink
				}
				penID = c.style
				penPacked = cs.packed
				penExtra = cs.extra != 0
			}
		}
	writeCell:

		switch {
		case c.flags&cellNoText != 0:
			prevSafe = true
			prevStr = ""
			prevRune = 0
		case isSingleByte:
			out = append(out, singleByte)
			prevSafe = true
			prevStr = asciiStr[singleByte]
			prevRune = 0
		case curStr != "":
			out = append(out, curStr...)
			prevSafe = curSafe
			prevStr = curStr
			prevRune = 0
		default:
			out = utf8.AppendRune(out, curRune)
			prevSafe = curSafe
			prevStr = ""
			prevRune = curRune
		}
	}

	if ext < len(cells) {
		if !penZero {
			out = append(out, ansi.ResetStyle...)
			penZero = true
		}
		if link.URL != "" {
			out = append(out, ansi.ResetHyperlink()...)
			link = uv.Link{}
		}
		blanks += len(cells) - ext
	}
	if blanks > 0 {
		out = appendSpaces(out, blanks)
	}
	if link.URL != "" {
		out = append(out, ansi.ResetHyperlink()...)
	}
	if !penZero {
		out = append(out, ansi.ResetStyle...)
	}
	return out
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
	if b.w != 0 {
		r.noteWide(x, right-x)
	} else if r.wideLo < r.wideHi {
		r.noteWide(x, right-x)
	}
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
	if b.w != 0 {
		r.noteWide(x, right-x)
	} else if r.wideLo < r.wideHi {
		r.noteWide(x, right-x)
	}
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
	if r.overlapsWide(x, x+n) {
		text := min(max(g.ext[y]-x, 0), n)
		for _, c := range row[x : x+text] {
			if c.w != 0 {
				return false
			}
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

func (g *grid) setPlainASCIIRow(y int, src []byte, flag rowFlag) {
	r := &g.rows[y]
	n := len(src)
	if n > 0 {
		if !r.live {
			g.makeLive(y)
		}
		dst := r.cells[:n]
		k := 0
		for ; k+4 <= n; k += 4 {
			dst[k] = cell{r: uint32(src[k]) ^ runeBias}
			dst[k+1] = cell{r: uint32(src[k+1]) ^ runeBias}
			dst[k+2] = cell{r: uint32(src[k+2]) ^ runeBias}
			dst[k+3] = cell{r: uint32(src[k+3]) ^ runeBias}
		}
		for ; k < n; k++ {
			dst[k] = cell{r: uint32(src[k]) ^ runeBias}
		}
		r.touch(0, n)
		r.plain = true
		r.wideLo, r.wideHi = 0, 0
		g.ext[y] = n
	}
	g.wrap[y] = flag
}

//go:noinline
func (g *grid) pushPlainRowsBatch(sb *Scrollback, y, n int) int {
	wByte := byte(g.width)
	i := y
	end := y + n
	for i < end {
		if !g.rows[i].live || !g.rows[i].plain {
			break
		}
		c := sb.tailChunk()
		take := min(end-i, sbChunkLines-int(c.lines))
		run := 0
		for run < take && g.rows[i+run].live && g.rows[i+run].plain {
			run++
		}
		cd := slices.Grow(c.data, run*(g.width+1))
		ce := slices.Grow(c.ends, run)
		lines := int(c.lines)
		var wraps []rowFlag
		for k := range run {
			rowIdx := i + k
			cells := g.rows[rowIdx].cells[:g.textExtent(rowIdx)]
			pos := len(cd)
			cd = cd[:pos+1+len(cells)]
			cd[pos] = wByte
			dst := cd[pos+1:]
			j := 0
			for ; j+4 <= len(cells); j += 4 {
				dst[j] = byte(cells[j].r ^ runeBias)
				dst[j+1] = byte(cells[j+1].r ^ runeBias)
				dst[j+2] = byte(cells[j+2].r ^ runeBias)
				dst[j+3] = byte(cells[j+3].r ^ runeBias)
			}
			for ; j < len(cells); j++ {
				dst[j] = byte(cells[j].r ^ runeBias)
			}
			ce = append(ce, uint32(len(cd)))
			if f := g.wrap[rowIdx]; f != 0 {
				if wraps == nil {
					c.ensureWraps(lines+run, &sb.spareWraps)
					wraps = c.wraps[lines : lines+run]
				}
				wraps[k] = f
			}
		}
		c.data = cd
		c.ends = ce
		c.lines = uint16(lines + run)
		sb.length += run
		sb.stored += int64(run)
		sb.gen += uint64(run)
		if excess := sb.length - sb.maxLines; excess > 0 {
			sb.dropOldest(excess)
		}
		if sb.rowLinks > 0 || len(sb.linkRows) > 0 {
			sb.boundLinks()
		}
		i += run
	}
	return i - y
}

func (g *grid) pushRows(sb *Scrollback, y, n int) {
	if g.width == 0 {
		return
	}
	if n > 1 && !sb.customTrim && !sb.discard && g.width < 0x80 && g.tail == nil && g.rows[y].live && g.rows[y].plain {
		done := g.pushPlainRowsBatch(sb, y, n)
		y += done
		n -= done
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
		rows = append(rows, reflowRow{cells: cells, flags: g.wrap[y], plain: g.rows[y].plain && len(t) == 0})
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
	reused := cap(slab) >= width*height
	if !reused {
		slab = make([]cell, width*height)
	} else {
		slab = slab[:width*height]
	}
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
			if reused {
				clear(slab[y*width:])
			}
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
			if reused {
				clear(r.cells[ext:])
			}
			plain := true
			for x, c := range src[:ext] {
				if c.w != 0 {
					r.noteWide(x, c.width())
					plain = false
				} else if plain && !c.plainASCII() {
					plain = false
				}
			}
			r.live, r.plain = true, plain
		} else if reused {
			clear(r.cells)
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
