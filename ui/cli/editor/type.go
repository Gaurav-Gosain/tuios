package editor

import (
	"encoding/json"
	"image"
	"slices"
	stdsort "sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

var (
	errNumber = plainSentence("Type a number here, such as 12 or 3.5.")
	errEmpty  = plainSentence("Type a word here, or press Esc to put the old words back.")
)

const (
	changesItself = "These words come from your data, so they change by themselves."
	noBreakSpace  = rune(0xA0)
)

type spot struct {
	id    string
	text  string
	r     image.Rectangle
	wraps bool
	tall  bool
	words bool
	num   bool
	set   func(string) error
	at    []image.Point
}

type typing struct {
	unit string
	id   string
	was  string
	f    *field
	base edit.Doc
	good edit.Doc
	last image.Point
	room int
	bad  string
	pull bool
	then bool

	table  bool
	edited bool
	box    cell.Rect
	from   int
}

func wordy(n *tml.Node) bool {
	if tml.ContentOf(n.Type) != tml.ContentInline {
		return false
	}
	for _, c := range n.Children {
		if !c.IsText() {
			return false
		}
	}
	return true
}

func wordsOf(n *tml.Node) string {
	s := ""
	for _, c := range n.Children {
		s += c.Text
	}
	return s
}

func (e *Editor) spots(ptr string) (out []spot, live []image.Rectangle) {
	if e.sc == nil || e.page == nil {
		return nil, nil
	}
	var walk func(ptr string)
	walk = func(ptr string) {
		n, r := e.doc.Root().At(ptr), e.sc.rects[ptr]
		if n == nil || n.IsText() || r.Empty() || n.AttrString("each") != "" {
			return
		}
		mine, own := e.spotsOf(ptr, n, r)
		if own {
			live = append(live, r)
		}
		for i := range mine {
			if mine[i].at == nil {
				e.find(&mine[i])
			}
		}
		out = append(out, mine...)
		if n.Type == "list" || n.Type == "table" || wordy(n) {
			return
		}
		for i := range n.Children {
			walk(childPtr(ptr, i))
		}
	}
	walk(ptr)
	return out, live
}

func (e *Editor) spotsOf(ptr string, n *tml.Node, r image.Rectangle) (out []spot, live bool) {
	attr := func(name string, where image.Rectangle) {
		v := n.AttrString(name)
		if key, _, _, ok := counterIn(v); ok && name == "value" && isNumber(stateOf(e.doc.Root()).vals[key]) {
			out = append(out, spot{id: ptr + " value", text: e.valueOf(e.doc.Root(), n), r: where, num: true, set: func(s string) error { return e.setCount(ptr, key, s) }})
			return
		}
		if isLive(v) {
			live = true
			return
		}
		out = append(out, spot{id: ptr + " " + name, text: plain(v), r: where, num: name == "value", set: func(s string) error { return e.setAttr(ptr, name, s) }})
	}
	row := func(y int) image.Rectangle { return image.Rect(r.Min.X, y, r.Max.X, y+1) }
	switch {
	case wordy(n):
		s := wordsOf(n)
		if isLive(s) {
			return nil, true
		}
		return []spot{{id: ptr, text: plain(s), r: r, wraps: true, words: true, set: func(v string) error {
			if blank(v) {
				v = string(noBreakSpace)
			}
			return e.doc.SetText(ptr, literal(v))
		}}}, false
	case n.Type == "card":
		attr("title", image.Rect(r.Min.X+3, r.Min.Y, r.Max.X-1, r.Min.Y+1))
	case n.Type == "stat":
		attr("value", r)
		under := r
		if len(out) > 0 {
			d := plot.Digits{Text: out[0].text}
			out[0].tall = r.Dy() >= bigRows && d.Drawable() && !e.p.plain && d.Width(plot.Braille) <= r.Dx()
			if out[0].tall {
				under = row(r.Min.Y + bigRows)
			}
		}
		for _, name := range []string{"label", "delta"} {
			if n.AttrString(name) != "" {
				attr(name, under)
			}
		}
	case n.Type == "gauge" || n.Type == "progress":
		attr("value", r)
		if n.Type == "gauge" && len(out) > 0 {
			s := &out[0]
			e.find(s)
			if len(s.at) == 0 {
				s.at = []image.Point{image.Pt(max(r.Min.X, r.Max.X-12), r.Min.Y)}
			}
		}
	case slices.Contains([]string{"toggle", "checkbox", "input", "textarea", "select", "slider"}, n.Type):
		if n.AttrString("label") != "" {
			attr("label", r)
		}
	case n.Type == "bar" || n.Type == "line" || n.Type == "area" || n.Type == "pie" || n.Type == "list":
		return e.dataSpots(ptr, n, r)
	case n.Type == "table":
		for i, c := range n.Children {
			if c.Type == "column" && c.AttrString("title") != "" {
				at := childPtr(ptr, i)
				out = append(out, spot{id: at + " title", text: plain(c.AttrString("title")), r: r, set: func(s string) error { return e.setAttr(at, "title", s) }})
			}
		}
		more, live := e.dataSpots(ptr, n, r)
		return e.inOrder(append(out, more...), r), live
	}
	return out, live
}

func (e *Editor) setCount(ptr, key, v string) error {
	before, n, after, ok := numberIn(strings.TrimSpace(v))
	if !ok {
		return errNumber
	}
	return e.doc.Group(func() error {
		if isSample(e.doc.Root().At(ptr)) {
			if err := e.doc.Unset(ptr, "id"); err != nil {
				return err
			}
		}
		if err := addState(e.doc, key, n); err != nil {
			return err
		}
		return e.doc.Set(ptr, "value", literal(before)+"{state."+key+"}"+literal(after))
	})
}

func (e *Editor) setAttr(ptr, name, v string) error {
	n := e.doc.Root().At(ptr)
	c, _ := tml.Lookup(n.Type)
	for _, a := range c.Attrs {
		if a.Name != name {
			continue
		}
		if a.Type == tml.TNumber {
			v = strings.TrimSpace(v)
			if top := n.AttrString("max"); n.Type == "gauge" && name == "value" && (top == "" || top == "100") {
				v = strings.TrimSpace(strings.TrimSuffix(v, "%"))
			}
			if !isNumber(json.RawMessage(v)) {
				return errNumber
			}
		}
		if v == "" && !a.Required {
			return e.doc.Unset(ptr, name)
		}
	}
	return e.doc.Group(func() error {
		if name == "value" && isSample(n) {
			if err := e.doc.Unset(ptr, "id"); err != nil {
				return err
			}
		}
		return e.doc.Set(ptr, name, literal(v))
	})
}

var itemField = lazyRE(`\{item\.(\w+)\}`)

func itemFields(n *tml.Node) []string {
	var out []string
	n.Walk(func(c *tml.Node, _ string) bool {
		for _, m := range itemField().FindAllStringSubmatch(c.Text+c.AttrString("label"), -1) {
			out = append(out, m[1])
		}
		return true
	})
	if out == nil {
		return []string{""}
	}
	return out
}

func (e *Editor) dataSpots(ptr string, n *tml.Node, r image.Rectangle) (out []spot, live bool) {
	fields := []string{n.AttrString("x"), n.AttrString("y")}
	where, sure := r, 1
	switch n.Type {
	case "bar", "line", "area":
		if n.AttrString("dir") != "h" {
			where, fields = image.Rect(r.Min.X, r.Max.Y-1, r.Max.X, r.Max.Y), fields[:1]
		}
	case "pie":
		fields = []string{n.AttrString("label"), n.AttrString("v")}
	case "list":
		fields = itemFields(n)
	case "table":
		fields, sure = nil, 1<<30
		for _, c := range n.Children {
			if c.Type == "column" {
				fields = append(fields, c.AttrString("field"))
			}
		}
	}
	rows, ok := rowsIn(e.doc.Root(), n)
	if !ok {
		return nil, true
	}
	for i, rec := range rows {
		for k, name := range fields {
			raw, ok := rec.vals[name]
			if name == "" {
				raw, ok = rec.one, rec.vals == nil
			}
			if !ok {
				continue
			}
			out = append(out, spot{id: ptr + " " + strconv.Itoa(i) + " " + name, text: shown(raw), r: where, num: isNumber(raw), set: func(s string) error {
				return e.setCell(ptr, i, name, s, isNumber(raw) && k >= sure)
			}})
		}
	}
	return e.inOrder(out, where), false
}

func (e *Editor) setCell(ptr string, i int, name, s string, number bool) error {
	rows, ok := rowsIn(e.doc.Root(), e.doc.Root().At(ptr))
	if !ok || i >= len(rows) {
		return edit.ErrNoPart
	}
	old := rows[i].one
	if name != "" {
		old = rows[i].vals[name]
	}
	raw := json.RawMessage(jsonText(s))
	if t := json.RawMessage(strings.TrimSpace(s)); isNumber(old) && isNumber(t) {
		raw = t
	} else if number {
		return errNumber
	}
	if name == "" {
		rows[i].one = raw
	} else {
		rows[i].vals[name] = raw
		rows[i].mine()
	}
	return setRows(e.doc, ptr, rows)
}

type glyph struct {
	p image.Point
	s string
	w int
}

func (e *Editor) glyphs(r image.Rectangle) []glyph {
	b := e.page
	r = r.Intersect(image.Rect(0, 0, b.W, b.H))
	out := make([]glyph, 0, max(r.Dx()*r.Dy(), 0))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if c := b.At(x, y); c.Width > 0 {
				out = append(out, glyph{image.Pt(x, y), b.Tab.Text(c), int(c.Width)})
			}
		}
	}
	return out
}

