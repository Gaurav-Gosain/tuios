package vt

import (
	"slices"
	"sync"

	uv "github.com/charmbracelet/ultraviolet"
)

var reflowScratchPool = sync.Pool{
	New: func() any { return &reflowScratch{} },
}

func clearReflowScratch(sc *reflowScratch) {
	if sc == nil {
		return
	}
	clear(sc.rows[:cap(sc.rows)])
	clear(sc.lines[:cap(sc.lines)])
	clear(sc.segs[:cap(sc.segs)])
	clear(sc.histRows[:cap(sc.histRows)])
	clear(sc.tails[:cap(sc.tails)])
	if cap(sc.decBuf) > 1<<20 {
		sc.decBuf = nil
	}
	if cap(sc.block) > 1<<20 {
		sc.block = nil
	}
	if cap(sc.hist) > 1<<20 {
		sc.hist = nil
	}
	clearReflowScratch(sc.cnt)
}

func putReflowScratch(sc *reflowScratch) {
	clearReflowScratch(sc)
	reflowScratchPool.Put(sc)
}

type reflowScratch struct {
	rows      []reflowRow
	ints      []int
	lines     []logicalLine
	segs      [][]cell
	flags     []rowFlag
	hist      []cell
	histRows  [][]cell
	histPlain []bool
	block     []cell
	blank     []cell
	grid      []cell
	rowOff    []int
	tails     []uv.Line
	decBuf    []byte
	cnt       *reflowScratch
}

// ReleaseReflowScratch releases idle scratch, mirror, and decode cache buffers.
// Reflow returns its own buffers to the pool as soon as it loads the grid.
func (e *Emulator) ReleaseReflowScratch() {
	e.parser.releaseData()
	e.stream = nil
	if e.scrs[0].buf != nil {
		e.scrs[0].buf.releaseMirrors()
	}
	if e.scrs[1].buf != nil {
		e.scrs[1].buf.releaseMirrors()
	}
	if sb := e.scrs[0].Scrollback(); sb != nil {
		sb.releaseCache()
	}
}

type reflowRow struct {
	cells  []cell
	flags  rowFlag
	frozen bool
	plain  bool
}

type logicalLine struct {
	segs    [][]cell
	cols    int
	keep    int
	rowsAt  int
	frozen  bool
	hasWide bool
	carry   rowFlag
}

type reflowSource struct {
	lines    []logicalLine
	rowLine  []int
	rowStart []int
}

func cellCols(c cell) int {
	return max(c.width(), 1)
}

func startsWide(cells []cell) bool {
	return len(cells) > 0 && cells[0].width() > 1
}

func joinRows(rows []reflowRow, sc *reflowScratch) reflowSource {
	var at []int
	var lines []logicalLine
	var all [][]cell
	if sc != nil {
		at = grow(sc.ints[:0], 2*len(rows))
		lines = slices.Grow(sc.lines[:0], len(rows))
		all = slices.Grow(sc.segs[:0], len(rows))
		sc.ints, sc.lines, sc.segs = at, lines, all
	} else {
		at = make([]int, 2*len(rows))
		lines = make([]logicalLine, 0, len(rows))
		all = make([][]cell, 0, len(rows))
	}
	src := reflowSource{
		rowLine:  at[:len(rows):len(rows)],
		rowStart: at[len(rows) : 2*len(rows)],
		lines:    lines,
	}
	var cur logicalLine
	first := 0
	for i, r := range rows {
		src.rowLine[i] = len(src.lines)
		src.rowStart[i] = cur.cols
		cells := r.cells
		cur.frozen = r.frozen
		wrapped := r.flags&rowWrapped != 0 && i+1 < len(rows)
		if wrapped && (r.frozen || rows[i+1].frozen) {
			wrapped, cur.carry = false, r.flags&(rowWrapped|rowPadded)
		}
		if wrapped && r.flags&rowPadded != 0 && len(cells) > 0 &&
			cells[len(cells)-1].blank() && startsWide(rows[i+1].cells) {
			cells = cells[:len(cells)-1]
		}
		cols := len(cells)
		if !r.plain {
			for _, c := range cells {
				if c.w != 0 {
					cur.hasWide = true
					if c.spacer() {
						cols--
					} else if w := c.width(); w > 1 {
						cols += w - 1
					}
				}
			}
		}
		cur.cols += cols
		if len(cells) > 0 {
			all = append(all, cells)
		}
		if wrapped {
			continue
		}
		cur.segs = all[first:len(all):len(all)]
		for cur.carry == 0 && len(cur.segs) > 0 {
			seg := cur.segs[len(cur.segs)-1]
			for len(seg) > 0 && seg[len(seg)-1].blank() {
				seg = seg[:len(seg)-1]
				cur.cols--
			}
			if len(seg) > 0 {
				cur.segs[len(cur.segs)-1] = seg
				break
			}
			cur.segs = cur.segs[:len(cur.segs)-1]
		}
		src.lines = append(src.lines, cur)
		cur = logicalLine{}
		first = len(all)
	}
	return src
}

