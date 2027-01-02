package vt

import (
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func (e *Emulator) reportedCursorPosition() (line, col int) {
	x, y := e.scr.CursorPosition()
	if e.originMode() {
		r := e.scr.ScrollRegion()
		x, y = x-r.Min.X, y-r.Min.Y
	}
	return y + 1, x + 1
}

func (e *Emulator) nextTab(n int) {
	x, y := e.scr.CursorPosition()
	scroll := e.scr.ScrollRegion()
	w := e.Width()
	if e.defaultTabs && !e.refMode && x >= 0 && n > 0 && w > 0 {
		limit := min(scroll.Max.X-1, w-1)
		nx := min(((x>>3)+min(n, w))<<3, limit)
		if nx < x {
			nx = limit
		}
		e.scr.setCursor(nx, y, false)
		return
	}
	n = min(n, w)
	for range n {
		ts := e.tabstops.Next(x)
		if ts < x {
			break
		}
		x = ts
	}

	if x >= scroll.Max.X {
		x = min(scroll.Max.X-1, w-1)
	}

	e.scr.setCursor(x, y, false)
}

func (e *Emulator) prevTab(n int) {
	x, _ := e.scr.CursorPosition()
	leftmargin := 0
	scroll := e.scr.ScrollRegion()
	if e.originMode() {
		leftmargin = scroll.Min.X
	}

	n = min(n, e.Width())
	for range n {
		ts := e.tabstops.Prev(x)
		if ts > x {
			break
		}
		x = ts
	}

	if x < leftmargin {
		x = leftmargin
	}

	e.scr.setCursorX(x, false)
}

func (e *Emulator) moveCursor(dx, dy int) {
	e.scr.moveCursor(dx, dy)
	e.atPhantom = false
}

func (e *Emulator) setCursor(x, y int) {
	e.scr.setCursor(x, y, false)
	e.atPhantom = false
}

func (e *Emulator) setCursorPosition(x, y int) {
	margins := e.originMode()
	e.scr.setCursor(x, y, margins)
	e.atPhantom = false
}

func (e *Emulator) cursorAddress(params ansi.Params) bool {
	row, _, _ := params.Param(0, 1)
	col, _, _ := params.Param(1, 1)
	y := min(e.Height()-1, max(row, 1)-1)
	x := min(e.Width()-1, max(col, 1)-1)
	e.setCursorPosition(x, y)
	return true
}

func (e *Emulator) setCursorColumn(col int) {
	_, y := e.scr.CursorPosition()
	if e.originMode() {
		r := e.scr.ScrollRegion()
		col = r.Min.X + clamp(col, 0, r.Dx()-1)
	}
	e.setCursor(col, y)
}

func (e *Emulator) setCursorRow(row int) {
	x, _ := e.scr.CursorPosition()
	if e.originMode() {
		r := e.scr.ScrollRegion()
		row = r.Min.Y + clamp(row, 0, r.Dy()-1)
	}
	e.setCursor(x, row)
}

func (e *Emulator) carriageReturn() {
	x, y := e.scr.CursorPosition()
	if left := e.scr.ScrollRegion().Min.X; e.originMode() || x >= left {
		e.scr.setCursor(left, y, false)
	} else {
		e.scr.setCursor(0, y, false)
	}
	e.atPhantom = false
}

func (e *Emulator) repeatPreviousCharacter(n int) {
	cluster := e.lastPrintedCluster()
	if cluster == "" {
		return
	}
	if maxN := e.Width() * e.Height(); maxN > 0 && n > maxN {
		n = maxN
	}
	if !e.refMode {
		n -= e.repeatRun(cluster, n)
	}
	for range n {
		for _, r := range cluster {
			e.handlePrint(r)
		}
	}
}

func (e *Emulator) repeatRun(cluster string, n int) int {
	_, size := utf8.DecodeRuneInString(cluster)
	if size != len(cluster) {
		return 0
	}
	if len(e.grapheme) > 0 {
		e.flushGrapheme()
	}
	var chunk [240]byte
	fill := min(n*size, len(chunk)/size*size)
	for i := 0; i < fill; i += size {
		copy(chunk[i:], cluster)
	}
	done := 0
	for done < n {
		p := chunk[:min((n-done)*size, fill)]
		if size == 1 {
			e.printASCIIRun(p)
			done += len(p)
			continue
		}
		k := e.printUTF8Run(p)
		if k == 0 {
			break
		}
		done += k / size
	}
	return done
}
