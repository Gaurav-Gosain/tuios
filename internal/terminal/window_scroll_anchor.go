package terminal

import (
	"maps"
	"slices"
)

type scrollAnchor struct {
	first, line              int
	selectionWidth           int
	active, pending, tracked bool
	alt                      bool
}

// CopyView keeps a client's selection and viewport across a pane rebuild.
type CopyView struct {
	mode   CopyMode
	anchor scrollAnchor
}

// CopyView returns the active copy session, including its numbered top row.
func (w *Window) CopyView() CopyView {
	cm := *w.CopyMode
	cm.Marks = maps.Clone(cm.Marks)
	cm.SearchMatches = slices.Clone(cm.SearchMatches)
	cm.SearchCache = SearchCache{}
	return CopyView{cm, w.scrollAnchor}
}

// RestoreCopyView applies a saved view to the same pane after a reconnect.
// Keep the cursor bounds the layout has already applied to the new window.
func (w *Window) RestoreCopyView(v CopyView) {
	cm := v.mode
	cm.CursorX, cm.CursorY = w.CopyMode.CursorX, w.CopyMode.CursorY
	w.CopyMode = &cm
	w.ScrollbackOffset, w.scrollOffsetSeen = cm.ScrollOffset, cm.ScrollOffset
	w.scrollAnchor = v.anchor
	w.ApplyScrollAnchor()
	w.InvalidateCache()
	w.MarkContentDirty()
}

// ApplyScrollAnchor holds the viewport on its numbered row. A snapshot can
// change both ends of the visible history independently. The offset counts
// back from the screen, while selection positions count from the oldest row.
func (w *Window) ApplyScrollAnchor() bool {
	reflowed := w != nil && w.applySelectionReflow()
	return w.applyScrollAnchor() || reflowed
}

func (w *Window) applyScrollAnchor() bool {
	if w == nil || !w.scrollAnchor.tracked || !w.ioMu.TryRLock() {
		return false
	}
	top, n := w.TopRowNumber(), w.ScrollbackLen()
	selected := w.selectingRows()
	moved := top-n != w.scrollAnchor.first
	want := w.anchoredOffset(top, n)
	w.ioMu.RUnlock()
	moved = moved || selected != w.selectingRows()
	if !w.scrollAnchor.active {
		return moved
	}
	if !moved && want == w.ScrollbackOffset && (want != 0 || w.selectingRows()) {
		return false
	}
	w.setAnchoredOffset(want)
	if want == 0 && !w.selectingRows() {
		w.scrollAnchor.active = false
		if w.InImplicitCopyMode() && w.CopyMode.State == CopyModeNormal {
			w.ExitCopyMode()
			return true
		}
	}
	w.InvalidateCache()
	w.MarkContentDirty()
	return true
}

func (w *Window) selectingRows() bool {
	return w.InCopyMode() && w.CopyMode.SelectionState().InVisual()
}

func (w *Window) setAnchoredOffset(offset int) {
	w.ScrollbackOffset, w.scrollOffsetSeen = offset, offset
	if w.CopyMode != nil {
		w.CopyMode.ScrollOffset = offset
	}
}

func (w *Window) anchoredOffset(top, n int) int {
	a := &w.scrollAnchor
	first := top - n
	if w.Terminal != nil && a.alt != w.Terminal.IsAltScreen() {
		a.alt = w.Terminal.IsAltScreen()
		if w.selectingRows() {
			w.CopyMode.clearSelection()
		}
	}
	if w.selectingRows() && w.Terminal != nil && a.selectionWidth != 0 && a.selectionWidth != w.Terminal.Width() {
		w.CopyMode.clearSelection()
	}
	if a.pending {
		a.first, a.line, a.pending = first, top-w.ScrollbackOffset, false
	}
	if first != a.first {
		if cm := w.CopyMode; cm != nil {
			cm.moveHistoryOrigin(a.first - first)
			cm.RebaseMarks(first)
			if a.active && first > a.line {
				cm.CursorY = max(0, cm.CursorY-(first-a.line))
			}
		}
		a.first = first
		a.line = max(first, a.line)
	}
	if !a.active {
		return 0
	}
	return min(max(top-a.line, 0), n)
}

func (cm *CopyMode) clearSelection() {
	cm.VisualStart, cm.VisualEnd = Position{}, Position{}
	if cm.State == CopyModeSearch {
		cm.SearchReturn = CopyModeNormal
	} else {
		cm.State = CopyModeNormal
	}
}