func grow[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	s = s[:n]
	clear(s)
	return s
}

func (src *reflowSource) offset(row, col int) (line, at int) {
	return src.rowLine[row], src.rowStart[row] + col
}

func (l *logicalLine) countEnd(width int) (endRow, endCol int) {
	if !l.hasWide {
		if l.frozen {
			return 0, min(l.cols, width)
		}
		if l.cols == 0 {
			return 0, 0
		}
		return (l.cols - 1) / width, (l.cols-1)%width + 1
	}
	row, col := 0, 0
	for _, seg := range l.segs {
		for _, c := range seg {
			if c.w == 0 {
				if col+1 > width {
					if l.frozen {
						return row, col
					}
					row++
					col = 0
				}
				col++
				continue
			}
			if c.spacer() {
				continue
			}
			w := min(cellCols(c), width)
			if l.frozen && col+w > width {
				return row, col
			}
			if col+w > width {
				row++
				col = 0
			}
			col += w
		}
	}
	return row, col
}

func (l *logicalLine) rows(width int) int {
	if l.frozen {
		return 1
	}
	endRow, endCol := l.countEnd(width)
	n := endRow + 1
	if l.keep > l.cols {
		n += (endCol + l.keep - l.cols - 1) / width
	}
	return n
}

type reflowPlan struct {
	src     reflowSource
	width   int
	lineRow []int
	cells   []cell
	flags   []rowFlag
	rowOff  []int
	tails   []uv.Line
}

