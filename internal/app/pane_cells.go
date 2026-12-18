package app

import (
	"image"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/termio"
	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
)

type directPane struct {
	w      *terminal.Window
	locked bool
	held   bool
	lone   bool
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

	snap               []uv.Cell
	snapRows, snapCols int

	linkTerm   vt.Terminal
	linkCols   int
	linkStamps []vt.RowStamp
	links      []bool

	box      string
	boxLayer *lipgloss.Layer
}

type rowStamper interface {
	RowStamp(y int) vt.RowStamp
	RowCells(y int) uv.Line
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
	if m.directHold.boxLayer == w.CachedLayer {
		return true
	}
	pd := m.direct.draws[w.ID]
	return pd != nil && pd.boxLayer == w.CachedLayer
}

func (m *OS) paneBoxLayer(id, box string, x, y, z int) *lipgloss.Layer {
	pd := m.paneDrawFor(id)
	if l := pd.boxLayer; l != nil && pd.box == box && l.GetX() == x && l.GetY() == y && l.GetZ() == z {
		return l
	}
	pd.box = box
	pd.boxLayer = lipgloss.NewLayer(box).X(x).Y(y).Z(z).ID(id)
	return pd.boxLayer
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
	if m.screen == nil || fastPathDisabled || m.fastPathPaints() || m.pipWanted() {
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
		p := directPane{w: w, locked: true}
		screen := w.Terminal
		fake := native == nil && focused && m.Mode == TerminalMode && !screen.IsCursorHidden()
		if fake || screen.Width() != w.ContentWidth() || screen.Height() != w.ContentHeight() ||
			(screen.IsSyncActive() && w.SyncHoldFresh()) || m.findsLinksIn(screen, w) {
			p.release()
			continue
		}
		d.list = append(d.list, p)
	}
}

func (m *OS) paneDrawsCells(w *terminal.Window, focused bool) bool {
	if w.Terminal == nil || m.DrawsTML(w) || m.tmlHostTooOld(w) || w.CopyMode != nil || w.ScrollbackOffset > 0 {
		return false
	}
	if m.paneDimFor(focused || m.MultifocusUndimmed(w.ID)) > 0 || m.MultiCopyParked(w.ID) || m.copyFlashFor(w.ID) != nil {
		return false
	}
	if windowNeedsScrollbar(w, &m.Settings) {
		return false
	}
	_, hover := m.linkHoverFor(w)
	return !hover
}

type paneHold struct {
	id    string
	rect  image.Rectangle
	drawn bool
	pure  bool
	saved *uv.Buffer

	box      string
	boxLayer *lipgloss.Layer

	fresh time.Time
}

func (m *OS) directBoxLayer(id, box string, x, y, z int) *lipgloss.Layer {
	h := &m.directHold
	if l := h.boxLayer; l != nil && h.box == box && l.GetID() == id && l.GetX() == x && l.GetY() == y && l.GetZ() == z {
		return l
	}
	h.box = box
	h.boxLayer = lipgloss.NewLayer(box).X(x).Y(y).Z(z).ID(id)
	return h.boxLayer
}

