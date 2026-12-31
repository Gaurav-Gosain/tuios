package editor

import (
	"image"
	"slices"
	"strings"

	"tuios.dev/cell"

	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

type geometry struct {
	w, h           int
	pad            int
	top, hint      int
	list, pane     cell.Rect
	ask            cell.Rect
	tiles          bool
	tileCols, step int
	cols           int
}

func layout(w, h int, trying, panel, ask bool) geometry {
	g := geometry{w: w, h: h, pad: 2, top: 1, hint: h - 2, tileCols: 1, step: 1, cols: 3}
	y, bottom := 3, h-3
	if h < 30 || w < 90 {
		g.pad, g.top, g.hint = 1, 0, h-1
		y, bottom = 1, h-1
		if !trying {
			y = 2
		}
		if h >= 24 {
			y, bottom = 2, h-2
		}
	}
	if ask {
		at, high := g.hint-1, 1
		if g.pad == 2 {
			at--
		}
		if h >= 46 {
			at, high = at-2, 3
		}
		bottom = min(bottom, at)
		g.ask = cell.Rect{X: g.pad, Y: at, W: w - 2*g.pad, H: high}
	}
	listW := 18
	g.tiles = w >= 120 && bottom-y >= 38
	if g.tiles {
		listW, g.tileCols = 37, 2
	} else if n := bottom - y - 2; n >= len(parts)*2+1 {
		g.step, listW = 2, 20
	}
	if trying || w < 60 {
		listW = 0
	}
	if panel && listW > 0 {
		listW = max(listW, 28)
	}
	g.list = cell.Rect{X: g.pad, Y: y, W: listW, H: bottom - y}
	x := g.pad
	if panel && listW == 0 {
		g.list.W = w - 2*g.pad
	}
	if listW > 0 {
		x += listW + g.pad
	}
	g.pane = cell.Rect{X: x, Y: y, W: max(w-g.pad-x, 0), H: bottom - y}
	return g
}

// Draw draws the editor on the whole frame.
func (e *Editor) Draw(f *ui.Frame) {
	h := night
	switch e.theme {
	case ThemeDay:
		h = day
	case ThemeOwn:
		h = ownHues(f.Theme)
	case "":
		e.theme = ThemeNight
		if !f.Theme.Dark() {
			h = day
			e.theme = ThemeDay
		}
	}
	p := &e.p
	p.begin(f, h)
	e.targets, e.barFrom = e.targets[:0], 0
	p.fill(f.Rect())
	if f.Buf.W < 40 || f.Buf.H < 12 {
		p.center(0, f.Buf.H/2, f.Buf.W, "Make this window bigger", h.ink, true)
		return
	}
	e.geo = layout(f.Buf.W, f.Buf.H, e.mode == trying, e.side != nil, e.hasWish())
	if e.mode == starting {
		e.drawStart()
		return
	}
	e.drawTop()
	if m, ok := e.side.(*makeApp); ok {
		m.acts = m.acts[:0]
		e.watch(f.Now)
		m.drawPane()
		e.drawHints()
		e.drawSide()
		e.drawWish()
		e.drawTour()
		return
	}
	if e.geo.list.W > 0 && e.side == nil {
		e.drawList()
	}
	e.watch(f.Now)
	e.drawCanvas()
	e.drawHints()
	switch {
	case e.sizing != nil:
		e.drawSizing()
	case e.drag != nil:
		e.drawDrag()
	case e.typing != nil:
		e.drawSelection()
		e.drawTyping()
	case e.mode == building:
		e.drawSelection()
	}
	if e.side != nil {
		if l, ok := e.side.(*pasted); ok && l.sheetWide() {
			l.drawWide()
		}
		e.drawLooks()
		e.drawChanges()
		if w, ok := e.side.(*whenPressed); ok {
			w.drawGrown()
		}
		e.drawSide()
	}
	if e.mode == building && e.geo.list.W == 0 && e.focus == onList && e.drag == nil && e.menu == nil {
		e.drawList()
	}
	if e.hasWish() {
		e.drawWish()
	}
	e.drawTour()
	if e.menu != nil {
		e.drawMenu()
	}
	if d, ok := e.wait(); ok {
		f.Wake(f.Now.Add(d))
	}
}

func (e *Editor) hit(r cell.Rect, id string, tile int, do func()) {
	e.targets = append(e.targets, target{r: r, id: id, do: do, tile: tile})
}

func (e *Editor) drawTop() {
	p, g, h := &e.p, e.geo, e.p.h
	x := g.pad + 2
	if e.naming() {
		x += p.text(x, g.top, "App name", h.ink, true) + 2
		p.field(e.typing.f, x, g.top, g.w-g.pad-x-2)
		return
	}
	right := g.w - g.pad
	compact := e.opt.Make != nil && g.w < 57
	if e.opt.Make != nil {
		label := "  Make my app  "
		if compact {
			label = " Make "
		} else if g.w < 100 {
			label = " Make my app "
		}
		right -= len(label) + 2
		p.pill(right, g.top, label, h.coral, h.on)
		e.hit(cell.Rect{X: right, Y: g.top, W: len(label) + 2, H: 1}, "make", -1, e.make)
	}
	mid, most := max(g.w/2-9, x+16), 24
	modes := [...]string{" Build ", " Try it "}
	if compact {
		modes = [...]string{"Build", "Try"}
		x, mid = g.pad+1, right-14
	} else if g.w < 100 {
		mid, most = max(mid, right-22), 12
	}
	state, ink := "saved", h.dim
	w, _ := e.side.(*whenPressed)
	switch {
	case !e.saved:
		state, ink = "not saved", h.coral
	case e.pasting() || e.wish.look:
		state = "preview"
	case e.typing != nil || e.grid != nil && e.grid.f != nil || w != nil && w.f != nil:
		state = "editing"
	}
	steps := []struct {
		name string
		on   bool
		do   func()
	}{{"Undo", e.doc.CanUndo(), e.undo}, {"Redo", e.doc.CanRedo(), e.redo}}
	if room := mid - x - len(state) - 20; e.mode == trying || room < min(ui.Width(e.title()), most) {
		steps = nil
	}
	room := mid - x - len(state) - 4 - 8*len(steps)
	label := cut(e.title(), room)
	if e.mode == building && e.side == nil && !e.wish.look {
		r := cell.Rect{X: x, Y: g.top, W: ui.Width(label), H: 1}
		e.hit(r, "title", -1, e.renameApp)
		if inRect(r, e.mx, e.my) {
			p.over(x, g.top, label, h.on, h.green, true)
		} else {
			p.text(x, g.top, label, h.ink, true)
		}
	} else {
		p.text(x, g.top, label, h.ink, true)
	}
	x += ui.Width(label) + 2
	if e.saved || e.opt.Save != nil {
		p.text(x, g.top, state, ink, false)
	}
	x += len(state) + 5
	for _, s := range steps {
		ink := h.line
		if s.on {
			ink = h.ink
			e.hit(cell.Rect{X: x, Y: g.top, W: len(s.name), H: 1}, "step", -1, s.do)
		}
		p.text(x, g.top, s.name, ink, false)
		x += len(s.name) + 3
	}
	x = mid
	for i, name := range modes {
		on := (i == 1) == (e.mode == trying)
		w := len(name) + 2
		if on {
			p.pill(x, g.top, name, h.ink, h.bg)
		} else {
			p.text(x+1, g.top, name, h.dim, false)
		}
		e.hit(cell.Rect{X: x, Y: g.top, W: w, H: 1}, "mode", -1, func() { e.try(i == 1) })
		x += w + 1
	}
}

func (e *Editor) drawList() {
	p, g, h := &e.p, e.geo, e.p.h
	overlay := g.list.W == 0
	if overlay {
		g.list = g.pane
		p.fill(g.list)
		e.hit(g.list, "panel", -1, nil)
	}
	edge := h.line
	if e.focus == onList && e.drag == nil {
		edge = h.ink
	}
	title := "Drag something in"
	if g.list.W < 24 {
		title = "Drag it in"
	}
	if overlay {
		title = "Parts"
	}
	p.box(g.list, edge, title, h.ink, solidLine)
	first := 0
	if room := g.list.H - 2; !overlay && room < len(parts) {
		first = max(0, e.listAt-room+1)
		if first > 0 {
			p.text(g.list.X+g.list.W-4, g.list.Y, " ↑ ", h.dim, false)
		}
		if first+room < len(parts) {
			p.text(g.list.X+g.list.W-4, g.list.Y+g.list.H-1, " ↓ ", h.dim, false)
		}
	}
	for i := first; i < len(parts); i++ {
		t := parts[i]
		hot := e.hot == i && e.drag == nil || e.drag != nil && e.drag.tile == i || e.focus == onList && e.listAt == i && e.drag == nil
		if g.tiles {
			r := cell.Rect{X: g.list.X + 2 + (i%2)*17, Y: g.list.Y + 1 + (i/2)*6, W: 16, H: 6}
			p.tile(r, t.name, hot)
			e.hit(r, "tile", i, nil)
			continue
		}
		x, w := g.list.X, g.list.W-2
		pad, step := 0, g.step
		y := g.list.Y + 1 + (i-first)*g.step
		if overlay {
			rows := (len(parts) + 1) / 2
			step = min(2, (g.list.H-2)/rows)
			w = (g.list.W - 2) / 2
			x += w * (i / rows)
			pad = (w - 17) / 2
			y = g.list.Y + (g.list.H-(rows-1)*step)/2 + i%rows*step
		} else if g.step == 2 {
			y++
		}
		if y >= g.list.Y+g.list.H-1 {
			break
		}
		ink, bold := h.ink, false
		if hot {
			ink, bold = h.green, true
			p.text(x+pad+1, y, "›", h.green, true)
		}
		p.text(x+pad+3, y, t.mini, []token.RGB{h.coral, h.yellow, h.green, h.pink, h.blue}[i%5], true)
		p.text(x+pad+6, y, t.name, ink, bold)
		e.hit(cell.Rect{X: x + 1, Y: y, W: w, H: min(step, g.list.Y+g.list.H-1-y)}, "tile", i, nil)
	}
}

func (e *Editor) drawCanvas() {
	p, g, h := &e.p, e.geo, e.p.h
	r := g.pane
	edge := h.line
	if e.mode == trying {
		edge = h.green
	}
	p.box(r, edge, "Your app", h.ink, solidLine)
	e.canvas = e.canvasRect()
	if e.canvas.W < 1 || e.canvas.H < 1 {
		return
	}
	src := e.render(e.canvas.W, e.canvas.H)
	if src == nil {
		return
	}
	src.TouchAll()
	from := 0
	e.view = e.canvas
	wide, _ := e.side.(*pasted)
	if wide != nil && wide.sheetWide() {
		from, e.view.H = wide.lift(e.canvas.H)
	}
	src.Blit(p.f.Buf, e.canvas.X, e.canvas.Y, cell.Rect{Y: from, W: src.W, H: min(src.H-from, e.view.H)})
	e.canvas.Y -= from
	if from > 0 {
		if u, ok := e.sc.unit(e.sel); ok {
			p.fill(cell.Rect{X: e.view.X, Y: e.view.Y, W: e.view.W, H: max(u.r.Min.Y-from, 0)})
		}
		words := "The rest of your app is above"
		if r.W > 48 {
			p.text(r.X+r.W-4-len(words), r.Y, " "+words+" ", h.dim, false)
		}
	} else if e.mode == building {
		e.drawSampleMeans(r)
	}
	e.drawSize()
	if e.mode != building {
		e.drawSamples()
		return
	}
	e.drawSamples()
	e.drawRowMark()
	if e.view != e.canvas {
		return
	}
	if len(e.sc.units) > 0 {
		e.drawAdd()
	} else if e.drag == nil && e.menu == nil {
		y := e.canvas.Y + e.canvas.H/2 - 1
		prompt, detail := "Click here or drag a part here", "A number, some bars, a list. You can move it later."
		if e.geo.list.W == 0 {
			prompt = "Click here to add a part"
		}
		if e.canvas.W < len(detail)+4 {
			detail = "You can move it later."
		}
		p.center(e.canvas.X, y, e.canvas.W, prompt, h.ink, true)
		p.center(e.canvas.X, y+1, e.canvas.W, detail, h.dim, false)
		e.hit(e.canvas, "add", -1, func() { e.openAdd(e.canvas.X+e.canvas.W/2-8, e.canvas.Y+3) })
	}
}

func (e *Editor) drawAdd() {
	s, ok := e.sc.end()
	if !ok || !s.box {
		return
	}
	p, r := &e.p, e.onScreen(s.line).Intersect(e.canvas)
	if r.H < 3 || r.W < 34 {
		return
	}
	p.box(r, p.h.line, "", p.h.dim, dashLine)
	p.center(r.X+1, r.Y+(r.H-1)/2, r.W-2, "Click here or drag a part here", p.h.dim, false)
	e.hit(r, "add", -1, func() { e.openAdd(r.X+r.W/2-8, r.Y-len(parts)) })
}

func (e *Editor) onScreen(r image.Rectangle) cell.Rect {
	return cell.Rect{X: r.Min.X + e.canvas.X, Y: r.Min.Y + e.canvas.Y, W: r.Dx(), H: r.Dy()}
}

func (e *Editor) recolorCells(r cell.Rect, fn func(x, y int, c cell.Cell) (rune, token.RGB, bool)) {
	b := e.p.f.Buf
	r = r.Intersect(e.p.f.Rect())
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			c := b.At(x, y)
			if to, ink, ok := fn(x, y, c); ok {
				if to != 0 {
					c.Rune, c.Width, c.Flags = uint32(to), 1, 0
				}
				c.Style = e.p.pen(ink, e.p.h.bg, 0)
				b.Set(x, y, c)
			}
		}
	}
}

