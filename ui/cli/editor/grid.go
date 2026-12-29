package editor

import (
	"encoding/json"
	"image"
	"slices"
	"strconv"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/tml/rows"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

var errHigh = plainSentence("Type a number here, such as 12 or 3.5.")

type column struct {
	key, name string
	number    bool
}

type grid struct {
	e        *Editor
	in, attr string
	cols     []column
	rows     []record
	r, c     int
	top      int
	room     int
	f        *field
	was      string
	fresh    bool
	file     string
	time     string
	base     edit.Doc
	good     edit.Doc
	bad      string
}

func (e *Editor) hasRows(n *tml.Node) bool {
	_, ok := rowsIn(e.doc.Root(), n)
	return ok
}

func gridName(n *tml.Node) string {
	if n.Type == "list" {
		return "Edit lines"
	}
	return "Edit numbers"
}

func (e *Editor) openGrid(in string, r int) {
	g := &grid{e: e, in: in, attr: rowsAttr(e.doc.Root().At(in))}
	if !g.load() {
		return
	}
	g.r = min(r, len(g.rows))
	for i, c := range g.cols {
		if c.number {
			g.c = i
			break
		}
	}
	e.openSide(g)
}

func (g *grid) part() string  { return g.in }
func (g *grid) title() string { return gridName(g.e.doc.Root().At(g.in)) }
func (g *grid) close()        { g.done() }
func (g *grid) reload() bool  { return g.load() }

func (g *grid) press(t *target) {
	if t == nil || t.id != "cell" {
		g.done()
	}
}

func (g *grid) undo() bool {
	was := g.f != nil
	g.end(false)
	return was
}

func (g *grid) hints() []string {
	if g.file != "" {
		return []string{"Fill by hand", "to type your own", "Esc", "to close"}
	}
	first, click := "a number", []string{"Click", "a bar to go to its row"}
	if g.attr == "items" {
		first, click[1] = "a line", "a line to go to it"
	} else if n := g.e.doc.Root().At(g.in); n != nil && n.Type != "bar" {
		click[1] = "a cell to go to it"
	}
	return []string{"Type", first, "Enter", "to go down", click[0], click[1], "Ctrl+Z", "to undo", "Ctrl+Shift+V", "to paste rows", "Esc", "to close"}
}

func (g *grid) load() bool {
	n := g.e.doc.Root().At(g.in)
	if n == nil {
		return false
	}
	if g.attr = rowsAttr(n); g.attr == "" {
		return false
	}
	list, ok := rowsIn(g.e.doc.Root(), n)
	if !ok {
		return false
	}
	g.rows, g.cols = list, columnsOf(n, list)
	g.file, g.time = "", ""
	if key, feed := feedOfPart(g.e.doc.Root(), n); feed != nil {
		g.file, g.time = feedName(feed), when(stateOf(g.e.doc.Root()), key, g.e.now())
		if s := seriesOf(n); n.Type != "table" && s.label != "" {
			g.cols = g.cols[:min(1+len(strings.Split(s.value, ",")), len(g.cols))]
		}
	}
	g.r, g.c = min(g.r, len(list)), min(g.c, len(g.cols)-1)
	return len(g.cols) > 0
}

func columnsOf(n *tml.Node, list []record) []column {
	var out []column
	add := func(key, name string, number bool) {
		if key == "role" || key == "series" || key == sampleKey || slices.ContainsFunc(out, func(c column) bool { return c.key == key }) {
			return
		}
		out = append(out, column{key, name, number || allNumbers(list, key)})
	}
	if s := seriesOf(n); n.Type != "table" && s.label != "" {
		add(s.label, word(s.label), false)
		for _, y := range strings.Split(s.value, ",") {
			y = strings.TrimSpace(y)
			add(y, word(y), true)
		}
	}
	for _, c := range n.Children {
		if n.Type == "table" && c.Type == "column" {
			key := c.AttrString("field")
			name := c.AttrString("title")
			if name == "" {
				name = word(key)
			}
			add(key, name, false)
		}
	}
	for _, r := range list {
		if r.vals == nil {
			add("", "Words", false)
			continue
		}
		for _, k := range r.keys {
			add(k, word(k), false)
		}
	}
	if len(out) == 0 && n.Type == "list" {
		for _, f := range itemFields(n) {
			add(f, "Words", false)
			break
		}
	}
	if len(out) == 1 && n.Type == "list" {
		out[0].name = "Words"
	}
	return out
}

func allNumbers(list []record, key string) bool {
	for _, r := range list {
		if !isNumber(r.at(key)) {
			return false
		}
	}
	return len(list) > 0
}

func (r *record) at(key string) json.RawMessage {
	if r.vals == nil {
		if key == "" {
			return r.one
		}
		return nil
	}
	return r.vals[key]
}

func (g *grid) value(r, c int) string {
	if r >= len(g.rows) {
		return ""
	}
	if raw := g.rows[r].at(g.cols[c].key); raw != nil {
		return shown(raw)
	}
	return ""
}

func (g *grid) blank() record {
	if len(g.rows) > 0 && g.rows[0].vals == nil || g.cols[0].key == "" {
		return record{one: json.RawMessage(`""`)}
	}
	r := record{vals: map[string]json.RawMessage{}}
	for _, c := range g.cols {
		r.keys = append(r.keys, c.key)
		r.vals[c.key] = json.RawMessage(`""`)
		if c.number {
			r.vals[c.key] = json.RawMessage("0")
		}
	}
	return r
}

func gridNumberLiteral(s string) json.RawMessage {
	s = strings.TrimSpace(s)
	start := strings.IndexAny(s, ".0123456789")
	digits := strings.TrimLeft(strings.ReplaceAll(s[start:], ",", ""), "0")
	if digits == "" || strings.ContainsAny(digits[:1], ".eE") {
		digits = "0" + digits
	}
	if strings.Contains(s[:start], "-") {
		digits = "-" + digits
	}
	digits = strings.ReplaceAll(digits, ".e", "e")
	digits = strings.ReplaceAll(digits, ".E", "E")
	return json.RawMessage(strings.TrimSuffix(digits, "."))
}

func (g *grid) put(v string) error {
	c := g.cols[g.c]
	raw := json.RawMessage(jsonText(v))
	if c.number {
		if _, ok := rows.Number(v); !ok {
			return errHigh
		}
		raw = gridNumberLiteral(v)
	}
	n := g.e.doc.Root().At(g.in)
	list, ok := rowsIn(g.e.doc.Root(), n)
	if !ok {
		return edit.ErrNoPart
	}
	if g.r >= len(list) {
		list = append(list, g.blank())
	}
	r := &list[g.r]
	if old := string(r.at(c.key)); (old == "true" || old == "false") && (v == "true" || v == "false") {
		raw = json.RawMessage(v)
	}
	if r.vals == nil {
		r.one = raw
	} else {
		if _, ok := r.vals[c.key]; !ok {
			r.keys = append(r.keys, c.key)
		}
		r.vals[c.key] = raw
		r.mine()
	}
	return setRows(g.e.doc, g.in, list)
}

func (g *grid) locked() bool {
	if g.file != "" {
		g.e.note = "These numbers come from " + g.file + ". To type here, click Fill by hand."
	}
	return g.file != ""
}

func (g *grid) byHand() {
	e := g.e
	key, _ := feedOfPart(e.doc.Root(), e.doc.Root().At(g.in))
	e.changed(e.doc.Group(func() error { return dropFeed(e.doc, key) }))
}

func (g *grid) open(text string, at int) {
	if g.locked() {
		return
	}
	g.was, g.fresh = g.value(g.r, g.c), g.r >= len(g.rows)
	g.base, g.good, g.bad = *g.e.doc, *g.e.doc, ""
	g.f = newField(g.was)
	if text != "" {
		g.f = newField("")
		g.f.insert(text)
		g.typed()
	} else if at >= 0 {
		g.f.put(at)
	}
}

func (g *grid) typed() {
	*g.e.doc, g.bad = g.base, ""
	if v := g.f.String(); v != g.was {
		if err := g.put(v); err != nil {
			*g.e.doc, g.bad = g.good, plainError(err)
		}
	}
	g.good = *g.e.doc
	g.e.refresh()
}

func (g *grid) end(keep bool) bool {
	if g.f == nil {
		return true
	}
	if keep && g.bad != "" {
		return false
	}
	same := g.f.String() == g.was
	g.f, g.bad = nil, ""
	if !keep || same {
		*g.e.doc = g.base
		g.e.refresh()
		return true
	}
	g.e.changed(nil)
	return true
}

func (g *grid) done() {
	if !g.end(true) {
		g.end(false)
	}
}

func (g *grid) move(dr, dc int) {
	if dr > 0 && g.r+dr >= len(g.rows) && g.r < len(g.rows) {
		g.jump(len(g.rows), 0)
		return
	}
	g.jump(g.r+dr, g.c+dc)
}

func (g *grid) jump(r, c int) {
	r, c = min(max(r, 0), len(g.rows)), min(max(c, 0), len(g.cols)-1)
	moved := r != g.r
	g.r, g.c = r, c
	if g.room > 0 {
		g.top = min(max(g.top, g.r-g.room+1), g.r)
	}
	if moved {
		g.e.refresh()
	}
}

func (g *grid) next() {
	fresh := g.fresh && g.r < len(g.rows)
	if !g.end(true) {
		return
	}
	switch {
	case fresh && g.c < len(g.cols)-1:
		g.move(0, 1)
	case fresh:
		g.jump(g.r+1, 0)
	default:
		g.move(1, 0)
	}
	g.fresh = fresh && g.c > 0
}

func (g *grid) store(list []record) {
	g.e.changed(setRows(g.e.doc, g.in, list))
}

func (g *grid) drop() {
	g.done()
	if g.r < len(g.rows) && len(g.rows) > 1 {
		g.store(slices.Delete(slices.Clone(g.rows), g.r, g.r+1))
	}
}

func (g *grid) allMine() {
	g.done()
	for i := range g.rows {
		g.rows[i].mine()
	}
	g.store(g.rows)
}

func (g *grid) add() {
	g.done()
	g.jump(len(g.rows), 0)
	g.open("", 0)
}

func (g *grid) key(ev ui.Event) {
	e := g.e
	if g.f != nil {
		switch {
		case ev.Is("esc", "ctrl+z"):
			g.end(false)
		case ev.Is("enter", "down"):
			g.next()
		case ev.Is("up"):
			if g.end(true) {
				g.move(-1, 0)
			}
		case ev.Is("tab"):
			g.across(1)
		case ev.Is("shift+tab"):
			g.across(-1)
		default:
			was := g.f.String()
			if g.f.key(ev); g.f.String() != was {
				g.typed()
			}
		}
		return
	}
	switch {
	case ev.Is("esc"):
		e.closeSide()
	case ev.Is("ctrl+z"):
		e.undo()
	case ev.Is("ctrl+y", "ctrl+shift+z", "ctrl+r"):
		e.redo()
	case ev.Is("enter", "down"):
		g.move(1, 0)
	case ev.Is("up"):
		g.move(-1, 0)
	case ev.Is("left"):
		g.move(0, -1)
	case ev.Is("right"):
		g.move(0, 1)
	case ev.Is("tab"):
		g.across(1)
	case ev.Is("shift+tab"):
		g.across(-1)
	case ev.Is("pgdown"):
		g.move(max(g.room, 1), 0)
	case ev.Is("pgup"):
		g.move(-max(g.room, 1), 0)
	case ev.Is("home"):
		g.jump(0, g.c)
	case ev.Is("end"):
		g.jump(len(g.rows)-1, g.c)
	case ev.Is("backspace", "delete"):
		if g.open("", -1); g.f == nil {
			return
		}
		g.f.all()
		g.f.key(ev)
		g.typed()
	case ev.Printable():
		fresh := g.fresh
		g.open(ev.Text, -1)
		g.fresh = g.fresh || fresh
	}
}

func (g *grid) across(by int) {
	fresh := g.fresh
	if !g.end(true) {
		return
	}
	k := g.r*len(g.cols) + g.c + by
	if k >= 0 {
		g.jump(k/len(g.cols), k%len(g.cols))
	}
	g.fresh = fresh && g.c > 0
}

func (g *grid) sum() (float64, int) {
	c := g.c
	if !g.cols[c].number {
		c = slices.IndexFunc(g.cols, func(c column) bool { return c.number })
	}
	total := 0.0
	for i := range g.rows {
		if c < 0 {
			break
		}
		if f, ok := rows.Number(g.value(i, c)); ok {
			total += f
		}
	}
	return total, c
}

func (g *grid) noun(n int) string {
	s := "row"
	if g.attr == "items" {
		s = "line"
	}
	if n != 1 {
		s += "s"
	}
	return s
}

func (e *Editor) marked() (in string, list []record, row int) {
	switch s := e.side.(type) {
	case *grid:
		return s.in, s.rows, s.r
	case *pasted:
		return s.in, s.lines, s.r
	}
	return "", nil, 0
}

func (e *Editor) shownRoot() *tml.Node {
	if w, ok := e.side.(*whenPressed); ok && w.after != nil {
		return w.lit()
	}
	in, rows, at := e.marked()
	if rows == nil || at >= len(rows) || rows[at].vals == nil {
		return e.doc.Root()
	}
	if n := e.doc.Root().At(in); n == nil || n.Type != "bar" {
		return e.doc.Root()
	}
	list, d := slices.Clone(rows), *e.doc
	list[at] = colored(list[at], "info")
	if setRows(&d, in, list) != nil {
		return e.doc.Root()
	}
	return d.Root()
}

func colored(r record, role string) record {
	vals := map[string]json.RawMessage{"role": json.RawMessage(strconv.Quote(role))}
	for k, v := range r.vals {
		if k != "role" {
			vals[k] = v
		}
	}
	keys := slices.Clone(r.keys)
	if !slices.Contains(keys, "role") {
		keys = append(keys, "role")
	}
	return record{keys: keys, vals: vals}
}

func barZones(n, w int) (left, step int) {
	left, step, size := plot.Bar{Values: make([]float64, n), ShowValues: true}.Columns(w)
	return left - (step-size)/2, step
}

func (e *Editor) gridAt(in string, x, y, c int) (int, int, bool) {
	n, r, p := e.doc.Root().At(in), e.sc.rects[in], image.Pt(x, y)
	if n == nil || !p.In(r) || !e.hasRows(n) {
		return 0, c, false
	}
	list, _ := rowsIn(e.doc.Root(), n)
	if n.Type == "table" {
		row, key, ok := e.surf.TableCellAt(x, y)
		if !ok || row >= len(list) {
			return 0, 0, false
		}
		if l, ok := e.side.(*pasted); ok {
			c = slices.IndexFunc(l.t.Columns, func(col rows.Column) bool { return col.Key == key })
		} else {
			c = slices.IndexFunc(columnsOf(n, list), func(col column) bool { return col.key == key })
		}
		return row, c, c >= 0
	}
	if len(list) == 0 {
		return 0, c, true
	}
	if n.Type == "bar" && n.AttrString("dir") != "h" {
		left, step := barZones(len(list), r.Dx())
		return max(0, min((x-r.Min.X-left)/step, len(list)-1)), c, true
	}
	best := 0
	for i, s := range e.names(n, list, r) {
		if len(s) == 0 {
			continue
		}
		if n.Type == "line" || n.Type == "area" {
			if s[0].X <= x {
				best = i
			}
		} else if s[0].Y <= y {
			best = i
		}
	}
	return best, c, true
}

func (e *Editor) names(n *tml.Node, list []record, r image.Rectangle) [][]image.Point {
	cols := columnsOf(n, list)
	if len(cols) == 0 || e.page == nil {
		return nil
	}
	if n.Type == "bar" && n.AttrString("dir") != "h" || n.Type == "line" || n.Type == "area" {
		r.Min.Y = r.Max.Y - 1
	}
	spots := make([]spot, len(list))
	for i := range list {
		spots[i].text = shown(list[i].at(cols[0].key))
	}
	out := make([][]image.Point, len(list))
	for i, s := range e.inOrder(spots, r) {
		out[i] = s.at
	}
	return out
}

func (e *Editor) openGridAt(x, y int) bool {
	u, ok := e.sc.unit(e.sel)
	if !ok {
		return false
	}
	if n := e.doc.Root().At(u.in); !e.hasRows(n) || !image.Pt(x, y).In(u.r) {
		return false
	}
	r, c, ok := e.gridAt(u.in, x, y, -1)
	if !ok {
		return false
	}
	e.openGrid(u.in, r)
	if c >= 0 && e.grid != nil {
		e.grid.c = c
	}
	return true
}

func (e *Editor) drawRowMark() {
	in, list, row := e.marked()
	if n := e.doc.Root().At(in); list != nil && n != nil && row < len(list) {
		e.markRow(in, n, list, row, e.p.h.blue)
	}
}

func (e *Editor) markRow(in string, n *tml.Node, list []record, row int, c token.RGB) {
	p, h := &e.p, e.p.h
	r := e.sc.rects[in]
	names := e.names(n, list, r)
	if row >= len(names) {
		return
	}
	at := names[row]
	if n.Type == "table" && len(at) > 0 {
		actual, _, ok := e.surf.TableCellAt(at[0].X, at[0].Y)
		if !ok || actual != row {
			return
		}
	}
	if n.Type != "bar" || n.AttrString("dir") == "h" {
		if len(at) == 0 || n.Type == "line" || n.Type == "area" {
			return
		}
		for x := r.Min.X; x < r.Max.X; x++ {
			e.tint(x+e.canvas.X, at[0].Y+e.canvas.Y, token.Mix(h.bg, c, 0.35))
		}
		return
	}
	left, step := barZones(len(list), r.Dx())
	zone := cell.Rect{X: e.canvas.X + r.Min.X + left + row*step, Y: e.canvas.Y + r.Min.Y, W: step, H: r.Dy() - 1}
	b := p.f.Buf
	for y := zone.Y; y < zone.Y+zone.H; y++ {
		for x := zone.X; x < zone.X+zone.W; x++ {
			under := b.At(x, y)
			if bg := b.Tab.StyleOf(under.Style).Bg; !bg.IsDefault() && bg != p.fit(h.bg) {
				continue
			}
			if t := b.Tab.Text(under); under.Width > 0 && !blank(t) && !strings.Contains("▁▂▃▄▅▆▇█#", t) {
				p.over(x, y, t, c, h.bg, true)
			}
		}
	}
	if len(at) > 1 {
		for _, g := range at {
			x, y := g.X+e.canvas.X, g.Y+e.canvas.Y
			p.over(x, y, b.Tab.Text(b.At(x, y)), c, h.bg, true)
		}
	}
}

func (e *Editor) tint(x, y int, bg token.RGB) {
	if inRect(e.view, x, y) {
		e.shade(x, y, bg, false)
	}
}

func (e *Editor) drawSide() {
	p, h, r := &e.p, e.p.h, e.geo.list
	p.fill(r)
	end := r.X + r.W - 2
	p.box(r, h.ink, cut(e.side.title(), r.W-14), h.ink, solidLine)
	e.hit(r, "panel", -1, nil)
	p.text(end-7, r.Y, " Close ", h.dim, false)
	e.hit(cell.Rect{X: end - 7, Y: r.Y, W: 7, H: 1}, "side", -1, e.closeSide)
	e.side.draw()
}

func (g *grid) draw() {
	e := g.e
	p, h, r := &e.p, e.p.h, e.geo.list
	x, end := r.X+2, r.X+r.W-2

	count := len(g.rows)
	if g.r >= count {
		count = g.r + 1
	}
	roomy := r.H >= 34
	named := roomy || g.file != ""
	y, foot := r.Y+1, 4
	if named {
		foot = 8
		s := "Filled by hand"
		if g.file != "" {
			tail := ""
			if g.time != "" {
				tail = ", " + g.time
			}
			s = "From " + cut(g.file, end-x-5-len(tail)) + tail
		}
		if roomy {
			y, foot = r.Y+2, 14
		}
		p.text(x, y, s, h.dim, false)
		y += 2
	}
	g.room = max(r.Y+r.H-1-foot-y-1, 1)
	step := 1
	if roomy && count*2 <= g.room {
		step = 2
	}
	g.top = max(min(g.top, count-g.room), 0)
	lines := min(count, g.room)
	height := lines*step + step - 1
	e.drawCells(cell.Rect{X: x, Y: y, W: end - x, H: 1 + height}, step, lines, count)

	y += 1 + height
	if roomy || y+6 < r.Y+r.H {
		y++
	}
	total, c := g.sum()
	left := x + g.gutter() + 1
	if c >= 0 {
		p.text(left, y, "All added up", h.dim, false)
		s := number(total)
		p.text(end-2-ui.Width(s), y, s, h.ink, true)
	} else {
		p.text(left, y, strconv.Itoa(len(g.rows))+" "+g.noun(len(g.rows)), h.dim, false)
	}
	y++
	if roomy {
		y++
	}
	if g.file != "" {
		if roomy {
			p.text(x, y, strings.Repeat(string(p.rule()), end-x), h.line, false)
			y += 2
		} else {
			y = min(y+1, r.Y+r.H-2)
		}
		if named {
			y = g.drawFiles(x, y, end)
		}
		g.drawDone(x, y, end, named)
		return
	}
	if g.r < len(g.rows) {
		label, tail := "+ Add a "+g.noun(1), " "+strconv.Itoa(g.r+1)
		if end-left < 27 {
			label, tail = "+ Add", ""
		}
		p.text(left, y, label, h.ink, false)
		e.hit(cell.Rect{X: left, Y: y, W: len(label), H: 1}, "add row", -1, g.add)
		if len(g.rows) > 1 {
			label = "Remove " + g.noun(1) + tail
			p.text(end-2-len(label), y, label, h.dim, false)
			e.hit(cell.Rect{X: end - 2 - len(label), Y: y, W: len(label), H: 1}, "drop row", -1, g.drop)
		}
	}
	y++
	if roomy {
		y++
		p.text(x, y, strings.Repeat(string(p.rule()), end-x), h.line, false)
		y += 2
	}
	made := 0
	for i := range g.rows {
		if g.rows[i].sample() {
			made++
		}
	}
	bad, col := g.notNumber()
	if bad >= 0 {
		s := cut(strings.TrimSpace(g.value(bad, 0)), 12)
		if s == "" || col == 0 {
			s = "Row " + strconv.Itoa(bad+1)
		}
		p.text(x, y, cut(s+" has no number", end-x-6), h.coral, false)
		p.text(end-4, y, "Show", h.ink, true)
		e.hit(cell.Rect{X: end - 4, Y: y, W: 4, H: 1}, "side", -1, func() {
			g.done()
			g.jump(bad, col)
		})
	} else if made > 0 {
		s := strconv.Itoa(made) + " " + g.noun(made) + " are samples"
		if made == 1 {
			s = "1 " + g.noun(1) + " is a sample"
		}
		if ui.Width(s) > end-x-10 {
			s = strconv.Itoa(made) + " samples"
		}
		p.text(x, y, cut(s, end-x-10), h.readable(h.yellow, h.bg), false)
		p.text(end-8, y, "All mine", h.ink, true)
		e.hit(cell.Rect{X: end - 8, Y: y, W: 8, H: 1}, "all mine", -1, g.allMine)
	}
	if !roomy || made > 0 || bad >= 0 {
		y++
	}
	if (!roomy || made > 0 || bad >= 0) && (roomy || y+2 < r.Y+r.H) {
		y++
	}
	if roomy {
		y = g.drawFiles(x, y, end)
	}
	g.drawDone(x, y, end, roomy)
}

func (g *grid) isBad(r, c int) bool {
	if !g.cols[c].number {
		return false
	}
	_, ok := rows.Number(g.value(r, c))
	return !ok
}

func (g *grid) notNumber() (r, c int) {
	for r := range g.rows {
		for c := range g.cols {
			if g.isBad(r, c) {
				return r, c
			}
		}
	}
	return -1, 0
}

func (g *grid) drawDone(x, y, end int, roomy bool) {
	e := g.e
	p, h := &e.p, e.p.h
	w := p.pill(x, y, "  Done  ", h.green, h.on)
	e.hit(cell.Rect{X: x, Y: y, W: w, H: 1}, "done", -1, e.closeSide)
	label, do := "Open a file", func() { e.fileForRows(g.in) }
	if g.file != "" {
		label, do = "Fill by hand", g.byHand
	} else if !e.canOpen() {
		return
	}
	if at := end - len(label); !roomy && at > x+w {
		p.text(at, y, label, h.ink, false)
		e.hit(cell.Rect{X: at, Y: y, W: len(label), H: 1}, "side", -1, do)
	}
}

func (g *grid) drawFiles(x, y, end int) int {
	e := g.e
	p, h := &e.p, e.p.h
	line := func(label, tail string, do func()) {
		p.text(x, y, label, h.ink, true)
		if x+len(label)+2+len(tail) <= end {
			p.text(end-len(tail), y, tail, h.dim, false)
		}
		e.hit(cell.Rect{X: x, Y: y, W: end - x, H: 1}, "side", -1, do)
		y++
	}
	line("Paste", "Ctrl+Shift+V works here", func() { e.note = pasteKeys })
	switch {
	case g.file != "":
		if e.canOpen() {
			line("Open another file", "CSV or Excel", func() { e.fileForRows(g.in) })
		}
		line("Fill by hand", "", g.byHand)
	case e.canOpen():
		line("Open a file", "CSV or Excel", func() { e.fileForRows(g.in) })
	}
	return y + 1
}

func (p *paint) rule() rune {
	if p.plain {
		return '-'
	}
	return '─'
}

func (g *grid) gutter() int { return len(strconv.Itoa(max(len(g.rows), g.r+1))) + 2 }

func (e *Editor) drawCells(r cell.Rect, step, lines, count int) {
	p, h, g := &e.p, e.p.h, e.grid
	gut := g.gutter()
	left, wide := r.X+gut, r.W-gut
	n := min(len(g.cols), max((wide+1)/10, 1))
	first := max(g.c-n+1, 0)
	hue := h.columns()
	for k := range n {
		c := first + k
		x := left + k*(wide+1)/n
		w := left + (k+1)*(wide+1)/n - 1 - x
		col := hue[c%len(hue)]
		p.over(x, r.Y, pad(" "+cut(g.cols[c].name, w-2), w), h.on, col, true)
		ground := token.Mix(h.bg, col, 0.13)
		for y := r.Y + 1; y < r.Y+r.H; y++ {
			p.over(x, y, pad("", w), h.ink, ground, false)
		}
		for i := range lines {
			at, y := g.top+i, r.Y+i*step+step
			box := cell.Rect{X: x, Y: y, W: w, H: 1}
			bg, ink, bold := ground, h.ink, false
			switch {
			case at == g.r && c == g.c:
				bg, ink, bold = h.blue, h.on, true
			case at == g.r:
				bg, bold = token.Mix(h.bg, h.blue, 0.4), true
			case at < len(g.rows) && g.rows[at].sample():
				ink = h.dim
			}
			if at < len(g.rows) && g.isBad(at, c) && (at != g.r || c != g.c) {
				bg, ink = token.Mix(h.bg, h.coral, 0.4), h.coral
			}
			if at == g.r && c == g.c && g.f != nil {
				p.cellField(g.f, box, g.left(g.c))
			} else if g.left(c) {
				p.over(x, y, pad(" "+cut(g.value(at, c), w-2), w), ink, bg, bold)
			} else {
				p.over(x, y, lpad(cut(g.value(at, c), w-3)+"  ", w), ink, bg, bold)
			}
			e.hit(box, "cell", -1, func() { g.click(at, c, box) })
		}
	}
	for i := range lines {
		if at := g.top + i; at < count {
			s := strconv.Itoa(at + 1)
			p.text(r.X+gut-2-len(s), r.Y+i*step+step, s, h.line, false)
		}
	}
}

func (g *grid) left(c int) bool { return !g.cols[c].number }

func (g *grid) click(r, c int, box cell.Rect) {
	if g.f != nil && r == g.r && c == g.c {
		if g.left(c) {
			g.f.put(g.e.mx - box.X - 1)
		} else {
			g.f.put(len(g.f.text) - (box.X + box.W - 2 - g.e.mx))
		}
		return
	}
	g.done()
	same := r == g.r && c == g.c
	g.jump(r, c)
	if same || g.r == len(g.rows) {
		g.open("", len([]rune(g.value(g.r, g.c))))
	}
}

func (p *paint) cellField(f *field, r cell.Rect, left bool) {
	h := p.h
	p.over(r.X, r.Y, pad("", r.W), h.on, h.blue, true)
	from, used := 0, 0
	for i := len(f.text); i > 0; i-- {
		if used += ui.Width(string(f.text[i-1])); used > r.W-3 {
			from = min(i, f.at)
			break
		}
	}
	a, b := f.marked()
	x := r.X + max(r.W-2-ui.Width(string(f.text[from:])), 1)
	if left {
		x = r.X + 1
	}
	for i := from; i <= len(f.text) && x < r.X+r.W; i++ {
		s := " "
		if i < len(f.text) {
			s = string(f.text[i])
		}
		fg, bg := h.on, h.blue
		if i == f.at || i >= a && i < b {
			fg, bg = h.bg, h.ink
		}
		p.over(x, r.Y, s, fg, bg, true)
		x += ui.Width(s)
	}
}

func pad(s string, w int) string { return s + strings.Repeat(" ", max(w-ui.Width(s), 0)) }

func lpad(s string, w int) string { return strings.Repeat(" ", max(w-ui.Width(s), 0)) + s }
