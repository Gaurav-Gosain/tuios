package app

import (
	"fmt"
	"image"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"
)

type markStyles struct {
	markInputs
	selection lipgloss.Style
	search    lipgloss.Style
	match     lipgloss.Style
	cursor    lipgloss.Style
}

type markInputs struct {
	gen, hostGen                uint64
	depth                       chromekit.Depth
	selBg, selFg                string
	selBold                     bool
	searchBg, searchFg, matchBg string
	matchFg, cursorBg, cursorFg string
}

func markStyle(bg, fg string, bold bool) lipgloss.Style {
	st := lipgloss.NewStyle()
	if bg != "" {
		st = st.Background(configInk(bg))
	}
	if fg != "" {
		st = st.Foreground(configInk(fg))
	}
	return st.Bold(bold)
}

func (m *OS) marks() *markStyles {
	s := &m.Settings
	in := markInputs{
		gen: theme.Generation(), hostGen: m.host.gen, depth: theme.Depth(),
		selBg: s.SelectionBg, selFg: s.SelectionFg, selBold: s.SelectionBold,
		searchBg: s.SearchBg, searchFg: s.SearchFg, matchBg: s.MatchBg, matchFg: s.MatchFg,
		cursorBg: s.CopyCursorBg, cursorFg: s.CopyCursorFg,
	}
	if c := m.markStyleCache; c != nil && c.markInputs == in {
		return c
	}
	m.markStyleCache = &markStyles{
		markInputs: in,
		selection:  m.readableMarkStyle(s.SelectionBg, s.SelectionFg, s.SelectionBold),
		search:     markStyle(s.SearchBg, s.SearchFg, false),
		match:      markStyle(s.MatchBg, s.MatchFg, true),
		cursor:     m.readableMarkStyle(s.CopyCursorBg, s.CopyCursorFg, true),
	}
	return m.markStyleCache
}

func (m *OS) readableMarkStyle(background, foreground string, bold bool) lipgloss.Style {
	st := markStyle(background, foreground, bold)
	if foreground != "" {
		return st
	}
	bg := theme.ConfigColor(background)
	if bg == nil {
		return st
	}
	ink := theme.TerminalFg()
	if theme.Current() == nil && m.host.fg != nil {
		ink = m.host.fg
	}
	if chromekit.ContrastRatio(chromekit.Shown(ink), chromekit.Shown(bg)) >= chromekit.ContrastFloor {
		return st
	}
	return st.Foreground(chromekit.Readable(ink, bg))
}

func linkHoverStyle() lipgloss.Style {
	return foregroundStyle(theme.LinkHover()).Underline(true)
}

func isBlankRender(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == 0x1b:
			i++
			for i < len(s) && !((s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= 'a' && s[i] <= 'z')) {
				i++
			}
		case c == ' ', c == '\n', c == '\r', c == '\t':
		default:
			return false
		}
	}
	return true
}

func cacheRender(window *terminal.Window, content string, cols, rows, dim int) {
	if isBlankRender(content) {
		window.KeepLastFrame(content, cols, rows, dim)
		return
	}
	window.CachedContent = content
	window.CachedContentCols, window.CachedContentRows = cols, rows
	window.SetCachedContentDim(dim)
	window.KeepLastFrame(content, cols, rows, dim)
	if window.Terminal == nil || !window.Terminal.IsSyncActive() {
		window.SyncHoldContent = content
		window.ResetSyncHold()
	}
	window.ContentDirty = false
}

type cellGrid interface {
	CellAt(x, y int) *uv.Cell
}

type cellIntoGrid interface {
	CellInto(x, y int, dst *uv.Cell) bool
}

type mainCellIntoGrid interface {
	MainCellInto(x, y int, dst *uv.Cell) bool
}

func readGridCell(grid cellGrid, ci cellIntoGrid, x, y int, scratch *uv.Cell) *uv.Cell {
	if ci != nil {
		if !ci.CellInto(x, y, scratch) {
			return nil
		}
		return scratch
	}
	return grid.CellAt(x, y)
}

func gridFillsEveryRow(grid cellGrid, w, h int) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	if fr, ok := grid.(interface{ FillsEveryRow(w, h int) bool }); ok {
		return fr.FillsEveryRow(w, h)
	}
	ci, _ := grid.(cellIntoGrid)
	var scratch uv.Cell
	for y := range h {
		total := 0
		for x := 0; x < w && total <= w; x++ {
			cell := readGridCell(grid, ci, x, y, &scratch)
			if cell == nil {
				return false
			}
			total += cell.Width
		}
		if total != w {
			return false
		}
	}
	return true
}