func (e *Editor) drawSelection() {
	if e.sel == "" || e.sc == nil {
		return
	}
	u, ok := e.sc.unit(e.sel)
	if !ok || u.r.Empty() {
		return
	}
	p, h := &e.p, e.p.h
	r := e.onScreen(u.r)
	if !u.framed {
		r = e.inked(r)
	}
	x1, y1 := r.X+r.W-1, r.Y+r.H-1
	if u.framed && r.W > 2 && r.H > 2 {
		e.recolorCells(r, func(x, y int, c cell.Cell) (rune, token.RGB, bool) {
			if y == r.Y && c.Width > 0 && p.f.Buf.Tab.StyleOf(c.Style).Attrs&cell.Bold != 0 {
				p.f.Buf.Set(x, y, cell.Cell{Rune: c.Rune, Width: c.Width, Flags: c.Flags, Style: p.pen(h.ink, h.bg, cell.Bold)})
				return 0, h.ink, false
			}
			if x != r.X && x != x1 && y != r.Y && y != y1 {
				return 0, h.ink, false
			}
			if (x == r.X || x == x1) && (y == r.Y || y == y1) {
				return p.dot(), h.ink, true
			}
			return 0, h.ink, strings.ContainsRune("─│-|", rune(c.Rune))
		})
	} else if ring := ringOf(r); e.typing == nil && e.empty(ring, r) {
		for x := ring.X; x < ring.X+ring.W; x++ {
			p.set(x, ring.Y, p.rule(), h.ink)
			p.set(x, ring.Y+ring.H-1, p.rule(), h.ink)
		}
		side := '│'
		if p.plain {
			side = '|'
		}
		for y := ring.Y; y < ring.Y+ring.H; y++ {
			mark := side
			if y == ring.Y || y == ring.Y+ring.H-1 {
				mark = p.dot()
			}
			p.set(ring.X, y, mark, h.ink)
			p.set(ring.X+ring.W-1, y, mark, h.ink)
		}
		r = ring
	} else {
		after := 1
		if e.typing != nil {
			after = 2
		}
		for y := r.Y; y <= y1; y++ {
			mark := '│'
			if y == r.Y || y == y1 {
				mark = p.dot()
			}
			p.set(max(r.X-1, e.geo.pane.X+1), y, mark, h.ink)
			p.set(min(x1+after, e.geo.pane.X+e.geo.pane.W-2), y, mark, h.ink)
		}
	}
	if u.framed && r.W > 2 && r.H > 2 && (e.canWiden(u.ptr) || tallNode(e.doc.Root(), u.ptr) != "") {
		e.hit(cell.Rect{X: x1, Y: y1, W: 1, H: 1}, "corner", -1, nil)
	}
	e.drawBar(u, r)
}

