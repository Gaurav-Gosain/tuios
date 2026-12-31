package editor

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

var (
	errWeb       = plainSentence("Type a web address here, such as https://example.com.")
	errSays      = plainSentence("Type some words here, or press Esc to put the old ones back.")
	errNoProgram = plainSentence("Type the words that start the program in a terminal, such as date.")
)

type whenPressed struct {
	e     *Editor
	in    string
	steps []step
	on    int
	f     *field
	slot  int
	what  string
	draft bool
	bad   string
	after *edit.Doc
	said  string
	note  string
	at    int
	hits  int
}

func (e *Editor) openPressed(in string) {
	w := &whenPressed{e: e, in: in, on: -1, at: -1}
	if w.reload() {
		e.openSide(w)
	}
}

func (w *whenPressed) part() string  { return w.in }
func (w *whenPressed) title() string { return "When pressed" }
func (w *whenPressed) close()        { w.leave(); w.rest() }

func (w *whenPressed) reload() bool {
	n := w.e.doc.Root().At(w.in)
	if n == nil || n.Type != "button" {
		return false
	}
	if w.f == nil {
		w.steps = stepsOf(n)
	}
	return true
}

func (w *whenPressed) hints() []string {
	switch {
	case w.f != nil:
		return []string{"Type", "the new one", "Enter", "to keep it", "Esc", "for the old one"}
	case w.after != nil:
		return []string{"Press it", "to press it again", "Esc", "to put the numbers back"}
	case len(w.steps) == 0:
		return []string{"Arrows", "to look", "Enter", "to choose", "Click", "a part in your app to add to it", "Esc", "to close"}
	}
	return []string{"Arrows", "to look", "Enter", "to change it", "Click", "a part in your app to choose it", "Esc", "to close"}
}

func (w *whenPressed) rest() {
	if w.after != nil {
		w.after, w.said, w.note = nil, "", ""
		w.e.refresh()
	}
}

func (w *whenPressed) undo() bool {
	if w.f != nil {
		w.drop()
		return true
	}
	if w.after != nil {
		w.rest()
		return true
	}
	return false
}

func (w *whenPressed) press(t *target) {
	if w.f == nil || t != nil && t.id == "field" {
		return
	}
	w.leave()
}

func (w *whenPressed) leave() {
	if w.f != nil && !w.keep() {
		w.drop()
	}
}

func (w *whenPressed) drop() {
	if w.draft {
		w.steps = w.steps[:len(w.steps)-1]
	}
	w.f, w.draft, w.bad = nil, false, ""
}

func (w *whenPressed) write(do func(d *edit.Doc) error) {
	e := w.e
	w.f, w.draft, w.bad = nil, false, ""
	w.after, w.said, w.note = nil, "", ""
	e.changed(e.doc.Group(func() error {
		if do != nil {
			if err := do(e.doc); err != nil {
				return err
			}
		}
		return setSteps(e.doc, w.in, w.steps)
	}))
}

func (w *whenPressed) open(i int, what, text string) {
	w.rest()
	w.f, w.slot, w.what, w.bad = newField(text), i, what, ""
	w.f.all()
}

func (w *whenPressed) keep() bool {
	s := &w.steps[w.slot]
	text := strings.TrimSpace(w.f.String())
	var err error
	switch {
	case w.what == "by":
		if n, bad := strconv.ParseFloat(text, 64); bad != nil || !isNumber(json.RawMessage(text)) {
			err = errNumber
		} else {
			s.by = n
		}
	case text == "" && s.kind == "run":
		err = errNoProgram
	case text == "" && s.kind != "web":
		err = errSays
	case s.kind == "web":
		if !strings.Contains(text, "://") {
			text = "https://" + text
		}
		if !webAddress(text) {
			err = errWeb
			break
		}
		s.text = text
	default:
		s.text = text
	}
	if err != nil {
		w.bad = err.Error()
		return false
	}
	if s.kind == "run" && w.what == "run" {
		w.write(w.showResult(s.key))
		return true
	}
	w.write(nil)
	return true
}