func newPlan(src reflowSource, width int, tab *cellTables, sc *reflowScratch) reflowPlan {
	p := reflowPlan{src: src, width: width}
	if sc != nil {
		used := 2 * len(src.rowLine)
		ints := sc.ints
		if cap(ints) < used+len(src.lines)+1 {
			ints = append(ints[:used:used], make([]int, len(src.lines)+1)...)
			sc.ints = ints
		}
		p.lineRow = ints[used : used+len(src.lines)+1]
		p.lineRow[0] = 0
	} else {
		p.lineRow = make([]int, len(src.lines)+1)
	}
	for i := range src.lines {
		n := src.lines[i].rowsAt
		if n == 0 {
			n = src.lines[i].rows(width)
		}
		p.lineRow[i+1] = p.lineRow[i] + n
	}
	total := p.lineRow[len(src.lines)]
	if sc != nil && cap(sc.block) >= total*width {
		p.cells = sc.block[:total*width]
	} else {
		p.cells = make([]cell, total*width)
	}
	if sc != nil {
		sc.flags = grow(sc.flags, total)
		sc.rowOff = grow(sc.rowOff, total)
		sc.tails = grow(sc.tails, total)
		p.flags, p.rowOff, p.tails = sc.flags, sc.rowOff, sc.tails
	} else {
		p.flags = make([]rowFlag, total)
		p.rowOff = make([]int, total)
		p.tails = make([]uv.Line, total)
	}
	for i := range src.lines {
		line := &src.lines[i]
		base := p.lineRow[i]
		nextBase := p.lineRow[i+1]
		for r := base; r < nextBase-1; r++ {
			p.flags[r] = rowWrapped
		}
		placed := 0
		row, col, off := 0, 0, 0
		rowCells := p.cells[base*width : (base+1)*width]
		if !line.hasWide {
			for _, seg := range line.segs {
				k := 0
				for k < len(seg) {
					if col >= width {
						if line.frozen {
							break
						}
						row++
						col = 0
						rowCells = p.cells[(base+row)*width : (base+row+1)*width]
					}
					if col == 0 {
						p.rowOff[base+row] = off
					}
					take := min(len(seg)-k, width-col)
					copy(rowCells[col:col+take], seg[k:k+take])
					placed += take
					off += take
					col += take
					k += take
				}
				if line.frozen && col >= width {
					break
				}
			}
		} else {
			frozenStop := false
			for _, seg := range line.segs {
				for _, c := range seg {
					if c.w == 0 {
						if col >= width {
							if line.frozen {
								frozenStop = true
								break
							}
							row++
							col = 0
							rowCells = p.cells[(base+row)*width : (base+row+1)*width]
						}
						if col == 0 {
							p.rowOff[base+row] = off
						}
						rowCells[col] = c
						placed++
						off++
						col++
						continue
					}
					if c.spacer() {
						continue
					}
					cw := cellCols(c)
					w := min(cw, width)
					if line.frozen && col+w > width {
						frozenStop = true
						break
					}
					if col+w > width {
						if col < width {
							clear(rowCells[col:])
							p.flags[base+row] |= rowPadded
						}
						row++
						col = 0
						rowCells = p.cells[(base+row)*width : (base+row+1)*width]
					}
					if col == 0 {
						p.rowOff[base+row] = off
					}
					placed++
					if cw > width {
						rowCells[col] = cell{style: c.style}
						if w > 1 {
							clear(rowCells[col+1 : col+w])
						}
					} else {
						rowCells[col] = c
						for j := 1; j < w; j++ {
							rowCells[col+j] = zeroWidthCell
						}
					}
					off += cw
					col += w
				}
				if frozenStop {
					break
				}
			}
		}
		clear(rowCells[col:])
		if base+row+1 < nextBase {
			clear(p.cells[(base+row+1)*width : nextBase*width])
			for r := base + row + 1; r < nextBase; r++ {
				p.rowOff[r] = line.cols + (width - col) + (r-base-row-1)*width
			}
		}
		if line.frozen {
			p.tails[base] = frozenTail(line, placed, tab)
		}
		if line.carry != 0 {
			p.flags[nextBase-1] |= line.carry
		}
	}
	return p
}

func frozenTail(line *logicalLine, placed int, tab *cellTables) uv.Line {
	var tail uv.Line
	n := 0
	for _, seg := range line.segs {
		for _, c := range seg {
			if !c.spacer() {
				n++
			}
			if n > placed {
				tail = append(tail, tab.decode(c))
			}
		}
	}
	return tail
}

func (p *reflowPlan) row(r int) []cell { return p.cells[r*p.width : (r+1)*p.width] }

func (p *reflowPlan) locate(row, col int) (int, int) {
	l, at := p.src.offset(row, col)
	if last := len(p.src.lines) - 1; l > last {
		l, at = last, p.src.lines[last].cols
	}
	r := reflowRowAt(p.lineRow, p.rowOff, l, at)
	return r, max(at-p.rowOff[r], 0)
}

func remapPositions(positions []uv.Position, from, taken, width int, locate func(int, int) (int, int)) {
	for i, p := range positions {
		if p.Y >= from && p.Y < from+taken {
			row, col := locate(p.Y-from, p.X)
			positions[i] = uv.Position{X: min(col, width-1), Y: from + row}
		}
	}
}

func reflowRowAt(lineRow, rowOff []int, line, at int) int {
	a, b := lineRow[line], lineRow[line+1]
	i, found := slices.BinarySearch(rowOff[a:b], at)
	if !found {
		i--
	}
	return max(a+i, a)
}

func freezePrompt(rows []reflowRow, start, end int) {
	start, end = max(start, 0), min(end, len(rows)-1)
	for i := start; i <= end; i++ {
		rows[i].frozen = true
	}
}

