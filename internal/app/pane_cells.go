package app

import (
	"image"
	"slices"
	"strings"
	"time"

	uv "github.com/charmbracelet/ultraviolet"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	kcell "tuios.dev/cell"
	"tuios.dev/vt"
)

type directPane struct {
	w      *terminal.Window
	locked bool
	held   bool
	lone   bool
	links  bool
	view   bool
	fake   bool
	dim    int
	snap   bool
}

const maxDirectPanes = 64

type paneDirect struct {
	list    []directPane
	gen     uint64
	draws   map[string]*paneDraw
	markers bool
}

type paneDraw struct {
	term   vt.Terminal
	rect   image.Rectangle
	gen    uint64
	stamps []vt.RowStamp

	snap               []kcell.Cell
	snapRows, snapCols int

	linkTerm   vt.Terminal
	linkCols   int
	linkStamps []vt.RowStamp
	links      []bool
	linkRow    []kcell.Cell
	linkMap    vt.RowMap

	rows vt.RowMap

	bare   paneLinks
	linked bool
	dim    dimCells
	dimmed int
	ground string

	viewed  bool
	viewLen []int
	deco    []bool
	marks   markCells

	box heldLayer
}

type rowStamper interface {
	RowStamp(y int) vt.RowStamp
	RowInto(dst []kcell.Cell, y int, tab *kcell.Table, m *vt.RowMap) bool
}

func (m *OS) paneDrawFor(id string) *paneDraw {
	d := &m.direct
	if d.draws == nil {
		d.draws = make(map[string]*paneDraw)
	}
	pd := d.draws[id]
	if pd == nil {
		if len(d.draws) > 2*len(m.Windows)+8 {
			m.prunePaneDraws()
		}
		pd = &paneDraw{}
		d.draws[id] = pd
	}
	return pd
}

func (m *OS) prunePaneDraws() {
	live := make(map[string]bool, len(m.Windows))
	for _, w := range m.Windows {
		live[w.ID] = true
	}
	for id := range m.direct.draws {
		if !live[id] {
			delete(m.direct.draws, id)
		}
	}
}

func (m *OS) isBlankBox(w *terminal.Window) bool {
	if w.CachedLayer == nil {
		return false
	}
	if m.directHold.box.last == w.CachedLayer {
		return true
	}
	pd := m.direct.draws[w.ID]
	return pd != nil && pd.box.last == w.CachedLayer
}

func (d *paneDirect) of(w *terminal.Window) *directPane {
	for i := range d.list {
		if d.list[i].w == w {
			return &d.list[i]
		}
	}
	return nil
}

func (d *paneDirect) release() {
	for i := range d.list {
		d.list[i].release()
	}
	clear(d.list)
	d.list = d.list[:0]
}

func (m *OS) chooseDirectPanes() {
	d := &m.direct
	d.release()
	d.gen++
	if m.screen == nil || fastPathDisabled || m.pipWanted() {
		return
	}
	if _, ok := m.loneWindow(true); ok {
		if p := m.chooseDirectPane(); p.w != nil {
			p.lone = true
			d.list = append(d.list, p)
		}
		return
	}
	if m.viewShifted() || m.sessionView.on || m.Resizing || m.InScratchView() || m.anyEffectLive() ||
		m.imagesOnScreen() || (m.KittyPassthrough != nil && m.KittyPassthrough.HasPlacements()) {
		return
	}
	if _, sliding := m.slideAt(); sliding {
		return
	}
	area := image.Rect(m.GetLeftMargin(), m.GetTopMargin(), m.GetLeftMargin()+m.GetContentWidth(), m.GetTopMargin()+m.GetUsableHeight())
	native, _ := m.paneCursor()
	for i, w := range m.Windows {
		if len(d.list) == maxDirectPanes {
			break
		}
		if w == nil || w.Workspace != m.CurrentWorkspace || w.Minimized || w.IsBeingManipulated {
			continue
		}
		if !image.Rect(w.X, w.Y, w.X+w.Width, w.Y+w.Height).In(area) {
			continue
		}
		focused := m.FocusedWindow == i
		if !m.paneDrawsCells(w, focused) {
			continue
		}
		if !w.TryRLockIO() {
			if m.hasSnap(w) {
				d.list = append(d.list, directPane{w: w, held: true, snap: true})
			}
			continue
		}
		p := directPane{w: w, locked: true, dim: m.directDim(w, focused)}
		screen := w.Terminal
		p.fake = native == nil && focused && m.Mode == TerminalMode && !m.AnyOverlayOpen() && !w.InCopyMode() && !screen.IsCursorHidden()
		if screen.Width() != w.ContentWidth() || screen.Height() != w.ContentHeight() ||
			(screen.IsSyncActive() && w.SyncHoldFresh()) {
			p.release()
			continue
		}
		p.view = p.fake || m.paneDecorated(w)
		if p.links = m.findsLinksIn(screen, w); (p.links || p.view) && !drawsRows(screen) {
			p.release()
			continue
		}
		d.list = append(d.list, p)
	}
}

