package app

import (
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	kcell "tuios.dev/cell"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"
)

const pipLayerID = "pip"

const pipMargin = 1

type pipCorner int

const (
	pipBottomRight pipCorner = iota
	pipBottomLeft
	pipTopRight
	pipTopLeft
	pipTopCenter
	pipBottomCenter
)

func parsePiPCorner(s string) pipCorner {
	switch s {
	case config.PiPCornerBottomLeft:
		return pipBottomLeft
	case config.PiPCornerTopRight:
		return pipTopRight
	case config.PiPCornerTopLeft:
		return pipTopLeft
	case config.PiPCornerTopCenter:
		return pipTopCenter
	case config.PiPCornerBottomCenter:
		return pipBottomCenter
	}
	return pipBottomRight
}

func pipCornerOrder(preferred pipCorner) []pipCorner {
	switch preferred {
	case pipBottomCenter:
		return []pipCorner{pipBottomCenter, pipTopCenter, pipBottomRight, pipBottomLeft, pipTopRight, pipTopLeft}
	case pipTopCenter:
		return []pipCorner{pipTopCenter, pipBottomCenter, pipTopRight, pipTopLeft, pipBottomRight, pipBottomLeft}
	}
	mirrorX := map[pipCorner]pipCorner{pipBottomRight: pipBottomLeft, pipBottomLeft: pipBottomRight, pipTopRight: pipTopLeft, pipTopLeft: pipTopRight}
	mirrorY := map[pipCorner]pipCorner{pipBottomRight: pipTopRight, pipBottomLeft: pipTopLeft, pipTopRight: pipBottomRight, pipTopLeft: pipBottomLeft}
	return []pipCorner{preferred, mirrorX[preferred], mirrorY[preferred], mirrorY[mirrorX[preferred]]}
}

func pipBox(region image.Rectangle, w, h int, c pipCorner) (image.Rectangle, bool) {
	w = min(w, region.Dx()-2*pipMargin)
	h = min(h, region.Dy()-2*pipMargin)
	if w < config.PiPMinWidth || h < config.PiPMinHeight {
		return image.Rectangle{}, false
	}
	x := region.Max.X - pipMargin - w
	y := region.Max.Y - pipMargin - h
	switch c {
	case pipBottomLeft, pipTopLeft:
		x = region.Min.X + pipMargin
	case pipTopCenter, pipBottomCenter:
		x = region.Min.X + (region.Dx()-w)/2
	}
	if c == pipTopRight || c == pipTopLeft || c == pipTopCenter {
		y = region.Min.Y + pipMargin
	}
	return image.Rect(x, y, x+w, y+h), true
}

func pipChooseCorner(region image.Rectangle, w, h int, current, preferred pipCorner, clear image.Rectangle) (pipCorner, bool) {
	holds := func(c pipCorner) bool {
		box, ok := pipBox(region, w, h, c)
		return !ok || box.Overlaps(clear)
	}
	if !holds(current) {
		return current, true
	}
	for _, c := range pipCornerOrder(preferred) {
		if c != current && !holds(c) {
			return c, true
		}
	}
	return current, false
}

type pipState struct {
	windowID   string
	corner     pipCorner
	from       string
	dirty      bool
	body       string
	cols, rows int
	view       image.Point
	viewSet    bool
	box        string
	boxKey     string
	rect       image.Rectangle
	occluder   []cellRect
	layer      *lipgloss.Layer
	splice     pipSplicer
	closedNote string
}

// PiPWindowID is the pane pinned as the picture-in-picture view, or "".
func (m *OS) PiPWindowID() string { return m.pip.windowID }

func (m *OS) pipSource() *terminal.Window {
	if m.pip.windowID == "" {
		return nil
	}
	if i := m.windowIndexByID(m.pip.windowID); i >= 0 {
		return m.Windows[i]
	}
	return nil
}

func (m *OS) pipWanted() bool {
	src := m.pipSource()
	if src == nil || src.Terminal == nil {
		return false
	}
	focused := m.FocusedWindow >= 0 && m.FocusedWindow < len(m.Windows) && m.Windows[m.FocusedWindow] == src
	onScreen := src.Workspace == m.CurrentWorkspace && !src.Minimized
	return !focused || !onScreen
}

func (m *OS) pipConfig() config.PiPConfig {
	if m.UserConfig == nil {
		return config.PiPConfig{}
	}
	return m.UserConfig.PiP
}