func (e *Editor) inked(r cell.Rect) cell.Rect {
	b, wide := e.p.f.Buf, 0
	for y := max(r.Y, 0); y < min(r.Y+r.H, b.H); y++ {
		for x := max(r.X, 0); x < min(r.X+r.W, b.W); x++ {
			if c := b.At(x, y); c.Rune != 0 && c.Rune != ' ' {
				wide = max(wide, x-r.X+max(int(c.Width), 1))
			}
		}
	}
	if wide > 0 {
		r.W = min(wide, r.W)
	}
	return r
}

func (e *Editor) empty(r, but cell.Rect) bool {
	in := cell.Rect{X: e.geo.pane.X + 1, Y: e.geo.pane.Y + 1, W: e.geo.pane.W - 2, H: e.geo.pane.H - 2}
	if r.Intersect(in) != r {
		return false
	}
	b := e.p.f.Buf
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			if c := b.At(x, y); !inRect(but, x, y) && c.Rune != 0 && c.Rune != ' ' {
				return false
			}
		}
	}
	return true
}

func (e *Editor) drawBar(u unit, r cell.Rect) {
	p, h, g := &e.p, e.p.h, e.geo
	n := e.doc.Root().At(u.in)
	if n == nil {
		return
	}
	looks := looksOf(n)
	name := " " + word(n.Type) + " "
	if n.Type == "stat" && e.sc.rects[u.in].Dy() < bigRows {
		name = " Small number "
	}
	if looks != nil {
		name += "▾ "
	}
	act, open, do := e.action(u)
	more, moreOpen, moreDo := e.second(u)
	dots := colorable(e.doc.Root().At(u.ptr))
	type link struct {
		name string
		do   func(x, y int)
	}
	links := []link{{"Copy", func(int, int) { e.copy() }}, {"Remove", func(int, int) { e.remove() }}}
	if e.canSize(u.ptr) {
		links = slices.Insert(links, 0, link{"Size", func(x, y int) { e.openSize(u.ptr, x, y) }})
	}
	width := func() int {
		w := ui.Width(name) + 2
		if do != nil {
			w += len(act) + 5
		}
		if more != "" {
			w += len(more) + 5
		}
		if dots {
			w += 2*len(swatchRoles) + 2
		}
		for _, l := range links {
			w += 3 + len(l.name)
		}
		return w
	}
	left, right := g.pane.X+2, g.pane.X+g.pane.W-2
	if width() > right-left {
		links = []link{{"More", e.actions}}
		if more != "" && width() > right-left {
			more = "From..."
		}
		dots = dots && width() <= right-left
		if act == getFrom && width() > right-left {
			act = "From..."
		}
		if width() > right-left {
			more = ""
		}
		if width() > right-left {
			act, _, _ = strings.Cut(act, ":")
		}
		if width() > right-left {
			act = strings.TrimSuffix(act, " number")
		}
		if width() > right-left {
			do = nil
		}
	}
	w := width()
	x := max(min(max(r.X, left), right-w), left)
	y := g.pane.Y - 1
	places := []cell.Rect{{X: x, Y: r.Y - 1}, {X: x, Y: r.Y + r.H}, {X: r.X + r.W + 3, Y: r.Y + r.H/2}}
	for _, at := range places {
		at.W, at.H = w+1, 1
		if e.empty(at, cell.Rect{}) {
			x, y = at.X, at.Y
			break
		}
	}
	p.fill(cell.Rect{X: x, Y: y, W: w + 1, H: 1})
	e.barFrom = len(e.targets)
	add := func(at, width int, id string, do func()) {
		e.hit(cell.Rect{X: at, Y: y, W: width, H: 1}, id, -1, do)
	}
	k := p.pill(x, y, name, h.ink, h.bg)
	at := x
	if looks != nil {
		add(x, k, "looks", func() { e.openLooks(u.in, looks, at, y+1) })
	}
	x += k + 1
	button := func(name, id string, open bool, do func()) {
		bg, fg := token.Mix(h.bg, h.dim, 0.5), h.ink
		if open {
			bg, fg = h.green, h.on
		}
		k := p.pill(x, y, " "+name+" ", bg, fg)
		add(x, k, id, func() {
			if !open {
				do()
			}
		})
		x += k + 1
	}
	if do != nil {
		button(act, "action", open, do)
	}
	if more != "" {
		button(more, "from", moreOpen, moreDo)
	}
	if do != nil {
		x++
	}
	if dots {
		for i, c := range h.swatches() {
			mark := p.dot()
			p.set(x, y, mark, c)
			role := swatchRoles[i]
			add(x, 2, "color", func() { e.changed(recolor(e.doc, u.ptr, u.in, role)) })
			x += 2
		}
	}
	x++
	for _, b := range links {
		p.text(x, y, b.name, h.dim, false)
		at := x
		add(x, len(b.name), b.name, func() { b.do(at, y+1) })
		x += len(b.name) + 3
	}
}