func (m *OS) paneDrawsCells(w *terminal.Window, focused bool) bool {
	if w.Terminal == nil || m.DrawsTML(w) || m.tmlHostTooOld(w) {
		return false
	}
	return true
}

type paneHold struct {
	id    string
	rect  image.Rectangle
	drawn bool
	pure  bool
	saved *kcell.Buffer

	box heldLayer

	fresh time.Time
}

func (m *OS) chooseDirectPane() directPane {
	if m.screen == nil || fastPathDisabled || m.pipWanted() {
		return directPane{}
	}
	w, ok := m.loneWindow(true)
	if !ok || w.Terminal == nil || m.DrawsTML(w) {
		return directPane{}
	}
	focused := m.FocusedWindow >= 0 && m.FocusedWindow < len(m.Windows) && m.Windows[m.FocusedWindow] == w
	native, _ := m.paneCursor()
	if !w.TryRLockIO() {
		if !m.directHeld(w) {
			if m.hasSnap(w) {
				return directPane{w: w, held: true, snap: true}
			}
			return directPane{}
		}
		if time.Since(m.directHold.fresh) < m.framePeriod() || !w.StreamChunkHeld() {
			return directPane{w: w, held: true}
		}
		w.RLockIO()
	}
	d := directPane{w: w, locked: true, dim: m.directDim(w, focused)}
	screen := w.Terminal
	if screen.Width() != w.ContentWidth() || screen.Height() != w.ContentHeight() {
		d.release()
		return directPane{}
	}
	d.fake = native == nil && !m.Resizing && focused && m.Mode == TerminalMode && !m.AnyOverlayOpen() && !w.InCopyMode() && !screen.IsCursorHidden()
	d.view = d.fake || m.paneDecorated(w)
	if d.links = m.findsLinksIn(screen, w); (d.links || d.view) && !drawsRows(screen) {
		d.release()
		return directPane{}
	}
	if screen.IsSyncActive() && w.SyncHoldFresh() {
		if !m.directHeld(w) {
			d.release()
			return directPane{}
		}
		d.held = true
	}
	return d
}

func (m *OS) hasSnap(w *terminal.Window) bool {
	pd := m.direct.draws[w.ID]
	if pd == nil || pd.snap == nil || pd.term != w.Terminal || pd.ground != m.paneGround().key || w.CachedContent != "" || w.HasLastFrame() {
		return false
	}
	return m.renderCanvas != nil && pd.rect == paneContentRect(w).Intersect(m.renderCanvas.Bounds())
}

func (m *OS) holdPaneContent(w *terminal.Window) bool {
	if w.SyncHoldContent == "" && m.hasSnap(w) {
		pd := m.direct.draws[w.ID]
		buf := kcell.Buffer{W: pd.snapCols, H: pd.snapRows, Cells: pd.snap, Tab: m.renderCanvas.Tab}
		w.SyncHoldContent = m.renderCanvas.renderer.render(&buf)
	}
	return w.SyncHoldContent != ""
}

func (m *OS) directHeld(w *terminal.Window) bool {
	h := &m.directHold
	return h.drawn && h.pure && h.id == w.ID && h.rect == paneContentRect(w)
}