func (e *Editor) find(s *spot) {
	switch {
	case s.tall:
		s.at = []image.Point{s.r.Min}
		for i := range len(s.text) {
			s.at = append(s.at, s.r.Min.Add(image.Pt(plot.Digits{Text: s.text[:i+1]}.Width(plot.Braille)+1, 0)))
		}
	case s.text == "":
		s.at = []image.Point{s.r.Min}
	default:
		if s.at, _ = match(e.glyphs(s.r), s.text, s.wraps); s.at == nil && s.words && !s.r.Empty() {
			s.at = []image.Point{s.r.Min}
		}
	}
}

func (e *Editor) inOrder(list []spot, r image.Rectangle) []spot {
	g := e.glyphs(r)
	for i := range list {
		if list[i].text == "" {
			list[i].at = []image.Point{}
			continue
		}
		at, end := match(g, list[i].text, false)
		if at != nil {
			list[i].at, g = at, g[end:]
		} else {
			list[i].at = []image.Point{}
		}
	}
	return list
}

func starts(words []rune, s string) bool {
	n := utf8.RuneCountInString(s)
	return n > 0 && n <= len(words) && strings.EqualFold(string(words[:n]), s)
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func match(g []glyph, text string, wraps bool) ([]image.Point, int) {
	words := []rune(text)
	first := -1
	for idx, r := range words {
		if !blank(string(r)) {
			first = idx
			break
		}
	}
	if first < 0 {
		return nil, 0
	}
	for i := range g {
		if !starts(words[first:], g[i].s) || i > 0 && !wraps && g[i-1].p.Y == g[i].p.Y && !blank(g[i-1].s) {
			continue
		}
		if at, end, ok := matchAt(g, i, words, first, wraps); ok {
			return at, end
		}
	}
	return nil, 0
}

func matchAt(g []glyph, i int, words []rune, first int, wraps bool) ([]image.Point, int, bool) {
	at := make([]image.Point, 0, len(words)+1)
	for k := range first {
		at = append(at, g[i].p.Sub(image.Pt(first-k, 0)))
	}
	next := g[i].p
	for k := first; k < len(words); {
		if blank(string(words[k])) {
			at = append(at, next)
			if i < len(g) && g[i].p == next && blank(g[i].s) {
				i++
			}
			next.X++
			k++
			continue
		}
		if wraps && k > first && (blank(string(words[k-1])) || i < len(g) && g[i].p != next) {
			for i < len(g) && blank(g[i].s) {
				i++
			}
		}
		if i >= len(g) || !wraps && g[i].p != next || !starts(words[k:], g[i].s) {
			return nil, 0, false
		}
		for range utf8.RuneCountInString(g[i].s) {
			at = append(at, g[i].p)
			k++
		}
		next = g[i].p.Add(image.Pt(g[i].w, 0))
		i++
	}
	return append(at, next), i, true
}

func (e *Editor) hitSpot(s *spot, p image.Point) bool {
	if len(s.at) == 0 {
		return false
	}
	end := s.at[len(s.at)-1]
	if s.tall {
		return p.In(image.Rect(s.r.Min.X, s.r.Min.Y, max(end.X, s.r.Min.X+1), s.r.Min.Y+bigRows))
	}
	if !slices.Contains(s.at, p) && !slices.Contains(s.at, p.Sub(image.Pt(1, 0))) {
		return false
	}
	ptr, id, _ := strings.Cut(s.id, " ")
	if row, field, ok := e.surf.TableCellAt(p.X, p.Y); ok {
		return id == strconv.Itoa(row)+" "+field
	}
	n := e.doc.Root().At(ptr)
	return n == nil || n.Type != "table"
}

func (s *spot) caret(p image.Point) int {
	best := 0
	for i, a := range s.at {
		if (s.tall || a.Y == p.Y) && a.X <= p.X && (i == 0 || s.at[i-1] != a) {
			best = i
		}
	}
	return best
}

func (e *Editor) typeAt(x, y int, word bool) bool {
	p := image.Pt(x, y)
	under := e.sc.unitsAt(x, y)
	if len(under) == 0 {
		return false
	}
	top := under[0].ptr
	all, live := e.spots(top)
	for i := range all {
		if e.hitSpot(&all[i], p) {
			e.startTyping(top, &all[i])
			if f := e.typing.f; !all[i].num {
				if f.put(all[i].caret(p)); word {
					f.word(f.at)
				}
			}
			return true
		}
	}
	for i := range all {
		s := &all[i]
		if len(s.at) > 0 && p.In(s.r) && (s.words || s.tall || strings.HasSuffix(s.id, " title") && s.r.Dy() == 1 || strings.HasSuffix(s.id, " label")) {
			e.startTyping(top, s)
			if !s.num {
				e.typing.f.put(len(e.typing.f.text))
			}
			return true
		}
	}
	for _, r := range live {
		if p.In(r) {
			e.note = changesItself
			return false
		}
	}
	return false
}

func (e *Editor) turns(unit string) (all []spot, live []image.Rectangle) {
	all, live = e.spots(unit)
	all = slices.DeleteFunc(all, func(s spot) bool { return len(s.at) == 0 })
	if hasNumber(e.doc.Root().At(content(e.doc.Root(), unit))) {
		stdsort.SliceStable(all, func(i, j int) bool { return all[i].num && !all[j].num })
	}
	return all, live
}

func hasNumber(n *tml.Node) bool {
	return n != nil && (n.Type == "stat" || n.Type == "gauge" || n.Type == "progress")
}

func (e *Editor) typeOne(end string) bool {
	all, _ := e.turns(e.sel)
	i := -1
	for idx, s := range all {
		if strings.HasSuffix(s.id, end) {
			i = idx
			break
		}
	}
	if i < 0 {
		return false
	}
	e.startTyping(e.sel, &all[i])
	e.typing.then = end == " value" && len(all) > 1
	return true
}

func (e *Editor) typeSelected() bool {
	root := e.doc.Root()
	if in := content(root, e.sel); hasNumber(root.At(in)) && e.typeOne(" value") {
		return true
	}
	all, live := e.turns(e.sel)
	if len(all) > 0 {
		e.startTyping(e.sel, &all[0])
		return true
	}
	if len(live) > 0 {
		e.note = changesItself
	}
	return len(live) > 0
}

func (e *Editor) startTyping(unit string, s *spot) {
	e.menu, e.press, e.drag, e.focus = nil, nil, nil, onCanvas
	e.note, e.bad, e.sel = "", false, unit
	e.typing = &typing{unit: unit, id: s.id, was: s.text, f: newField(s.text), base: *e.doc, good: *e.doc, last: s.at[0], room: s.r.Max.X - s.at[0].X}
	ptr, _, _ := strings.Cut(s.id, " ")
	n := e.doc.Root().At(ptr)
	e.typing.table = s.num && n != nil && n.Type == "table"
	e.typing.f.all()
}

func (e *Editor) naming() bool {
	return e.typing != nil && e.typing.id == "app title"
}

func (e *Editor) renameApp() {
	e.startTyping(e.sel, &spot{id: "app title", text: e.title(), at: []image.Point{{}}})
}

func (e *Editor) spotNow() (spot, bool) {
	if e.naming() {
		return spot{set: func(v string) error {
			if blank(v) {
				return plainSentence("Type a name for your app.")
			}
			return e.doc.Set("", "title", v)
		}}, true
	}
	all, _ := e.spots(e.typing.unit)
	i := -1
	for idx, s := range all {
		if s.id == e.typing.id {
			i = idx
			break
		}
	}
	if i < 0 {
		return spot{}, false
	}
	s, now := all[i], e.typing.f.String()
	if s.words && s.text != now && !blank(now) {
		s.text = now
		e.find(&s)
	}
	return s, true
}

func (e *Editor) typed() {
	t := e.typing
	t.edited = t.table
	*e.doc, t.bad = t.base, ""
	if v := t.f.String(); v != t.was {
		s, ok := e.spotNow()
		err := edit.ErrNoPart
		if ok {
			err = s.set(v)
		}
		if err != nil {
			*e.doc, t.bad = t.good, plainError(err)
		} else if s.words && blank(v) {
			t.bad = errEmpty.Error()
		}
	}
	t.good = *e.doc
	e.refresh()
}

func plainError(err error) string {
	msg, _, _ := strings.Cut(err.Error(), "\n")
	if strings.Contains(msg, "(limit at ") {
		return "That is too much for one page. Use fewer rows, or open a file."
	}
	return msg
}

func (e *Editor) endTyping(keep bool) bool {
	t := e.typing
	if keep && t.bad != "" {
		return false
	}
	e.typing = nil
	if !keep || t.f.String() == t.was {
		*e.doc = t.base
		e.refresh()
		return true
	}
	e.changed(nil)
	return true
}

func (e *Editor) nextWords(by int) {
	unit, id := e.typing.unit, e.typing.id
	if !e.endTyping(true) {
		return
	}
	e.render(e.sc.size.Dx(), e.sc.size.Dy())
	all, _ := e.turns(unit)
	for i := range all {
		if all[i].id == id {
			e.startTyping(unit, &all[(i+by+len(all))%len(all)])
			return
		}
	}
}

func (e *Editor) typeKey(ev ui.Event) {
	switch {
	case ev.Is("esc", "ctrl+z"):
		e.endTyping(false)
	case e.naming() && ev.Is("tab", "shift+tab"):
		e.endTyping(true)
	case ev.Is("enter") && e.typing.then:
		e.nextWords(1)
	case ev.Is("enter"):
		e.endTyping(true)
	case ev.Is("tab"):
		e.nextWords(1)
	case ev.Is("shift+tab"):
		e.nextWords(-1)
	default:
		was := e.typing.f.String()
		if e.typing.f.key(ev); e.typing.f.String() != was {
			e.typed()
		}
	}
}

func (e *Editor) typeMouse(m ui.Mouse) bool {
	t := e.typing
	if m.Action == ui.Release {
		t.pull = false
		return true
	}
	if m.Action != ui.Press && (m.Action != ui.Motion || !t.pull) {
		return true
	}
	s, ok := e.spotNow()
	p, f := image.Pt(m.X-e.canvas.X, m.Y-e.canvas.Y), t.f
	onField := inRect(t.box, m.X, m.Y)
	at := s.caret(p)
	if onField {
		at = t.from + m.X - t.box.X
	}
	switch {
	case m.Action == ui.Motion:
		hitY := false
		if ok && !s.tall {
			for _, a := range s.at {
				if a.Y == p.Y {
					hitY = true
					break
				}
			}
		}
		if onField || ok && (s.tall || hitY) {
			f.at = min(at, len(f.text))
		}
		return true
	case m.Button == ui.Left && (onField || ok && e.hitSpot(&s, p)):
		if t.edited {
			m.Count = 1
			t.edited = false
		}
		if f.put(at); m.Count == 2 {
			f.word(f.at)
		} else if m.Count > 2 {
			f.all()
		}
		t.pull = m.Count < 2
		return true
	}
	return !e.endTyping(t.bad == "")
}

func (p *paint) typeBg() token.RGB { return token.Mix(p.h.bg, p.h.line, 0.6) }

func (e *Editor) drawTyping() {
	if e.naming() {
		return
	}
	t, p := e.typing, &e.p
	s, ok := e.spotNow()
	t.box = cell.Rect{}
	if !ok || len(s.at) != len(t.f.text)+1 || t.table && !e.hitSpot(&s, s.at[0]) {
		x := t.last.X + e.canvas.X
		w := min(max(t.room, 12), e.geo.pane.X+e.geo.pane.W-1-x)
		y := t.last.Y + e.canvas.Y
		first := -1
		if t.table && t.pull {
			first = t.from
		}
		t.from = p.fieldAt(t.f, x, y, w, first)
		if t.table {
			t.box = cell.Rect{X: x, Y: y, W: w, H: 1}
		}
		return
	}
	t.last, t.room = s.at[0], s.r.Max.X-s.at[0].X
	if t.table {
		end := s.at[len(s.at)-1]
		t.from = len(t.f.text)
		t.box = cell.Rect{X: e.canvas.X + end.X, Y: e.canvas.Y + end.Y, W: 1, H: 1}
	}
	rows := 1
	if s.tall {
		rows = bigRows
	}
	shade := func(at image.Point, w int, bg token.RGB, flip bool) {
		for y := range rows {
			for x := range w {
				e.shade(at.X+e.canvas.X+x, at.Y+e.canvas.Y+y, bg, flip)
			}
		}
	}
	from, to := t.f.marked()
	for i, a := range s.at[:len(s.at)-1] {
		w := 1
		if b := s.at[i+1]; b.Y == a.Y {
			w = b.X - a.X
		}
		marked := i >= from && i < to
		if s.tall && marked {
			shade(a, w, token.Mix(p.h.bg, p.h.blue, 0.45), false)
			continue
		}
		shade(a, w, p.typeBg(), marked)
	}
	if from != to {
		return
	}
	at := s.at[t.f.at]
	if s.tall {
		at.X--
	}
	shade(at, 1, p.h.ink, !s.tall)
}

func (e *Editor) shade(x, y int, bg token.RGB, flip bool) {
	b := e.p.f.Buf
	if !inRect(e.geo.pane, x, y) {
		return
	}
	c := b.At(x, y)
	st := b.Tab.StyleOf(c.Style)
	st.Bg = b.Tab.StyleOf(e.p.pen(e.p.h.ink, bg, 0)).Bg
	if flip {
		st = b.Tab.StyleOf(e.p.pen(e.p.h.bg, e.p.h.ink, cell.Bold))
	} else if bg == e.p.typeBg() {
		st.Fg = b.Tab.StyleOf(e.p.pen(e.p.h.ink, bg, 0)).Fg
	}
	c.Style = b.Tab.Style(st)
	b.Set(x, y, c)
}
