package editor

import (
	"slices"
	"strconv"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

type side interface {
	part() string
	title() string
	hints() []string
	key(ui.Event)
	press(*target)
	undo() bool
	reload() bool
	close()
	draw()
}

func (e *Editor) openSide(s side) {
	e.closeSide()
	e.menu, e.drag, e.press, e.focus = nil, nil, nil, onCanvas
	e.side = s
	e.grid, _ = s.(*grid)
	e.refresh()
}

func (e *Editor) closeSide() {
	if s := e.side; s != nil {
		s.close()
		e.side, e.grid = nil, nil
		if e.doc != nil {
			e.refresh()
		}
	}
}

func (e *Editor) checkSide() {
	if _, ok := e.side.(*makeApp); ok && e.mode == building {
		return
	}
	if s := e.side; s != nil && (e.mode != building || e.sel == "" || content(e.doc.Root(), e.sel) != s.part()) {
		e.closeSide()
	}
}

type from struct {
	e    *Editor
	in   string
	base edit.Doc
	was  string
	list []source
	pick int
	op   int
	look bool
}

const getFrom = "Get this number from..."

func (e *Editor) openFrom(in string) {
	f := &from{e: e, in: in, base: *e.doc, pick: -1, list: e.sources()}
	f.was = e.valueOf(e.doc.Root(), e.doc.Root().At(in))
	f.find()
	e.openSide(f)
}

func (f *from) find() {
	root := f.e.doc.Root()
	l, _, _, ok := linkIn(root.At(f.in).AttrString("value"))
	if !ok {
		return
	}
	for i := range f.list {
		key := f.list[i].key
		if n := root.At(f.list[i].in); key == "" && f.list[i].file == "" {
			key = stateKey(n.AttrString(rowsAttr(n)))
		}
		if key != l.key {
			continue
		}
		f.pick = i
		if l.field != "" && slices.Contains(f.list[i].fields, l.field) {
			f.list[i].field = l.field
		}
		for k, op := range f.list[i].ops() {
			if op == l.op {
				f.op = k
			}
		}
		return
	}
}

func (f *from) part() string { return f.in }
func (f *from) title() string {
	if f.e.geo.list.W < 34 {
		return "Get it from..."
	}
	return getFrom
}
func (f *from) reload() bool { return f.e.doc.Root().At(f.in) != nil }

func (f *from) hints() []string {
	if f.look {
		return []string{"Click", "a line to look at it", f.use(), "to keep it", "Esc", "for the old number"}
	}
	return []string{"Click", "a line to look at it", "Esc", "to close"}
}

func (f *from) use() string {
	return "Use " + cut(f.e.valueOf(f.e.doc.Root(), f.e.doc.Root().At(f.in)), 10)
}

func (f *from) forget() {
	if f.look {
		*f.e.doc, f.look, f.pick, f.op = f.base, false, -1, 0
		f.find()
		f.e.refresh()
	}
}

func (f *from) close() { f.forget() }

func (f *from) undo() bool {
	was := f.look
	f.forget()
	return was
}

func (f *from) press(t *target) {
	if t != nil && (t.id == "side" || t.id == "panel" || t.id == "step") || f.sourceAt() >= 0 {
		return
	}
	f.forget()
}

func (f *from) sourceAt() int {
	e := f.e
	if t := e.targetAt(e.mx, e.my); t != nil && t.id != "add" {
		return -1
	}
	for _, u := range e.sc.unitsAt(e.mx-e.canvas.X, e.my-e.canvas.Y) {
		for i := range f.list {
			if f.list[i].kind != "file" && (f.list[i].in == u.in || f.list[i].ptr == u.ptr) {
				return i
			}
		}
	}
	return -1
}

func (f *from) show(pick, op int) {
	e := f.e
	d := f.base
	s := f.list[pick]
	if err := connect(&d, f.in, s, s.ops()[op]); err != nil {
		e.fail(err)
		return
	}
	*e.doc, f.pick, f.op, f.look = d, pick, op, true
	e.refresh()
}

func (f *from) keep() {
	if !f.look {
		return
	}
	f.look = false
	_ = f.e.doc.Amend(func() error { return settleButtons(f.e.doc) })
	f.e.changed(nil)
	f.e.closeSide()
	if s := f.list[f.pick]; s.file != "" {
		f.e.allow(fileCommand(s.file))
		f.e.offerFile(f.in, s.file)
	}
}

func (f *from) openFile() {
	e, in, pick, op, look := f.e, f.in, f.pick, f.op, f.look
	list := f.list
	again := func() *from {
		e.openFrom(in)
		g, _ := e.side.(*from)
		if g == nil {
			return nil
		}
		for _, s := range list {
			if s.file != "" {
				g.list = append(g.list, s)
			}
		}
		return g
	}
	e.pickFile(in, func() {
		if g := again(); g != nil && look && pick < len(g.list) {
			g.show(pick, op)
		}
	}, func(name string) {
		s, ok := e.fileSource(name)
		if !ok {
			return
		}
		e.closeSide()
		g := again()
		if g == nil {
			return
		}
		g.list = append(slices.DeleteFunc(g.list, func(o source) bool { return o.file == name }), s)
		g.show(len(g.list)-1, 0)
	})
}

func (f *from) column(i int, field string) {
	f.list[i].field = field
	f.show(i, min(f.op, len(f.list[i].ops())-1))
}

func (f *from) mine() {
	e := f.e
	f.forget()
	n := e.doc.Root().At(f.in)
	v := e.valueOf(e.doc.Root(), n)
	e.changed(e.doc.Set(f.in, "value", literal(v)))
	e.closeSide()
	e.render(e.sc.size.Dx(), e.sc.size.Dy())
	e.typeSelected()
}

func (f *from) key(ev ui.Event) {
	switch {
	case ev.Is("esc"):
		if f.look {
			f.forget()
			return
		}
		f.e.closeSide()
	case ev.Is("enter", "space"):
		f.keep()
	case ev.Is("ctrl+z"):
		f.e.undo()
	case ev.Is("ctrl+y", "ctrl+shift+z", "ctrl+r"):
		f.forget()
		f.e.redo()
	case ev.Is("down", "tab"):
		f.step(1)
	case ev.Is("up", "shift+tab"):
		f.step(-1)
	}
}

func (f *from) step(by int) {
	if len(f.list) == 0 {
		return
	}
	pick, op := f.pick, f.op+by
	if pick < 0 {
		pick, op = 0, 0
	} else if op < 0 {
		if pick == 0 {
			return
		}
		pick--
		op = len(f.list[pick].ops()) - 1
	} else if op >= len(f.list[pick].ops()) {
		if pick == len(f.list)-1 {
			return
		}
		pick, op = pick+1, 0
	}
	f.show(pick, op)
}

func (f *from) draw() {
	e := f.e
	p, h, r := &e.p, e.p.h, e.geo.list
	x, end := r.X+2, r.X+r.W-2
	gap := 0
	if r.H >= 34 {
		gap = 1
	}
	y, last := r.Y+1+gap, r.Y+r.H-2-2*gap
	root := f.base.Root()
	n := root.At(f.in)
	now := "Now it is " + f.was + "."
	if _, _, _, ok := linkIn(n.AttrString("value")); !ok && isSample(n) {
		now = "Now it is " + f.was + ", a sample."
	}
	p.text(x, y, cut(now, end-x), h.dim, false)
	y += 1 + gap
	if len(f.list) == 0 {
		for _, l := range wrap("There is nothing in your app to get it from yet. Drag in Bars, a List or a Table.", end-x) {
			p.text(x, y, l, h.dim, false)
			y++
		}
		f.drawOutside(x, y+gap, end, gap)
		return
	}
	outside := 0
	if e.canOpen() {
		outside = 1 + gap*4
	}
	inside := slices.IndexFunc(f.list, func(s source) bool { return s.kind == "file" })
	if inside != 0 {
		p.text(x, y, "From your app", h.ink, true)
		y += 1 + gap
	}
	first := 0
	for f.pick > first && f.height(first, gap) > last-y-1-outside {
		first++
	}
	for i := first; i < len(f.list) && y < last-1-outside; i++ {
		s := f.list[i]
		on := i == f.pick
		bg := h.bg
		tall := 1
		if on && s.made > 0 {
			tall = 2
		}
		if on {
			bg = token.Mix(h.bg, h.lilac, 0.22)
			for k := range tall {
				p.over(x-1, y+k, pad("", end-x+2), h.ink, bg, false)
			}
		}
		mini := miniOf(word(s.kind))
		if s.kind == "file" {
			mini = "█▙"
		}
		p.over(x, y, mini, roleHue(h, s.role), bg, true)
		count := strconv.Itoa(len(s.rows)) + " rows"
		if s.kind == "list" {
			count = strconv.Itoa(len(s.rows)) + " lines"
		}
		if len(s.rows) == 1 {
			count = strings.TrimSuffix(count, "s")
		}
		p.over(end-len(count), y, count, h.dim, bg, false)
		p.over(x+4, y, cut(s.name, end-x-len(count)-6), h.ink, bg, on)
		if tall == 2 {
			words := "Samples too, for now"
			if s.made < len(s.rows) {
				words = strconv.Itoa(s.made) + " of them are samples"
			}
			if ui.Width(words) > end-x-5 {
				words = strconv.Itoa(s.made) + " samples"
			}
			p.over(x+4, y+1, cut(words, end-x-5), h.readable(h.yellow, bg), bg, false)
		}
		e.hit(cell.Rect{X: x - 1, Y: y, W: end - x + 2, H: tall}, "side", -1, func() {
			if i != f.pick {
				f.show(i, 0)
			}
		})
		y += tall + gap
		if !on {
			continue
		}
		if len(s.fields) > 1 {
			y = f.columns(i, x+4, y, end, gap)
		}
		for k, op := range s.ops() {
			if y >= last-1 {
				break
			}
			mark, ink, bold := '○', h.dim, false
			if p.plain {
				mark = '-'
			}
			if k == f.op {
				mark, ink, bold = p.dot(), h.ink, true
				p.set(x+4, y, mark, h.yellow)
			} else {
				p.set(x+4, y, mark, h.dim)
			}
			v, ok := work(s.rows, op, s.field)
			if !ok {
				v = "?"
			}
			p.text(x+6, y, cut(opName(op, s.kind), end-x-8-len(v)), ink, bold)
			p.text(end-ui.Width(v), y, v, ink, bold)
			e.hit(cell.Rect{X: x + 3, Y: y, W: end - x - 3, H: 1}, "side", -1, func() { f.show(i, k) })
			y += 1 + gap
		}
	}
	if _, _, _, ok := linkIn(n.AttrString("value")); ok && y < last-1 {
		if gap > 0 {
			p.text(x, y, strings.Repeat(string(p.rule()), end-x), h.line, false)
			y += 2
		}
		p.text(x, y, "Type it myself", h.ink, false)
		e.hit(cell.Rect{X: x, Y: y, W: 14, H: 1}, "side", -1, f.mine)
		y += 1 + gap
	}
	f.drawOutside(x, y, end, gap)
	if f.look {
		label := " " + f.use() + " "
		if r.W >= 34 {
			label = " " + label + " "
		}
		k := p.pill(x, last, label, h.green, h.on)
		e.hit(cell.Rect{X: x, Y: last, W: k, H: 1}, "side", -1, f.keep)
		x += k + 1
		label = " Keep " + cut(f.was, 9) + " "
		if x+ui.Width(label)+2 <= end+1 {
			k = p.pill(x, last, label, token.Mix(h.bg, h.dim, 0.5), h.ink)
			e.hit(cell.Rect{X: x, Y: last, W: k, H: 1}, "side", -1, f.forget)
		}
	}
}

func (f *from) columns(i, x, y, end, gap int) int {
	e := f.e
	p, h, s := &e.p, e.p.h, f.list[i]
	x0 := x
	for _, k := range s.fields {
		label := " " + cut(word(k), end-x0-4) + " "
		if x > x0 && x+ui.Width(label)+2 > end {
			x, y = x0, y+1
		}
		bg, fg := token.Mix(h.bg, h.dim, 0.5), h.ink
		if k == s.field {
			bg, fg = h.yellow, h.on
		}
		n := p.pill(x, y, label, bg, fg)
		e.hit(cell.Rect{X: x, Y: y, W: n, H: 1}, "side", -1, func() { f.column(i, k) })
		x += n + 1
	}
	return y + 1 + gap
}

func (f *from) drawOutside(x, y, end, gap int) {
	e := f.e
	p, h, r := &e.p, e.p.h, e.geo.list
	last := r.Y + r.H - 2 - 2*gap
	if !e.canOpen() || y >= last-gap {
		return
	}
	do := func() { f.openFile() }
	if gap == 0 || y+6 >= last {
		p.text(x, y, "█▙", h.blue, true)
		p.text(x+4, y, "A file", h.ink, true)
		e.hit(cell.Rect{X: x - 1, Y: y, W: end - x + 2, H: 1}, "side", -1, do)
		return
	}
	p.text(x, y, strings.Repeat(string(p.rule()), end-x), h.line, false)
	y += 2
	p.text(x, y, "From outside", h.ink, true)
	y += 2
	p.text(x, y, "█▙", h.blue, true)
	p.text(x+4, y, "A file", h.ink, true)
	p.text(x, y+1, "██", h.blue, true)
	p.text(x+4, y+1, "Such as a spreadsheet", h.dim, false)
	e.hit(cell.Rect{X: x - 1, Y: y, W: end - x + 2, H: 2}, "side", -1, do)
}

func (f *from) height(first, gap int) int {
	n := 0
	for i := first; i <= f.pick; i++ {
		n += 1 + gap
	}
	if len(f.list[f.pick].fields) > 1 {
		n += 1 + gap
	}
	return n + 1 + len(f.list[f.pick].ops())*(1+gap)
}

func roleHue(h hues, role string) token.RGB {
	role = strings.TrimSuffix(role, "-tint")
	for i, r := range swatchRoles {
		if r == role {
			return h.swatches()[i]
		}
	}
	return h.yellow
}

func (e *Editor) drawLooks() {
	if e.pasting() {
		if u, ok := e.sc.unit(e.sel); ok {
			e.badge(e.onScreen(u.r).Intersect(e.view), e.p.h.yellow, "A look, not used yet", "A look")
		}
		return
	}
	f, ok := e.side.(*from)
	if !ok || !f.look {
		return
	}
	if u, ok := e.sc.unit(e.sel); ok {
		e.badge(e.onScreen(u.r), e.p.h.yellow, "A look, not used yet", "A look")
	}
	s := f.list[f.pick]
	v, _ := work(s.rows, s.ops()[f.op], s.field)
	name := opName(s.ops()[f.op], s.kind)
	if s.kind != "file" {
		e.badge(e.onScreen(e.sc.rects[s.ptr]), e.p.h.yellow, name+": "+v, v)
	}
}

func (e *Editor) badge(r cell.Rect, c token.RGB, texts ...string) {
	y := r.Y + r.H - 1
	if r.H < 2 || !inRect(e.view, r.X, y) {
		return
	}
	for _, s := range texts {
		if x := r.X + r.W - 4 - ui.Width(s); x > r.X+1 {
			e.p.pill(x, y, s, c, e.p.h.on)
			return
		}
	}
}

func (e *Editor) drawChanges() {
	g := e.grid
	if g == nil || g.f == nil {
		return
	}
	for _, u := range e.sc.units {
		n, was := e.doc.Root().At(u.in), g.base.Root().At(u.in)
		if n == nil || was == nil || !u.framed {
			continue
		}
		l, _, _, ok := linkIn(n.AttrString("value"))
		if !ok {
			continue
		}
		sum := func(d *edit.Doc) float64 {
			list, _ := records(stateOf(d.Root()).vals[l.key])
			s, _ := work(list, l.op, l.field)
			f, _ := strconv.ParseFloat(s, 64)
			return f
		}
		if by := sum(e.doc) - sum(&g.base); by != 0 {
			s := number(by)
			if by > 0 {
				s = "+" + s
			}
			e.badge(e.onScreen(u.r), e.p.h.green, s)
		}
	}
}
