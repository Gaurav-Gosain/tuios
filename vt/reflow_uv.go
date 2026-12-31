package vt

import (
	"slices"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
)

type uvReflowRow struct {
	cells  uv.Line
	flags  rowFlag
	frozen bool
}

type uvLogicalLine struct {
	segs   []uv.Line
	cols   int
	keep   int
	frozen bool
	carry  rowFlag
}

type uvReflowSource struct {
	lines    []uvLogicalLine
	rowLine  []int
	rowStart []int
}

type uvReflowPlan struct {
	src     uvReflowSource
	width   int
	lineRow []int
	cells   []uv.Cell
	flags   []rowFlag
	rowOff  []int
	tails   []uv.Line
}

func uvCellCols(c *uv.Cell) int { return max(c.Width, 1) }

func uvWideSpacer(c *uv.Cell) bool { return c.Width == 0 && c.Content == "" }

func uvStartsWide(cells uv.Line) bool { return len(cells) > 0 && cells[0].Width > 1 }

func joinUVRows(rows []uvReflowRow) uvReflowSource {
	at := make([]int, 2*len(rows))
	src := uvReflowSource{
		rowLine:  at[:len(rows):len(rows)],
		rowStart: at[len(rows) : 2*len(rows)],
		lines:    make([]uvLogicalLine, 0, len(rows)),
	}
	all := make([]uv.Line, 0, len(rows))
	var cur uvLogicalLine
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
			isBlankCell(&cells[len(cells)-1]) && uvStartsWide(rows[i+1].cells) {
			cells = cells[:len(cells)-1]
		}
		for x := range cells {
			if c := &cells[x]; !uvWideSpacer(c) {
				cur.cols += uvCellCols(c)
			}
		}
		if len(cells) > 0 {
			all = append(all, cells)
		}
		if wrapped {
			continue
		}
		cur.segs = all[first:len(all):len(all)]
		for cur.carry == 0 && len(cur.segs) > 0 {
			seg := cur.segs[len(cur.segs)-1]
			for len(seg) > 0 && isBlankCell(&seg[len(seg)-1]) {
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
		cur = uvLogicalLine{}
		first = len(all)
	}
	return src
}

func (l *uvLogicalLine) walk(width int, fn func(c *uv.Cell, off, row, col int, early bool) bool) (endRow, endCol int) {
	row, col, off := 0, 0, 0
	for _, seg := range l.segs {
		for x := range seg {
			c := &seg[x]
			if uvWideSpacer(c) {
				continue
			}
			w := min(uvCellCols(c), width)
			early := false
			if l.frozen && col+w > width {
				return row, col
			}
			if col+w > width {
				early = col < width
				row++
				col = 0
			}
			if fn != nil && !fn(c, off, row, col, early) {
				return row, col
			}
			off += uvCellCols(c)
			col += w
		}
	}
	return row, col
}

func (l *uvLogicalLine) rows(width int) int {
	if l.frozen {
		return 1
	}
	endRow, endCol := l.walk(width, nil)
	n := endRow + 1
	if l.keep > l.cols {
		n += (endCol + l.keep - l.cols - 1) / width
	}
	return n
}

func newUVPlan(src uvReflowSource, width int) uvReflowPlan {
	p := uvReflowPlan{
		src:     src,
		width:   width,
		lineRow: make([]int, len(src.lines)+1),
	}
	for i := range src.lines {
		p.lineRow[i+1] = p.lineRow[i] + src.lines[i].rows(width)
	}
	total := p.lineRow[len(src.lines)]
	p.cells = make([]uv.Cell, total*width)
	for i := range p.cells {
		p.cells[i] = uv.EmptyCell
	}
	p.flags = make([]rowFlag, total)
	p.rowOff = make([]int, total)
	p.tails = make([]uv.Line, total)
	for i := range src.lines {
		line := &src.lines[i]
		base := p.lineRow[i]
		for r := base; r < p.lineRow[i+1]-1; r++ {
			p.flags[r] = rowWrapped
		}
		placed := 0
		endRow, endCol := line.walk(width, func(c *uv.Cell, off, row, col int, early bool) bool {
			r := base + row
			placed++
			if col == 0 {
				p.rowOff[r] = off
			}
			if early {
				p.flags[r-1] |= rowPadded
			}
			cell := *c
			if uvCellCols(c) > width {
				cell = uv.Cell{Content: " ", Width: 1, Style: c.Style, Link: c.Link}
			}
			p.row(r).Set(col, &cell)
			return true
		})
		for r := base + endRow + 1; r < p.lineRow[i+1]; r++ {
			p.rowOff[r] = line.cols + (width - endCol) + (r-base-endRow-1)*width
		}
		if line.frozen {
			var tail uv.Line
			n := 0
			for _, seg := range line.segs {
				for x := range seg {
					if !uvWideSpacer(&seg[x]) {
						n++
					}
					if n > placed {
						tail = append(tail, seg[x])
					}
				}
			}
			p.tails[base] = tail
		}
		if line.carry != 0 {
			p.flags[p.lineRow[i+1]-1] |= line.carry
		}
	}
	return p
}

func (p *uvReflowPlan) row(r int) uv.Line { return p.cells[r*p.width : (r+1)*p.width] }

func (p *uvReflowPlan) locate(row, col int) (int, int) {
	l, at := p.src.rowLine[row], p.src.rowStart[row]+col
	if last := len(p.src.lines) - 1; l > last {
		l, at = last, p.src.lines[last].cols
	}
	r := reflowRowAt(p.lineRow, p.rowOff, l, at)
	return r, max(at-p.rowOff[r], 0)
}

func (sb *Scrollback) decodeUVRows(from, end int) []uvReflowRow {
	from, end = max(from, 0), min(end, sb.length)
	if from >= end {
		return nil
	}
	rows := make([]uvReflowRow, 0, end-from)
	var decBuf []byte
	var endsBuf [sbChunkLines]uint32
	decChunk := -1
	for i := from; i < end; i++ {
		ci, li := sb.locate(i)
		var raw []byte
		var ends []uint32
		raw, ends, decBuf = sb.chunkRaw(ci, decBuf, endsBuf[:], &decChunk)
		var start uint32
		if li > 0 {
			start = ends[li-1]
		}
		data := raw[start:ends[li]]
		w, n := lineWidth(data)
		line := make(uv.Line, w)
		if n > 0 {
			sb.decodeInto(line, data[n:])
		} else {
			for x := range line {
				line[x] = uv.EmptyCell
			}
		}
		rows = append(rows, uvReflowRow{cells: line, flags: sb.lineFlags(i)})
	}
	return rows
}

func (g *grid) appendUVReflowRows(rows []uvReflowRow) []uvReflowRow {
	w := g.width
	var blank uv.Line
	for y := range g.rows {
		var cells uv.Line
		switch {
		case g.rows[y].live && g.rows[y].mirror != nil:
			cells = slices.Clone(g.line(y))
		case g.rows[y].live:
			cells = make(uv.Line, w)
			g.decodeInto(cells, g.rows[y].cells)
		default:
			if len(blank) != w {
				blank = make(uv.Line, w)
				for x := range blank {
					blank[x] = uv.EmptyCell
				}
			}
			cells = blank
		}
		if t := g.rowTail(y); len(t) > 0 {
			cells = append(cells[:len(cells):len(cells)], t...)
		}
		rows = append(rows, uvReflowRow{cells: cells, flags: g.wrap[y]})
	}
	return rows
}

func (g *grid) loadUVPlan(p *uvReflowPlan, top, total, width, height int) {
	rows := make([]gridRow, height)
	slab := make([]cell, width*height)
	for y := range rows {
		rows[y].cells = slab[y*width : (y+1)*width : (y+1)*width]
	}
	tab := g.tab
	tab.reset()
	next := grid{
		epoch:   gridEpochs.Add(1),
		rows:    rows,
		ext:     make([]int, height),
		wrap:    make([]rowFlag, height),
		width:   width,
		slab:    slab,
		tab:     tab,
		tabGen:  g.tabGen + 1,
		pens:    g.pens,
		scratch: g.scratch,
		readMu:  g.readMu,
	}
	if g.tail != nil {
		next.tail = make([]uv.Line, height)
	}
	next.setCaps()
	for y := range height {
		if top+y >= total {
			break
		}
		cells := p.row(top + y)
		r := &next.rows[y]
		r.live = true
		next.ext[y] = width
		ext, plain := 0, true
		for x := range cells {
			c := &cells[x]
			if len(c.Content) == 1 && c.Content[0] < utf8.RuneSelf && c.Width == 1 && plainStyle(&c.Style, &c.Link) {
				r.cells[x] = cell{r: uint32(c.Content[0]) ^ runeBias}
				if c.Content[0] != ' ' {
					ext = x + 1
				}
				continue
			}
			r.cells[x] = next.enc(c)
			if r.cells[x].w != 0 {
				r.noteWide(x, r.cells[x].width())
			}
			plain = plain && r.cells[x].plainASCII()
			if !isBlankCell(c) {
				ext = x + 1
			}
		}
		next.ext[y] = ext
		if ext > 0 || len(p.tails[top+y]) > 0 {
			r.live, r.plain = true, plain
		} else {
			r.live = false
		}
		next.wrap[y] = p.flags[top+y]
		if t := p.tails[top+y]; len(t) > 0 {
			next.setTail(y, t)
		}
	}
	next.wrap[height-1] = 0
	*g = next
}

func (s *screen) reflowUV(width, height int, bottom bool, phantom *bool, prompt int, marks *SemanticMarkerList, wantRemap bool, positions []uv.Position) (remap func(abs int) int) {
	sb := s.scrollback
	n0 := sb.Len()
	h0 := s.buf.Height()
	limit := reflowHistoryCap * max(height, h0)

	take := func(from int) ([]uvReflowRow, uvReflowSource) {
		rows := s.buf.appendUVReflowRows(sb.decodeUVRows(from, n0))
		curRow := n0 - from + s.cur.Y
		if prompt >= 0 {
			end := curRow
			for end+1 < len(rows) && rows[end].flags&rowWrapped != 0 {
				end++
			}
			start := max(prompt-from, 0)
			stop := min(end, len(rows)-1)
			for i := start; i <= stop; i++ {
				rows[i].frozen = true
			}
		}
		src := joinUVRows(rows)
		cl, cat := src.rowLine[curRow], src.rowStart[curRow]+s.cursorCol()
		src.lines[cl].keep = max(src.lines[cl].keep, cat+1)
		last := len(src.lines) - 1
		for last > cl && len(src.lines[last].segs) == 0 {
			last--
		}
		src.lines = src.lines[:last+1]
		return rows, src
	}
	countRows := func(src *uvReflowSource) int {
		n := 0
		for i := range src.lines {
			n += src.lines[i].rows(width)
		}
		return n
	}

	from := n0
	for from > 0 && n0-from < limit && sb.lineFlags(from-1)&rowWrapped != 0 {
		from--
	}
	rows, src := take(from)
	total := countRows(&src)

	if bottom && total < height {
		need := height - total
		back := from
		for need > 0 && back > 0 && n0-back < 2*limit {
			end := back
			lf := end - 1
			for lf > 0 && end-lf < limit && sb.lineFlags(lf-1)&rowWrapped != 0 {
				lf--
			}
			csrc := joinUVRows(sb.decodeUVRows(lf, end))
			need -= countRows(&csrc)
			back = lf
		}
		if back < from {
			from = back
			rows, src = take(from)
			total = countRows(&src)
		}
	}
	p := newUVPlan(src, width)
	screenRow := n0 - from

	cr, cc := p.locate(screenRow+s.cur.Y, s.cursorCol())
	wideX := cc
	cc = min(cc, width-1)
	newPhantom := false
	if phantom != nil && *phantom {
		c := p.row(cr)[cc]
		if next := cc + uvCellCols(&c); next < width {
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
		rowLine := slices.Clone(p.src.rowLine)
		rowStart := slices.Clone(p.src.rowStart)
		lineRow := slices.Clone(p.lineRow)
		rowOff := slices.Clone(p.rowOff)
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
		cells := p.row(r)
		if t := p.tails[r]; len(t) > 0 {
			cells = append(cells[:len(cells):len(cells)], t...)
		}
		sb.PushLine(cells)
		sb.markNewest(p.flags[r])
	}

	s.buf.loadUVPlan(&p, top, total, width, height)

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