func (s *screen) fitsWithoutReflow(width, height int) bool {
	h0 := s.buf.Height()
	if s.cur.X >= width || s.saved.X >= width || s.buf.hasTail() || s.cursorCol() != s.cur.X {
		return false
	}
	if n := s.scrollback.Len(); n > 0 {
		if s.scrollback.lineFlags(n-1)&rowWrapped != 0 {
			return false
		}
		if height > h0 && s.cur.Y == h0-1 {
			return false
		}
	}
	for y := range h0 {
		if s.buf.SoftWrapped(y) {
			return false
		}
		if width < s.buf.Width() && s.buf.textExtent(y) > width {
			return false
		}
	}
	return true
}

func historyRows(sb *Scrollback, from, end, extra int, tab *cellTables, sc *reflowScratch, decChunk *int) ([]reflowRow, bool) {
	var rows []reflowRow
	var lines [][]cell
	var plain []bool
	var ok bool
	if sc != nil {
		rows = slices.Grow(sc.rows[:0], end-from+extra)
		lines, plain, sc.hist, sc.decBuf, ok = sb.decodeCellRows(from, end, tab, sc.hist, sc.histRows, sc.histPlain, sc.decBuf, decChunk)
		sc.histRows = lines
		sc.histPlain = plain
	} else {
		rows = make([]reflowRow, 0, end-from+extra)
		lines, plain, _, _, ok = sb.decodeCellRows(from, end, tab, nil, nil, nil, nil, decChunk)
	}
	if !ok {
		return nil, false
	}
	for i, cells := range lines {
		rows = append(rows, reflowRow{cells: cells, flags: sb.lineFlags(from + i), plain: plain[i]})
	}
	return rows, true
}

const reflowHistoryCap = 4