func (e *Editor) openLooks(in string, looks []looks, x, y int) {
	if looks == nil {
		return
	}
	n := e.doc.Root().At(in)
	m := &menu{x: x, y: y}
	for i, l := range looks {
		if l.name == word(n.Type) {
			m.at = i
		}
		m.items = append(m.items, menuItem{mini: miniOf(l.name), name: l.name, do: func() { e.changed(turnInto(e.doc, in, l)) }})
	}
	e.menu = m
}

func miniOf(name string) string {
	switch name {
	case "Lines":
		return "╱╲"
	case "Hills":
		return "▂▅"
	case "Title":
		return "T"
	}
	for _, p := range parts {
		if p.name == name {
			return p.mini
		}
	}
	return ""
}

func (e *Editor) drawMenu() {
	p, h, m := &e.p, e.p.h, e.menu
	w := 0
	icons := false
	for _, it := range m.items {
		w = max(w, ui.Width(it.name))
		icons = icons || it.mini != ""
	}
	w += 6
	if icons {
		w += 3
	}
	room := min(len(m.items), e.geo.h-4)
	first := max(m.at-room+1, 0)
	r := cell.Rect{X: m.x, Y: m.y, W: min(w, e.geo.w-2), H: room + 2}
	r.X = max(min(r.X, e.geo.w-r.W-1), 0)
	r.Y = max(min(r.Y, e.geo.h-r.H-1), 0)
	p.fill(r)
	p.box(r, h.ink, "", h.ink, solidLine)
	if first > 0 {
		p.text(r.X+r.W-4, r.Y, " ↑ ", h.dim, false)
	}
	if first+room < len(m.items) {
		p.text(r.X+r.W-4, r.Y+r.H-1, " ↓ ", h.dim, false)
	}
	for i := first; i < first+room; i++ {
		it := m.items[i]
		y := r.Y + 1 + i - first
		ink, bold := h.ink, false
		if i == m.at {
			ink, bold = h.green, true
			p.text(r.X+1, y, "›", h.green, true)
		}
		x := r.X + 3
		if icons {
			c := h.yellow
			if it.hue > 0 {
				c = h.swatches()[it.hue-1]
			}
			p.text(x, y, it.mini, c, true)
			x += 3
		}
		p.text(x, y, cut(it.name, r.X+r.W-2-x), ink, bold)
		row := cell.Rect{X: r.X, Y: y, W: r.W, H: 1}
		e.hit(row, "menu", -1, it.do)
	}
}

