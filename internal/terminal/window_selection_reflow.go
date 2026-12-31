package terminal

import uv "github.com/charmbracelet/ultraviolet"

type selectionReflow struct {
	start, end    Position
	points        [4]uv.Position
	top, history  int
	width, height int
	done          bool
}

func (w *Window) followSelection() {
	w.applySelectionReflow()
	now := w.selectionToFollow()
	if now == nil && !w.selectionShared || !w.selectionMu.TryLock() {
		return
	}
	defer w.selectionMu.Unlock()
	if w.selection == nil || !w.selection.done {
		w.selection, w.selectionShared = now, now != nil
	}
}

func (w *Window) selectionToFollow() *selectionReflow {
	a, cm := w.scrollAnchor, w.CopyMode
	if !w.InCopyMode() || cm.SelectionState() != CopyModeVisualChar || !a.active || a.pending {
		return nil
	}
	s := &selectionReflow{start: cm.VisualStart, end: cm.VisualEnd}
	s.start.Y += a.first
	s.end.Y += a.first
	s.points = [4]uv.Position{uv.Position(s.start), uv.Position(s.end), {Y: a.line}, {X: cm.CursorX, Y: a.line + cm.CursorY}}
	return s
}

func (w *Window) resizeStreamLocked(width, height int) {
	w.selectionMu.Lock()
	defer w.selectionMu.Unlock()
	grid, ok := w.Terminal.(interface {
		ResizeWithPositions(int, int, []uv.Position)
	})
	s := w.selection
	if !ok || s == nil || w.Terminal.IsAltScreen() || w.Terminal.Width() == width {
		w.Terminal.Resize(width, height)
		return
	}
	first := w.TopRowNumber() - w.Terminal.ScrollbackLen()
	points := s.points
	for i := range points {
		points[i].Y -= first
	}
	points[2].Y = max(points[2].Y, 0)
	before := points
	grid.ResizeWithPositions(width, height, points[:])
	top, local, n := w.TopRowNumber(), w.Terminal.ScrollbackLen(), w.ScrollbackLen()
	for i := range points {
		if before[i].Y < 0 || points[i].Y < 0 {
			points[i].Y = top - n - 1
		} else {
			points[i].Y += top - local
		}
	}
	w.selection = &selectionReflow{start: s.start, end: s.end, points: points, top: top, history: n, width: width, height: height, done: true}
}

func (w *Window) applySelectionReflow() bool {
	if !w.selectionMu.TryLock() {
		return false
	}
	defer w.selectionMu.Unlock()
	s := w.selection
	if s == nil || !s.done {
		return false
	}
	now := w.selectionToFollow()
	w.selection = nil
	if now == nil || now.start != s.start || now.end != s.end {
		return false
	}
	points := s.points
	for i := range points {
		points[i].Y -= s.top - s.history
	}
	w.placeSelection(points[:], s.top, s.history, s.width, s.height)
	w.selection = w.selectionToFollow()
	w.selectionShared = w.selection != nil
	w.InvalidateCache()
	w.MarkContentDirty()
	return true
}