func (m *OS) pipRegion() image.Rectangle {
	view := m.viewReserve()
	x, y := view.Left, view.Top
	return image.Rect(x, y, x+m.ViewContentWidth(), y+m.ViewUsableHeight())
}

func (m *OS) pipKeepClear() image.Rectangle {
	cur, _ := m.viewCursor()
	return m.pipKeepClearAt(cur)
}

func (m *OS) pipKeepClearAt(c *tea.Cursor) image.Rectangle {
	if c == nil {
		return image.Rectangle{}
	}
	left := c.X
	if w := m.GetFocusedWindow(); w != nil {
		left, _ = m.sessionView.toScreen(w.X, 0)
		if !w.Tiled {
			left++
		}
		left = min(left, c.X)
	}
	return image.Rect(left, c.Y, c.X+1, c.Y+1)
}

func (m *OS) pipCoversCursor(c *tea.Cursor) bool {
	if m.pip.rect.Empty() || c == nil {
		return false
	}
	return m.pip.rect.Overlaps(m.pipKeepClearAt(c))
}

// PinPiP pins the pane with this id as the picture-in-picture view, in place
// of any pane pinned before.
func (m *OS) PinPiP(windowID string) error {
	i := m.windowIndexByID(windowID)
	if i < 0 {
		return errfmt.Errorf("no pane has the id %s", windowID)
	}
	if prev := m.pipSource(); prev != nil && prev.ID != windowID {
		m.UnpinPiP()
	}
	w := m.Windows[i]
	m.pip.windowID = w.ID
	m.pip.dirty = true
	m.pip.view, m.pip.viewSet = image.Point{}, false
	m.pip.box, m.pip.boxKey = "", ""
	if m.IsDaemonSession && w.DaemonMode && w.PTYID != "" && !m.SubscribedPTYs[w.PTYID] {
		m.primePaneFromDaemon(w)
	}
	m.cachedViewContent = ""
	return nil
}

// UnpinPiP takes the view away. It is a no-op when nothing is pinned.
func (m *OS) UnpinPiP() {
	src := m.pipSource()
	m.pip = pipState{occluder: m.pip.occluder[:0]}
	m.cachedViewContent = ""
	if src != nil && m.IsDaemonSession && src.DaemonMode && src.Workspace != m.CurrentWorkspace {
		m.unsubscribeFromPTY(src)
	}
}

func (m *OS) pipKeepsStream(w *terminal.Window) bool {
	return w != nil && m.pip.windowID != "" && w.ID == m.pip.windowID
}

// TogglePiP is the toggle_pip key and the palette row. With nothing pinned it
// pins the focused pane. With a pane pinned it unpins it, whichever pane has
// the focus, so the key that put the view up takes it down from anywhere.
func (m *OS) TogglePiP() {
	if src := m.pipSource(); src != nil {
		name := pipPaneName(src)
		m.UnpinPiP()
		m.ShowNotification(fmt.Sprintf("Unpinned %s.", name), "info", m.Settings.NotificationDuration)
		return
	}
	if m.FocusedWindow < 0 || m.FocusedWindow >= len(m.Windows) {
		m.ShowNotification("No pane has the focus. Focus a pane to pin it.", "info", m.Settings.NotificationDuration)
		return
	}
	w := m.Windows[m.FocusedWindow]
	if err := m.PinPiP(w.ID); err != nil {
		m.ShowNotification(err.Error(), "error", m.Settings.NotificationDuration)
		return
	}
	m.ShowNotification(fmt.Sprintf("Pinned %s. Focus another pane to see it in the corner.", pipPaneName(w)),
		"info", m.Settings.NotificationDuration)
}

// SetPiP is the pip verb on this client. window is the pane to pin, "" for
// the focused one. A pane that is already pinned is unpinned, so the verb
// toggles the way the key does. off unpins whatever is pinned.
func (m *OS) SetPiP(window string, off bool) (pinned bool, windowID string, err error) {
	if off {
		m.UnpinPiP()
		return false, "", nil
	}
	if window == "" {
		if m.FocusedWindow < 0 || m.FocusedWindow >= len(m.Windows) {
			return false, "", errfmt.Errorf("no pane has the focus, so name the pane to pin")
		}
		window = m.Windows[m.FocusedWindow].ID
	}
	if window == m.pip.windowID {
		m.UnpinPiP()
		return false, "", nil
	}
	if err := m.PinPiP(window); err != nil {
		return false, "", err
	}
	return true, window, nil
}