func webAddress(s string) bool {
	_, rest, ok := strings.Cut(s, "://")
	return ok && stepOf("open("+inQuotes(s)+")").kind == "web" && (strings.Contains(rest, ".") || strings.HasPrefix(rest, "localhost")) && !strings.ContainsAny(s, " \"<>")
}

func (w *whenPressed) add(s step) {
	w.steps = append(slices.Clone(w.steps), s)
	w.on = len(w.steps) - 1
}

func (w *whenPressed) start(kind, text string) {
	w.rest()
	w.add(step{kind: kind, key: "program", text: text})
	w.draft = true
	w.open(w.on, kind, text)
}

func (w *whenPressed) remove(i int) {
	keys := []string{w.steps[i].key}
	w.steps = slices.Delete(slices.Clone(w.steps), i, i+1)
	w.on = -1
	w.write(nil)
	if keys[0] != "" {
		w.e.tidyUp(func(d *edit.Doc) error { return forgetState(d, keys) })
	}
}

func (e *Editor) tidyUp(do func(*edit.Doc) error) {
	if err := e.doc.Amend(func() error { return do(e.doc) }); err != nil {
		e.fail(err)
		return
	}
	e.refresh()
	e.save()
}

func (w *whenPressed) choose(i int, g goal) {
	if g.file != "" {
		w.e.note, w.e.bad = g.name+" gets its numbers from "+g.file+". Make a new counter for this button.", true
		return
	}
	w.rest()
	by := 1.0
	if i >= 0 {
		by = w.steps[i].by
	}
	w.write(func(d *edit.Doc) error {
		if err := g.ready(d); err != nil {
			return err
		}
		if i < 0 {
			w.add(g.step(by))
			return nil
		}
		w.steps = slices.Clone(w.steps)
		w.steps[i], w.on = g.step(by), i
		return nil
	})
}

func (w *whenPressed) counter() {
	w.rest()
	w.write(func(d *edit.Doc) error {
		key := slug(d.Root(), "count")
		if err := addState(d, key, json.RawMessage("0")); err != nil {
			return err
		}
		in := w.in
		title := "Count"
		if n := strings.TrimPrefix(key, "count"); n != "" {
			title += " " + n
		}
		p := part{tml: "<card " + edit.Attr("title", title) + ` role="warning"><stat label="" ` + edit.Attr("value", "{state."+key+"}") + ` role="warning"/></card>`}
		if err := w.below(d, p); err != nil {
			return err
		}
		w.in = in
		w.add(step{kind: "count", key: key, by: 1})
		return nil
	})
}

func (w *whenPressed) below(d *edit.Doc, p part) error {
	at := w.in
	for up, _ := parentOf(at); up != ""; up, _ = parentOf(up) {
		if t := d.Root().At(up).Type; t == "card" {
			at = up
		} else if t != "row" && t != "col" {
			break
		}
	}
	parent, i := parentOf(at)
	_, err := put(d, p, slot{parent: parent, index: i + 1})
	return err
}

func (w *whenPressed) showResult(key string) func(d *edit.Doc) error {
	return func(d *edit.Doc) error {
		shown := false
		d.Root().Walk(func(n *tml.Node, _ string) bool {
			shown = shown || strings.Contains(n.Text, "state."+key)
			for _, a := range n.Attrs {
				shown = shown || a.Name != "on-press" && a.Name != "state" && strings.Contains(a.Value.Text(), "state."+key)
			}
			return !shown
		})
		if shown {
			return nil
		}
		if stateOf(d.Root()).vals[key] == nil {
			if err := addState(d, key, json.RawMessage(`""`)); err != nil {
				return err
			}
		}
		at := "state." + key
		return w.below(d, part{tml: `<card title="Result" role="series5"><text>{` + at + " ? " + at + ` : 'Nothing yet'}</text></card>`})
	}
}

func (w *whenPressed) goalAt() (goal, bool) {
	e := w.e
	root := e.doc.Root()
	for _, u := range e.sc.unitsAt(e.mx-e.canvas.X, e.my-e.canvas.Y) {
		n := root.At(u.in)
		if l, _, _, ok := linkIn(n.AttrString("value")); ok {
			parts, _ := usesKey(root, l.key)
			for _, ptr := range parts {
				if g, ok := goalOf(root, ptr); ok {
					return g, true
				}
			}
		}
		if g, ok := goalOf(root, u.in); ok {
			return g, true
		}
	}
	return goal{}, false
}