func (e *Editor) drawDrag() {
	p, h, d := &e.p, e.p.h, e.drag
	if d.ptr != "" {
		if u, ok := e.sc.unit(d.ptr); ok {
			e.recolorCells(e.onScreen(u.r), func(_, _ int, c cell.Cell) (rune, token.RGB, bool) {
				return 0, h.line, c.Width > 0
			})
		}
	}
	draws := d.ok && !(d.ptr != "" && e.stays(d.ptr, d.slot))
	if draws && d.slot.box {
		r := e.onScreen(d.slot.line)
		p.fill(r)
		p.box(r, h.blue, "", h.blue, dashLine)
		msg := "Let go to put it here"
		if d.keys {
			msg = "Press Enter to put it here"
		} else if d.stick {
			msg = "Click to put it here"
		}
		if r.H >= 3 {
			e.dropWords(d, r, msg)
		}
	}
	if !d.keys {
		e.drawGhost(d)
	}
	if draws && !d.slot.box {
		e.drawLine(d.slot.line)
	}
}

func (e *Editor) drawGhost(d *drag) {
	p, h := &e.p, e.p.h
	if !e.geo.tiles {
		w := ui.Width(d.name) + 4
		x := min(max(d.x+1, 0), e.geo.w-w)
		y := min(d.y+1, e.geo.h-1)
		p.pill(x, y, " "+d.name+" ", h.green, h.on)
		return
	}
	p.tile(e.ghost(d), d.name, true)
}