func (m *OS) pipSourceClosed(w *terminal.Window) {
	if w == nil || m.pip.windowID == "" || w.ID != m.pip.windowID {
		return
	}
	note := fmt.Sprintf("%s closed. The picture-in-picture view is off.", pipPaneName(w))
	m.pip = pipState{occluder: m.pip.occluder[:0]}
	m.cachedViewContent = ""
	if m.applyingPeerSync {
		m.pip.closedNote = note
		return
	}
	m.ShowNotification(note, "info", m.Settings.NotificationDuration)
}

func (m *OS) flushPiPNote() {
	if note := m.pip.closedNote; note != "" {
		m.pip.closedNote = ""
		m.ShowNotification(note, "info", m.Settings.NotificationDuration)
	}
}

// PiPAt reports whether the cell at x, y is on the view as it was last drawn.
func (m *OS) PiPAt(x, y int) bool {
	x, y = m.ScreenPoint(x, y)
	return m.pip.windowID != "" && image.Pt(x, y).In(m.pip.rect)
}

// JumpToPiP focuses the pinned pane: it switches to the pane's workspace,
// restores it when it is minimised, and shows its group when it is a scratch
// pane (FocusWindow does the switch). The view then is not drawn,
// because its pane has the focus. It reports whether there was a pane to go
// to.
func (m *OS) JumpToPiP() bool {
	i := m.windowIndexByID(m.pip.windowID)
	if i < 0 {
		return false
	}
	w := m.Windows[i]
	if w.Minimized {
		if w.Workspace != m.CurrentWorkspace {
			m.FocusWindow(i)
		}
		m.RestoreWindow(i)
		if i = m.windowIndexByID(w.ID); i < 0 {
			return false
		}
	}
	m.FocusWindow(i)
	if i = m.windowIndexByID(w.ID); i >= 0 {
		m.Windows[i].MinimizeHighlightUntil = time.Now().Add(time.Second)
	}
	m.MarkAllDirty()
	return true
}

func pipPaneName(w *terminal.Window) string {
	if w.CustomName != "" {
		return printableTitle(w.CustomName)
	}
	if t := w.Title(); t != "" && !isDefaultTitle(t, w.ID) {
		return printableTitle(t)
	}
	return "pane " + shortID(w.ID)
}

func (m *OS) renderPiP() *lipgloss.Layer {
	m.pip.rect = image.Rectangle{}
	if !m.pipWanted() {
		return nil
	}
	src := m.pipSource()
	cfg := m.pipConfig()
	region := m.pipRegion()
	w, h := cfg.SizeIn(region.Dx(), region.Dy())
	preferred := cfg.CornerName()
	if m.pip.from != preferred {
		m.pip.from = preferred
		m.pip.corner = parsePiPCorner(preferred)
	}
	corner, ok := pipChooseCorner(region, w, h, m.pip.corner, parsePiPCorner(preferred), m.pipKeepClear())
	if !ok {
		return nil
	}
	m.pip.corner = corner
	box, _ := pipBox(region, w, h, corner)

	cols, rows := box.Dx()-2, box.Dy()-2
	m.pipReadBody(src, cols, rows)

	pal := theme.UI()
	state, seen := m.railAgentState(src.ID, src.AgentState, src.AgentCompletionSeq)
	name := pipPaneName(src)
	key := fmt.Sprintf("%d:%d:%s:%s:%t:%d:%t", box.Dx(), box.Dy(), name, state, seen, src.AgentSubagents, chromekit.UseASCII())
	if m.pip.box == "" || m.pip.boxKey != key {
		m.pip.box = pipFrame(m.pip.body, cols, rows, name, state, seen, src.AgentSubagents, pal)
		m.pip.boxKey = key
	}
	m.pip.rect = box
	if l := m.pip.layer; l == nil || l.GetContent() != m.pip.box || l.GetX() != box.Min.X || l.GetY() != box.Min.Y {
		m.pip.layer = lipgloss.NewLayer(m.pip.box).X(box.Min.X).Y(box.Min.Y).Z(config.ZIndexPiP).ID(pipLayerID)
	}
	return m.pip.layer
}