func (m *OS) renderTerminal(window *terminal.Window, isFocused bool, inTerminalMode bool) string {
	entryDirty := window.ContentDirty
	window.RenderedCols, window.RenderedRows = 0, 0

	if window.IsBeingManipulated && m.Resizing {
		out := m.renderResizeIndicator(window)
		if renderTraceEnabled {
			traceRender(window, isFocused, inTerminalMode, entryDirty, "resize-indicator", out)
		}
		return out
	}

	undimmed := isFocused || (!m.Settings.DimMultifocus && len(m.MultifocusSet) > 0 && m.MultifocusSet[window.ID])
	dim := 0
	if !undimmed {
		dim = m.Settings.DimUnfocused
	}
	if m.Mode == WindowManagementMode && m.Settings.WindowModeIndicator == "tint" && windowModeTint > dim {
		dim = windowModeTint
	}
	if m.MultiCopy != nil && m.MultiCopy.Parked[window.ID] && m.Settings.MultiCopyDim > dim {
		dim = m.Settings.MultiCopyDim
	}

	cacheUsable := window.CachedContent != "" && window.CachedContentDim() == dim

	flashing := m.copyFlash != nil && m.copyFlashFor(window.ID) != nil && m.CopyFlashActive()

	if !flashing && (window.IsBeingManipulated || !window.ContentDirty) && cacheUsable {
		window.RenderedCols, window.RenderedRows = window.CachedContentCols, window.CachedContentRows
		if renderTraceEnabled {
			traceRender(window, isFocused, inTerminalMode, entryDirty, "cache-clean", window.CachedContent)
		}
		return window.CachedContent
	}

	if m.DrawsTML(window) {
		return m.renderTML(window, dim)
	}
	if m.tmlHostTooOld(window) {
		return m.renderTMLHostTooOld(window, dim)
	}

	if window.SyncHoldContent != "" && window.Terminal != nil && window.Terminal.IsSyncActive() && window.SyncHoldFresh() {
		if renderTraceEnabled {
			traceRender(window, isFocused, inTerminalMode, entryDirty, "sync-hold", window.SyncHoldContent)
		}
		return window.SyncHoldContent
	}

	m.terminalMu.Lock()
	defer m.terminalMu.Unlock()

	if window.Terminal == nil {
		window.CachedContent = "Terminal not initialized"
		window.CachedContentCols, window.CachedContentRows = 0, 0
		window.SetCachedContentDim(dim)
		if renderTraceEnabled {
			traceRender(window, isFocused, inTerminalMode, entryDirty, "no-terminal", window.CachedContent)
		}
		return window.CachedContent
	}

	screen := window.Terminal
	if screen == nil {
		window.CachedContent = "No screen"
		window.CachedContentCols, window.CachedContentRows = 0, 0
		window.SetCachedContentDim(dim)
		if renderTraceEnabled {
			traceRender(window, isFocused, inTerminalMode, entryDirty, "no-screen", window.CachedContent)
		}
		return window.CachedContent
	}

	nativeCursor, _ := m.paneCursor()
	useRealCursor := nativeCursor != nil

	overlayOpen := m.AnyOverlayOpen()

	if !window.TryRLockIO() {
		if window.CachedContent != "" {
			window.RenderedCols, window.RenderedRows = window.CachedContentCols, window.CachedContentRows
			if renderTraceEnabled {
				traceRender(window, isFocused, inTerminalMode, entryDirty, "shed-locked", window.CachedContent)
			}
			return window.CachedContent
		}
		if last, cols, rows, ok := window.LastFrame(dim); ok {
			window.RenderedCols, window.RenderedRows = cols, rows
			if renderTraceEnabled {
				traceRender(window, isFocused, inTerminalMode, entryDirty, "shed-last-frame", last)
			}
			return last
		}
		window.RLockIO()
	}
	defer window.RUnlockIO()
	if screen.IsSyncActive() && window.SyncHoldFresh() && m.holdPaneContent(window) {
		if renderTraceEnabled {
			traceRender(window, isFocused, inTerminalMode, entryDirty, "sync-hold-locked", window.SyncHoldContent)
		}
		return window.SyncHoldContent
	}

	_, hasLinkRun := m.linkHoverFor(window)

	if !isFocused && !flashing && dim == 0 && !hasLinkRun && window.CopyMode == nil && window.ScrollbackOffset == 0 {
		rendered := screen.Render()
		cols, rows := 0, 0
		if gridFillsEveryRow(screen, screen.Width(), screen.Height()) {
			cols, rows = screen.Width(), screen.Height()
		}
		cacheRender(window, rendered, cols, rows, dim)
		window.RenderedCols, window.RenderedRows = cols, rows
		if renderTraceEnabled {
			traceRender(window, isFocused, inTerminalMode, entryDirty, "fast-unfocused", rendered)
		}
		return rendered
	}

	contentW, contentH := window.ContentWidth(), window.ContentHeight()
	n, cols := min(contentH, screen.Height()), min(contentW, screen.Width())
	if n <= 0 || cols <= 0 {
		cacheRender(window, "", 0, 0, dim)
		return ""
	}
	d := directPane{w: window, view: true, dim: dim,
		fake: !useRealCursor && !m.Resizing && !overlayOpen && isFocused && inTerminalMode && !window.InCopyMode() && !screen.IsCursorHidden()}
	content := m.paneTextOf(&d, screen, n, cols)

	rcols, rrows := 0, 0
	if cols == contentW && n == contentH {
		rcols, rrows = cols, n
	}
	window.RenderedCols, window.RenderedRows = rcols, rrows
	if !flashing {
		cacheRender(window, content, rcols, rrows, dim)
	}
	if renderTraceEnabled {
		traceRender(window, isFocused, inTerminalMode, entryDirty, "slow", content)
	}
	return content
}

