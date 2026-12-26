package terminal

import (
	"bytes"
	"strings"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

// ScrollbackLenSync returns the scrollback length without blocking on the
// window's I/O lock. Callers on the render loop must use this rather than
// ScrollbackLen, because the PTY reader and the daemon outputWriter push
// scrollback lines from background goroutines. ScrollbackLen itself stays
// lock-free: renderTerminal calls it while already holding RLockIO, and RWMutex
// read locks do not nest safely against a waiting writer.
//
// The acquisition is a try, not a wait. This is only ever a scrollbar's
// dimensions, and a pane under a heavy burst holds the exclusive lock almost
// continuously, so waiting here blocked the compositor for the entire screen on
// one background pane's output. When the lock is busy the last observed length
// is returned instead: it is at most a few frames stale, which a scrollbar
// cannot show, and the true value is republished on the next frame that
// acquires.
func (w *Window) ScrollbackLenSync() int {
	if !w.ioMu.TryRLock() {
		return int(w.lastScrollbackLen.Load())
	}
	defer w.ioMu.RUnlock()
	if w.Terminal == nil {
		return 0
	}
	n := w.remoteLines().n + w.Terminal.ScrollbackLen()
	w.lastScrollbackLen.Store(int64(n))
	return n
}

// ScrollbackLen returns the number of lines in the scrollback buffer.
func (w *Window) ScrollbackLen() int {
	if w.Terminal == nil {
		return 0
	}
	return w.remoteLines().n + w.Terminal.ScrollbackLen()
}

// TopRowNumber returns the number of the main screen's top row, as
// vt.Terminal.ScrollbackBase numbers rows: it keeps counting once the history
// is at its limit, and a daemon pane's rows carry the daemon's numbers. A
// backend that does not number its history counts from its oldest row. It
// takes no lock, as ScrollbackLen.
func (w *Window) TopRowNumber() int {
	if w.Terminal == nil {
		return 0
	}
	base, _ := w.Terminal.ScrollbackBase()
	return int(base) + w.Terminal.ScrollbackLen()
}

// RowNumbersSync returns the number of the oldest history row the window can
// show, its daemon's included, and TopRowNumber. Like ScrollbackLenSync, it
// does not wait for the I/O lock and returns what it last read when the lock
// is busy.
func (w *Window) RowNumbersSync() (first, top int) {
	if !w.ioMu.TryRLock() {
		return int(w.lastFirstRow.Load()), int(w.lastTopRow.Load())
	}
	defer w.ioMu.RUnlock()
	top = w.TopRowNumber()
	first = top - w.ScrollbackLen()
	w.lastFirstRow.Store(int64(first))
	w.lastTopRow.Store(int64(top))
	return first, top
}

// ScrollbackLine returns a line from the scrollback buffer at the given index.
// Index 0 is the oldest line. Returns nil if index is out of bounds, and for a
// line only the daemon holds that has not been read yet.
func (w *Window) ScrollbackLine(index int) uv.Line {
	if w.Terminal == nil {
		return nil
	}
	if span := w.remoteLines(); index < span.n {
		if index < 0 {
			return nil
		}
		line, _, _, _ := w.remote.Load().line(w, span.first+int64(index), span.local, true)
		return line
	} else {
		index -= span.n
	}
	return w.Terminal.ScrollbackLine(index)
}

// ScrollbackRows calls fn with the history lines from to end-1, oldest
// first, decoded into one buffer it reuses. fn must not keep a line past its
// call. It stops when fn returns false. It takes no lock: a caller that needs
// a steady history holds RLockIO.
func (w *Window) ScrollbackRows(from, end int, fn func(index int, line uv.Line) bool) {
	if w.Terminal == nil {
		return
	}
	span := w.remoteLines()
	extra := span.n
	for i := max(from, 0); i < min(end, extra); i++ {
		line, _, _, _ := w.remote.Load().line(w, span.first+int64(i), span.local, false)
		if !fn(i, line) {
			return
		}
	}
	if end <= extra {
		return
	}
	w.Terminal.ScrollbackRows(max(from-extra, 0), end-extra, func(i int, line uv.Line) bool {
		return fn(i+extra, line)
	})
}

var sixelLead = []byte(vt.SixelMarkerLead)

func searchLineMatches(lineIdx, width int, cells []vt.TextCell, query []byte, fold, padSpaces bool, fn func(line, startCol, endCol int) bool) bool {
	var text []byte
	var cellOfByte []int32
	var cols []int32
	add := func(content []byte, cw, col int) {
		if cw == 0 {
			return
		}
		k := int32(len(cols))
		cols = append(cols, int32(col))
		if len(content) == 0 || bytes.HasPrefix(content, sixelLead) {
			text = append(text, ' ')
			cellOfByte = append(cellOfByte, k)
			return
		}
		if len(content) == 1 && content[0] < utf8.RuneSelf {
			ch := content[0]
			if fold && ch >= 'A' && ch <= 'Z' {
				ch += 'a' - 'A'
			}
			text = append(text, ch)
			cellOfByte = append(cellOfByte, k)
			return
		}
		s := string(content)
		if fold {
			s = strings.ToLower(s)
		}
		text = append(text, s...)
		for range len(s) {
			cellOfByte = append(cellOfByte, k)
		}
	}
	for col, tc := range cells {
		add(tc.Content, tc.Width, col)
	}
	nextCol := len(cells)
	if padSpaces {
		for ; nextCol < width; nextCol++ {
			add([]byte{' '}, 1, nextCol)
		}
	}
	cols = append(cols, int32(nextCol))
	for at := 0; at <= len(text); {
		idx := bytes.Index(text[at:], query)
		if idx < 0 {
			break
		}
		start := at + idx
		stop := start + len(query)
		if !fn(lineIdx, int(cols[cellOfByte[start]]), int(cols[cellOfByte[stop-1]+1])) {
			return false
		}
		at = stop
	}
	return true
}

// SearchScrollback searches history lines [from, end) for query and invokes fn
// for each match with its history line index and half-open column span. It
// takes no lock, as ScrollbackText.
func (w *Window) SearchScrollback(from, end int, query string, caseSensitive bool, fn func(line, startCol, endCol int) bool) {
	if w.Terminal == nil || query == "" {
		return
	}
	span := w.remoteLines()
	extra := span.n
	if from < extra {
		fold := !caseSensitive
		q := query
		if fold {
			q = strings.ToLower(q)
		}
		qBytes := []byte(q)
		padSpaces := strings.ContainsRune(q, ' ')
		var buf []vt.TextCell
		for i := max(from, 0); i < min(end, extra); i++ {
			line, _, _, _ := w.remote.Load().line(w, span.first+int64(i), span.local, false)
			buf = remoteText(line, buf)
			if !searchLineMatches(i, len(line), buf, qBytes, fold, padSpaces, fn) {
				return
			}
		}
	}
	if end <= extra {
		return
	}
	w.Terminal.SearchScrollback(max(from-extra, 0), end-extra, query, caseSensitive, func(i, startCol, endCol int) bool {
		return fn(i+extra, startCol, endCol)
	})
}

func appendUVSelectionLine(buf *strings.Builder, line uv.Line, lo, hi int, wraps, padded bool) {
	if wraps && padded && len(line) > 0 {
		line = line[:len(line)-1]
	}
	if lo < 0 {
		lo = 0
	}
	if hi < 0 || hi >= len(line) {
		hi = len(line) - 1
	}
	if !wraps {
		last := len(line) - 1
		for last >= 0 && (line[last].Content == "" || line[last].Content == " ") {
			last--
		}
		if hi > last {
			hi = last
		}
	}
	for lo > 0 && lo <= hi && line[lo].Width == 0 && line[lo].Content == "" && line[lo-1].Width > 1 {
		lo--
	}
	covered := 0
	for x := lo; x <= hi; x++ {
		c := line[x]
		if covered > 0 {
			covered--
			if c.Content == "" {
				continue
			}
		}
		if c.Content == "" {
			buf.WriteByte(' ')
			continue
		}
		buf.WriteString(c.Content)
		if c.Width > 1 {
			covered = c.Width - 1
		}
	}
	if !wraps {
		buf.WriteByte('\n')
	}
}

// AppendScrollbackSelection writes the selected text across history lines
// [fromLine, endLine] inclusive into buf. It takes no lock, as ScrollbackRows.
func (w *Window) AppendScrollbackSelection(buf *strings.Builder, fromLine, fromCol, endLine, endCol int) {
	if w.Terminal == nil || fromLine > endLine {
		return
	}
	span := w.remoteLines()
	extra := span.n
	if fromLine < extra {
		remEnd := min(endLine, extra-1)
		for i := max(fromLine, 0); i <= remEnd; i++ {
			line, wrapped, padded, ok := w.remote.Load().line(w, span.first+int64(i), span.local, false)
			wraps := i < endLine && ok && wrapped
			lo := 0
			if i == fromLine {
				lo = fromCol
			}
			hi := -1
			if i == endLine {
				hi = endCol
			}
			appendUVSelectionLine(buf, line, lo, hi, wraps, wraps && padded)
		}
	}
	if endLine < extra {
		return
	}
	lFrom := max(fromLine-extra, 0)
	lEnd := endLine - extra
	lFromCol := 0
	if fromLine >= extra {
		lFromCol = fromCol
	}
	w.Terminal.AppendScrollbackSelection(buf, lFrom, lFromCol, lEnd, endCol)
}

// ScrollbackSoftWrapped reports whether history line index carries on to the
// next line by autowrap. known is false when the backend cannot tell.
func (w *Window) ScrollbackSoftWrapped(index int) (wrapped, known bool) {
	if w.Terminal == nil {
		return false, false
	}
	if span := w.remoteLines(); index < span.n {
		_, wrapped, _, ok := w.remote.Load().line(w, span.first+int64(index), span.local, true)
		return wrapped, ok
	} else {
		index -= span.n
	}
	return w.Terminal.ScrollbackSoftWrapped(index)
}

// ScrollbackPadded reports whether the last column of history line index is
// padding left by a wide character that wrapped, and not text.
func (w *Window) ScrollbackPadded(index int) bool {
	if w.Terminal == nil {
		return false
	}
	if span := w.remoteLines(); index < span.n {
		_, _, padded, _ := w.remote.Load().line(w, span.first+int64(index), span.local, true)
		return padded
	} else {
		index -= span.n
	}
	return w.Terminal.ScrollbackPadded(index)
}

// ScrollbackGeneration changes whenever the history changes, for a reader
// that caches what it found in it.
func (w *Window) ScrollbackGeneration() uint64 {
	if w.Terminal == nil {
		return 0
	}
	return w.Terminal.ScrollbackGeneration() + w.remoteGeneration()
}

// ClearScrollback clears the scrollback buffer.
func (w *Window) ClearScrollback() {
	if w.Terminal != nil {
		w.Terminal.ClearScrollback()
	}
}

// SetScrollbackMaxLines sets the maximum number of lines for the scrollback buffer.
func (w *Window) SetScrollbackMaxLines(maxLines int) {
	if w.Terminal != nil {
		w.Terminal.SetScrollbackMaxLines(maxLines)
	}
}

// EnterCopyMode enters vim-style copy/scrollback mode with the copy cursor on
// the terminal cursor, clamped to the viewport. That is where tmux puts it, and
// it is usually the prompt line, so a search starts from where the person was
// typing rather than from an arbitrary row.
func (w *Window) EnterCopyMode() {
	x, y := w.copyEntryCursor()
	w.enterCopyMode(x, y)
}

// EnterCopyModeCentered enters copy mode with the copy cursor at column 0 of
// the middle row, the vim-style entry tuios used before the cursor entry. It is
// what appearance.selection.copy_entry = "center" asks for.
func (w *Window) EnterCopyModeCentered() {
	w.enterCopyMode(0, w.ContentHeight()/2)
}

func (w *Window) copyEntryCursor() (int, int) {
	pos, _, _ := w.GuestCursor()
	maxX := max(w.ContentWidth()-1, 0)
	maxY := max(w.ContentHeight()-1, 0)
	return max(min(pos.X, maxX), 0), max(min(pos.Y, maxY), 0)
}

func (w *Window) enterCopyMode(x, y int) {
	if w.CopyMode == nil {
		w.CopyMode = &CopyMode{}
	}

	w.CopyMode.Active = true
	w.CopyMode.State = CopyModeNormal
	w.CopyMode.CursorX = x
	w.CopyMode.CursorY = y
	w.CopyMode.ScrollOffset = 0
	w.CopyMode.Search.Set("")
	w.CopyMode.SearchMatches = nil
	w.CopyMode.CurrentMatch = 0
	w.CopyMode.CaseSensitive = false
	w.CopyMode.Pending = CopyPendingNone
	w.CopyMode.Implicit = false

	w.ScrollbackOffset = 0

	w.InvalidateCache()
}

// EnterCopyModeImplicit turns copy mode on as a mechanism rather than as a
// mode: it is how a mouse wheel, a scrollbar drag, or a drag-selection gets
// scrollback on screen at all. Nothing about the session is announced and the
// dock keeps showing terminal mode, so scrolling looks like scrolling.
//
// The cursor is hidden in an implicit session and the gesture places it, so
// the entry row is the old middle row and no terminal lock is taken.
//
// See CopyMode.Implicit for what the flag changes.
func (w *Window) EnterCopyModeImplicit() {
	w.enterCopyMode(0, w.Height/2)
	if w.CopyMode != nil {
		w.CopyMode.Implicit = true
	}
}

// InCopyMode reports whether copy mode is active at all, implicit sessions
// included. Use it for anything that reads or writes copy-mode state.
//
// This and the two predicates below tolerate a nil window: the render and dock
// paths ask about the focused window, and there is not always one.
func (w *Window) InCopyMode() bool {
	return w != nil && w.CopyMode != nil && w.CopyMode.Active
}

// CopyModeVisible reports whether copy mode should present itself as a mode:
// the dock's copy-mode pill and key hints, and the block cursor. An implicit
// session is a scrolled view, so it reports false.
func (w *Window) CopyModeVisible() bool {
	return w.InCopyMode() && !w.CopyMode.Implicit
}

// InImplicitCopyMode reports whether copy mode is active only because a scroll
// or drag gesture needed it.
func (w *Window) InImplicitCopyMode() bool {
	return w.InCopyMode() && w.CopyMode.Implicit
}

// HasSelection reports whether the pane is holding text a copy action could act
// on. A visual selection is copy mode's whole representation of one, whether it
// came from v/V or from a mouse gesture, so this is the single question every
// consumer asks: the context menu deciding whether to offer "Copy selection",
// the right-click that opens the selection menu, and the copy action itself.
//
// It exists because the answer used to be read off Window.SelectedText, a field
// the mouse path deliberately never wrote, so a plainly visible selection
// presented as no selection at all.
func (w *Window) HasSelection() bool {
	return w.InCopyMode() && w.CopyMode.State.InVisual()
}

// BlockCorners is the rectangle two corners of a block selection span: its top
// left and its bottom right, whichever corners the selection holds.
func BlockCorners(a, b Position) (topLeft, bottomRight Position) {
	return Position{X: min(a.X, b.X), Y: min(a.Y, b.Y)},
		Position{X: max(a.X, b.X), Y: max(a.Y, b.Y)}
}

// BlockRowSpan is the columns a block from left to right covers on one row. A
// wide character on either edge is taken whole, so the span can be wider than
// the block. cellAt reads the row, and returns nil past its end.
func BlockRowSpan(left, right int, cellAt func(x int) *uv.Cell) (lo, hi int) {
	lo, hi = left, right
	for lo > 0 {
		c, prev := cellAt(lo), cellAt(lo-1)
		if c == nil || prev == nil || c.Width != 0 || c.Content != "" || prev.Width < 2 {
			break
		}
		lo--
	}
	if c := cellAt(right); c != nil && c.Width > 1 {
		hi = right + c.Width - 1
	}
	return lo, hi
}

// ExitCopyMode exits copy mode and returns to normal terminal mode.
func (w *Window) ExitCopyMode() {
	if w.CopyMode != nil {
		w.CopyMode.Active = false
		w.CopyMode.State = CopyModeNormal
		w.CopyMode.ScrollOffset = 0
		w.CopyMode.Implicit = false
		w.CopyMode.Search.Set("")
		w.CopyMode.SearchMatches = nil
		w.CopyMode.SearchCache.Valid = false
	}

	w.ScrollbackOffset = 0
	w.InvalidateCache()
}

// EnableCallbacks re-enables VT emulator callbacks after state restoration.
// This is used to prevent race conditions where buffered PTY output overwrites
// restored state during daemon session reattachment.
func (w *Window) EnableCallbacks() {
	w.suppressCallbacks.Store(false)
}

// DisableCallbacks temporarily disables VT emulator callbacks.
// This is used during state restoration to prevent race conditions.
func (w *Window) DisableCallbacks() {
	w.suppressCallbacks.Store(true)
}

// DiscardScrollback makes the pane's emulator drop the lines that scroll off
// its screen instead of keeping them, for a client whose history lives
// elsewhere (tuios gui-bridge: its renderer keeps each pane's history). The
// libghostty backend keeps its history; only the pure Go emulator offers this.
func (w *Window) DiscardScrollback() {
	w.LockIO()
	defer w.UnlockIO()
	if d, ok := w.Terminal.(interface{ DiscardScrollback() }); ok {
		d.DiscardScrollback()
	}
}