func (cm *CopyMode) moveHistoryOrigin(shift int) {
	if cm.SelectionState().InVisual() {
		cm.VisualStart.Y += shift
		cm.VisualEnd.Y += shift
		if min(cm.VisualStart.Y, cm.VisualEnd.Y) < 0 {
			cm.clearSelection()
		}
	}
	cm.SearchOrigin.Line = max(0, cm.SearchOrigin.Line+shift)
	cm.SearchCache = SearchCache{}
	removed := 0
	for i := range cm.SearchMatches {
		cm.SearchMatches[i].Line += shift
		if cm.SearchMatches[i].Line < 0 {
			removed++
		}
	}
	cm.SearchMatches = cm.SearchMatches[removed:]
	cm.CurrentMatch = max(0, cm.CurrentMatch-removed)
}

// RebaseMarks keeps marks relative to the oldest retained row, even when
// the viewport follows live output and has no scroll anchor.
func (cm *CopyMode) RebaseMarks(first int) {
	shift := cm.marksFirst - first
	known := cm.marksFirstKnown
	cm.marksFirst, cm.marksFirstKnown = first, true
	if !known || shift == 0 {
		return
	}
	for key, pos := range cm.Marks {
		pos.Y += shift
		if pos.Y < 0 {
			delete(cm.Marks, key)
		} else {
			cm.Marks[key] = pos
		}
	}
}

// HoldScrollAnchorAt derives the offset from the same rows the frame draws.
// Output may have arrived since Update. The caller holds the I/O lock.
func (w *Window) HoldScrollAnchorAt(sbLen int) {
	if w == nil || !w.scrollAnchor.tracked {
		return
	}
	w.applySelectionReflow()
	w.holdAnchor(w.TopRowNumber(), sbLen)
}

func (w *Window) holdAnchor(top, n int) {
	if !w.scrollAnchor.tracked {
		return
	}
	if want := w.anchoredOffset(top, n); want != 0 && want != w.ScrollbackOffset {
		w.setAnchoredOffset(want)
	}
}

// RecordScrollAnchor records a new row only when the user scrolls or starts
// selecting on the live screen. Output between updates must not move it.
// A busy writer can leave the scrollbar length known before any row numbers.
// Keep the requested offset until an update or draw can resolve it.
func (w *Window) RecordScrollAnchor() {
	w.recordScrollAnchor(w.RowNumbersSync)
	if w != nil && w.streamOwnsSize.Load() {
		w.followSelection()
	}
}

// RecordScrollAnchorLocked records the rows a copy command just used.
// The caller holds the I/O lock until the new selection has an anchor.
func (w *Window) RecordScrollAnchorLocked() {
	w.recordScrollAnchor(func() (int, int) {
		top := w.TopRowNumber()
		return top - w.ScrollbackLen(), top
	})
	if w.selectingRows() && w.Terminal != nil {
		w.scrollAnchor.alt = w.Terminal.IsAltScreen()
		w.scrollAnchor.selectionWidth = 0
		if max(w.CopyMode.VisualStart.Y, w.CopyMode.VisualEnd.Y) >= w.ScrollbackLen() {
			w.scrollAnchor.selectionWidth = w.Terminal.Width()
		}
	}
}

func (w *Window) recordScrollAnchor(numbers func() (int, int)) {
	if w == nil {
		return
	}
	active := w.ScrollbackOffset > 0 || w.selectingRows()
	tracked := active || w.InCopyMode() && (w.CopyMode.State == CopyModeSearch || len(w.CopyMode.SearchMatches) != 0)
	if w.ScrollbackOffset == w.scrollOffsetSeen && w.scrollAnchor.active == active && w.scrollAnchor.tracked == tracked {
		return
	}
	w.scrollOffsetSeen = w.ScrollbackOffset
	if !tracked {
		w.scrollAnchor = scrollAnchor{}
		return
	}
	first, top := numbers()
	if first == top && w.ScrollbackOffset > 0 {
		w.scrollAnchor = scrollAnchor{alt: w.IsAltScreen(), active: true, pending: true, tracked: true}
		return
	}
	if cm := w.CopyMode; cm != nil && len(cm.Marks) != 0 && !cm.marksFirstKnown {
		cm.RebaseMarks(first)
	}
	w.scrollAnchor = scrollAnchor{alt: w.IsAltScreen(), first: first, line: top - w.ScrollbackOffset, active: active, tracked: true}
}

// ScrollAnchorLine returns the anchored row number and whether it is active.
func (w *Window) ScrollAnchorLine() (int, bool) {
	if w == nil {
		return 0, false
	}
	return w.scrollAnchor.line, w.scrollAnchor.active && !w.scrollAnchor.pending
}