func (m *OS) saveHeldPane(canvas *frameCanvas, r image.Rectangle) {
	r = r.Intersect(canvas.Bounds())
	h := &m.directHold
	if h.saved == nil || h.saved.W != canvas.W || h.saved.H != canvas.H || h.saved.Tab != canvas.Tab {
		h.saved = kcell.NewBuffer(canvas.W, canvas.H, canvas.Tab)
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(h.saved.Row(y)[r.Min.X:r.Max.X], canvas.Row(y)[r.Min.X:r.Max.X])
	}
}

func (m *OS) heldSource(canvas *frameCanvas, kept bool) *kcell.Buffer {
	if kept {
		return &canvas.Buffer
	}
	return m.directHold.saved
}

func (d *directPane) release() {
	if d.locked {
		d.w.RUnlockIO()
		d.locked = false
	}
}

func (m *OS) findsLinksIn(screen vt.Terminal, w *terminal.Window) bool {
	if m.Settings.Links != config.LinksAll {
		return false
	}
	if !m.Settings.LinkRules.Empty() {
		return true
	}
	rows, cols := min(w.ContentHeight(), screen.Height()), min(w.ContentWidth(), screen.Width())
	if st, ok := screen.(rowStamper); ok {
		return m.findsLinksInRows(st, screen, w.ID, rows, cols)
	}
	ci, _ := screen.(cellIntoGrid)
	var scratch uv.Cell
	for y := range rows {
		prev2, prev1 := "", ""
		for x := range cols {
			c := readGridCell(screen, ci, x, y, &scratch)
			if c == nil {
				prev2, prev1 = prev1, ""
				continue
			}
			if prev2 == ":" && prev1 == "/" && c.Content == "/" {
				return true
			}
			prev2, prev1 = prev1, c.Content
		}
		if prev1 == ":" || prev2 == ":" && prev1 == "/" {
			return true
		}
	}
	return false
}

func (m *OS) findsLinksInRows(st rowStamper, screen vt.Terminal, id string, rows, cols int) bool {
	pd := m.paneDrawFor(id)
	if pd.linkTerm != screen || pd.linkCols != cols || len(pd.links) != rows {
		pd.linkTerm, pd.linkCols = screen, cols
		pd.linkStamps = slices.Grow(pd.linkStamps[:0], rows)[:rows]
		pd.links = slices.Grow(pd.links[:0], rows)[:rows]
		clear(pd.linkStamps)
	}
	found := false
	pd.linkRow = slices.Grow(pd.linkRow[:0], cols)[:cols]
	for y := range rows {
		if s := st.RowStamp(y); s != pd.linkStamps[y] {
			pd.links[y] = st.RowInto(pd.linkRow, y, m.linkTable(), &pd.linkMap) && rowHasScheme(pd.linkRow)
			pd.linkStamps[y] = s
		}
		found = found || pd.links[y]
	}
	return found
}

func (m *OS) linkTable() *kcell.Table {
	if m.linkTab == nil || m.linkTab.Styles() > maxFrameStyles || m.linkTab.Full() {
		m.linkTab = kcell.NewTable()
	}
	return m.linkTab
}

func rowHasScheme(row []kcell.Cell) bool {
	var prev2, prev1 uint32
	for _, c := range row {
		r := c.Rune
		if c.Width == 0 || c.Flags != 0 {
			r = 0
		}
		if prev2 == ':' && prev1 == '/' && r == '/' {
			return true
		}
		prev2, prev1 = prev1, r
	}
	return prev1 == ':' || prev2 == ':' && prev1 == '/'
}

func (m *OS) blankBody(w, h int) string {
	if m.blank.w != w || m.blank.h != h {
		row := strings.Repeat(" ", w)
		rows := make([]string, h)
		for i := range rows {
			rows[i] = row
		}
		m.blank.s, m.blank.w, m.blank.h = strings.Join(rows, "\n"), w, h
	}
	return m.blank.s
}