func (m *OS) chooseDirectPane() directPane {
	if m.screen == nil || fastPathDisabled || m.fastPathPaints() || m.pipWanted() {
		return directPane{}
	}
	w, ok := m.loneWindow(true)
	if !ok || w.Terminal == nil || m.DrawsTML(w) || w.CopyMode != nil || w.ScrollbackOffset > 0 {
		return directPane{}
	}
	focused := m.FocusedWindow >= 0 && m.FocusedWindow < len(m.Windows) && m.Windows[m.FocusedWindow] == w
	if m.paneDimFor(focused || m.MultifocusUndimmed(w.ID)) > 0 || m.MultiCopyParked(w.ID) {
		return directPane{}
	}
	if m.copyFlashFor(w.ID) != nil {
		return directPane{}
	}
	if _, hover := m.linkHoverFor(w); hover {
		return directPane{}
	}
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
	d := directPane{w: w, locked: true}
	screen := w.Terminal
	fake := native == nil && !m.Resizing && focused && m.Mode == TerminalMode && !screen.IsCursorHidden()
	if fake || m.findsLinksIn(screen, w) {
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
	if pd == nil || pd.snap == nil || pd.term != w.Terminal || w.CachedContent != "" || w.HasLastFrame() {
		return false
	}
	return m.renderCanvas != nil && pd.rect == paneContentRect(w).Intersect(m.renderCanvas.Bounds())
}

func (m *OS) directHeld(w *terminal.Window) bool {
	h := &m.directHold
	return h.drawn && h.pure && h.id == w.ID && h.rect == paneContentRect(w)
}

func (m *OS) saveHeldPane(canvas *frameCanvas, r image.Rectangle) {
	r = r.Intersect(canvas.Bounds())
	h := &m.directHold
	if h.saved == nil || h.saved.Width() != canvas.Width() || h.saved.Height() != canvas.Height() {
		h.saved = uv.NewBuffer(canvas.Width(), canvas.Height())
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(h.saved.Lines[y][r.Min.X:r.Max.X], canvas.Lines[y][r.Min.X:r.Max.X])
	}
}

func (m *OS) heldSource(canvas *frameCanvas, kept bool) *uv.Buffer {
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
	for y := range rows {
		prev2, prev1 := "", ""
		for x := range cols {
			c := screen.CellAt(x, y)
			if c == nil {
				prev2, prev1 = prev1, ""
				continue
			}
			if prev2 == ":" && prev1 == "/" && c.Content == "/" {
				return true
			}
			prev2, prev1 = prev1, c.Content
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
	for y := range rows {
		if s := st.RowStamp(y); s != pd.linkStamps[y] {
			pd.links[y] = rowHasScheme(st.RowCells(y), cols)
			pd.linkStamps[y] = s
		}
		found = found || pd.links[y]
	}
	return found
}

func rowHasScheme(row uv.Line, cols int) bool {
	prev2, prev1 := "", ""
	for x := range min(cols, len(row)) {
		c := row[x].Content
		if prev2 == ":" && prev1 == "/" && c == "/" {
			return true
		}
		prev2, prev1 = prev1, c
	}
	return false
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

func (m *OS) paneCells(canvas *frameCanvas, d *directPane, kept bool, rows []bool, held *uv.Buffer) {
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
		if held != nil && held.Bounds().Eq(canvas.Bounds()) {
			for y := r.Min.Y; y < r.Max.Y; y++ {
				dst, src := canvas.Lines[y][r.Min.X:r.Max.X], held.Lines[y][r.Min.X:r.Max.X]
				if kept && termio.SameLine(dst, src) {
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
	for y := range n {
		line := canvas.Lines[r.Min.Y+y]
		changed := false
		for x := range cols {
			src := screen.CellAt(x, y)
			if src == nil {
				src = &uv.EmptyCell
			}
			dst := &line[r.Min.X+x]
			if kept && termio.SameCell(dst, src) {
				continue
			}
			*dst = *src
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
	fresh := !kept || m.direct.markers || pd.gen+1 != m.direct.gen || pd.term != screen || pd.rect != r || len(pd.stamps) != n
	fresh = pd.sizeSnap(n, cols, fresh)
	if fresh {
		pd.stamps = slices.Grow(pd.stamps[:0], n)[:n]
	}
	for y := range n {
		s := st.RowStamp(y)
		if !fresh && s == pd.stamps[y] {
			continue
		}
		pd.stamps[y] = s
		line := canvas.Lines[r.Min.Y+y][r.Min.X : r.Min.X+cols]
		if src := st.RowCells(y); len(src) >= cols {
			copy(line, src[:cols])
		} else {
			for x := range line {
				line[x] = uv.EmptyCell
			}
		}
		copy(pd.snap[y*cols:(y+1)*cols], line)
		mark(r.Min.Y + y)
	}
	pd.term, pd.rect, pd.gen = screen, r, m.direct.gen
}

func (pd *paneDraw) sizeSnap(n, cols int, fresh bool) bool {
	if pd.snapRows == n && pd.snapCols == cols && len(pd.snap) == n*cols {
		return fresh
	}
	pd.snap = slices.Grow(pd.snap[:0], n*cols)[:n*cols]
	pd.snapRows, pd.snapCols = n, cols
	return true
}

func (m *OS) snapCells(canvas *frameCanvas, d *directPane, r image.Rectangle, kept bool, mark func(int)) {
	pd := m.direct.draws[d.w.ID]
	n, cols := min(r.Dy(), pd.snapRows), min(r.Dx(), pd.snapCols)
	for y := range n {
		dst, src := canvas.Lines[r.Min.Y+y][r.Min.X:r.Min.X+cols], pd.snap[y*pd.snapCols:y*pd.snapCols+cols]
		if kept && termio.SameLine(dst, src) {
			continue
		}
		copy(dst, src)
		mark(r.Min.Y + y)
	}
	pd.gen = m.direct.gen
}