func (e *Editor) ghost(d *drag) cell.Rect {
	r := cell.Rect{X: d.x - 15, Y: d.y - 5, W: 18, H: 6}
	r.X = min(max(r.X, 0), e.geo.w-r.W)
	r.Y = min(max(r.Y, 0), e.geo.h-r.H)
	return r
}

func (e *Editor) dropWords(d *drag, r cell.Rect, msg string) {
	in := cell.Rect{X: r.X + 1, Y: r.Y + (r.H-1)/2, W: r.W - 2, H: 1}
	need := min(ui.Width(msg)+2, in.W)
	g := e.ghost(d)
	if !d.keys && e.geo.tiles && in.Y >= g.Y && in.Y < g.Y+g.H && g.X < in.X+(in.W+need)/2 && g.X+g.W > in.X+(in.W-need)/2 {
		left := cell.Rect{X: in.X, Y: in.Y, W: g.X - in.X, H: 1}
		right := cell.Rect{X: g.X + g.W, Y: in.Y, W: in.X + in.W - g.X - g.W, H: 1}
		if right.W > left.W {
			left = right
		}
		switch {
		case left.W >= need:
			in = left
		case g.Y > r.Y+1:
			in.Y = g.Y - 1
		case g.Y+g.H < r.Y+r.H-1:
			in.Y = g.Y + g.H
		}
	}
	e.p.center(in.X, in.Y, in.W, cut(msg, in.W-2), e.p.h.blue, true)
}

func (e *Editor) drawLine(l image.Rectangle) {
	p, h := &e.p, e.p.h
	r := e.onScreen(l)
	pane := e.geo.pane
	r.X = min(max(r.X, pane.X+1), pane.X+pane.W-2)
	r.Y = min(max(r.Y, pane.Y+1), pane.Y+pane.H-2)
	r.W = min(r.W, pane.X+pane.W-1-r.X)
	r.H = min(r.H, pane.Y+pane.H-1-r.Y)
	mark := '━'
	if l.Dx() == 1 {
		mark = '┃'
	}
	if p.plain {
		mark = '#'
	}
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			p.set(x, y, mark, h.blue)
		}
	}
	p.set(r.X, r.Y, p.dot(), h.blue)
	p.set(r.X+r.W-1, r.Y+r.H-1, p.dot(), h.blue)
}

func (e *Editor) drawHints() {
	p, g, h := &e.p, e.geo, e.p.h
	if e.drawTrouble() {
		return
	}
	x := g.pad + 2
	note, bad := e.note, e.bad
	if e.typing != nil {
		note, bad = e.typing.bad, true
	} else if e.grid != nil && e.grid.bad != "" {
		note, bad = e.grid.bad, true
	}
	if note != "" {
		ink := h.ink
		if bad {
			ink = h.coral
		}
		p.text(x, g.hint, cut(note, g.w-x-2), ink, true)
		return
	}
	var keys []string
	switch {
	case e.mode == trying && e.menu == nil:
		keys = []string{"F5", "to go back and build"}
		if e.opt.Command != nil && e.opt.Command() != "" {
			e.command(e.opt.Command(), x, g.hint)
			return
		}
	case e.tour.on:
		keys = []string{"Arrows", "for the next button", "Enter", "to press it", "Esc", "to go back"}
	case e.wish.look, e.hasWish() && (e.wish.on || e.wish.stop != nil && e.sel == "" && e.side == nil):
		keys = e.wishHints()
	case e.drag != nil && e.drag.keys:
		keys = []string{"Arrows", "to choose a place", "Enter", "to put it there", "Esc", "to stop"}
	case e.drag != nil && e.drag.stick:
		keys = []string{"Click", "to put it there", "Esc", "to stop"}
	case e.drag != nil:
		keys = []string{"Let go", "to put it there", "Esc", "to stop"}
	case e.typing != nil:
		keys = e.typeHints()
	case e.sizing != nil:
		keys = []string{"Let go", "to keep this size"}
	case e.menu != nil:
		keys = []string{"Arrows", "to look", "Enter", "to choose", "Esc", "to close"}
		if g.w < 49 {
			keys = []string{"Arrows", "move", "Enter", "pick", "Esc", "back"}
		}
	case e.side != nil:
		keys = e.side.hints()
		switch e.side.(type) {
		case *makeApp, *whenPressed, *offer, *pasted:
		default:
			keys = slices.Insert(slices.Clone(keys), 2, "F4", "for the buttons")
		}
	case e.focus == onList && g.list.W == 0:
		keys = []string{"Arrows", "move", "Enter", "pick", "Esc", "back"}
	case e.focus == onList:
		keys = []string{"Arrows", "to look", "Enter", "to pick it up", "Tab", "to go to your app"}
	case e.brokenPart():
		keys = []string{"Pick file", "to show where it is now", "Try again", "to look once more", "Your app", "also looks every minute"}
	default:
		keys = e.mainHints()
	}
	e.keys(keys, x, g.hint)
}