func (m *OS) pipReadBody(src *terminal.Window, cols, rows int) {
	if !m.pip.dirty && m.pip.body != "" && m.pip.cols == cols && m.pip.rows == rows {
		return
	}
	if !src.TryRLockIO() {
		return
	}
	body := ""
	if src.Terminal != nil {
		top, left := pipFollow(src.Terminal, cols, rows, m.pip.view, m.pip.viewSet)
		_, end := pipTail(src.Terminal, rows)
		body = pipCellsAt(src.Terminal, cols, rows, top, max(end, top+rows-1), left)
		m.pip.view, m.pip.viewSet = image.Pt(left, top), true
	}
	src.RUnlockIO()
	if body != m.pip.body {
		m.pip.boxKey = ""
	}
	m.pip.body, m.pip.cols, m.pip.rows = body, cols, rows
	m.pip.dirty = false
}

type pipScreen interface {
	Width() int
	Height() int
	CellAt(x, y int) *uv.Cell
	CursorPosition() uv.Position
	IsCursorHidden() bool
}

func pipCells(scr pipScreen, cols, rows int) string {
	start, end := pipTail(scr, rows)
	return pipCellsAt(scr, cols, rows, start, end, 0)
}

func pipTail(scr pipScreen, rows int) (start, end int) {
	sw, sh := scr.Width(), scr.Height()
	if rows <= 0 || sw <= 0 || sh <= 0 {
		return 0, -1
	}
	end = min(scr.CursorPosition().Y, sh-1)
	for y := sh - 1; y > end; y-- {
		if pipRowHasText(scr, y, sw) {
			end = y
			break
		}
	}
	end = max(end, min(rows, sh)-1)
	return max(0, end-rows+1), end
}

func pipFollow(scr pipScreen, cols, rows int, last image.Point, placed bool) (top, left int) {
	start, _ := pipTail(scr, rows)
	sw, sh := scr.Width(), scr.Height()
	if scr.IsCursorHidden() {
		if !placed {
			return start, 0
		}
		return max(0, min(last.Y, sh-rows)), max(0, min(last.X, sw-cols))
	}
	cur := scr.CursorPosition()
	cy, cx := max(0, min(cur.Y, sh-1)), max(0, min(cur.X, sw-1))
	in := func(pos, first, n int) bool { return pos >= first && pos < first+n }
	follow := func(pos, n, total, last int) int {
		first := pos - n/2
		if placed {
			first = last
			if pos < last {
				first = pos
			} else if pos >= last+n {
				first = pos - n + 1
			}
		}
		return max(0, min(first, total-n))
	}
	switch {
	case placed && in(cy, last.Y, rows) && last.Y+rows <= max(sh, rows):
		top = last.Y
	case in(cy, start, rows):
		top = start
	default:
		top = follow(cy, rows, sh, last.Y)
	}
	if !in(cx, 0, cols) {
		placed = true
		left = follow(cx, cols, sw, last.X)
	}
	return top, left
}

func pipCellsAt(scr pipScreen, cols, rows, start, end, left int) string {
	sw, sh := scr.Width(), scr.Height()
	if cols <= 0 || rows <= 0 || sw <= 0 || sh <= 0 {
		return ""
	}

	var b strings.Builder
	line := make(uv.Line, cols)
	for i := range rows {
		if i > 0 {
			b.WriteByte('\n')
		}
		y := start + i
		for x := range cols {
			line[x] = uv.EmptyCell
			if y > end || y >= sh || left+x >= sw {
				continue
			}
			c := scr.CellAt(left+x, y)
			if c == nil {
				continue
			}
			cell := *c
			cell.Link = uv.Link{}
			switch {
			case cell.Width > 1 && x+cell.Width > cols:
				cell = uv.EmptyCell
			case vt.IsKittyPlaceholder(cell.Content):
				cell = uv.EmptyCell
			case x == 0 && left > 0 && cell.Width == 0:
				cell = uv.EmptyCell
			}
			line[x] = cell
		}
		b.WriteString(line.Render())
	}
	return b.String()
}

func pipRowHasText(scr pipScreen, y, w int) bool {
	for x := range w {
		c := scr.CellAt(x, y)
		if c != nil && !c.IsZero() && !c.Equal(&uv.EmptyCell) && c.Content != " " && c.Content != "" {
			return true
		}
		if c != nil && !c.Style.IsZero() && c.Style.Bg != nil {
			return true
		}
	}
	return false
}

