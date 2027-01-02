package terminal

import (
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

// CopyText is the part of an emulator that copy mode reads: a screen of cells
// below a history of lines, oldest first. vt.Terminal has all of it, so a
// pane's emulator is one. The quick look preview is another, built from the
// rows of a file.
type CopyText interface {
	CellAt(x, y int) *uv.Cell
	Width() int
	Height() int
	ScrollbackLen() int
	ScrollbackLine(index int) uv.Line
	SearchScrollback(from, end int, query string, caseSensitive bool, fn func(line, startCol, endCol int) bool)
	AppendScrollbackSelection(buf *strings.Builder, fromLine, fromCol, endLine, endCol int)
	ScrollbackGeneration() uint64
	RowSoftWrapped(y int) (wrapped, known bool)
	ScrollbackSoftWrapped(index int) (wrapped, known bool)
	RowPadded(y int) bool
	ScrollbackPadded(index int) bool
}

// CopyGrid is what copy mode moves over: the text, and the view on it. The
// scroll offset is how many lines the view is scrolled back from the bottom.
// A pane's Window is one, and so is the quick look preview.
type CopyGrid interface {
	// Text is the emulator, or nil when there is none.
	Text() CopyText
	ScrollbackLen() int
	ScrollbackLine(index int) uv.Line
	ScrollOffset() int
	SetScrollOffset(offset int)
	// ViewHeight is the height half-page moves are measured in.
	ViewHeight() int
	ContentHeight() int
	LastContentRow() int
	LastContentCol() int
}

// Text is the window's emulator, or nil. Its history is read through the
// window (see PaneText).
func (w *Window) Text() CopyText {
	if w.Terminal == nil {
		return nil
	}
	return w.paneTextOf()
}

// PaneText is the window's emulator for a reader of its screen, history and
// marks, such as the scrollback browser, or nil. The screen and the marks are
// the emulator's. The history lines are read through the window.
func (w *Window) PaneText() PaneText {
	if w.Terminal == nil {
		return nil
	}
	return w.paneTextOf()
}

// PaneText is CopyText with the emulator's OSC 133 marks.
type PaneText interface {
	CopyText
	SemanticMarkers() *vt.SemanticMarkerList
}

func (w *Window) paneTextOf() *paneText {
	t := w.Terminal
	if p := w.paneText.Load(); p != nil && p.t == t {
		return p
	}
	p := &paneText{t: t, w: w}
	w.paneText.Store(p)
	return p
}

type paneText struct {
	t vt.Terminal
	w *Window
}

func (p *paneText) CellAt(x, y int) *uv.Cell { return p.t.CellAt(x, y) }

func (p *paneText) CellInto(x, y int, dst *uv.Cell) bool {
	if ci, ok := p.t.(interface {
		CellInto(x, y int, dst *uv.Cell) bool
	}); ok {
		return ci.CellInto(x, y, dst)
	}
	if c := p.t.CellAt(x, y); c != nil {
		*dst = *c
		return true
	}
	return false
}

func (p *paneText) MatchRow(m *vt.LineMatcher, index, y int, fn func(line, startCol, endCol int) bool) bool {
	if rm, ok := p.t.(interface {
		MatchRow(m *vt.LineMatcher, index, y int, fn func(line, startCol, endCol int) bool) bool
	}); ok {
		return rm.MatchRow(m, index, y, fn)
	}
	w := p.t.Width()
	return m.Match(index, w, w, func(x int) *uv.Cell { return p.t.CellAt(x, y) }, fn)
}
func (p *paneText) Width() int                                 { return p.t.Width() }
func (p *paneText) Height() int                                { return p.t.Height() }
func (p *paneText) RowSoftWrapped(y int) (wrapped, known bool) { return p.t.RowSoftWrapped(y) }
func (p *paneText) RowPadded(y int) bool                       { return p.t.RowPadded(y) }
func (p *paneText) SemanticMarkers() *vt.SemanticMarkerList    { return p.t.SemanticMarkers() }
func (p *paneText) ScrollbackLen() int                         { return p.w.ScrollbackLen() }
func (p *paneText) ScrollbackLine(index int) uv.Line           { return p.w.ScrollbackLine(index) }

func (p *paneText) ScrollbackRows(from, end int, fn func(index int, line uv.Line) bool) {
	remote := p.w.remoteLines().n
	for from = max(from, 0); from < min(end, remote); from++ {
		if !fn(from, p.w.ScrollbackLine(from)) {
			return
		}
	}
	if from < end {
		p.t.ScrollbackRows(from-remote, end-remote, func(i int, line uv.Line) bool { return fn(i+remote, line) })
	}
}

func (p *paneText) ScrollbackTextRows(from, end int, fn func(index, width int, text []byte) bool) {
	remote := p.w.remoteLines().n
	for from = max(from, 0); from < min(end, remote); from++ {
		line := p.w.ScrollbackLine(from)
		if !fn(from, len(line), []byte(line.String())) {
			return
		}
	}
	if from < end {
		if tr, ok := p.t.(interface {
			ScrollbackTextRows(from, end int, fn func(index, width int, text []byte) bool)
		}); ok {
			tr.ScrollbackTextRows(from-remote, end-remote, func(i, width int, text []byte) bool {
				return fn(i+remote, width, text)
			})
			return
		}
		p.t.ScrollbackRows(from-remote, end-remote, func(i int, line uv.Line) bool {
			return fn(i+remote, len(line), []byte(line.String()))
		})
	}
}

func (p *paneText) ScrollbackStyledRows(from, end int, fn func(index int, row []byte) bool) {
	remote := p.w.remoteLines().n
	for from = max(from, 0); from < min(end, remote); from++ {
		if !fn(from, []byte(p.w.ScrollbackLine(from).Render())) {
			return
		}
	}
	if from < end {
		if sr, ok := p.t.(interface {
			ScrollbackStyledRows(from, end int, fn func(index int, row []byte) bool)
		}); ok {
			sr.ScrollbackStyledRows(from-remote, end-remote, func(i int, row []byte) bool {
				return fn(i+remote, row)
			})
			return
		}
		p.t.ScrollbackRows(from-remote, end-remote, func(i int, line uv.Line) bool {
			return fn(i+remote, []byte(line.Render()))
		})
	}
}

func (p *paneText) ScrollbackPadded(index int) bool { return p.w.ScrollbackPadded(index) }
func (p *paneText) ScrollbackGeneration() uint64    { return p.w.ScrollbackGeneration() }

func (p *paneText) ScrollbackSoftWrapped(index int) (wrapped, known bool) {
	return p.w.ScrollbackSoftWrapped(index)
}

func (p *paneText) SearchScrollback(from, end int, query string, caseSensitive bool, fn func(line, startCol, endCol int) bool) {
	p.w.SearchScrollback(from, end, query, caseSensitive, fn)
}

func (p *paneText) SearchScrollbackReverse(from, end int, query string, caseSensitive bool, only []int, fn func(line, startCol, endCol int) bool) bool {
	return p.w.SearchScrollbackReverse(from, end, query, caseSensitive, only, fn)
}

func (p *paneText) AppendScrollbackSelection(buf *strings.Builder, fromLine, fromCol, endLine, endCol int) {
	p.w.AppendScrollbackSelection(buf, fromLine, fromCol, endLine, endCol)
}

// ScrollOffset is how many lines the window is scrolled back.
func (w *Window) ScrollOffset() int { return w.ScrollbackOffset }

// SetScrollOffset scrolls the window back offset lines.
func (w *Window) SetScrollOffset(offset int) { w.ScrollbackOffset = offset }

// ViewHeight is the window's height, borders included.
func (w *Window) ViewHeight() int { return w.Height }