func (e *Editor) typeHints() []string {
	if e.naming() {
		return []string{"Enter", "to save the name", "Esc", "to cancel"}
	}
	from, to := e.typing.f.marked()
	s, ok := e.spotNow()
	num := ok && s.num
	keys := []string{"Type", "your words", "Double click", "to mark one word", "Enter", "to keep them", "Esc", "for the old words", "Tab", "for the next words"}
	switch {
	case num:
		keys = []string{"Type", "your number", "Enter", "to keep it", "Esc", "for the old number", "Tab", "for the next words"}
		if from != to {
			keys[1] = "a new number"
		}
		if e.typing.then {
			keys[3] = "for the title"
		}
	case from != to:
		keys = []string{"Type", "new words", "Arrows", "to change the old words", "Enter", "to keep them", "Esc", "for the old words", "Tab", "for the next words"}
	}
	return keys
}

func (e *Editor) mainHints() []string {
	if t := e.targetAt(e.mx, e.my); t != nil && t.id == "title" {
		return []string{"Click", "to rename your app"}
	}
	keys := []string{"Click", "a part to choose it", "Tab", "for the parts", "F4", "for the buttons", "F5", "to try it", "F6", "to make your app", "Ctrl+Z", "to undo", "Ctrl+C", "to leave", "F2", "for day or night"}
	switch narrow := e.geo.w < 130; {
	case e.sel != "" && narrow:
		keys = []string{"Enter", "type", "F4", "buttons", "Space", "move", "Arrows", "look", "F5", "try it", "F6", "make it", "Ctrl+Z", "undo", "Ctrl+C", "leave"}
	case e.sel != "":
		keys = []string{"Enter", "to type in it", "F4", "for its buttons", "Space", "to move it", "Arrows", "to look around", "F5", "to try it", "F6", "to make your app", "Ctrl+Z", "to undo", "Ctrl+C", "to leave"}
	case narrow:
		keys = []string{"Tab", "parts", "F4", "buttons", "F5", "try it", "F6", "make it", "Ctrl+Z", "undo", "Ctrl+C", "leave", "F2", "day or night"}
	}
	if e.opt.Make == nil {
		i := slices.Index(keys, "F6")
		keys = slices.Delete(keys, i, i+2)
	}
	return keys
}

func (e *Editor) brokenPart() bool {
	if e.sel == "" || len(e.lost) == 0 || e.sc == nil {
		return false
	}
	u, ok := e.sc.unit(e.sel)
	if !ok {
		return false
	}
	key, feed := feedOfPart(e.doc.Root(), e.doc.Root().At(u.in))
	return feed != nil && fileOf(feed) != "" && e.why(key) != ""
}

func (e *Editor) command(cmd string, x, y int) {
	p, h := &e.p, e.p.h
	back, label := "to go back and build", "Start your app with "
	fits := func() bool { return x+3+ui.Width(back)+4+len(label)+ui.Width(cmd) < e.geo.w }
	if !fits() {
		label = ""
	}
	if !fits() {
		back = "to build"
	}
	if !fits() {
		back, cmd = "to go back and build", ""
	}
	x += p.text(x, y, "F5", h.ink, true) + 1
	x += p.text(x, y, back, h.dim, false) + 4
	x += p.text(x, y, label, h.dim, false)
	p.text(x, y, cmd, h.green, true)
}

func (e *Editor) keys(keys []string, x, y int) {
	p, h := &e.p, e.p.h
	gap := 4
	if e.geo.w < 100 {
		gap = 2
	}
	wide := func() int {
		n := x - gap
		for i := 0; i+1 < len(keys); i += 2 {
			n += ui.Width(keys[i]) + 1 + ui.Width(keys[i+1]) + gap
		}
		return n
	}
	for n := len(keys); n > 2 && keys[n-2] == "Esc" && wide() > e.geo.w-1; n = len(keys) {
		keys = append(slices.Clone(keys[:n-4]), keys[n-2:]...)
	}
	for i := 0; i+1 < len(keys); i += 2 {
		if x+ui.Width(keys[i])+1+ui.Width(keys[i+1]) > e.geo.w-1 {
			return
		}
		x += p.text(x, y, keys[i], h.ink, true) + 1
		x += p.text(x, y, keys[i+1], h.dim, false) + gap
	}
}