func (w *whenPressed) clicked() bool {
	g, ok := w.goalAt()
	if !ok {
		return false
	}
	i := w.on
	if i < 0 || i >= len(w.steps) || !w.steps[i].adds() {
		i = -1
		for k, s := range w.steps {
			if s.adds() {
				i = k
			}
		}
	}
	w.choose(i, g)
	return true
}

func (s step) adds() bool { return s.kind == "add" || s.kind == "count" }

func (w *whenPressed) menu(x, y int, items []menuItem) {
	w.e.menu = &menu{x: x, y: y, at: -1, items: items}
}

func hueOf(role string) int {
	return max(slices.Index(swatchRoles, strings.TrimSuffix(role, "-tint")), 0) + 1
}

func (w *whenPressed) goals(i, x, y int) {
	var items []menuItem
	for _, g := range goalsOf(w.e.doc.Root()) {
		if g.file == "" {
			items = append(items, menuItem{mini: string(w.e.p.dot()), hue: hueOf(g.role), name: cut(g.name, 28), do: func() { w.choose(i, g) }})
		}
	}
	if i < 0 && len(items) == 1 {
		items[0].do()
		return
	}
	w.menu(x, y, items)
}

const mostRows = 12

func (w *whenPressed) rows(i int, g goal, x, y int) {
	set := func(at string) func() {
		return func() {
			w.steps = slices.Clone(w.steps)
			w.steps[i].at, w.on = at, i
			w.write(nil)
		}
	}
	var items []menuItem
	if label, unit, ok := g.now(w.e.now()); ok {
		items = append(items, menuItem{name: upper(nowWords(unit)) + ", now " + label, do: set("")})
	}
	for _, name := range g.names() {
		if len(items) == mostRows {
			break
		}
		if name != "" {
			items = append(items, menuItem{name: cut(name, 28), do: set(name)})
		}
	}
	w.menu(x, y, items)
}

