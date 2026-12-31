package editor

import (
	"encoding/csv"
	"encoding/json"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/tml/rows"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

type ask struct {
	attr, key string
	words     string
	short     string
	number    bool
	col       int
}

type cellWas struct {
	r, c int
	v    string
}

type pasted struct {
	e      *Editor
	in     string
	base   edit.Doc
	text   string
	file   string
	t      *rows.Table
	asks   []ask
	out    []bool
	steps  []cellWas
	r, c   int
	top    int
	left   int
	room   int
	lines  []record
	wide   int
	area   cell.Rect
	f      *field
	bad    string
	failed bool
}

func (e *Editor) paste(in, text string) {
	n := e.doc.Root().At(in)
	if n == nil || !e.hasRows(n) {
		return
	}
	l := &pasted{e: e, in: in, text: text}
	if !l.read(nil) {
		return
	}
	e.openSide(l)
	l.base = *e.doc
	l.show()
}

func (l *pasted) read(header *bool) bool {
	var t *rows.Table
	var err error
	if header == nil {
		t, err = rows.Parse(l.text)
	} else {
		t, err = rows.ParseHeader(l.text, *header)
	}
	if err != nil {
		l.e.fail(sentence(err))
		return false
	}
	t.Rows = slices.DeleteFunc(t.Rows, func(r []string) bool {
		for _, s := range r {
			if strings.TrimSpace(s) != "" {
				return false
			}
		}
		return true
	})
	if len(t.Rows) == 0 {
		l.e.note, l.e.bad = "There are no rows in what you pasted.", true
		return false
	}
	l.start(t)
	return true
}

func (l *pasted) start(t *rows.Table) {
	l.t, l.out, l.steps = t, make([]bool, len(t.Columns)), nil
	l.asks = asksOf(l.e.doc.Root(), l.e.doc.Root().At(l.in))
	l.guess()
	l.r, l.c, l.top, l.left = 0, 0, 0, 0
	best := 0.0
	for _, a := range l.asks {
		if a.number && a.col >= 0 {
			l.c = a.col
			for i := range t.Rows {
				if f, ok := rows.Number(t.Rows[i][a.col]); ok && f > best {
					best, l.r = f, i
				}
			}
			break
		}
	}
}

func sentence(err error) error { return plainSentence(err.Error()) }

type plainSentence string

func (s plainSentence) Error() string {
	if s == "" {
		return ""
	}
	out := strings.ToUpper(string(s[:1])) + string(s[1:])
	if !strings.HasSuffix(out, ".") {
		out += "."
	}
	return out
}

func asksOf(root, n *tml.Node) []ask {
	s := seriesOf(n)
	first, _, _ := strings.Cut(s.value, ",")
	s.value = strings.TrimSpace(first)
	switch n.Type {
	case "bar", "line", "area":
		under, high, short, how := "What stands under the bars?", "How high are they?", "under bars", "how high"
		switch {
		case n.Type == "bar" && n.AttrString("dir") == "h":
			under, high, short, how = "What are the names?", "How long are the bars?", "names", "how long"
		case n.Type == "line":
			under, high, short = "What stands under the line?", "How high is it?", "under line"
		case n.Type == "area":
			under, short = "What stands under the hills?", "under hills"
		}
		return []ask{{attr: "x", key: s.label, words: under, short: short}, {attr: "y", key: s.value, words: high, short: how, number: true}}
	case "pie":
		return []ask{{attr: "label", key: s.label, words: "What are the names?", short: "names"}, {attr: "v", key: s.value, words: "How big are they?", short: "how big", number: true}}
	case "list":
		list, _ := rowsIn(root, n)
		var out []ask
		for _, c := range columnsOf(n, list) {
			if len(list) > 0 {
				if v := string(list[0].at(c.key)); v == "true" || v == "false" {
					continue
				}
			}
			out = append(out, ask{key: c.key, words: "Which one is " + c.name + "?", short: strings.ToLower(c.name), number: c.number})
		}
		if len(out) == 1 {
			out[0].words, out[0].short = "What do the lines say?", "the words"
		}
		return out
	}
	return nil
}

func (l *pasted) guess() {
	used := map[int]bool{}
	for i := range l.asks {
		a := &l.asks[i]
		a.col = -1
		if len(l.asks) > 2 {
			for j, c := range l.t.Columns {
				if !used[j] && strings.EqualFold(c.Key, a.key) {
					a.col = j
				}
			}
		}
		from, first := l.t.Names, l.t.X
		if a.number {
			from, first = l.t.Heights, l.t.Y
		}
		if a.col < 0 && first >= 0 && !used[first] {
			a.col = first
		}
		for _, j := range from {
			if a.col < 0 && !used[j] {
				a.col = j
			}
		}
		if a.col < 0 && !a.number && a.attr == "" && len(l.asks) == 1 {
			a.col = 0
		}
		if a.col >= 0 {
			used[a.col] = true
		}
	}
}

func (l *pasted) askAt(col int) int {
	for i, a := range l.asks {
		if a.col == col {
			return i
		}
	}
	return -1
}

func (l *pasted) key1(i int) string {
	c := l.t.Columns[l.asks[i].col]
	if l.asks[i].attr == "" || !l.linked() && (!l.t.Header || strings.EqualFold(c.Key, l.asks[i].key)) {
		return l.asks[i].key
	}
	return c.Key
}

func (l *pasted) list() []record {
	root := l.base.Root()
	old, _ := rowsIn(root, root.At(l.in))
	out := make([]record, len(l.t.Rows))
	for i, row := range l.t.Rows {
		if len(l.asks) == 0 {
			r := record{vals: map[string]json.RawMessage{}}
			for j, c := range l.t.Columns {
				if l.out[j] {
					continue
				}
				r.keys = append(r.keys, c.Key)
				r.vals[c.Key] = cellValue(row[j], c.Kind == "number")
			}
			out[i] = r
			continue
		}
		if len(old) > 0 && old[0].vals == nil || l.asks[0].key == "" {
			out[i] = record{one: cellValue(row[max(l.asks[0].col, 0)], false)}
			continue
		}
		r := record{vals: map[string]json.RawMessage{}}
		for k, a := range l.asks {
			key, v := a.key, json.RawMessage(`""`)
			if a.number {
				v = json.RawMessage("0")
			}
			if a.col >= 0 {
				key, v = l.key1(k), cellValue(row[a.col], a.number)
			} else if i < len(old) && old[i].at(a.key) != nil {
				v = old[i].at(a.key)
			}
			r.keys = append(r.keys, key)
			r.vals[key] = v
		}
		if len(old) > 0 && l.e.doc.Root().At(l.in).Type == "list" {
			for _, k := range old[0].keys {
				if v := string(old[0].at(k)); v == "true" || v == "false" {
					if k != sampleKey {
						r.keys = append(r.keys, k)
						r.vals[k] = json.RawMessage("false")
					}
				}
			}
		}
		out[i] = r
	}
	return out
}

func cellValue(s string, number bool) json.RawMessage {
	s = strings.TrimSpace(s)
	if number {
		if _, ok := rows.Number(s); ok {
			return gridNumberLiteral(s)
		}
	}
	return jsonText(tml.Sanitize(s))
}

func (l *pasted) linked() bool {
	return l.file != "" && l.base.Root().At(l.in).Type != "list"
}

func (l *pasted) apply(d *edit.Doc) error {
	return d.Group(func() error {
		root := d.Root()
		n := root.At(l.in)
		key := stateKey(n.AttrString(rowsAttr(n)))
		if l.linked() {
			if k := keyOfFile(root, l.file); k != "" && k != key {
				key = k
			} else if key == "" {
				name := baseName(l.file)
				key = feedSlug(root, strings.TrimSuffix(name, path.Ext(name)))
			}
			if err := d.Set(l.in, rowsAttr(n), "state."+key); err != nil {
				return err
			}
		} else if err := dropFeed(d, key); err != nil {
			return err
		}
		if len(l.asks) == 0 {
			if err := l.columns(d); err != nil {
				return err
			}
		}
		for i, a := range l.asks {
			if a.attr == "" || a.col < 0 || l.key1(i) == a.key && n.AttrString(a.attr) == a.key {
				continue
			}
			if err := renameField(d, l.in, key, a.attr, a.key, l.key1(i)); err != nil {
				return err
			}
		}
		l.lines = l.list()
		if l.linked() {
			return setFeed(d, key, l.file, l.t, time.Now())
		}
		return setRows(d, l.in, l.lines)
	})
}

func renameField(d *edit.Doc, in, key, attr, was, now string) error {
	if err := d.Set(in, attr, now); err != nil || key == "" {
		return err
	}
	parts, numbers := usesKey(d.Root(), key)
	for _, ptr := range parts {
		n := d.Root().At(ptr)
		for _, a := range []string{"x", "y", "label", "v"} {
			if n.AttrString(a) == was {
				if err := d.Set(ptr, a, now); err != nil {
					return err
				}
			}
		}
	}
	for _, ptr := range numbers {
		l, before, after, _ := linkIn(d.Root().At(ptr).AttrString("value"))
		if l.op == "count" || l.field != was {
			continue
		}
		l.field = now
		if err := d.Set(ptr, "value", before+l.String()+after); err != nil {
			return err
		}
	}
	return nil
}

func (l *pasted) columns(d *edit.Doc) error {
	var have []int
	for i, c := range d.Root().At(l.in).Children {
		if c.Type == "column" {
			have = append(have, i)
		}
	}
	k := 0
	for j, c := range l.t.Columns {
		if l.out[j] {
			continue
		}
		right := c.Kind == "number" || c.Kind == "money"
		if k >= len(have) {
			text := "<column " + edit.Attr("field", c.Key) + " " + edit.Attr("title", c.Name)
			if right {
				text += ` align="right"`
			}
			if _, err := d.Insert(l.in, len(d.Root().At(l.in).Children), text+"/>"); err != nil {
				return err
			}
			continue
		}
		at := childPtr(l.in, have[k])
		if err := d.Set(at, "field", c.Key); err != nil {
			return err
		}
		if err := d.Set(at, "title", c.Name); err != nil {
			return err
		}
		n := d.Root().At(at)
		if is := n.AttrString("align") == "right"; right && !is {
			if err := d.Set(at, "align", "right"); err != nil {
				return err
			}
		} else if !right && is {
			if err := d.Unset(at, "align"); err != nil {
				return err
			}
		}
		k++
	}
	for i := len(have) - 1; i >= k; i-- {
		if err := d.Remove(childPtr(l.in, have[i])); err != nil {
			return err
		}
	}
	return nil
}

func (l *pasted) show() {
	d := l.base
	l.failed = false
	if err := l.apply(&d); err != nil {
		l.failed = true
		if err == errFeedField {
			l.e.fail(err)
			return
		}
		l.e.note, l.e.bad = "These rows are too much for one app. Paste fewer rows.", true
		return
	}
	*l.e.doc = d
	l.e.refresh()
}

func (l *pasted) part() string { return l.in }

func (l *pasted) title() string { return gridName(l.base.Root().At(l.in)) }

func (l *pasted) reload() bool { return l.e.doc.Root().At(l.in) != nil }

func (l *pasted) close() {
	if l.t != nil {
		*l.e.doc = l.base
		l.e.refresh()
	}
}

func (l *pasted) undo() bool {
	if l.f != nil {
		l.f, l.bad = nil, ""
		return true
	}
	if k := len(l.steps); k > 0 {
		s := l.steps[k-1]
		l.steps = l.steps[:k-1]
		l.t.Rows[s.r][s.c] = s.v
		l.r, l.c = s.r, s.c
		l.show()
		return true
	}
	l.forget()
	return true
}

func (l *pasted) press(t *target) {
	if t == nil || t.id == "panel" || t.id == "side" || t.id == "step" || t.id == "menu" {
		if t == nil || t.id != "side" {
			l.end(true)
		}
		return
	}
	l.end(false)
	l.e.closeSide()
}

func (l *pasted) forget() {
	e := l.e
	e.closeSide()
	e.openGrid(l.in, 0)
}

func (l *pasted) keep() {
	if !l.end(true) || l.failed || l.broken() {
		return
	}
	e := l.e
	l.t = nil
	_ = e.doc.Amend(func() error { return settleButtons(e.doc) })
	e.changed(nil)
	e.closeSide()
	e.openGrid(l.in, l.r)
}

func (l *pasted) broken() bool {
	_, bad, _ := l.issues()
	return bad > 0 && l.linked()
}

func (l *pasted) again() {
	l.e.lookAtFile(l.in, l.file)
}

func (l *pasted) use() string {
	if l.linked() {
		if l.broken() {
			return "Try again"
		}
		return "Use this file"
	}
	return "Use " + l.these()
}

func (l *pasted) useLabel() string {
	if s := l.use(); max(ui.Width(s), 16)+10 <= l.e.geo.list.W {
		return s
	}
	return "Use them"
}

func (l *pasted) these() string {
	k := len(l.t.Rows)
	noun := l.noun(k)
	if k == 1 {
		return "this " + noun
	}
	return "these " + grouped(k) + " " + noun
}

func grouped(k int) string {
	s := strconv.Itoa(k)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (l *pasted) noun(k int) string {
	s := "row"
	if l.base.Root().At(l.in).Type == "list" {
		s = "line"
	}
	if k != 1 {
		s += "s"
	}
	return s
}

func (l *pasted) hints() []string {
	if l.f != nil {
		return []string{"Type", "what this cell must say", "Enter", "to keep it", "Esc", "for the old words"}
	}
	if l.linked() {
		return []string{"Enter", l.useHint(), "F4", "to choose", "Arrows", "to look", "Esc", "for the old ones"}
	}
	return []string{"Enter", l.useHint(), "F4", "to choose", "Arrows", "to look", "Type", "to change a cell", "Esc", "for the old ones"}
}

func (l *pasted) useHint() string {
	if l.broken() {
		return "to read the file once more"
	}
	return "to keep it"
}

func (l *pasted) end(keep bool) bool {
	if l.f == nil {
		return true
	}
	v := strings.TrimSpace(l.f.String())
	l.f = nil
	if keep && v != l.t.Rows[l.r][l.c] {
		l.steps = append(l.steps, cellWas{l.r, l.c, l.t.Rows[l.r][l.c]})
		l.t.Rows[l.r][l.c] = v
		l.show()
	}
	return true
}

func (l *pasted) jump(r, c int) {
	l.r, l.c = min(max(r, 0), len(l.t.Rows)-1), min(max(c, 0), len(l.t.Columns)-1)
	if l.room > 0 {
		l.top = min(max(l.top, l.r-l.room+1), l.r)
	}
	if l.wide > 0 {
		l.left = min(max(l.left, l.c-l.wide+1), l.c)
	}
	l.e.refresh()
}

func (l *pasted) open(s string) {
	if l.linked() {
		l.e.note = "The file holds these numbers. Change them there, then open it again."
		return
	}
	l.f = newField(l.t.Rows[l.r][l.c])
	if s != "" {
		l.f = newField("")
		l.f.insert(s)
	}
}

func (l *pasted) key(ev ui.Event) {
	if l.f != nil {
		switch {
		case ev.Is("esc", "ctrl+z"):
			l.end(false)
		case ev.Is("enter", "down"):
			l.end(true)
			l.jump(l.r+1, l.c)
		case ev.Is("up"):
			l.end(true)
			l.jump(l.r-1, l.c)
		case ev.Is("tab"):
			l.end(true)
			l.jump(l.r, l.c+1)
		case ev.Is("shift+tab"):
			l.end(true)
			l.jump(l.r, l.c-1)
		default:
			l.f.key(ev)
		}
		return
	}
	switch {
	case ev.Is("esc"):
		l.forget()
	case ev.Is("enter") && l.broken():
		l.again()
	case ev.Is("enter"):
		l.keep()
	case ev.Is("ctrl+z"):
		l.undo()
	case ev.Is("down"):
		l.jump(l.r+1, l.c)
	case ev.Is("up"):
		l.jump(l.r-1, l.c)
	case ev.Is("left", "shift+tab"):
		l.jump(l.r, l.c-1)
	case ev.Is("right", "tab"):
		l.jump(l.r, l.c+1)
	case ev.Is("pgdown"):
		l.jump(l.r+max(l.room, 1), l.c)
	case ev.Is("pgup"):
		l.jump(l.r-max(l.room, 1), l.c)
	case ev.Is("home"):
		l.jump(0, l.c)
	case ev.Is("end"):
		l.jump(len(l.t.Rows)-1, l.c)
	case ev.Is("backspace", "delete"):
		if l.open(""); l.f != nil {
			l.f = newField("")
		}
	case ev.Printable():
		l.open(ev.Text)
	}
}

func (l *pasted) choose(i, col int) {
	l.end(true)
	was := l.asks[i].col
	if j := l.askAt(col); j >= 0 && j != i {
		l.asks[j].col = was
	}
	l.asks[i].col = col
	l.c = col
	l.show()
}

func (l *pasted) name(col, x, y int) {
	l.end(true)
	if len(l.asks) == 0 {
		used := 0
		for _, out := range l.out {
			if !out {
				used++
			}
		}
		if l.out[col] || used > 1 {
			l.out[col] = !l.out[col]
			l.show()
		}
		return
	}
	if len(l.asks) == 1 {
		l.choose(0, col)
		return
	}
	m := &menu{x: x, y: y, at: l.askAt(col)}
	for i, a := range l.asks {
		m.items = append(m.items, menuItem{name: strings.ToUpper(a.short[:1]) + a.short[1:], do: func() { l.choose(i, col) }})
	}
	l.e.menu = m
}

func (l *pasted) header() {
	l.end(true)
	h := !l.t.Header
	was := l.text
	if len(l.steps) != 0 {
		var buf strings.Builder
		w := csv.NewWriter(&buf)
		w.Comma = '\t'
		records := l.t.Rows
		if l.t.Header {
			first := make([]string, len(l.t.Columns))
			copy(first, l.t.HeaderRow)
			records = append([][]string{first}, records...)
		}
		if err := w.WriteAll(records); err != nil {
			l.e.fail(sentence(err))
			return
		}
		l.text = buf.String()
	}
	if !l.read(&h) {
		l.text = was
		return
	}
	l.show()
}

func (l *pasted) issues() (first rows.Issue, count int, col string) {
	for _, a := range l.asks {
		if !a.number || a.col < 0 {
			continue
		}
		x := -1
		for _, b := range l.asks {
			if !b.number {
				x = b.col
				break
			}
		}
		for i, r := range l.t.Rows {
			if _, ok := rows.Number(r[a.col]); ok {
				continue
			}
			if count == 0 {
				first = rows.Issue{Row: i, Name: "Row " + strconv.Itoa(i+1), Value: strings.TrimSpace(r[a.col])}
				if x >= 0 && strings.TrimSpace(r[x]) != "" {
					first.Name = strings.TrimSpace(r[x])
				}
			}
			count++
		}
		if count > 0 {
			return first, count, l.t.Columns[a.col].Name
		}
	}
	return
}

type change struct{ name, was, now string }

func (l *pasted) changes() []change {
	was, now := l.base.Root(), l.e.doc.Root()
	n := was.At(l.in)
	key := stateKey(n.AttrString(rowsAttr(n)))
	if key == "" {
		return nil
	}
	_, numbers := usesKey(was, key)
	var out []change
	for _, ptr := range numbers {
		if now.At(ptr) == nil {
			continue
		}
		a, b := l.e.valueOf(was, was.At(ptr)), l.e.valueOf(now, now.At(ptr))
		if a != b {
			name, _ := partName(was, ptr)
			out = append(out, change{name, a, b})
		}
	}
	return out
}

func (l *pasted) sheetWide() bool {
	return len(l.t.Columns) > 2 && l.e.geo.pane.W >= 44 && l.e.geo.pane.H >= 14
}

func wrap(s string, w int) []string {
	lines := cellstr.WrapWords(strings.FieldsSeq(s), w, "…")
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

func (l *pasted) draw() {
	e := l.e
	p, h, r := &e.p, e.p.h, e.geo.list
	x, end := r.X+2, r.X+r.W-2
	w := end - x
	gap := 0
	if r.H >= 34 {
		gap = 1
	}
	y, last := r.Y+1+gap, r.Y+r.H-2-gap
	k := len(l.t.Rows)
	said := "You pasted " + grouped(k) + " " + l.noun(k) + "."
	if l.file != "" {
		tail := " has " + grouped(k) + " " + l.noun(k) + "."
		said = cut(baseName(l.file), w-len(tail)) + tail
	}
	p.text(x, y, said, h.green, true)
	y++
	sheet := l.sheetWide()
	many := len(l.t.Columns) > 2
	below := l.words(w)
	if sheet && len(l.asks) > 0 {
		s := "Row " + grouped(l.r+1) + " is the example"
		if len(s)+6 <= w {
			s += " here"
		}
		p.text(x, y, s+".", h.dim, false)
		y++
	}
	y += gap
	buttons := 1 + gap + 1
	narrow := w < 30
	if narrow && gap == 0 {
		buttons = 2
	}
	if many {
		for i := range l.asks {
			if y+2 > last-buttons {
				break
			}
			y += gap
			words := l.asks[i].words
			if ui.Width(words) > w {
				words = strings.Replace(words, "What stands", "What is", 1)
			}
			p.text(x, y, cut(words, w), h.ink, true)
			y += 1 + gap
			y = l.pills(i, x, y, end, gap) + 1
			if i < len(l.asks)-1 {
				y += gap
			}
		}
		if y+1+gap+len(below) < last-buttons {
			y += gap
			s := "Or click a column name."
			if len(l.asks) == 0 {
				s = "Click a column name to leave it out."
			}
			for _, s := range wrap(s, w) {
				p.text(x, y, s, h.dim, false)
				y++
			}
			y += gap
		}
	}
	if !sheet {
		area := cell.Rect{X: x, Y: y, W: w, H: last - buttons - len(below) - 1 - gap - y}
		if gap == 0 && !narrow {
			area.H--
		}
		if step := 1; area.H >= 3 {
			area.H = min(area.H, 1+k*step)
			l.sheet(area)
			y += area.H + 1
		}
	} else if gap > 0 {
		p.text(x, y, strings.Repeat(string(p.rule()), w), h.line, false)
		y += 2
	}
	room := last - buttons + 1 - y
	if gap == 0 && len(below) < room {
		y++
	}
	for _, b := range below {
		if y >= last-buttons+1 {
			break
		}
		if b.text != "" || len(below) <= room {
			p.text(x, y, b.text, b.ink, b.bold)
			y++
		}
	}
	if gap == 0 && y < last-buttons+1 {
		gap = 1
	}
	l.buttons(x, last, w, narrow, gap)
}

func (l *pasted) buttons(x, last, w int, narrow bool, gap int) {
	e := l.e
	p, h := &e.p, e.p.h
	use, old := l.useLabel(), "Keep my old ones"
	if use != l.use() {
		old = "Keep mine"
	}
	size := max(ui.Width(use), ui.Width(old))
	label := func(s string) string {
		room := min(size+4, w-2)
		in := (room - ui.Width(s)) / 2
		return pad(strings.Repeat(" ", max(in, 0))+s, room)
	}
	y := last - 1 - gap
	if !l.failed {
		k := p.pill(x, y, label(use), h.green, h.on)
		do := l.keep
		if l.broken() {
			do = l.again
		}
		e.hit(cell.Rect{X: x, Y: y, W: k, H: 1}, "side", -1, do)
	}
	k := p.pill(x, last, label(old), token.Mix(h.bg, h.dim, 0.5), h.ink)
	e.hit(cell.Rect{X: x, Y: last, W: k, H: 1}, "side", -1, l.forget)
}

type styled struct {
	text string
	ink  token.RGB
	bold bool
}

func (l *pasted) words(w int) []styled {
	h := l.e.p.h
	var out []styled
	add := func(s string, ink token.RGB, bold bool) {
		for _, s := range wrap(s, w) {
			out = append(out, styled{s, ink, bold})
		}
	}
	old, _ := rowsIn(l.base.Root(), l.base.Root().At(l.in))
	add("What changes", h.ink, true)
	k := len(l.t.Rows)
	s := grouped(k) + " new " + l.noun(k)
	if k == 1 {
		s += " replaces"
	} else {
		s += " replace"
	}
	add(s+" your "+grouped(len(old))+".", h.dim, false)
	for _, a := range l.asks {
		if a.col < 0 && !a.number {
			add("The names stay as they are.", h.dim, false)
		} else if a.col < 0 {
			add("There are no numbers in it, so the bars stay as they are.", h.coral, false)
		}
	}
	if l.linked() {
		add("Your app looks in the file every minute.", h.dim, false)
	} else if l.file != "" {
		add("Your app gets a copy of these lines.", h.dim, false)
	}
	list := l.changes()
	for i, c := range list {
		if i == 2 && len(list) > 3 {
			add(strconv.Itoa(len(list)-2)+" more numbers change too.", h.dim, false)
			break
		}
		out = append(out, styled{})
		add(c.name+" changes too:", h.dim, false)
		add(c.was+" to "+c.now, h.ink, true)
	}
	first, bad, _ := l.issues()
	if bad > 0 {
		out = append(out, styled{})
		in := ""
		if len(list) == 1 {
			in = " in the " + list[0].now
		} else if len(list) > 1 {
			in = " in the new numbers"
		}
		says := ` says "` + cut(first.Value, 16) + `"`
		if first.Value == "" {
			says = " has no number"
		}
		it, not := "It gets no bar", " and is not"
		fix := " until you fix it."
		if l.base.Root().At(l.in).Type != "bar" {
			it = "It is not shown"
		}
		s := cut(first.Name, 16) + says + ". " + it
		if bad > 1 {
			it, not, fix = strings.Replace(strings.Replace(it, "It gets", "They get", 1), "It is", "They are", 1), " and are not", " until you fix them."
			s = grouped(bad) + " rows are not numbers, such as " + cut(first.Name, 16) + ". " + it
		}
		if in != "" {
			s += not + in
		}
		if l.linked() {
			s, _, _ = strings.Cut(s, ". ")
			add(s+". Write a number there in your file, then try again.", h.coral, false)
			return out
		}
		add(s+fix, h.coral, false)
	}
	return out
}

func (l *pasted) pills(i, x0, y, end, gap int) int {
	e := l.e
	p, h, a := &e.p, e.p.h, l.asks[i]
	x := x0
	from := l.t.Names
	if a.number {
		from = l.t.Heights
	}
	list := slices.Clone(from)
	if a.col >= 0 && !slices.Contains(list, a.col) {
		list = append(list, a.col)
	}
	lines := 0
	for _, j := range list {
		c := l.t.Columns[j]
		s := strings.TrimSpace(l.t.Rows[l.r][j])
		if s == "" {
			s = c.Name
		} else if _, ok := rows.Number(s); a.number && ok && l.t.Header && !strings.ContainsAny(s, "$£€¥₹") {
			s += " " + strings.ToLower(c.Name)
		}
		s = "  " + cut(s, min(end-x0-6, 20)) + "  "
		if gap == 0 {
			s = s[1 : len(s)-1]
		}
		if x > x0 && x+ui.Width(s)+2 > end {
			if lines++; lines > 1 {
				break
			}
			x, y = x0, y+1+gap
		}
		bg, fg := token.Mix(h.bg, h.dim, 0.5), h.ink
		if j == a.col {
			bg, fg = h.columns()[i%5], h.on
		}
		k := p.pill(x, y, s, bg, fg)
		e.hit(cell.Rect{X: x, Y: y, W: k, H: 1}, "side", -1, func() { l.choose(i, j) })
		x += k + 1 + gap
	}
	return y
}

func (l *pasted) sheet(r cell.Rect) {
	e := l.e
	p, h := &e.p, e.p.h
	l.area = r
	count := len(l.t.Rows)
	l.room = max(r.H-1, 1)
	l.top = max(min(l.top, count-l.room), 0)
	gut := max(len(strconv.Itoa(count)), 2) + 2
	between := 2
	if r.W < 60 {
		between = 1
	}
	wide := r.W - gut
	n := min(len(l.t.Columns), max((wide+between)/(min(11, r.W/3)+between), 1))
	l.wide = n
	l.left = max(min(l.left, len(l.t.Columns)-n), 0)
	for i := range min(l.room, count) {
		s := grouped(l.top + i + 1)
		p.text(r.X+gut-2-len(s), r.Y+1+i, s, h.line, false)
	}
	for k := range n {
		c := l.left + k
		col := l.t.Columns[c]
		x := r.X + gut + k*(wide+between)/n
		w := r.X + gut + (k+1)*(wide+between)/n - between - x
		hue, role := token.Mix(h.bg, h.dim, 0.3), ""
		on := h.dim
		a := l.askAt(c)
		if a >= 0 {
			hue, role, on = h.columns()[a%5], l.asks[a].short, h.on
		} else if len(l.asks) == 0 && !l.out[c] {
			hue, on = h.columns()[c%5], h.on
		} else {
			role = "not used"
		}
		name := cut(col.Name, w-2)
		p.over(x, r.Y, pad(" "+name, w), on, hue, true)
		if room := w - 3 - ui.Width(name); role != "" && ui.Width(role) < room {
			p.over(x+w-1-ui.Width(role), r.Y, role, on, hue, false)
		}
		e.hit(cell.Rect{X: x, Y: r.Y, W: w, H: 1}, "side", -1, func() { l.name(c, x, r.Y+1) })
		used := a >= 0 || len(l.asks) == 0 && !l.out[c]
		ground := h.bg
		if used {
			ground = token.Mix(h.bg, hue, 0.13)
		}
		for i := range min(l.room, count) {
			row := l.top + i
			box := cell.Rect{X: x, Y: r.Y + 1 + i, W: w, H: 1}
			v := strings.TrimSpace(l.t.Rows[row][c])
			bg, ink, bold := ground, h.ink, false
			if !used {
				ink = h.dim
			}
			if a >= 0 && l.asks[a].number {
				if _, ok := rows.Number(v); !ok {
					bg, ink = token.Mix(h.bg, h.coral, 0.4), h.coral
					if v == "" {
						v = "?"
					}
				}
			}
			if row == l.r {
				if c == l.c {
					bg, ink, bold = h.blue, h.on, true
				} else {
					bg = token.Mix(h.bg, h.blue, 0.4)
				}
			}
			switch {
			case row == l.r && c == l.c && l.f != nil:
				p.cellField(l.f, box, col.Kind == "text")
			case col.Kind == "text":
				p.over(x, box.Y, pad(" "+cut(v, w-2), w), ink, bg, bold)
			default:
				p.over(x, box.Y, lpad(cut(v, w-3)+"  ", w), ink, bg, bold)
			}
			e.hit(box, "side", -2, func() { l.click(row, c, box) })
		}
	}
}

func (l *pasted) click(r, c int, box cell.Rect) {
	if l.f != nil && r == l.r && c == l.c {
		if l.t.Columns[c].Kind == "text" {
			l.f.put(l.e.mx - box.X - 1)
		} else {
			l.f.put(len(l.f.text) - (box.X + box.W - 2 - l.e.mx))
		}
		return
	}
	l.end(true)
	same := r == l.r && c == l.c
	l.jump(r, c)
	if same {
		l.open("")
	}
}

func (l *pasted) lift(h int) (from, room int) {
	e := l.e
	u, ok := e.sc.unit(e.sel)
	if !ok {
		return 0, h
	}
	gap := 0
	if e.geo.pane.H >= 34 {
		gap = 1
	}
	sheet := min(len(l.t.Rows), 4) + 3 + 4*gap
	from = min(max(u.r.Min.Y-1-gap, 0), max(h-1, 0))
	return from, max(min(u.r.Max.Y-from, h-sheet), 1)
}

func (l *pasted) drawWide() {
	e := l.e
	p, h, v := &e.p, e.p.h, e.view
	pane := e.geo.pane
	gap := 0
	if pane.H >= 34 {
		gap = 1
	}
	r := cell.Rect{X: pane.X + 4, Y: v.Y + v.H + gap, W: pane.W - 8}
	if pane.W < 60 {
		r.X, r.W = pane.X+1, pane.W-2
	}
	r.H = min(pane.Y+pane.H-1-gap-r.Y, len(l.t.Rows)+3+2*gap)
	p.fill(cell.Rect{X: pane.X + 1, Y: v.Y + v.H, W: pane.W - 2, H: pane.Y + pane.H - 1 - v.Y - v.H})
	title := "The " + l.noun(2) + " that you pasted"
	if l.file != "" {
		title = "The " + l.noun(2) + " in " + cut(baseName(l.file), 24)
	}
	p.box(r, h.yellow, title, h.ink, solidLine)
	e.hit(cell.Rect{X: pane.X, Y: v.Y + v.H, W: pane.W, H: pane.Y + pane.H - v.Y - v.H}, "panel", -1, nil)
	in := cell.Rect{X: r.X + 1 + gap, Y: r.Y + 1 + gap, W: r.W - 4 - gap, H: r.H - 2 - 2*gap}
	l.sheet(in)
	word := " Row 1 is data "
	if l.t.Header {
		word = " Row 1 has the names "
	}
	if room := r.W - 30 - len(word); room > 0 && l.file == "" {
		x := r.X + r.W - 2 - len(word)
		p.text(x, r.Y, word, h.dim, false)
		e.hit(cell.Rect{X: x, Y: r.Y, W: len(word), H: 1}, "side", -1, l.header)
	}
	if more := len(l.t.Columns) - l.wide; more > 0 {
		s := " " + strconv.Itoa(more) + " more columns › "
		if more == 1 {
			s = " 1 more column › "
		}
		if l.left == len(l.t.Columns)-l.wide {
			s = " ‹ Back to the first columns "
		}
		x := r.X + r.W - 2 - ui.Width(s)
		p.text(x, r.Y+r.H-1, s, h.ink, false)
		e.hit(cell.Rect{X: x, Y: r.Y + r.H - 1, W: ui.Width(s), H: 1}, "side", -1, func() {
			l.end(true)
			if l.left == len(l.t.Columns)-l.wide {
				l.left = 0
			} else {
				l.left = min(l.left+l.wide, len(l.t.Columns)-l.wide)
			}
		})
	}
}