func (m *OS) copyDirectPane(canvas *frameCanvas, d *directPane, kept bool) {
	if d.w == nil {
		return
	}
	m.paneCells(canvas, d, kept, m.frameRows, m.heldSource(canvas, kept))
	if d.held {
		return
	}
	w := d.w
	if d.lone {
		m.directHold.id, m.directHold.rect, m.directHold.drawn = w.ID, paneContentRect(w), true
		m.directHold.fresh = time.Now()
	}
	w.RenderedCols, w.RenderedRows = w.ContentWidth(), w.ContentHeight()
	w.CachedContent = ""
	w.CachedContentCols, w.CachedContentRows = 0, 0
	w.SyncHoldContent = ""
	w.DropLastFrame()
	if !w.Terminal.IsSyncActive() {
		w.ResetSyncHold()
	}
}

func (m *OS) paneCells(canvas *frameCanvas, d *directPane, kept bool, rows []bool, held *kcell.Buffer) {
	w, screen := d.w, d.w.Terminal
	r := paneContentRect(w).Intersect(canvas.Bounds())
	mark := func(y int) {
		if y < len(rows) {
			rows[y] = true
		}
	}
	if d.snap {
		m.snapCells(canvas, d, r, kept, mark)
		return
	}
	if d.held {
		if held != nil && held.W == canvas.W && held.H == canvas.H && held.Tab == canvas.Tab {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				dst, src := canvas.Row(y)[r.Min.X:r.Max.X], held.Row(y)[r.Min.X:r.Max.X]
				if kept && termio.SameRow(dst, src) {
					continue
				}
				copy(dst, src)
				mark(y)
			}
		}
		return
	}
	n, cols := min(r.Dy(), screen.Height()), min(r.Dx(), screen.Width())
	if st, ok := screen.(rowStamper); ok {
		m.paneRows(canvas, d, st, r, n, cols, kept, mark)
		return
	}
	if pd := m.direct.draws[d.w.ID]; pd != nil {
		pd.snap, pd.snapRows, pd.snapCols = nil, 0, 0
	}
	conv := m.uvCells.on(canvas.Tab)
	ci, _ := screen.(cellIntoGrid)
	g := m.paneGround()
	var scratch uv.Cell
	for y := range n {
		line := canvas.Row(r.Min.Y + y)
		changed := false
		for x := range cols {
			c := conv.cell(readGridCell(screen, ci, x, y, &scratch))
			if g.on() {
				c.Style = paintCellGround(canvas.Tab, &canvas.fx.ground, c.Style, g)
			}
			dst := &line[r.Min.X+x]
			if kept && *dst == c {
				continue
			}
			*dst = c
			changed = true
		}
		if changed {
			mark(r.Min.Y + y)
		}
	}
}

func (m *OS) paneRows(canvas *frameCanvas, d *directPane, st rowStamper, r image.Rectangle, n, cols int, kept bool, mark func(int)) {
	pd := m.paneDrawFor(d.w.ID)
	screen := d.w.Terminal
	g := m.paneGround()
	fresh := !kept || m.direct.markers || pd.gen+1 != m.direct.gen || pd.term != screen || pd.rect != r || len(pd.stamps) != n || pd.linked != d.links || pd.dimmed != d.dim || pd.viewed != d.view || pd.ground != g.key
	fresh = pd.sizeSnap(n, cols, fresh)
	if d.dim > 0 {
		fg, bg, pal, t, text := m.paneDimParams(d.dim)
		if pd.dim.set(canvas.Tab, fg, bg, pal, t, text) {
			fresh = true
		}
	}
	pd.dimmed = d.dim
	pd.ground = g.key
	if fresh {
		pd.stamps = slices.Grow(pd.stamps[:0], n)[:n]
	}
	pd.linked = d.links
	pd.viewed = d.view
	if d.view {
		m.viewPaneRows(canvas, d, pd, st, r, n, cols, mark)
		pd.keepSnap(canvas, r, n, cols)
		pd.term, pd.rect, pd.gen = screen, r, m.direct.gen
		return
	}
	if d.links {
		m.linkedPaneRows(canvas, d, pd, st, r, n, cols, fresh, g, mark)
		pd.keepSnap(canvas, r, n, cols)
		pd.term, pd.rect, pd.gen = screen, r, m.direct.gen
		return
	}
	for y := range n {
		s := st.RowStamp(y)
		if !fresh && s == pd.stamps[y] {
			continue
		}
		pd.stamps[y] = s
		line := canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols]
		if !st.RowInto(line, y, canvas.Tab, &pd.rows) {
			for x := range line {
				line[x] = kcell.Blank
			}
		}
		if d.dim > 0 {
			pd.dim.apply(line)
		}
		if g.on() {
			paintRowGround(line, canvas.Tab, &canvas.fx.ground, g)
		}
		copy(pd.snap[y*cols:(y+1)*cols], line)
		mark(r.Min.Y + y)
	}
	pd.term, pd.rect, pd.gen = screen, r, m.direct.gen
}

