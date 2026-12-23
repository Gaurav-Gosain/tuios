package app

import (
	"image"
	"slices"
	"time"

	"charm.land/lipgloss/v2"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/kitlook"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

type frameCanvas struct {
	kcell.Buffer
	fx        *frameStyles
	renderer  frameRenderer
	ground    []kcell.Cell
	groundKey string
	groundGen uint32
	text      *kcell.Buffer
}

func newFrameCanvas(tab *kcell.Table, fx *frameStyles, w, h int) *frameCanvas {
	if fx == nil {
		fx = &frameStyles{}
	}
	return &frameCanvas{Buffer: *kcell.NewBuffer(w, h, tab), fx: fx}
}

func (c *frameCanvas) Width() int  { return c.W }
func (c *frameCanvas) Height() int { return c.H }

func (c *frameCanvas) Bounds() image.Rectangle { return image.Rect(0, 0, c.W, c.H) }

func (c *frameCanvas) Render() string {
	return c.renderer.render(&c.Buffer)
}

type cellLayer struct {
	content              string
	w, h                 int
	buf                  kcell.Buffer
	tabGen               uint32
	spill                []bool
	gen                  uint64
	fillRect             image.Rectangle
	fillInner, fillOuter string
	kit                  *kitSurface
	kitGen               uint64
	under                map[uint32]uint16
}

const wideMargin = 8

func (cl *cellLayer) update(c *frameCanvas, content string, w, h int, fill *layerFill) {
	tab := c.Tab
	if cl.same(tab, content, fill) {
		return
	}
	cl.kit = nil
	cl.content = content
	cl.w, cl.h = w, h
	cl.fillRect, cl.fillInner, cl.fillOuter = fill.rect, fill.inner.key, fill.outer.key
	cl.use(tab)
	cl.buf.Resize(cl.w+wideMargin, cl.h)
	cl.buf.Clear()
	parseClipped(&cl.buf, content, cl.w)
	if fill.on() {
		paintLayerFill(&cl.buf, &c.fx.ground, cl.w, cl.h, fill)
	}
	cl.spill = slices.Grow(cl.spill[:0], cl.h)[:cl.h]
	for row := range cl.h {
		line := cl.buf.Row(row)
		cl.spill[row] = false
		for col := max(cl.w-wideMargin, 0); col < cl.w; col++ {
			if c := &line[col]; c.Width > 1 && col+int(c.Width) > cl.w {
				cl.spill[row] = true
				break
			}
		}
	}
}

func parseClipped(buf *kcell.Buffer, s string, w int) {
	buf.Parse(0, 0, s, 0)
	if w >= buf.W {
		return
	}
	for y := range buf.H {
		row := buf.Row(y)
		x := w
		if x > 0 && row[x].Width == 0 {
			x++
		}
		for ; x < len(row); x++ {
			row[x] = kcell.Blank
		}
	}
}

func (cl *cellLayer) use(tab *kcell.Table) {
	if cl.buf.Tab != tab || cl.tabGen != tab.Gen() {
		cl.buf.Tab, cl.tabGen = tab, tab.Gen()
		clear(cl.under)
	}
}

func (cl *cellLayer) updateKit(tab *kcell.Table, s *kitSurface, b *kitlook.Blitter) bool {
	if cl.kit == s && cl.kitGen == s.gen && cl.w >= 0 && cl.buf.Tab == tab && cl.tabGen == tab.Gen() {
		return false
	}
	cl.kit, cl.kitGen, cl.content = s, s.gen, ""
	cl.fillRect, cl.fillInner, cl.fillOuter = image.Rectangle{}, "", ""
	cl.w, cl.h = s.frame.Buf.W, s.frame.Buf.H
	cl.use(tab)
	cl.buf.Resize(cl.w+wideMargin, cl.h)
	cl.buf.Clear()
	b.Blit(&cl.buf, 0, 0, s.frame.Buf)
	cl.spill = slices.Grow(cl.spill[:0], cl.h)[:cl.h]
	clear(cl.spill)
	return true
}

func (m *OS) refreshCells(canvas *frameCanvas, cl *composedLayer, fill *layerFill) bool {
	if s := m.kit.of(cl.layer.GetID(), cl.layer.GetContent()); s != nil {
		return cl.cells.updateKit(canvas.Tab, s, &m.kit.blit)
	}
	if cl.cells.same(canvas.Tab, cl.layer.GetContent(), fill) {
		return false
	}
	cl.cells.update(canvas, cl.layer.GetContent(), cl.layer.Width(), cl.layer.Height(), fill)
	return true
}

func (cl *cellLayer) same(tab *kcell.Table, content string, fill *layerFill) bool {
	return cl.content == content && cl.w >= 0 && cl.fillRect == fill.rect &&
		cl.fillInner == fill.inner.key && cl.fillOuter == fill.outer.key &&
		cl.buf.Tab == tab && cl.tabGen == tab.Gen()
}

func (c *frameCanvas) drawText(r image.Rectangle, s string) {
	r = r.Intersect(c.Bounds())
	if r.Empty() {
		return
	}
	t := c.text
	if t == nil || t.Tab != c.Tab {
		t = kcell.NewBuffer(r.Dx(), r.Dy(), c.Tab)
		c.text = t
	} else {
		t.Resize(r.Dx(), r.Dy())
	}
	t.Clear()
	t.Parse(0, 0, s, 0)
	for y := range r.Dy() {
		copy(c.Row(r.Min.Y + y)[r.Min.X:r.Max.X], t.Row(y))
		c.Touch(r.Min.Y + y)
	}
}

func (c *frameCanvas) ClearTo(g ground) {
	if !g.on() {
		c.Clear()
		return
	}
	if c.groundKey != g.key || c.groundGen != c.Tab.Gen() || len(c.ground) < c.W {
		c.ground = slices.Grow(c.ground[:0], c.W)[:c.W]
		blank := desktopBlank(c.Tab, g)
		for i := range c.ground {
			c.ground[i] = blank
		}
		c.groundKey, c.groundGen = g.key, c.Tab.Gen()
	}
	for y := range c.H {
		copy(c.Row(y), c.ground[:c.W])
	}
	c.TouchAll()
}

func (cl *cellLayer) blit(canvas *frameCanvas, x, y int) {
	if cl.kit != nil {
		cl.blitThrough(canvas, x, y)
		return
	}
	for row := range cl.h {
		cy := y + row
		if cy < 0 || cy >= canvas.H {
			continue
		}
		line := canvas.Row(cy)
		src := cl.buf.Row(row)
		if x >= 0 && x+cl.w <= len(line) && !cl.spill[row] &&
			!isPlaceholder(&line[x]) && (x+cl.w == len(line) || !isPlaceholder(&line[x+cl.w])) {
			copy(line[x:x+cl.w], src[:cl.w])
			continue
		}
		for col := range cl.w {
			canvas.Set(x+col, cy, kcell.Blank)
		}
		for col := range cl.w {
			if c := src[col]; c.Width != 0 {
				canvas.Set(x+col, cy, c)
			}
		}
	}
}

func (cl *cellLayer) beneath(tab *kcell.Table, id, under uint16) uint16 {
	k := uint32(id)<<16 | uint32(under)
	if v, ok := cl.under[k]; ok {
		return v
	}
	st := tab.StyleOf(id)
	st.Bg = tab.StyleOf(under).Bg
	v := tab.Style(st)
	if cl.under == nil || len(cl.under) > 4096 {
		cl.under = make(map[uint32]uint16, 32)
	}
	cl.under[k] = v
	return v
}

func (cl *cellLayer) blitThrough(canvas *frameCanvas, x, y int) {
	for row := range cl.h {
		cy := y + row
		if cy < 0 || cy >= canvas.H {
			continue
		}
		line := canvas.Row(cy)
		src := cl.buf.Row(row)
		for col := range cl.w {
			cx := x + col
			c := src[col]
			if c.Width == 0 || cx < 0 || cx >= len(line) {
				continue
			}
			if c.Flags&kitlook.FlagBeneath != 0 {
				c.Flags &^= kitlook.FlagBeneath
				c.Style = cl.beneath(canvas.Tab, c.Style, line[cx].Style)
			}
			canvas.Set(cx, cy, c)
		}
	}
}

func (m *OS) layerShadow(canvas *frameCanvas, cl *composedLayer, r image.Rectangle) {
	if cl.cells == nil || cl.cells.kit == nil || cl.cells.kit.boxed || r.Dy() < 3 {
		m.dropShadow(canvas, r)
		return
	}
	m.dropShadow(canvas, image.Rect(r.Min.X, r.Min.Y+1, r.Max.X, r.Max.Y-1))
	cl.cells.blitBeneath(canvas, r.Min.X, r.Min.Y)
}

func (cl *cellLayer) blitBeneath(canvas *frameCanvas, x, y int) {
	for row := range cl.h {
		cy := y + row
		if cy < 0 || cy >= canvas.H {
			continue
		}
		line := canvas.Row(cy)
		for col, c := range cl.buf.Row(row)[:cl.w] {
			if cx := x + col; c.Flags&kitlook.FlagBeneath != 0 && cx >= 0 && cx < len(line) {
				c.Flags &^= kitlook.FlagBeneath
				c.Style = cl.beneath(canvas.Tab, c.Style, line[cx].Style)
				canvas.Set(cx, cy, c)
			}
		}
	}
}

func isPlaceholder(c *kcell.Cell) bool {
	return c.Width == 0
}

type composedLayer struct {
	layer  *lipgloss.Layer
	bounds image.Rectangle
	cells  *cellLayer
	pane   bool
	direct int
}

func (m *OS) composeLayersIn(canvas *frameCanvas, layers []*lipgloss.Layer, paneLayers int) {
	m.composeLayers(canvas, layers, paneLayers, nil)
}

type keptCanvas struct {
	valid  bool
	ground string
	w, h   int
	panes  []image.Point
	sizes  []image.Point
	layers []keptLayer
}

type keptLayer struct {
	cells  *cellLayer
	bounds image.Rectangle
	z      int
}

type keepRequest struct {
	ground   ground
	keepable bool
	panes    []directPane
}

func (k *keptCanvas) paneSizes(panes []directPane) []image.Point {
	k.sizes = k.sizes[:0]
	for i := range panes {
		var size image.Point
		switch p := &panes[i]; {
		case p.locked && p.w != nil:
			size = image.Pt(p.w.Terminal.Width(), p.w.Terminal.Height())
		case i < len(k.panes):
			size = k.panes[i]
		}
		k.sizes = append(k.sizes, size)
	}
	return k.sizes
}

func (k *keptCanvas) matches(canvas *frameCanvas, g ground, ordered []composedLayer, panes []image.Point) bool {
	if !k.valid || k.w != canvas.Width() || k.h != canvas.Height() || k.ground != g.key || !slices.Equal(k.panes, panes) || len(k.layers) != len(ordered) {
		return false
	}
	for i := range ordered {
		e, was := &ordered[i], &k.layers[i]
		if e.cells != was.cells || e.bounds != was.bounds || layerZ(e.layer) != was.z {
			return false
		}
	}
	return true
}

func (k *keptCanvas) record(canvas *frameCanvas, g ground, ordered []composedLayer, panes []image.Point) {
	k.valid = true
	k.w, k.h, k.ground = canvas.Width(), canvas.Height(), g.key
	k.panes = append(k.panes[:0], panes...)
	k.layers = k.layers[:0]
	for i := range ordered {
		e := &ordered[i]
		k.layers = append(k.layers, keptLayer{cells: e.cells, bounds: e.bounds, z: layerZ(e.layer)})
	}
}

func (m *OS) composeLayers(canvas *frameCanvas, layers []*lipgloss.Layer, paneLayers int, keep *keepRequest) bool {
	m.composeGen++
	if m.layerCells == nil {
		m.layerCells = make(map[string]*cellLayer)
	}

	ordered := m.composeScratch[:0]
	ordered = append(ordered, composedLayer{bounds: image.Rect(0, 0, 0, 1)})
	now := time.Now()
	view := m.sessionView
	slide, sliding := m.slideAt()
	if sliding {
		if !view.on {
			view = sessionView{on: true, clip: slide.area}
		}
		view.dx += slide.newShift
		view.clip = view.clip.Intersect(slide.newClip)
	}
	slideDrawn := !sliding
	for i, l := range layers {
		if l == nil {
			continue
		}
		entry := composedLayer{layer: l, pane: view.on && i < paneLayers}
		if id := l.GetID(); id != "" {
			cl := m.layerCells[id]
			if cl == nil {
				cl = &cellLayer{w: -1}
				m.layerCells[id] = cl
			}
			cl.gen = m.composeGen
			entry.cells = cl
		}
		entry.bounds = image.Rect(l.GetX(), l.GetY(), l.GetX()+l.Width(), l.GetY()+l.Height())
		if keep != nil {
			entry.direct = directIndex(keep.panes, l.GetID())
		}
		ordered = append(ordered, entry)
	}
	sortx.ShortStableFunc(ordered, func(a, b composedLayer) int {
		return layerZ(a.layer) - layerZ(b.layer)
	})

	grounds := m.frameGrounds()
	painted := grounds.any()

	popup, popupDim := m.popupScrimTarget()
	scrimmed := m.Settings.ModalDim <= 0 && popupDim <= 0
	dialogScrim := popup != "" && m.isTMLPopup(m.GetFocusedWindow())
	chromeScrim := false
	fading := m.motion.fading > 0
	exiting := m.motion.exiting > 0
	shimmer := len(m.motion.rail) > 0

	var panes []directPane
	var lone *directPane
	if keep != nil {
		panes = keep.panes
		if len(panes) == 1 && panes[0].lone {
			lone = &panes[0]
		}
	}
	paneSizes := m.kept.paneSizes(panes)

	quiet := keep != nil && keep.keepable && !sliding && !view.on && popup == "" && !fading && !exiting && !shimmer &&
		!m.gradient.on && m.hints == nil && m.paneLabels == nil && !m.dropZoneShown && !m.dropRingOn()
	if quiet && m.Settings.ModalDim > 0 {
		for i := range ordered {
			if l := ordered[i].layer; l != nil && scrimBehind(l.GetID()) {
				quiet = false
				break
			}
		}
	}
	plain := quiet
	drawn, reparsed := ordered[:0:0], false
	if plain {
		drawn = ordered[1:]
		var below uint64
		for i := range drawn {
			e := &drawn[i]
			if e.layer == nil || e.cells == nil || coversPane(panes, below, e.bounds) {
				plain = false
				break
			}
			if e.direct > 0 {
				below |= 1 << (e.direct - 1)
			}
			var fill layerFill
			if painted {
				fill = m.layerFill(e.layer.GetID(), e.bounds, e.layer.Width(), e.layer.Height(), &grounds)
			}
			if m.refreshCells(canvas, e, &fill) {
				reparsed = true
			}
		}
	}
	var ground ground
	if keep != nil {
		ground = keep.ground
	}
	kept := plain && !reparsed && m.kept.matches(canvas, ground, drawn, paneSizes)
	if !kept && keep != nil {
		if lone != nil && lone.held {
			m.saveHeldPane(canvas, paneContentRect(lone.w))
		}
		canvas.ClearTo(keep.ground)
	}

	area := canvas.Bounds()
	var panesDrawn uint64
	drawPane := func(cl *composedLayer) {
		if cl.direct == 0 {
			return
		}
		if bit := uint64(1) << (cl.direct - 1); panesDrawn&bit == 0 {
			m.copyDirectPane(canvas, &panes[cl.direct-1], kept)
			panesDrawn |= bit
		}
	}
	for _, cl := range ordered {
		if kept {
			break
		}
		if cl.layer == nil {
			continue
		}
		if cl.pane {
			at := cl.bounds.Add(image.Pt(view.dx, view.dy))
			if !at.Overlaps(view.clip) {
				continue
			}
			if !scrimmed && (popup != "" && cl.layer.GetID() == popup) {
				m.drawImageSymbols(canvas)
				m.applyScrim(canvas, popupDim)
				scrimmed, chromeScrim = true, true
			}
			m.drawPaneLayer(canvas, cl, at, view.clip, painted, &grounds)
			drawPane(&cl)
			if chromeScrim && dialogScrim && cl.layer.GetID() == popup {
				m.scrimDialogGround(canvas, at.Intersect(view.clip), popupDim)
				m.dropShadow(canvas, at.Intersect(view.clip))
			}
			if m.gradient.on && m.gradientLayer(cl.layer.GetID()) {
				m.applyBorderGradient(canvas, at.Intersect(view.clip), image.Pt(view.dx, view.dy))
			}
			if m.hints != nil {
				m.applyHints(canvas, cl.layer.GetID(), &grounds)
			}
			if m.paneLabels != nil {
				m.applyPaneLabels(canvas, cl.layer.GetID())
			}
			if m.dropZoneShown {
				m.applyDropZone(canvas, cl.layer.GetID())
			}
			if m.dropRingOn() {
				m.applyDropRing(canvas, cl.layer.GetID())
			}
			continue
		}
		if !cl.bounds.Overlaps(area) {
			continue
		}
		if !slideDrawn && cl.bounds.Overlaps(slide.area) {
			m.drawSlideOld(canvas, slide)
			slideDrawn = true
		}
		if !scrimmed && (popup != "" && cl.layer.GetID() == popup) {
			m.drawImageSymbols(canvas)
			m.applyScrim(canvas, popupDim)
			scrimmed, chromeScrim = true, true
		}
		shadowed := false
		if !scrimmed && m.Settings.ModalDim > 0 && scrimBehind(cl.layer.GetID()) {
			m.drawImageSymbols(canvas)
			m.applyScrim(canvas, m.Settings.ModalDim)
			scrimmed, shadowed = true, true
		}
		m.drawComposedLayer(canvas, cl, painted, &grounds, area)
		if shadowed {
			m.layerShadow(canvas, &cl, cl.bounds)
		}
		drawPane(&cl)
		if chromeScrim && scrimmedChrome(cl.layer.GetID()) {
			m.applyScrimIn(canvas, cl.bounds, popupDim)
		}
		if chromeScrim && dialogScrim && cl.layer.GetID() == popup {
			m.scrimDialogGround(canvas, cl.bounds, popupDim)
			m.layerShadow(canvas, &cl, cl.bounds)
		}
		if m.gradient.on && m.gradientLayer(cl.layer.GetID()) {
			m.applyBorderGradient(canvas, cl.bounds, image.Point{})
		}
		if m.hints != nil {
			m.applyHints(canvas, cl.layer.GetID(), &grounds)
		}
		if m.paneLabels != nil {
			m.applyPaneLabels(canvas, cl.layer.GetID())
		}
		if m.dropZoneShown {
			m.applyDropZone(canvas, cl.layer.GetID())
		}
		if m.dropRingOn() {
			m.applyDropRing(canvas, cl.layer.GetID())
		}
		switch id := cl.layer.GetID(); {
		case fading:
			m.applyFade(canvas, id, cl.bounds, now)
			if shimmer && id == sidebarLayerID {
				m.applyShimmer(canvas, now)
			}
		case shimmer && id == sidebarLayerID:
			m.applyShimmer(canvas, now)
		}
		if m.motion.open != 0 {
			m.snapOverlay(canvas, cl.layer.GetID(), cl.bounds)
		}
	}

	if !slideDrawn {
		m.drawSlideOld(canvas, slide)
	}
	if kept {
		for i := range ordered {
			drawPane(&ordered[i])
		}
	}
	if lone != nil && panesDrawn == 0 {
		m.copyDirectPane(canvas, lone, kept)
	}
	if exiting && !kept {
		m.drawOverlayExits(canvas, now)
	}
	if quiet {
		m.checkFrame(canvas, ordered, painted, &grounds, ground, panes, kept)
	}
	if lone != nil {
		m.directHold.pure = plain
		m.directHold.saved = nil
	}

	if !m.keepLayerCells {
		for id, cl := range m.layerCells {
			if cl.gen != m.composeGen {
				delete(m.layerCells, id)
			}
		}
	}
	for s, cl := range m.anonLayerCells {
		if cl.gen != m.composeGen {
			delete(m.anonLayerCells, s)
		}
	}
	switch {
	case kept:
	case plain:
		m.kept.record(canvas, ground, drawn, paneSizes)
	default:
		m.kept.valid = false
	}
	clear(ordered)
	m.composeScratch = ordered[:0]
	return kept
}

func (m *OS) drawComposedLayer(canvas *frameCanvas, cl composedLayer, painted bool, grounds *frameGrounds, area image.Rectangle) {
	if cl.cells != nil {
		var fill layerFill
		if painted {
			fill = m.layerFill(cl.layer.GetID(), cl.bounds, cl.layer.Width(), cl.layer.Height(), grounds)
		}
		m.refreshCells(canvas, &cl, &fill)
		cl.cells.blit(canvas, cl.bounds.Min.X, cl.bounds.Min.Y)
		return
	}
	m.anonCells(canvas, cl.layer).blitClipped(canvas, cl.bounds.Min.X, cl.bounds.Min.Y, cl.bounds)
	if g := grounds[surfaceDesktop]; g.on() {
		paintGround(&canvas.Buffer, &canvas.fx.ground, cl.bounds.Intersect(area), g)
	}
}

func (m *OS) anonCells(canvas *frameCanvas, l *lipgloss.Layer) *cellLayer {
	if m.anonLayerCells == nil {
		m.anonLayerCells = make(map[string]*cellLayer)
	}
	content := l.GetContent()
	cl := m.anonLayerCells[content]
	if cl == nil {
		cl = &cellLayer{w: -1}
		m.anonLayerCells[content] = cl
	}
	cl.gen = m.composeGen
	cl.update(canvas, content, l.Width(), l.Height(), &layerFill{})
	return cl
}

func (m *OS) drawPaneLayer(canvas *frameCanvas, cl composedLayer, at, clip image.Rectangle, painted bool, grounds *frameGrounds) {
	if cl.cells == nil {
		m.anonCells(canvas, cl.layer).blitClipped(canvas, at.Min.X, at.Min.Y, clip.Intersect(at))
		return
	}
	var fill layerFill
	if painted {
		fill = m.layerFill(cl.layer.GetID(), cl.bounds, cl.layer.Width(), cl.layer.Height(), grounds)
	}
	cl.cells.update(canvas, cl.layer.GetContent(), cl.layer.Width(), cl.layer.Height(), &fill)
	if at.In(clip) {
		cl.cells.blit(canvas, at.Min.X, at.Min.Y)
		return
	}
	cl.cells.blitClipped(canvas, at.Min.X, at.Min.Y, clip)
}

func (cl *cellLayer) blitClipped(canvas *frameCanvas, x, y int, clip image.Rectangle) {
	for row := range cl.h {
		cy := y + row
		if cy < clip.Min.Y || cy >= clip.Max.Y || cy < 0 || cy >= canvas.H {
			continue
		}
		line := canvas.Row(cy)
		src := cl.buf.Row(row)
		from, to := max(x, clip.Min.X, 0), min(x+cl.w, clip.Max.X, len(line))
		if from >= to {
			continue
		}
		if !cl.spill[row] &&
			!isPlaceholder(&line[from]) && (to == len(line) || !isPlaceholder(&line[to])) &&
			!isPlaceholder(&src[from-x]) && !isPlaceholder(&src[to-x]) {
			copy(line[from:to], src[from-x:to-x])
			continue
		}
		for cx := from; cx < to; cx++ {
			canvas.Set(cx, cy, kcell.Blank)
		}
		for cx := from; cx < to; cx++ {
			if c := src[cx-x]; c.Width != 0 {
				canvas.Set(cx, cy, c)
			}
		}
	}
}

func layerZ(l *lipgloss.Layer) int {
	if l == nil {
		return 0
	}
	return l.GetZ()
}

func directIndex(panes []directPane, id string) int {
	if id == "" {
		return 0
	}
	for i := range panes {
		if panes[i].w.ID == id {
			return i + 1
		}
	}
	return 0
}

func coversPane(panes []directPane, drawn uint64, r image.Rectangle) bool {
	for i := range panes {
		if drawn&(1<<i) != 0 && r.Overlaps(paneContentRect(panes[i].w)) {
			return true
		}
	}
	return false
}
