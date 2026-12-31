package terminal

// CopyLocation holds the numbered rows a replacement client needs to
// interpret the viewport, selection and marks from the previous client.
type CopyLocation struct {
	First          int           `json:"first,omitempty"`
	Line           int           `json:"line,omitempty"`
	Anchored       bool          `json:"anchored,omitempty"`
	Alt            bool          `json:"alt,omitempty"`
	State          CopyModeState `json:"state,omitempty"`
	SelectionWidth int           `json:"selection_width,omitempty"`
	Start, End     Position
	MarksFirst     *int `json:"marks_first,omitempty"`
}

// CopyLocation returns the origins that belong to the saved coordinates.
// The latest terminal rows may already have moved past them.
func (w *Window) CopyLocation() *CopyLocation {
	cm := w.CopyMode
	if cm == nil {
		return nil
	}
	var loc CopyLocation
	if len(cm.Marks) > 0 && cm.marksFirstKnown {
		first := cm.marksFirst
		loc.MarksFirst = &first
	}
	if line, ok := w.ScrollAnchorLine(); ok && w.InCopyMode() {
		loc.First, loc.Line, loc.Anchored, loc.Alt = w.scrollAnchor.first, line, true, w.scrollAnchor.alt
		if w.selectingRows() {
			loc.SelectionWidth = w.scrollAnchor.selectionWidth
			loc.State, loc.Start, loc.End = cm.SelectionState(), cm.VisualStart, cm.VisualEnd
		}
	}
	if !loc.Anchored && loc.MarksFirst == nil {
		return nil
	}
	return &loc
}

// RestoreCopyLocation restores the row numbers after the mode and marks.
func (w *Window) RestoreCopyLocation(loc *CopyLocation) {
	cm := w.CopyMode
	if cm == nil || loc == nil {
		return
	}
	if loc.MarksFirst != nil {
		cm.marksFirst, cm.marksFirstKnown = *loc.MarksFirst, true
	}
	if loc.Anchored && w.InCopyMode() {
		if loc.State.InVisual() {
			cm.State, cm.VisualStart, cm.VisualEnd = loc.State, loc.Start, loc.End
		}
		w.scrollAnchor = scrollAnchor{first: loc.First, line: loc.Line, active: true, tracked: true, alt: loc.Alt, selectionWidth: loc.SelectionWidth}
		w.ApplyScrollAnchor()
	}
}
