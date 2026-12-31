package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const reviewPaneTop = 3

const reviewDiffMin = 20

type reviewDrag int

const (
	reviewDragNone reviewDrag = iota
	reviewDragRule
	reviewDragBar
)

type reviewHintSpan struct {
	x0, x1 int
	key    string
}

type reviewFold struct{ path, header string }

type reviewScrollBar struct {
	shown              bool
	x, top, rows       int
	thumbTop, thumbLen int
	total              int
}

type reviewGeometry struct {
	w, h, listW, diffW, paneH int
	listX, ruleX, diffX       int
}

func (m *OS) reviewGeometry() reviewGeometry {
	w, h, listW, diffW, paneH := m.reviewLayout()
	return reviewGeometry{w: w, h: h, listW: listW, diffW: diffW, paneH: paneH,
		listX: 2, ruleX: 3 + listW, diffX: 5 + listW}
}

func (g reviewGeometry) reviewPaneRow(y int) (int, bool) {
	row := y - reviewPaneTop
	return row, row >= 0 && row < g.paneH
}

func (g reviewGeometry) reviewLaidOut() bool {
	return g.w >= reviewMinW && g.h >= reviewMinH && g.diffW >= reviewDiffMin
}

// ReviewMouseClick handles a left press at x, y while the review is open,
// other than on a key hint (see ReviewHintKeyAt).
func (m *OS) ReviewMouseClick(x, y int) {
	r := &m.review
	g := m.reviewGeometry()
	if !g.reviewLaidOut() {
		return
	}
	if y == 1 && r.follow.x1 > r.follow.x0 && x >= r.follow.x0 && x < r.follow.x1 {
		m.reviewPersonMoved()
		m.ReviewNextNew()
		return
	}
	if m.ReviewCompareShown() {
		m.reviewCompareClick(y)
		return
	}
	if m.reviewWhoClick(x, y) {
		return
	}
	if r.editor != nil {
		if row, ok := g.reviewPaneRow(y); ok && r.editorAt == row+1 && m.reviewEditorNameAt(x-g.diffX, g.diffW) {
			m.reviewNextReceiver()
		}
		return
	}
	row, inPanes := g.reviewPaneRow(y)
	if !inPanes {
		return
	}
	defer m.reviewMoved()
	switch {
	case r.bar.shown && x == r.bar.x:
		m.reviewBarPress(row)
	case x >= g.ruleX-1 && x <= g.ruleX+1:
		r.drag = reviewDragRule
	case x >= g.listX && x < g.listX+g.listW:
		m.reviewListClick(row)
	case x >= g.diffX && x < g.diffX+g.diffW:
		m.reviewDiffClick(row, x-g.diffX)
	}
}

func (m *OS) reviewListClick(row int) {
	r := &m.review
	idx := r.listScroll + row
	if idx < 0 || idx >= len(r.files) {
		return
	}
	if idx != r.file {
		r.file, r.cursor, r.scroll = idx, 0, 0
	}
	r.listFocus, r.listBack = false, 0
}

func (m *OS) reviewDiffClick(row, x int) {
	r := &m.review
	rows := m.reviewRows(m.reviewRowsWidth())
	idx := r.scroll + row
	if idx < 0 || idx >= len(rows) {
		return
	}
	r.listFocus = false
	r.cursor = reviewNoteStart(rows, idx)
	if rows[idx].kind == reviewRowHunk && !m.reviewChipClick(rows[idx].hunk, x) {
		m.reviewToggleFold(rows[idx].hunk)
	}
}

func (m *OS) reviewCompareClick(y int) {
	c := m.review.compare
	if c == nil || c.confirmKeep != "" || m.review.editor != nil {
		return
	}
	_, h := m.GetRenderWidth(), m.GetRenderHeight()
	listH := h - 2 - 6
	start := 0
	if c.cursor >= listH {
		start = c.cursor - listH + 1
	}
	i := start + y - 4
	if y < 4 || y-4 >= listH || i >= len(c.rows) {
		return
	}
	c.cursor = i
}

// ReviewFoldHunk folds or unfolds the hunk under the cursor. It reports
// whether the cursor is on a hunk's header.
func (m *OS) ReviewFoldHunk() bool {
	row, ok := m.reviewRowUnderCursor()
	if !ok || row.kind != reviewRowHunk {
		return false
	}
	m.reviewToggleFold(row.hunk)
	return true
}

func (m *OS) reviewToggleFold(h int) {
	r := &m.review
	e := r.currentFile()
	if e == nil || e.file == nil || h < 0 || h >= len(e.file.Hunks) {
		return
	}
	r.pageSeen = reviewPageSeen{}
	k := reviewFold{e.path, e.file.Hunks[h].Header}
	if r.folds == nil {
		r.folds = map[reviewFold]bool{}
	}
	if r.folds[k] {
		delete(r.folds, k)
	} else {
		r.folds[k] = true
	}
	for i, row := range m.reviewRows(m.reviewRowsWidth()) {
		if row.kind == reviewRowHunk && row.hunk == h {
			r.cursor = i
			break
		}
	}
}

func (r *reviewState) reviewFolded(path, header string) bool {
	return r.folds[reviewFold{path, header}]
}