func pipFrame(body string, cols, rows int, name, state string, seen bool, running int, pal chromekit.Palette) string {
	tl, tr, bl, br, hz, vl := "╭", "╮", "╰", "╯", "─", "│"
	if chromekit.UseASCII() {
		tl, tr, bl, br, hz, vl = "+", "+", "+", "+", "-", "|"
	}
	edge := lipgloss.NewStyle().Foreground(pal.Accent)

	glyph, glyphColor := agentMark(state, seen, running, pal)
	mark := ""
	if glyph != "" {
		mark = lipgloss.NewStyle().Foreground(glyphColor).Bold(sidebarAttention(state)).Render(" " + glyph)
	}
	tail := "…"
	if chromekit.UseASCII() {
		tail = "."
	}
	title := ""
	if room := cols - 1 - lipgloss.Width(mark) - 2; room >= 1 {
		title = mark + lipgloss.NewStyle().Foreground(pal.Fg).Bold(true).Render(" "+ansi.Truncate(name, room, tail)+" ")
	}
	tw := lipgloss.Width(title)

	var b strings.Builder
	b.WriteString(edge.Render(tl + hz))
	b.WriteString(title)
	b.WriteString(edge.Render(strings.Repeat(hz, max(cols-1-tw, 0)) + tr))
	lines := strings.Split(body, "\n")
	left, right := edge.Render(vl), edge.Render(vl)
	for i := range rows {
		b.WriteByte('\n')
		b.WriteString(left)
		row := ""
		if i < len(lines) {
			row = lines[i]
		}
		b.WriteString(row)
		if pad := cols - ansi.StringWidth(row); pad > 0 {
			b.WriteString(strings.Repeat(" ", pad))
		}
		b.WriteString(right)
	}
	b.WriteByte('\n')
	b.WriteString(edge.Render(bl + strings.Repeat(hz, cols) + br))
	return b.String()
}

type pipSplicer struct {
	tab         *kcell.Table
	rows, cells *kcell.Buffer
	line        cellconv.Renderer
}

func (p *pipSplicer) use() {
	if p.tab == nil {
		p.tab = kcell.NewTable()
		p.rows, p.cells = kcell.NewBuffer(0, 0, p.tab), kcell.NewBuffer(0, 0, p.tab)
	}
	if p.tab.Full() || p.tab.Styles() > ckMaxStyles {
		p.tab.Reset()
	}
}

func pipSplice(frame, box string, x, y, w, width int, sp *pipSplicer) string {
	lines := strings.Split(frame, "\n")
	boxLines := strings.Split(box, "\n")
	parsed := false
	for i, bl := range boxLines {
		row := y + i
		if row < 0 || row >= len(lines) {
			continue
		}
		line := lines[row]
		lineW := max(width, x+w)
		left, right := ansi.Cut(line, 0, x), ansi.Cut(line, x+w, lineW)
		if ansi.StringWidth(left) == x && ansi.StringWidth(right) == lineW-x-w {
			lines[row] = left + ansi.ResetStyle + ansi.ResetHyperlink() + bl + ansi.ResetStyle + right
			continue
		}
		if !parsed {
			sp.use()
			sp.cells.Resize(w, len(boxLines))
			sp.cells.Clear()
			sp.cells.Parse(0, 0, box, 0)
			parsed = true
		}
		rows := sp.rows
		rows.Resize(lineW, 1)
		rows.Clear()
		rows.Parse(0, 0, line, 0)
		src := sp.cells.Row(i)
		for col := range w {
			rows.Set(x+col, 0, kcell.Blank)
		}
		for col := range w {
			if c := src[col]; c != (kcell.Cell{}) {
				rows.Set(x+col, 0, c)
			}
		}
		lines[row] = string(sp.line.AppendLine(nil, sp.tab, rows.Row(0)))
	}
	return strings.Join(lines, "\n")
}

func (m *OS) pipOccluders(rects []cellRect) []cellRect {
	if m.pip.rect.Empty() {
		return rects
	}
	r := m.pip.rect
	if rects == nil {
		m.pip.occluder = append(m.pip.occluder[:0], cellRect{r.Min.X, r.Min.Y, r.Dx(), r.Dy()})
		return m.pip.occluder
	}
	return append(rects, cellRect{r.Min.X, r.Min.Y, r.Dx(), r.Dy()})
}