func (s *screen) reflow(width, height int, bottom bool, phantom *bool, prompt int, marks *SemanticMarkerList, wantRemap bool, positions []uv.Position) (remap func(abs int) int) {
	sb := s.scrollback
	n0 := sb.Len()
	h0 := s.buf.Height()
	limit := reflowHistoryCap * max(height, h0)
	if len(s.buf.tab.styles) > maxCellStyles-4096 || len(s.buf.tab.clusters) > maxCellClusters-4096 {
		s.buf.compactTables()
	}
	tab := &s.buf.tab
	sc := reflowScratchPool.Get().(*reflowScratch)
	defer putReflowScratch(sc)
	decChunk := -1

	take := func(from int) ([]reflowRow, reflowSource, bool) {
		hr, ok := historyRows(sb, from, n0, h0, tab, sc, &decChunk)
		if !ok {
			return nil, reflowSource{}, false
		}
		rows, ok := s.buf.appendReflowRows(hr, sc)
		if !ok {
			return nil, reflowSource{}, false
		}
		sc.rows = rows
		curRow := n0 - from + s.cur.Y
		if prompt >= 0 {
			end := curRow
			for end+1 < len(rows) && rows[end].flags&rowWrapped != 0 {
				end++
			}
			freezePrompt(rows, prompt-from, end)
		}
		src := joinRows(rows, sc)
		cl, cat := src.offset(curRow, s.cursorCol())
		src.lines[cl].keep = max(src.lines[cl].keep, cat+1)

		last := len(src.lines) - 1
		for last > cl && len(src.lines[last].segs) == 0 {
			last--
		}
		src.lines = src.lines[:last+1]
		return rows, src, true
	}
	countRows := func(src *reflowSource) int {
		n := 0
		for i := range src.lines {
			r := src.lines[i].rows(width)
			src.lines[i].rowsAt = r
			n += r
		}
		return n
	}

	from := n0
	for from > 0 && n0-from < limit && sb.lineFlags(from-1)&rowWrapped != 0 {
		from--
	}
	rows, src, ok := take(from)
	if !ok {
		s.buf.compactTables()
		return s.reflowUV(width, height, bottom, phantom, prompt, marks, wantRemap, positions)
	}
	total := countRows(&src)

	if bottom && total < height {
		if sc.cnt == nil {
			sc.cnt = &reflowScratch{}
		}
		cnt := sc.cnt
		cntChunk := -1
		need := height - total
		back := from
		for need > 0 && back > 0 && n0-back < 2*limit {
			end := back
			lf := end - 1
			for lf > 0 && end-lf < limit && sb.lineFlags(lf-1)&rowWrapped != 0 {
				lf--
			}
			r, ok := historyRows(sb, lf, end, 0, tab, cnt, &cntChunk)
			if !ok {
				s.buf.compactTables()
				return s.reflowUV(width, height, bottom, phantom, prompt, marks, wantRemap, positions)
			}
			cnt.rows = r
			csrc := joinRows(r, cnt)
			need -= countRows(&csrc)
			back = lf
		}
		if back < from {
			from = back
			rows, src, ok = take(from)
			if !ok {
				s.buf.compactTables()
				return s.reflowUV(width, height, bottom, phantom, prompt, marks, wantRemap, positions)
			}
			total = countRows(&src)
		}
	}
	p := newPlan(src, width, tab, sc)
	screenRow := n0 - from

	cr, cc := p.locate(screenRow+s.cur.Y, s.cursorCol())
	wideX := cc
	cc = min(cc, width-1)
	newPhantom := false
	if phantom != nil && *phantom {
		c := p.row(cr)[cc]
		if next := cc + cellCols(c); next < width {
			cc = next
		} else {
			cc = width - 1
			newPhantom = true
		}
	}

	var top int
	if bottom {
		top = max(total-height, 0)
	} else {
		r0, _ := p.locate(screenRow, 0)
		top = max(r0, cr-height+1, total-height)
	}

	taken := len(rows)
	savR, savC := p.locate(screenRow+s.saved.Y, s.saved.X)
	marks.remapFrom(from, taken, width, p.locate)
	remapPositions(positions, from, taken, width, p.locate)
	if wantRemap {
		n1, n2, n3, n4 := len(p.src.rowLine), len(p.src.rowStart), len(p.lineRow), len(p.rowOff)
		flat := make([]int, n1+n2+n3+n4)
		rowLine := flat[:n1]
		rowStart := flat[n1 : n1+n2]
		lineRow := flat[n1+n2 : n1+n2+n3]
		rowOff := flat[n1+n2+n3:]
		copy(rowLine, p.src.rowLine)
		copy(rowStart, p.src.rowStart)
		copy(lineRow, p.lineRow)
		copy(rowOff, p.rowOff)
		lastLine := len(p.src.lines) - 1
		lastCols := 0
		if lastLine >= 0 {
			lastCols = p.src.lines[lastLine].cols
		}
		remap = func(abs int) int {
			if r := abs - from; abs >= from && r < taken {
				l, at := rowLine[r], rowStart[r]
				if l > lastLine {
					l, at = lastLine, lastCols
				}
				return from + reflowRowAt(lineRow, rowOff, l, at)
			}
			if abs >= from+taken {
				return abs - taken + total
			}
			return abs
		}
	}

	sb.truncate(from)
	for r := range top {
		row := p.row(r)
		if t := p.tails[r]; len(t) > 0 {
			line := make(uv.Line, len(row)+len(t))
			s.buf.decodeInto(line[:len(row)], row)
			copy(line[len(row):], t)
			sb.PushLine(line)
			sb.markNewest(p.flags[r])
			continue
		}
		ext := len(row)
		for ext > 0 && row[ext-1].blank() {
			ext--
		}
		plain := true
		for _, c := range row[:ext] {
			if !c.plainASCII() {
				plain = false
				break
			}
		}
		sb.pushCells(row[:ext], plain, tab, width, p.flags[r])
	}

	s.buf.loadPlan(&p, top, total, width, height)
	sc.block = p.cells

	s.cur.X, s.cur.Y = cc, clamp(cr-top, 0, height-1)
	s.wideCol = wideX > cc && !newPhantom
	s.wideColX, s.wideColAt = wideX, s.cur.Position
	if savR < top {
		savR, savC = top, 0
	}
	s.saved.X, s.saved.Y = savC, clamp(savR-top, 0, height-1)
	if phantom != nil {
		*phantom = newPhantom
	}
	s.scroll = s.buf.Bounds()
	return remap
}