func (m *OS) paneDecorated(w *terminal.Window) bool {
	if w.CopyMode != nil || w.ScrollbackOffset > 0 || m.copyFlashFor(w.ID) != nil {
		return true
	}
	_, hover := m.linkHoverFor(w)
	return hover
}

func (m *OS) directDim(w *terminal.Window, focused bool) int {
	dim := m.paneDimFor(focused || m.MultifocusUndimmed(w.ID))
	if m.MultiCopyParked(w.ID) {
		dim = max(dim, m.Settings.MultiCopyDim)
	}
	return dim
}

func drawsRows(t vt.Terminal) bool {
	_, ok := t.(rowStamper)
	return ok
}

func (m *OS) linkedPaneRows(canvas *frameCanvas, d *directPane, pd *paneDraw, st rowStamper, r image.Rectangle, n, cols int, changed bool, g ground, mark func(int)) {
	for y := range n {
		if s := st.RowStamp(y); s != pd.stamps[y] {
			pd.stamps[y] = s
			changed = true
		}
	}
	if !changed {
		return
	}
	row := func(y int) []kcell.Cell { return canvas.Row(r.Min.Y + y)[r.Min.X : r.Min.X+cols] }
	for y := range n {
		if line := row(y); !st.RowInto(line, y, canvas.Tab, &pd.rows) {
			for x := range line {
				line[x] = kcell.Blank
			}
		}
	}
	pd.bare.on(canvas.Tab)
	bare := m.paneBareRows(d.w, &pd.bare, row, cols, n)
	for y := range n {
		var spans []paneBareSpan
		if bare != nil {
			spans = bare[y]
		}
		line := row(y)
		pd.bare.apply(line, spans)
		if d.dim > 0 {
			pd.dim.apply(line)
		}
		if g.on() {
			paintRowGround(line, canvas.Tab, &canvas.fx.ground, g)
		}
		mark(r.Min.Y + y)
	}
}

func (pd *paneDraw) sizeSnap(n, cols int, fresh bool) bool {
	if pd.snapRows == n && pd.snapCols == cols && len(pd.snap) == n*cols {
		return fresh
	}
	pd.snap = slices.Grow(pd.snap[:0], n*cols)[:n*cols]
	pd.snapRows, pd.snapCols = n, cols
	return true
}

func (pd *paneDraw) keepSnap(canvas *frameCanvas, r image.Rectangle, n, cols int) {
	for y := range n {
		copy(pd.snap[y*cols:(y+1)*cols], canvas.Row(r.Min.Y + y)[r.Min.X:r.Min.X+cols])
	}
}

func (m *OS) snapCells(canvas *frameCanvas, d *directPane, r image.Rectangle, kept bool, mark func(int)) {
	pd := m.direct.draws[d.w.ID]
	n, cols := min(r.Dy(), pd.snapRows), min(r.Dx(), pd.snapCols)
	for y := range n {
		dst, src := canvas.Row(r.Min.Y + y)[r.Min.X:r.Min.X+cols], pd.snap[y*pd.snapCols:y*pd.snapCols+cols]
		if kept && slices.Equal(dst, src) {
			continue
		}
		copy(dst, src)
		mark(r.Min.Y + y)
	}
	pd.gen = m.direct.gen
}