func (e *Editor) drawStart() {
	p, h, w, height := &e.p, e.p.h, e.geo.w, e.geo.h
	if height < 13 || w < 74 && height < 16 {
		e.geo.cols = 1
		x := (w - min(w-4, 38)) / 2
		y := (height - len(ideas)) / 2
		p.center(0, y-3, w, "Toffee", h.lilac, true)
		p.center(0, y-2, w, "What do you want to make?", h.ink, true)
		for i, it := range ideas {
			ink := h.ink
			if i == e.idea {
				ink = h.green
				p.text(x, y+i, "›", ink, true)
			}
			p.text(x+2, y+i, it.name, ink, true)
			p.text(x+17, y+i, it.short, h.dim, false)
			e.hit(cell.Rect{X: x, Y: y + i, W: w - 2*x, H: 1}, "idea", i, func() { e.start(i) })
		}
		e.startHints()
		return
	}
	cardW, cardH, gapX, gapY := 42, 13, 4, 1
	big := w >= 142 && height >= 42
	y := 2
	if big {
		if height >= 46 {
			p.tilly((w-14)/2, 2)
			y = 10
		}
	} else {
		cardW, gapX = min((w-6)/3, 42), 1
		cardH = min((height-7)/2, 13)
		gapY = 0
		if w < 74 {
			e.geo.cols = 2
			cardW = (w - 4) / 2
			cardH = (height - 7) / 3
		}
		lines := (len(ideas) + e.geo.cols - 1) / e.geo.cols
		if 7+lines*(cardH+1) <= height {
			gapY = 1
		}
		y = max((height-4-lines*cardH-(lines-1)*gapY)/2, 1)
	}
	p.center(0, y-1, w, "Toffee", h.lilac, true)
	p.center(0, y, w, "What do you want to make?", h.ink, true)
	prompt := "Pick one and change it, or start with an empty page."
	if w < len(prompt)+2 {
		prompt = "Choose a page to change."
	}
	p.center(0, y+1, w, prompt, h.dim, false)
	cols := e.geo.cols
	y += 3
	x0 := (w - cols*cardW - (cols-1)*gapX) / 2
	for i, it := range ideas {
		r := cell.Rect{X: x0 + (i%cols)*(cardW+gapX), Y: y + (i/cols)*(cardH+gapY), W: cardW, H: cardH}
		c := []token.RGB{h.yellow, h.blue, h.coral, h.pink, h.green, h.line}[i]
		p.box(r, c, it.name, h.ink, solidLine)
		if i == e.idea {
			p.box(r, h.ink, it.name, h.ink, solidLine)
			for _, k := range [][2]int{{r.X, r.Y}, {r.X + r.W - 1, r.Y}, {r.X, r.Y + r.H - 1}, {r.X + r.W - 1, r.Y + r.H - 1}} {
				p.set(k[0], k[1], p.dot(), h.ink)
			}
		}
		if cardW == 42 && cardH == 13 {
			p.ideaPicture(it.name, r)
		} else if cardH >= 6 && cardW >= 16 {
			p.smallIdea(i, r.X+(r.W-12)/2, r.Y+1+max(cardH-8, 0)/2)
		}
		about := it.about
		if cardW < 32 {
			about = it.short
		}
		if cardH >= 7 {
			p.text(r.X+3, r.Y+cardH-2, cut(about, cardW-5), h.dim, false)
		} else if cardH < 6 {
			p.text(r.X+3, r.Y+1, cut(about, cardW-4), h.dim, false)
		}
		e.hit(r, "idea", i, func() { e.start(i) })
	}
	e.startHints()
}

func (e *Editor) startHints() {
	p, h, w := &e.p, e.p.h, e.geo.w
	x := e.geo.pad + 2
	if e.note != "" {
		p.text(x, e.geo.hint, cut(e.note, w-x-2), h.coral, true)
		return
	}
	if w < 60 {
		e.keys([]string{"Arrows", "to choose", "Enter", "to start", "Ctrl+C", "to leave"}, x, e.geo.hint)
		return
	}
	e.keys([]string{"Click", "to pick", "Arrows", "to look around", "Enter", "to start", "F2", "for day or night", "Ctrl+C", "to leave"}, x, e.geo.hint)
}

func (p *paint) smallIdea(i, x, y int) {
	switch i {
	case 0:
		p.picture("Bars", x, y)
	case 1:
		p.picture("List", x, y)
	case 2:
		a := newArt(12, 4)
		a.ring(6, 4, 3, 1.4, 0, 1, p.h.line)
		a.ring(6, 4, 3, 1.4, 0, 0.62, p.h.coral)
		a.draw(p, x, y)
	case 3:
		p.picture("Button", x, y)
	case 4:
		a := newArt(12, 4)
		a.rect(5, 5, 1, 3, p.h.green)
		a.rect(4, 6, 1, 1, p.h.green)
		a.sprite(3, 1, []string{"..f..", ".fff.", "ffwff", ".fff."}, map[byte]token.RGB{'f': p.h.pink, 'w': {R: 255, G: 255, B: 255}})
		a.draw(p, x, y)
	default:
		a := newArt(12, 4)
		a.rect(3, 3, 6, 2, p.h.dim)
		a.rect(5, 1, 2, 6, p.h.dim)
		a.draw(p, x, y)
	}
}
