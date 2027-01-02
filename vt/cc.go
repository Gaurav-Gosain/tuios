package vt

import (
	uv "github.com/charmbracelet/ultraviolet"
)

func (e *Emulator) handleControl(r byte) {
	e.flushGrapheme()
	if !e.handleCc(r) {
		e.logf("unhandled sequence: ControlCode %q", r)
	}
}

func (e *Emulator) linefeed() {
	e.index()
	if e.cachedLineFeedNewLine.Load() {
		e.carriageReturn()
	}
}

func (e *Emulator) index() {
	x, y := e.scr.CursorPosition()
	scroll := e.scr.ScrollRegion()
	if y == scroll.Max.Y-1 && x >= scroll.Min.X && x < scroll.Max.X {
		e.scr.ScrollUp(1)
	} else if y < scroll.Max.Y-1 || !uv.Pos(x, y).In(scroll) {
		e.scr.moveCursor(0, 1)
	}
	e.atPhantom = false
}

//go:noinline
func (e *Emulator) noteSoftWrap(left, right int) {
	if left != 0 || right != e.scr.Width() {
		return
	}
	_, y := e.scr.CursorPosition()
	e.scr.buf.setSoftWrapped(y, true)
}

// RowSoftWrapped reports whether row y of the active screen carries on to
// row y+1 because autowrap moved the text there, rather than because the
// program wrote a newline. known is always true for this backend.
func (e *Emulator) RowSoftWrapped(y int) (wrapped, known bool) {
	return e.scr.buf.SoftWrapped(y), true
}

// ScrollbackSoftWrapped reports whether scrollback line index (oldest first)
// carries on to the next line by autowrap. The newest line carries on to the
// screen's first row. known is always true for this backend.
func (e *Emulator) ScrollbackSoftWrapped(index int) (wrapped, known bool) {
	sb := e.scrs[0].Scrollback()
	if sb == nil {
		return false, true
	}
	return sb.LineWrapped(index), true
}

// MainRowTail returns the cells of main screen row y past the width that a
// reflow held for an open prompt (see freezePrompt), or nil. A reader that
// keeps a row whole, such as a saved history, appends them.
func (e *Emulator) MainRowTail(y int) uv.Line {
	return e.scrs[0].buf.rowTail(y)
}

// RowPadded reports whether row y of the active screen wrapped a column
// early before a wide character. See Terminal.RowPadded.
func (e *Emulator) RowPadded(y int) bool {
	return e.scr.buf.padded(y)
}

// ScrollbackPadded is RowPadded for a history line, oldest first.
func (e *Emulator) ScrollbackPadded(index int) bool {
	sb := e.scrs[0].Scrollback()
	return sb != nil && sb.lineFlags(index)&rowPadded != 0
}

// RestorePads sets the padding flags a snapshot carries. See
// Terminal.RestorePads.
func (e *Emulator) RestorePads(screen, history []bool) {
	buf := e.scr.buf
	for y := range min(buf.Height(), len(screen)) {
		if screen[y] && buf.SoftWrapped(y) {
			buf.setPadded(y)
		}
	}
	sb := e.scrs[0].Scrollback()
	if sb == nil || len(history) == 0 {
		return
	}
	base := sb.Len() - len(history)
	for i, p := range history {
		if p && base+i >= 0 && sb.lineFlags(base+i)&rowWrapped != 0 {
			sb.setPadded(base + i)
		}
	}
}

// RestoreSoftWraps sets the soft-wrap flags a snapshot carries. See
// Terminal.RestoreSoftWraps.
func (e *Emulator) RestoreSoftWraps(screen, history []bool) {
	buf := e.scr.buf
	for y := range buf.Height() {
		buf.setSoftWrapped(y, y < len(screen) && screen[y])
	}
	if main := &e.scrs[0]; main != e.scr {
		main.buf.clearWrapFlags()
	}
	sb := e.scrs[0].Scrollback()
	if sb == nil || sb.Len() == 0 {
		return
	}
	if len(history) == 0 {
		sb.setWrapped(sb.Len()-1, false)
		return
	}
	base := sb.Len() - len(history)
	for i, w := range history {
		sb.setWrapped(base+i, w)
	}
}

func (e *Emulator) horizontalTabSet() {
	x, _ := e.scr.CursorPosition()
	e.tabstops.Set(x)
	e.defaultTabs = false
}

func (e *Emulator) reverseIndex() {
	x, y := e.scr.CursorPosition()
	scroll := e.scr.ScrollRegion()
	if y == scroll.Min.Y && x >= scroll.Min.X && x < scroll.Max.X {
		e.scr.ScrollDown(1)
	} else {
		e.scr.moveCursor(0, -1)
	}
	e.atPhantom = false
}

func (e *Emulator) backspace() {
	e.moveCursor(-1, 0)
}

// MainWraps returns the main screen's wrap and wide character padding flags
// while an alternate screen covers it.
func (e *Emulator) MainWraps() (wraps, pads []bool) {
	b := e.scrs[0].buf
	wraps, pads = make([]bool, b.Height()), make([]bool, b.Height())
	for y := range wraps {
		wraps[y], pads[y] = b.SoftWrapped(y), b.padded(y)
	}
	return wraps, pads
}

// RestoreMainWraps restores the flags from MainWraps after RestoreSoftWraps.
func (e *Emulator) RestoreMainWraps(wraps, pads []bool) {
	b := e.scrs[0].buf
	for y := range min(b.Height(), len(wraps)) {
		b.setSoftWrapped(y, wraps[y])
		if wraps[y] && y < len(pads) && pads[y] {
			b.setPadded(y)
		}
	}
}
