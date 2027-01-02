package layout

import (
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// ScrollColumn represents a column in the scrolling layout.
// Each column contains one or more windows stacked vertically.
type ScrollColumn struct {
	WindowIDs  []int   // Windows stacked in this column
	Proportion float64 // Width as proportion of screen (0.0-1.0), 0 = default
	FixedWidth int     // Fixed width in cells (0 = use proportion)
	// Active is the index in WindowIDs of the window this column is focused on,
	// which is the window focus lands on when the column is focused.
	//
	// A column remembers it, so stepping away from a column and back returns
	// to the window that was focused there, as niri does. Without it, focusing
	// a column would always focus its top window.
	Active int
}

func (c *ScrollColumn) activeID() int {
	if len(c.WindowIDs) == 0 {
		return -1
	}
	return c.WindowIDs[c.clampActive()]
}

func (c *ScrollColumn) clampActive() int {
	if c.Active < 0 {
		c.Active = 0
	}
	if c.Active >= len(c.WindowIDs) {
		c.Active = max(len(c.WindowIDs)-1, 0)
	}
	return c.Active
}

// ScrollingLayout manages the scrollable tiling strip.
type ScrollingLayout struct {
	Columns      []ScrollColumn
	FocusedCol   int       // Index of the focused column
	ViewportX    int       // Scroll offset in cells
	DefaultWidth float64   // Default column width proportion (e.g., 0.5)
	PresetWidths []float64 // Preset width proportions to cycle through
	// Gap is the cells of empty ground kept between neighbouring columns, and
	// between windows stacked inside one column. It is appearance.gap, set by
	// the caller on every access (see OS.GetOrCreateScrollingLayout) because it
	// is session state that a peer client can move mid-session.
	//
	// The strip's panes always draw their own borders, so this is ground and
	// never a divider: there is no separator overlay in scrolling mode for a
	// wider gap to thicken.
	Gap int
	// MaxProportion is the widest a column may be, as a share of the screen.
	// Zero reads as nine tenths, which is where the next column stops peeking
	// in at the edge. It is appearance.scroll_column_max, set by the caller on
	// every access for the same reason Gap is.
	MaxProportion float64
	// ZoomedCol is the column holding the workspace's zoomed pane, or -1 for
	// none, and ZoomProportion is the share of the screen it is given while it
	// holds it. Together they are what a zoom means on the strip: one column
	// widened past the cap the others are held to, with the rest of the strip
	// still running off the edges. Set by the caller alongside Gap.
	ZoomedCol      int
	ZoomProportion float64
	// ZoomPeek is the cells the zoomed column leaves on each side of itself for
	// its neighbours. It caps the zoomed width and is the margin the viewport
	// keeps around that column. Zero asks for neither. Set by the caller
	// alongside ZoomedCol.
	ZoomPeek int
}

// DefaultPresetWidths are the widths CycleWidth steps through when
// appearance.scroll_column_presets sets none. Callers share it, so nothing may
// write to it.
var DefaultPresetWidths = []float64{0.333, 0.5, 0.55, 0.667, 0.9, 1.0}

// NewScrollingLayout creates a new scrolling layout with sensible defaults.
func NewScrollingLayout() *ScrollingLayout {
	return &ScrollingLayout{
		DefaultWidth: 0.55,
		PresetWidths: DefaultPresetWidths,
		ZoomedCol:    -1,
	}
}

// AddColumn inserts a new column after the focused column and focuses it.
func (s *ScrollingLayout) AddColumn(windowID int) {
	col := ScrollColumn{
		WindowIDs: []int{windowID},
	}

	insertIdx := len(s.Columns)
	if len(s.Columns) > 0 && s.FocusedCol < len(s.Columns)-1 {
		insertIdx = s.FocusedCol + 1
		s.Columns = append(s.Columns, ScrollColumn{})
		copy(s.Columns[insertIdx+1:], s.Columns[insertIdx:])
		s.Columns[insertIdx] = col
	} else {
		s.Columns = append(s.Columns, col)
	}

	s.FocusedCol = insertIdx
}

// RemoveWindow removes a window from the layout.
// If the column becomes empty, it's removed and focus shifts LEFT.
func (s *ScrollingLayout) RemoveWindow(windowID int) {
	for i := range s.Columns {
		for j, id := range s.Columns[i].WindowIDs {
			if id == windowID {
				s.Columns[i].WindowIDs = append(
					s.Columns[i].WindowIDs[:j],
					s.Columns[i].WindowIDs[j+1:]...,
				)
				if j < s.Columns[i].Active {
					s.Columns[i].Active--
				}
				s.Columns[i].clampActive()
				if len(s.Columns[i].WindowIDs) == 0 {
					removedIdx := i
					s.Columns = append(s.Columns[:i], s.Columns[i+1:]...)
					if s.FocusedCol >= removedIdx && s.FocusedCol > 0 {
						s.FocusedCol--
					}
					if s.FocusedCol >= len(s.Columns) && len(s.Columns) > 0 {
						s.FocusedCol = len(s.Columns) - 1
					}
				}
				return
			}
		}
	}
}

// FocusLeft moves focus to the column to the left.
func (s *ScrollingLayout) FocusLeft() {
	if s.FocusedCol > 0 {
		s.FocusedCol--
	}
}

// FocusRight moves focus to the column to the right.
func (s *ScrollingLayout) FocusRight() {
	if s.FocusedCol < len(s.Columns)-1 {
		s.FocusedCol++
	}
}

// MoveColumnLeft swaps the focused column with the one to its left.
func (s *ScrollingLayout) MoveColumnLeft() {
	if s.FocusedCol > 0 {
		s.Columns[s.FocusedCol], s.Columns[s.FocusedCol-1] =
			s.Columns[s.FocusedCol-1], s.Columns[s.FocusedCol]
		s.FocusedCol--
	}
}

// MoveColumnRight swaps the focused column with the one to its right.
func (s *ScrollingLayout) MoveColumnRight() {
	if s.FocusedCol < len(s.Columns)-1 {
		s.Columns[s.FocusedCol], s.Columns[s.FocusedCol+1] =
			s.Columns[s.FocusedCol+1], s.Columns[s.FocusedCol]
		s.FocusedCol++
	}
}

// CycleWidth cycles the focused column through preset widths.
//
// Presets above the ceiling are skipped, so the cycle never offers a width the
// strip will cap. A default ceiling reaches the 0.9 preset (the cap is 0.9, so
// 1.0 would resolve to 0.9 anyway); a raised ceiling adds it to the chain.
func (s *ScrollingLayout) CycleWidth() {
	if s.FocusedCol < 0 || s.FocusedCol >= len(s.Columns) || len(s.PresetWidths) == 0 {
		return
	}
	col := &s.Columns[s.FocusedCol]
	current := col.Proportion
	if current == 0 {
		current = s.DefaultWidth
	}
	col.FixedWidth = 0

	ceiling := s.Ceiling()
	for i, w := range s.PresetWidths {
		if w > ceiling+0.01 {
			continue
		}
		if w > current+0.01 {
			col.Proportion = s.PresetWidths[i]
			return
		}
	}
	col.Proportion = s.PresetWidths[0]
}

// MaximizeColumn widens the focused column to the configured ceiling, the widest
// the strip will give it. The ceiling is MaxProportion, which a user setting
// (scroll_column_max) raises up to 1.0 for a full-width column. Cycling past
// 0.9 lands on the same place via the 1.0 preset.
func (s *ScrollingLayout) MaximizeColumn() {
	if s.FocusedCol < 0 || s.FocusedCol >= len(s.Columns) {
		return
	}
	col := &s.Columns[s.FocusedCol]
	col.FixedWidth = 0
	col.Proportion = s.Ceiling()
}

// ConsumeWindow moves the window from the next column into the focused column.
func (s *ScrollingLayout) ConsumeWindow() {
	if s.FocusedCol >= len(s.Columns)-1 {
		return
	}
	next := &s.Columns[s.FocusedCol+1]
	if len(next.WindowIDs) == 0 {
		return
	}
	windowID := next.activeID()
	idx := next.clampActive()
	next.WindowIDs = append(next.WindowIDs[:idx], next.WindowIDs[idx+1:]...)
	next.clampActive()

	col := &s.Columns[s.FocusedCol]
	col.WindowIDs = append(col.WindowIDs, windowID)
	col.Active = len(col.WindowIDs) - 1

	if len(next.WindowIDs) == 0 {
		s.Columns = append(s.Columns[:s.FocusedCol+1], s.Columns[s.FocusedCol+2:]...)
	}
}

// ExpelWindow moves the last window from the focused column into a new column.
func (s *ScrollingLayout) ExpelWindow() {
	if s.FocusedCol < 0 || s.FocusedCol >= len(s.Columns) {
		return
	}
	col := &s.Columns[s.FocusedCol]
	if len(col.WindowIDs) < 2 {
		return
	}
	at := col.clampActive()
	windowID := col.WindowIDs[at]
	col.WindowIDs = append(col.WindowIDs[:at], col.WindowIDs[at+1:]...)
	col.clampActive()

	newCol := ScrollColumn{WindowIDs: []int{windowID}}
	idx := s.FocusedCol + 1
	s.Columns = append(s.Columns, ScrollColumn{})
	copy(s.Columns[idx+1:], s.Columns[idx:])
	s.Columns[idx] = newCol
	s.FocusedCol = idx
}

// ResolveColumnWidth returns the width in cells for a column by index.
func (s *ScrollingLayout) ResolveColumnWidth(colIndex, screenWidth int) int {
	if colIndex < 0 || colIndex >= len(s.Columns) {
		return 0
	}
	return s.resolveWidthAt(colIndex, s.Columns[colIndex], screenWidth)
}

// MaxColumnWidth is the widest a column may be resolved to, in cells.
//
// The default cap is nine tenths of the screen. That is where the next column
// stops peeking in at the edge, which is the only thing that says the strip
// has one, and it is the right default. It is not
// somebody else's decision to make for a person who wants one column and the
// whole screen: appearance.scroll_column_max is theirs, and MaxProportion is
// how it reaches this far.
//
// Exported so the resize keys and the like-scroll cap live in one place.
func (s *ScrollingLayout) MaxColumnWidth(screenWidth int) int {
	return max(int(float64(screenWidth)*s.Ceiling()), 10)
}

// Ceiling is the widest a column may be as a share of the screen, defaulted to
// 0.9 if MaxProportion is unset or out of range.
//
// Every width calculation the strip does against the ceiling reads through
// this helper, so a Settings built by hand with a zero MaxProportion still gets
// the nine tenths the strip always showed before a user could raise it.
//
// Exported so the cycle and the maximize action can ask the strip what its
// ceiling is without re-reading the settings row.
func (s *ScrollingLayout) Ceiling() float64 {
	p := s.MaxProportion
	if p <= 0 || p > 1 {
		return 0.9
	}
	return p
}

// DefaultColumnWidth returns the width of a new default column in cells.
func (s *ScrollingLayout) DefaultColumnWidth(screenWidth int) int {
	return s.resolveWidth(ScrollColumn{}, screenWidth)
}

func (s *ScrollingLayout) resolveWidth(col ScrollColumn, screenWidth int) int {
	maxWidth := s.MaxColumnWidth(screenWidth)
	if col.FixedWidth > 0 {
		return min(col.FixedWidth, maxWidth)
	}
	proportion := col.Proportion
	if proportion <= 0 {
		proportion = s.DefaultWidth
	}
	return min(max(int(float64(screenWidth)*proportion), 10), maxWidth)
}

func (s *ScrollingLayout) resolveWidthAt(i int, col ScrollColumn, screenWidth int) int {
	if i == s.ZoomedCol && s.ZoomProportion > 0 {
		zoomed := min(max(int(float64(screenWidth)*s.ZoomProportion), 10), screenWidth)
		if s.ZoomPeek > 0 && len(s.Columns) > 1 {
			zoomed = max(min(zoomed, screenWidth-2*s.ZoomPeek), s.resolveWidth(col, screenWidth))
		}
		return zoomed
	}
	return s.resolveWidth(col, screenWidth)
}

// TotalStripWidth returns the total width of all columns in cells.
func (s *ScrollingLayout) TotalStripWidth(screenWidth int) int {
	total := 0
	for i, col := range s.Columns {
		total += s.resolveWidthAt(i, col, screenWidth)
		if i < len(s.Columns)-1 {
			total += s.Gap
		}
	}
	return total
}

func (s *ScrollingLayout) columnX(index, screenWidth int) int {
	x := 0
	for i := 0; i < index && i < len(s.Columns); i++ {
		x += s.resolveWidthAt(i, s.Columns[i], screenWidth) + s.Gap
	}
	return x
}

// ClampViewport ensures the viewport doesn't scroll past the content.
func (s *ScrollingLayout) ClampViewport(screenWidth int) {
	maxScroll := max(s.TotalStripWidth(screenWidth)-screenWidth, 0)
	if s.ViewportX < 0 {
		s.ViewportX = 0
	}
	if s.ViewportX > maxScroll {
		s.ViewportX = maxScroll
	}
}

// SnapViewport lines the viewport up on a column: its left edge goes to the
// start of a column, or to the strip's far end, so the last columns are not
// pushed back off it. dir is the way the strip was travelling. With dir 0 it
// goes to the nearest of those. With dir > 0 it goes to the nearest one at or
// past where it is, and with dir < 0 the nearest one at or before, so a step
// shorter than half a column still reaches the next one instead of sliding
// back.
func (s *ScrollingLayout) SnapViewport(screenWidth, dir int) {
	if len(s.Columns) == 0 {
		return
	}
	maxScroll := max(s.TotalStripWidth(screenWidth)-screenWidth, 0)
	best, found := 0, false
	consider := func(x int) {
		x = min(x, maxScroll)
		if (dir > 0 && x < s.ViewportX) || (dir < 0 && x > s.ViewportX) {
			return
		}
		if !found || abs(x-s.ViewportX) < abs(best-s.ViewportX) {
			best, found = x, true
		}
	}
	for i := range s.Columns {
		consider(s.columnX(i, screenWidth))
	}
	consider(maxScroll)
	if !found {
		s.SnapViewport(screenWidth, 0)
		return
	}
	s.ViewportX = best
	s.ClampViewport(screenWidth)
}

const scrollPeek = 4

func (s *ScrollingLayout) reveal(screenWidth, margin int) {
	colX := s.columnX(s.FocusedCol, screenWidth)
	colW := s.resolveWidthAt(s.FocusedCol, s.Columns[s.FocusedCol], screenWidth)

	if s.FocusedCol == s.ZoomedCol {
		margin = max(margin, s.ZoomPeek)
	}
	if colW+2*margin > screenWidth {
		margin = max((screenWidth-colW)/2, 0)
	}
	if colX-margin < s.ViewportX {
		s.ViewportX = colX - margin
	}
	if colX+colW+margin > s.ViewportX+screenWidth {
		s.ViewportX = colX + colW + margin - screenWidth
	}
	s.ClampViewport(screenWidth)
}

// EnsureFocusedVisible brings the focused column on screen if none of it is,
// and otherwise leaves the viewport where it is.
//
// The threshold is deliberately "nothing of it is visible" rather than "not all
// of it is": this runs on every retile and on every click, and a column the user
// can already see and click does not need the strip to move under them. Explicit
// keyboard navigation asks for more; that is ScrollToFocusedColumn.
func (s *ScrollingLayout) EnsureFocusedVisible(screenWidth int) {
	if s.FocusedCol < 0 || s.FocusedCol >= len(s.Columns) {
		return
	}
	colX := s.columnX(s.FocusedCol, screenWidth)
	colW := s.resolveWidthAt(s.FocusedCol, s.Columns[s.FocusedCol], screenWidth)
	if colX < s.ViewportX+screenWidth && colX+colW > s.ViewportX {
		return
	}
	s.reveal(screenWidth, 0)
}

// ScrollToFocusedColumn shows the whole focused column, with a peek of its
// neighbour beside it. Used by explicit keyboard navigation (FocusLeft/Right,
// MoveColumn, CycleWidth, ResizeColumn), where the user asked to be taken to
// this column and wants to see all of it.
func (s *ScrollingLayout) ScrollToFocusedColumn(screenWidth int) {
	if s.FocusedCol < 0 || s.FocusedCol >= len(s.Columns) {
		return
	}
	s.reveal(screenWidth, scrollPeek)
}

// PutColumn moves the column that holds window a beside the column that holds
// window b, to its right when after, and focuses it.
func (s *ScrollingLayout) PutColumn(a, b int, after bool) bool {
	i, j := s.ColumnContaining(a), s.ColumnContaining(b)
	if i < 0 || j < 0 || i == j {
		return false
	}
	col := s.Columns[i]
	s.Columns = append(s.Columns[:i], s.Columns[i+1:]...)
	if i < j {
		j--
	}
	if after {
		j++
	}
	s.Columns = sortx.Insert(s.Columns, j, col)
	s.FocusColumnContaining(a)
	return true
}

// SwapWindows exchanges two slots without moving column widths or other rows.
func (s *ScrollingLayout) SwapWindows(a, b int) bool {
	if a == b {
		return false
	}
	i, j := s.ColumnContaining(a), s.ColumnContaining(b)
	if i < 0 || j < 0 {
		return false
	}
	focus := s.GetFocusedWindowID()
	left, right := s.Columns[i].WindowIDs, s.Columns[j].WindowIDs
	left[slices.Index(left, a)], right[slices.Index(right, b)] = b, a
	if focus == a || focus == b {
		s.FocusColumnContaining(focus)
	}
	return true
}

// ColumnContaining is the index of the column holding a window, or -1.
//
// It reports without moving the focus, which is what a caller asking where a
// pane is needs: FocusColumnContaining answers the same question by changing
// the answer to a different one.
func (s *ScrollingLayout) ColumnContaining(windowID int) int {
	for i, col := range s.Columns {
		if slices.Contains(col.WindowIDs, windowID) {
			return i
		}
	}
	return -1
}

// FocusColumnContaining sets focus to the column containing the given window ID.
// Returns true if the window was found. If not found, FocusedCol is unchanged
// and the caller should avoid scrolling the viewport.
func (s *ScrollingLayout) FocusColumnContaining(windowID int) bool {
	for ci := range s.Columns {
		if at := slices.Index(s.Columns[ci].WindowIDs, windowID); at >= 0 {
			s.FocusedCol = ci
			s.Columns[ci].Active = at
			return true
		}
	}
	return false
}

// ComputePositions computes positions for ALL columns using current ViewportX.
// Pure function: does NOT modify ViewportX. Caller must call EnsureFocusedVisible
// and ClampViewport beforehand if needed.
func (s *ScrollingLayout) ComputePositions(screenWidth, usableHeight, topMargin int) map[int]Rect {
	result := make(map[int]Rect)
	if len(s.Columns) == 0 {
		return result
	}

	x := 0
	for ci, col := range s.Columns {
		colWidth := s.resolveWidthAt(ci, col, screenWidth)
		screenX := x - s.ViewportX

		windowCount := len(col.WindowIDs)
		if windowCount == 0 {
			x += colWidth + s.Gap
			continue
		}
		rows := spans(topMargin, usableHeight, windowCount, s.Gap)
		for j, winID := range col.WindowIDs {
			result[winID] = Rect{
				X: screenX,
				Y: rows[j].Pos,
				W: colWidth,
				H: rows[j].Size,
			}
		}
		x += colWidth + s.Gap
	}

	return result
}

// WindowCount returns the total number of windows across all columns.
func (s *ScrollingLayout) WindowCount() int {
	count := 0
	for _, col := range s.Columns {
		count += len(col.WindowIDs)
	}
	return count
}

// GetFocusedWindowID returns the first window ID in the focused column.
func (s *ScrollingLayout) GetFocusedWindowID() int {
	if s.FocusedCol < 0 || s.FocusedCol >= len(s.Columns) {
		return -1
	}
	return s.Columns[s.FocusedCol].activeID()
}

// HasWindow checks if a window is in the layout.
func (s *ScrollingLayout) HasWindow(windowID int) bool {
	for _, col := range s.Columns {
		if slices.Contains(col.WindowIDs, windowID) {
			return true
		}
	}
	return false
}