func (m *OS) renderResizeIndicator(window *terminal.Window) string {
	termWidth := window.ContentWidth()
	termHeight := window.ContentHeight()

	resizeMsg := fmt.Sprintf("Resizing... %dx%d", termWidth, termHeight)

	var builder strings.Builder

	centerY := termHeight / 2
	centerX := max((termWidth-len(resizeMsg))/2, 0)

	for y := range termHeight {
		for x := range termWidth {
			if y == centerY && x >= centerX && x < centerX+len(resizeMsg) {
				msgIdx := x - centerX
				if msgIdx < len(resizeMsg) {
					builder.WriteRune(rune(resizeMsg[msgIdx]))
				} else {
					builder.WriteRune(' ')
				}
			} else {
				builder.WriteRune(' ')
			}
		}

		if y < termHeight-1 {
			builder.WriteRune('\n')
		}
	}

	return builder.String()
}

type paneTextScratch struct {
	tab    *kcell.Table
	canvas *frameCanvas
	pd     paneDraw
	r      frameRenderer
	parsed textRows
}

type textRows struct{ b *kcell.Buffer }

func (t *textRows) RowStamp(int) vt.RowStamp { return vt.RowStamp{} }

func (t *textRows) RowInto(dst []kcell.Cell, y int, _ *kcell.Table, _ *vt.RowMap) bool {
	if y < 0 || y >= t.b.H {
		return false
	}
	copy(dst, t.b.Row(y))
	return true
}

func (m *OS) paneTextOf(d *directPane, screen vt.Terminal, n, cols int) string {
	s := &m.textPane
	if s.tab == nil || s.tab.Styles() > maxFrameStyles || s.tab.Full() {
		*s = paneTextScratch{tab: kcell.NewTable()}
	}
	if s.canvas == nil {
		s.canvas = newFrameCanvas(s.tab, &m.frameFx, cols, n)
	} else {
		s.canvas.Resize(cols, n)
	}
	st, ok := screen.(rowStamper)
	if !ok {
		if s.parsed.b == nil {
			s.parsed.b = kcell.NewBuffer(cols, n, s.tab)
		} else {
			s.parsed.b.Resize(cols, n)
		}
		s.parsed.b.Clear()
		for y, line := range strings.SplitN(screen.Render(), "\n", n) {
			s.parsed.b.Parse(0, y, line, 0)
		}
		st = &s.parsed
	}
	if d.dim > 0 {
		fg, bg, pal, t, text := m.paneDimParams(d.dim)
		s.pd.dim.set(s.tab, fg, bg, pal, t, text)
	}
	m.viewPaneRows(s.canvas, d, &s.pd, st, image.Rect(0, 0, cols, n), n, cols, nil)
	if s.r.line.Link == nil {
		s.r.line.Link = vt.SetHostHyperlink
	}
	out := s.r.out[:0]
	for y := range n {
		row := s.canvas.Row(y)
		if last := &row[cols-1]; last.Width > 1 {
			*last = kcell.Blank
		}
		out = s.r.line.AppendLine(out, s.tab, row)
		if y < n-1 {
			out = append(out, '\n')
		}
	}
	s.r.out = out
	return string(out)
}