func nowWords(unit string) string {
	if unit == "day" {
		return "today"
	}
	return "this " + unit
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

type choice struct {
	name string
	hue  func(hues) token.RGB
	do   func(x, y int)
}

func (w *whenPressed) choices() []choice {
	root := w.e.doc.Root()
	var out []choice
	add := func(name string, hue func(hues) token.RGB, do func(x, y int)) {
		out = append(out, choice{name, hue, do})
	}
	hello := "Hello!"
	found := false
	for _, item := range w.steps {
		if step.adds(item) {
			found = true
			break
		}
	}
	if found {
		hello = "One more!"
	}
	add("Show a message", func(h hues) token.RGB { return h.blue }, func(int, int) { w.start("say", hello) })
	matched := false
	for _, g := range goalsOf(root) {
		if g.file == "" {
			matched = true
			break
		}
	}
	if matched {
		name := "Change a number"
		if hello != "Hello!" {
			name = "Change another number"
		}
		add(name, func(h hues) token.RGB { return h.coral }, func(x, y int) { w.goals(-1, x, y) })
	}
	add("Make a new counter", func(h hues) token.RGB { return h.yellow }, func(int, int) { w.counter() })
	if feeds := feedKeys(root); len(feeds) > 0 {
		add("Get fresh numbers", func(h hues) token.RGB { return h.green }, func(int, int) {
			w.rest()
			w.add(step{kind: "fresh", key: feeds[0]})
			w.write(nil)
		})
	}
	add("Open a web page", func(h hues) token.RGB { return h.pink }, func(int, int) { w.start("web", "") })
	add("Run a program", func(h hues) token.RGB { return h.lilac }, func(int, int) { w.start("run", "") })
	hasMatch := false
	for _, s := range w.steps {
		if s.kind == "close" {
			hasMatch = true
			break
		}
	}
	if !hasMatch {
		add("Close the app", func(h hues) token.RGB { return h.dim }, func(int, int) {
			w.rest()
			w.add(step{kind: "close"})
			w.write(nil)
		})
	}
	return out
}

func feedKeys(root *tml.Node) []string {
	var out []string
	root.Walk(func(n *tml.Node, _ string) bool {
		if key := stateKey(n.AttrString("bind")); n.Type == "data" && key != "" {
			out = append(out, key)
		}
		return true
	})
	return out
}

func feedWords(root *tml.Node, key string) string {
	if _, feed := feedOf(root, key); feed != nil && fileOf(feed) != "" {
		return feedName(feed)
	}
	parts, _ := usesKey(root, key)
	for _, ptr := range parts {
		if root.At(ptr).Type != "data" {
			name, _ := partName(root, ptr)
			return name
		}
	}
	return word(key)
}

func (e *Editor) now() time.Time {
	if e.clock != nil {
		return e.clock()
	}
	return time.Now()
}

func (w *whenPressed) pressNow() {
	e := w.e
	w.leave()
	d := *e.doc
	if w.after != nil {
		d = *w.after
	}
	root := d.Root()
	acts, err := tml.ParseActions(root.At(w.in).AttrString("on-press"))
	if err != nil {
		e.fail(err)
		return
	}
	if len(acts) == 0 {
		e.note = "It does nothing yet. Choose what it does first."
		return
	}
	store, err := tml.StoreFor(root, &e.limits)
	if err != nil {
		e.fail(err)
		return
	}
	res, err := loom.RunActions(root, store, loom.NewView(), w.in, acts, &tml.Env{Now: e.now})
	if err != nil {
		e.fail(err)
		return
	}
	st := stateOf(root)
	for k, v := range store.State() {
		if raw, err := json.Marshal(v); err == nil {
			if st.vals[k] == nil {
				st.keys = append(st.keys, k)
			}
			st.vals[k] = raw
		}
	}
	if err := setState(&d, st); err != nil {
		e.fail(err)
		return
	}
	w.said, w.note = "", ""
	for _, x := range res.Effects {
		switch x.Action {
		case "say":
			w.said = tml.Stringify(x.Value)
		case "refresh":
			w.note = "In your app this gets fresh numbers."
		case "link":
			w.note = "In your app this opens " + x.Name + "."
		case "run":
			w.note = "In your app this runs the program. The editor does not run it."
		case "close":
			w.note = "In your app this closes it."
		}
	}
	w.after = &d
	e.refresh()
	e.note = w.note
}

type grew struct {
	ptr, in string
	row     int
	by      float64
	rows    []record
	words   []string
}

func (w *whenPressed) grown() []grew {
	if w.after == nil {
		return nil
	}
	e := w.e
	was, now := e.doc.Root(), w.after.Root()
	var out []grew
	now.Walk(func(n *tml.Node, ptr string) bool {
		if n.IsText() || was.At(ptr) == nil {
			return true
		}
		if v := n.AttrString("value"); isLive(v) {
			_, a, _, ok1 := numberIn(e.valueOf(was, was.At(ptr)))
			_, b, _, ok2 := numberIn(e.valueOf(now, n))
			x, _ := strconv.ParseFloat(string(a), 64)
			y, _ := strconv.ParseFloat(string(b), 64)
			if ok1 && ok2 && x != y {
				_, box := partName(now, ptr)
				out = append(out, grew{ptr: box, in: ptr, row: -1, by: y - x, words: []string{signed(y - x)}})
			}
			return true
		}
		g, ok := goalOf(now, ptr)
		old, _ := goalOf(was, ptr)
		if !ok || g.kind != "rows" {
			return true
		}
		had := map[string]float64{}
		for i, name := range old.names() {
			had[name], _ = strconv.ParseFloat(string(old.rows[i].at(old.value)), 64)
		}
		for i, name := range g.names() {
			v, _ := strconv.ParseFloat(string(g.rows[i].at(g.value)), 64)
			if v == had[name] {
				continue
			}
			by := signed(v - had[name])
			long := by + " at " + name
			if label, unit, ok := g.now(e.now()); !ok {
				long = by + " for " + name
			} else if strings.EqualFold(label, name) {
				long = by + " " + map[string]string{"hour": "at this hour", "day": "today", "month": "this month"}[unit]
			}
			out = append(out, grew{ptr: g.ptr, in: ptr, row: i, by: v - had[name], rows: g.rows, words: []string{long, by}})
		}
		return true
	})
	return out
}

func signed(by float64) string {
	if by > 0 {
		return "+" + number(by)
	}
	return number(by)
}

func (w *whenPressed) lit() *tml.Node {
	d := *w.after
	for _, g := range w.grown() {
		if n := d.Root().At(g.in); g.row >= 0 && n.Type == "bar" {
			list, _ := rowsIn(d.Root(), n)
			list[g.row] = colored(list[g.row], "success")
			if setRows(&d, g.in, list) != nil {
				return w.after.Root()
			}
		}
	}
	return d.Root()
}

func (w *whenPressed) drawGrown() {
	e := w.e
	for _, g := range w.grown() {
		if g.row >= 0 {
			e.markRow(g.in, w.after.Root().At(g.in), g.rows, g.row, e.p.h.green)
		}
		c := e.p.h.green
		if g.by < 0 {
			c = e.p.h.coral
		}
		e.badge(e.onScreen(e.sc.rects[g.ptr]), c, g.words...)
	}
	if w.after != nil && w.said != "" {
		s := "  " + cut(w.said, e.view.W-10) + "  "
		e.p.pill(e.view.X+(e.view.W-ui.Width(s)-2)/2, e.view.Y+e.view.H-2, s, e.p.h.blue, e.p.h.on)
	}
}

func (w *whenPressed) key(ev ui.Event) {
	e := w.e
	if w.f != nil {
		switch {
		case ev.Is("enter", "tab"):
			w.keep()
		case ev.Is("esc", "ctrl+z"):
			w.drop()
		default:
			w.f.key(ev)
			w.bad = ""
		}
		return
	}
	switch {
	case ev.Is("esc"):
		if w.after != nil {
			w.rest()
			return
		}
		e.closeSide()
	case ev.Is("ctrl+z"):
		e.undo()
	case ev.Is("ctrl+y", "ctrl+shift+z", "ctrl+r"):
		w.rest()
		e.redo()
	case ev.Is("down", "tab", "right"):
		w.at = (w.at + 1) % max(w.hits, 1)
	case ev.Is("up", "shift+tab", "left"):
		w.at = (max(w.at, 0) + w.hits - 1) % max(w.hits, 1)
	case ev.Is("enter", "space"):
		if t := w.spot(); t != nil {
			t.do()
		}
	}
}

func (w *whenPressed) spot() *target {
	k := 0
	for i := range w.e.targets {
		if w.e.targets[i].id == "press" {
			if k == w.at {
				return &w.e.targets[i]
			}
			k++
		}
	}
	return nil
}

type bit struct {
	text string
	hue  *token.RGB
	do   func(x, y int)
	edit bool
}

func (w *whenPressed) tokens(i int) []bit {
	h, s := w.e.p.h, w.steps[i]
	root := w.e.doc.Root()
	var out []bit
	say := func(words string) {
		for word := range strings.FieldsSeq(words) {
			out = append(out, bit{text: word})
		}
	}
	pill := func(text string, c token.RGB, do func(x, y int)) {
		out = append(out, bit{text: text, hue: &c, do: do})
	}
	typed := func(what, text string, c token.RGB) {
		pill(text, c, func(int, int) { w.open(i, what, text) })
		out[len(out)-1].edit = w.f != nil && w.slot == i && w.what == what
	}
	if i > 0 {
		say("then")
	}
	switch s.kind {
	case "add", "count":
		g, _ := goalFor(goalsOf(root), s)
		hue := roleHue(h, g.role)
		from := "to"
		if s.by < 0 {
			say("take")
			from = "from"
		} else {
			say("add")
		}
		c := h.coral
		out = append(out, bit{text: strings.TrimPrefix(number(s.by), "-"), hue: &c, do: func(int, int) { w.open(i, "by", number(s.by)) }, edit: w.f != nil && w.slot == i && w.what == "by"})
		say(from)
		if s.kind == "add" {
			at := s.at
			if _, unit, ok := g.now(w.e.now()); at == "" && ok {
				at = nowWords(unit)
			}
			pill(at, hue, func(x, y int) { w.rows(i, g, x, y) })
			say("in")
		}
		pill(g.name, hue, func(x, y int) { w.goals(i, x, y) })
	case "say":
		say("say")
		typed("say", s.text, h.blue)
	case "put":
		say("put")
		typed("put", s.text, h.blue)
		say("in " + s.key)
	case "fresh":
		say("get fresh numbers for")
		keys := feedKeys(root)
		pill(feedWords(root, s.key), h.green, func(x, y int) {
			var items []menuItem
			for _, k := range keys {
				items = append(items, menuItem{name: cut(feedWords(root, k), 28), do: func() {
					w.steps = slices.Clone(w.steps)
					w.steps[i].key = k
					w.write(nil)
				}})
			}
			w.menu(x, y, items)
		})
	case "web":
		say("open")
		typed("web", s.text, h.pink)
	case "run":
		say("run")
		typed("run", s.text, h.lilac)
	case "take":
		say("remove the lines with a tick")
	case "close":
		say("close the app")
	default:
		say("do")
		out = append(out, bit{text: s.src})
	}
	for k := range out {
		if i == 0 && k == 0 && out[k].hue == nil {
			out[k].text = upper(out[k].text)
		}
	}
	return out
}

type placed struct {
	bit
	x, y, w int
}

func (w *whenPressed) flow(i, width int) (out []placed, high int) {
	x, y := 0, 0
	for _, t := range w.tokens(i) {
		n := ui.Width(t.text)
		if t.hue != nil {
			n += 4
			if t.edit {
				n = max(ui.Width(w.f.String())+3, 14)
				if t.text == "" || w.what == "by" {
					n = max(ui.Width(w.f.String())+3, 6)
				}
				if w.what == "web" || w.what == "run" {
					n = width
				}
			}
		}
		n = min(n, width)
		if x > 0 && x+n > width {
			x, y = 0, y+1
		}
		out = append(out, placed{t, x, y, n})
		x += n + 1
	}
	return out, y + 1
}

func (w *whenPressed) hit(r cell.Rect, do func()) {
	if w.hits == w.at {
		for x := r.X; x < r.X+r.W; x++ {
			w.e.shade(x, r.Y, token.Mix(w.e.p.h.bg, w.e.p.h.ink, 0.3), false)
		}
		w.e.p.over(max(r.X-1, w.e.geo.list.X+1), r.Y, "›", w.e.p.h.green, w.e.p.h.bg, true)
	}
	w.e.hit(r, "press", -1, do)
	w.hits++
}

func (w *whenPressed) draw() {
	e := w.e
	p, h, r := &e.p, e.p.h, e.geo.list
	w.hits = 0
	x, end := r.X+2, r.X+r.W-2
	gap := 0
	if r.H >= 34 {
		gap = 1
	}
	last := r.Y + r.H - 2 - 2*gap
	list := w.choices()

	inner := end - x
	if gap > 0 {
		inner -= 4
	}
	flows := make([][]placed, len(w.steps))
	lines := 0
	for i := range w.steps {
		var n int
		flows[i], n = w.flow(i, inner-2)
		lines += n
	}
	room := last - (r.Y + 1 + gap)
	space := gap
	if space > 0 && 2*lines+5+4+len(list) > room {
		space = 0
	}

	y := r.Y + 1 + gap
	top := y
	if gap > 0 {
		x += 2
		y++
	}
	if len(w.steps) == 0 {
		for _, l := range wrap("Nothing yet. Choose below, or click a part in your app to add to it.", inner-1) {
			p.text(x, y+space, l, h.dim, false)
			y++
		}
	}
	for i := range w.steps {
		y += space
		if y >= last-1 {
			break
		}
		end2 := 0
		for _, t := range flows[i] {
			at := y + t.y*(1+space)
			if at >= last-1 {
				break
			}
			end2 = at
			switch {
			case t.edit:
				p.field(w.f, x+t.x, at, t.w)
				e.hit(cell.Rect{X: x + t.x, Y: at, W: t.w, H: 1}, "field", -1, func() {})
			case t.hue != nil:
				p.pill(x+t.x, at, " "+cut(t.text, t.w-4)+" ", *t.hue, h.on)
				w.hit(cell.Rect{X: x + t.x, Y: at, W: t.w, H: 1}, func() { t.do(x+t.x, at+1) })
			default:
				p.text(x+t.x, at, cut(t.text, t.w), h.ink, false)
			}
		}
		if end2 > 0 && !(w.draft && i == len(w.steps)-1) {
			p.text(x+inner-1, y, "×", h.dim, false)
			w.hit(cell.Rect{X: x + inner - 2, Y: y, W: 3, H: 1}, func() { w.remove(i) })
		}
		y = end2 + 1
		if w.f != nil && w.slot == i && w.bad != "" {
			for _, l := range wrap(w.bad, inner) {
				p.text(x, y, l, h.coral, false)
				y++
			}
		}
	}
	y += space
	if len(w.steps) > 0 && y < last {
		p.text(x, y, "+ and then", h.dim, false)
		mx, my := x, y+1
		w.hit(cell.Rect{X: x, Y: y, W: 10, H: 1}, func() {
			var items []menuItem
			for _, c := range w.choices() {
				items = append(items, menuItem{name: c.name, do: func() { c.do(mx, my) }})
			}
			w.menu(mx, my, items)
		})
		y++
	}
	if gap > 0 {
		p.box(cell.Rect{X: r.X + 2, Y: top, W: r.W - 4, H: y - top + 1}, h.ink, "What happens", h.ink, solidLine)
		x -= 2
		y++
	}
	y += gap
	hasAdds := false
	for _, st := range w.steps {
		if st.adds() {
			hasAdds = true
			break
		}
	}
	if hasAdds && y+2 < last {
		warns := w.warns(end - x)
		spare := last - y - len(warns) - 2 - len(list)
		if gap == 0 && spare > 1 {
			y++
		}
		for _, l := range warns {
			if y < last-1 {
				p.text(x, y, l.s, l.ink, false)
				y++
			}
		}
		if gap > 0 || spare > 0 {
			y++
		}
	}
	if gap == 0 && y+3+len(list) < last {
		y++
	}
	space = gap
	if y+1+gap+len(list)*(1+gap) > last {
		space = 0
	}
	if y+1+gap+len(list) <= last {
		title := "What else can it do"
		if len(w.steps) == 0 {
			title = "What can it do"
		}
		p.text(x, y, title, h.ink, true)
		y += 1 + gap
		for _, c := range list {
			mark := "█"
			if space == 0 {
				mark = string(p.dot())
			}
			p.text(x, y, mark, c.hue(h), true)
			p.text(x+3, y, c.name, h.ink, false)
			at := y
			w.hit(cell.Rect{X: x, Y: y, W: end - x, H: 1}, func() { c.do(x+3, at+1) })
			y += 1 + space
		}
	}
	done, label, apart := "  Done  ", " Press it now ", 2
	if end-x < ui.Width(done+label)+6 {
		done, label, apart = " Done ", " Press it ", 1
	}
	k := p.pill(x, last, done, h.green, h.on)
	w.hit(cell.Rect{X: x, Y: last, W: k, H: 1}, e.closeSide)
	if len(w.steps) > 0 {
		x += k + apart
		if x+ui.Width(label)+2 <= end+1 {
			k = p.pill(x, last, label, token.Mix(h.bg, h.dim, 0.5), h.ink)
			w.hit(cell.Rect{X: x, Y: last, W: k, H: 1}, w.pressNow)
		}
	}
}

type inked struct {
	s   string
	ink token.RGB
}

func (w *whenPressed) warns(width int) []inked {
	h := w.e.p.h
	goals := goalsOf(w.e.doc.Root())
	var out []inked
	add := func(s string, ink token.RGB) {
		for _, l := range wrap(s, width) {
			out = append(out, inked{l, ink})
		}
	}
	for _, s := range w.steps {
		g, ok := goalFor(goals, s)
		switch {
		case !ok || !s.adds():
		case g.file != "":
			add(g.name+" gets its numbers from "+g.file+", so it loses what the button adds. Make a new counter.", h.coral)
		case s.at != "" && !slices.Contains(g.names(), s.at):
			add(s.at+" is not in "+g.name+". The button puts it there.", h.dim)
		}
	}
	add("The count starts again when the app is closed.", h.dim)
	return out
}