// ReviewMouseWheel scrolls the side under x, y by delta rows.
func (m *OS) ReviewMouseWheel(x, y, delta int) {
	defer m.reviewMoved()
	r := &m.review
	g := m.reviewGeometry()
	if !m.ReviewCompareShown() && g.reviewLaidOut() && r.editor == nil && x < g.ruleX {
		if _, in := g.reviewPaneRow(y); in {
			r.listScroll = min(max(r.listScroll+delta, 0), max(len(r.files)-g.paneH, 0))
			return
		}
	}
	if m.ReviewCompareShown() || r.editor != nil || !g.reviewLaidOut() {
		m.ReviewWheel(delta)
		return
	}
	m.reviewScrollTo(r.scroll + delta)
}

// ReviewMouseWheelX scrolls the code sideways by delta cells.
func (m *OS) ReviewMouseWheelX(delta int) {
	if m.ReviewCompareShown() || m.review.editor != nil {
		return
	}
	m.review.listFocus = false
	m.ReviewScrollX(delta)
}

// ReviewMouseDrag follows the pointer while a press on the rule or the
// scroll bar is held. It reports whether one is.
func (m *OS) ReviewMouseDrag(x, y int) bool {
	r := &m.review
	switch r.drag {
	case reviewDragRule:
		g := m.reviewGeometry()
		inner := g.w - 2
		r.listWidth = min(max(x-3, reviewListMin), max(inner-5-reviewDiffMin, reviewListMin))
		return true
	case reviewDragBar:
		m.reviewBarMove(y - reviewPaneTop - r.barGrab)
		m.reviewMoved()
		return true
	}
	return false
}

// ReviewMouseRelease ends a drag. It reports whether one was going on.
func (m *OS) ReviewMouseRelease() bool {
	r := &m.review
	held := r.drag != reviewDragNone
	r.drag = reviewDragNone
	return held
}

func (m *OS) reviewBarPress(row int) {
	r := &m.review
	b := r.bar
	if row < b.thumbTop || row >= b.thumbTop+b.thumbLen {
		r.barGrab = b.thumbLen / 2
		m.reviewBarMove(row - r.barGrab)
	} else {
		r.barGrab = row - b.thumbTop
	}
	r.drag = reviewDragBar
}

func (m *OS) reviewBarMove(top int) {
	r := &m.review
	b := r.bar
	if !b.shown || b.total <= b.rows {
		return
	}
	s := m.reviewBarSettings()
	hidden := b.total - b.rows
	perRow, _, _ := scrollbarTravel(b.rows, hidden, s)
	offset := scrollbarOffsetForStart(b.rows, hidden, top*perRow, s)
	m.reviewScrollTo(hidden - offset)
}

func (m *OS) reviewScrollTo(top int) {
	r := &m.review
	rows := m.reviewRows(m.reviewRowsWidth())
	page := max(r.pageRows, 1)
	if len(rows) == 0 {
		return
	}
	r.listFocus = false
	r.scroll = min(max(top, 0), max(len(rows)-page, 0))
	if r.cursor < r.scroll {
		r.cursor = reviewStep(rows, r.scroll, 0)
		if r.cursor < r.scroll {
			r.cursor = reviewStep(rows, r.cursor, 1)
		}
	}
	if last := min(r.scroll+page-1, len(rows)-1); r.cursor > last {
		r.cursor = reviewNoteStart(rows, last)
	}
}

func (m *OS) reviewBarCells(x, total, rows int, pal *chromekit.Palette) []string {
	r := &m.review
	out := make([]string, rows)
	blank := reviewSpaces(1, pal.Surface)
	r.bar = reviewScrollBar{}
	if total <= rows || rows <= 0 {
		for i := range out {
			out[i] = blank
		}
		return out
	}
	s := m.reviewBarSettings()
	hidden := total - rows
	glyphs, thumbTop, thumbLen := scrollbarRows(rows, hidden, hidden-min(r.scroll, hidden), s)
	thumb := scrollbarQuietInk(pal.Surface, scrollbarQuietThumbContrast)
	track := scrollbarQuietInk(pal.Surface, scrollbarQuietTrackContrast)
	for i, gl := range glyphs {
		fg := track
		if i >= thumbTop && i < thumbTop+thumbLen {
			fg = thumb
		}
		if gl == "" {
			gl = " "
		}
		out[i] = reviewInk(gl, fg, pal.Surface)
	}
	r.bar = reviewScrollBar{shown: true, x: x, top: reviewPaneTop, rows: rows, thumbTop: thumbTop, thumbLen: thumbLen, total: total}
	return out
}

func (m *OS) reviewBarSettings() *config.Settings { return &m.Settings }

// ReviewHintKeyAt is the key of the footer hint at x, y, empty when there is
// none. A click there is that key: the input layer runs it through the
// review's own keys, so a click does what the hint says the key does.
func (m *OS) ReviewHintKeyAt(x, y int) string {
	r := &m.review
	if y != r.hintRow {
		return ""
	}
	for _, s := range r.hintHits {
		if x >= s.x0 && x < s.x1 {
			return s.key
		}
	}
	return ""
}

func reviewHintKey(h overlay.Hint) string {
	if h.Key == overlay.EnterGlyph {
		return "enter"
	}
	return h.Key
}
