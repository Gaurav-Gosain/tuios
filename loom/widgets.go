package loom

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

func (s *Surface) inline(n *tml.Node, vars map[string]any, base style) []span {
	var out []span
	var walk func(n *tml.Node, st style)
	walk = func(n *tml.Node, st style) {
		for _, c := range n.Children {
			if c.IsText() {
				t := s.template(c, "", c.Text)
				text := c.Text
				if t != nil && t.HasExpr() {
					text = t.Render(s.env(vars))
				} else if t != nil {
					v, _ := t.Eval(nil)
					text = tml.Stringify(v)
				}
				out = append(out, span{text: text, st: st})
				continue
			}
			cs := st
			switch c.Type {
			case "b":
				cs = cs.with(attrBold)
			case "i":
				cs = cs.with(attrItalic)
			case "u":
				cs = cs.with(attrUnderline)
			case "s":
				cs = cs.with(attrStrike)
			case "code":
				cs.fg = "info"
			case "kbd":
				cs.fg = "accent-bright"
				cs = cs.with(attrBold)
			case "c":
				if r := s.str(c, "role", vars); validRole(r) {
					cs.fg = r
				}
			case "a":
				cs.fg = "info"
				cs = cs.with(attrUnderline)
				if href := c.AttrString("href"); strings.HasPrefix(href, "https:") || strings.HasPrefix(href, "file:") {
					cs.link = href
				}
			}
			if tml.ContentOf(c.Type) == tml.ContentRaw {
				for _, r := range c.Children {
					if r.IsText() {
						out = append(out, span{text: r.Text, st: cs})
					}
				}
				continue
			}
			walk(c, cs)
		}
	}
	walk(n, base)
	return out
}

func (s *Surface) plainText(n *tml.Node, vars map[string]any) string {
	var b strings.Builder
	for _, sp := range s.inline(n, vars, style{}) {
		b.WriteString(sp.text)
	}
	return b.String()
}

func validRole(r string) bool { return r != "" && slices.Contains(docRoles, r) }

var docRoles = tml.Roles()

func (s *Surface) roleOr(n *tml.Node, vars map[string]any, def string) string {
	if r := s.str(n, "role", vars); validRole(r) {
		return r
	}
	return def
}

func (s *Surface) buildLeaf(b *box, vars map[string]any) widget {
	n := b.src
	switch n.Type {
	case "spacer":
		return nil
	case "text":
		w := &textWidget{spans: s.inline(n, vars, style{fg: s.roleOr(n, vars, "fg")})}
		w.wrap = wrapModeOf(n.AttrString("wrap"))
		w.align = alignOf(n.AttrString("align"))
		w.press = s.actionsOf(n, "on-press")
		return w
	case "heading":
		return s.buildHeading(b, vars)
	case "toast":
		role := s.roleOr(n, vars, "info")
		return &badgeWidget{label: s.plainText(n, vars), role: role, block: true}
	case "badge":
		return &badgeWidget{label: s.plainText(n, vars), role: s.roleOr(n, vars, "accent"), press: s.actionsOf(n, "on-press")}
	case "stat":
		return &statWidget{label: s.str(n, "label", vars), value: s.str(n, "value", vars),
			delta: s.str(n, "delta", vars), role: s.roleOr(n, vars, "fg"), press: s.actionsOf(n, "on-press")}
	case "kv":
		return s.buildKV(b, vars)
	case "code", "markdown", "diff":
		return s.buildCode(b, vars)
	case "mermaid":
		return s.buildMermaid(b, vars)
	case "button":
		kind := n.AttrString("kind")
		return &buttonWidget{label: s.plainText(n, vars), key: n.AttrString("key"), primary: kind == "primary",
			danger: kind == "danger", disabled: s.flag(n, "disabled", vars, false), press: s.actionsOf(n, "on-press")}
	case "status":
		st := s.str(n, "state", vars)
		return &statusWidget{state: st, label: s.str(n, "label", vars)}
	case "spinner":
		return &statusWidget{state: "spinner", label: s.str(n, "label", vars)}
	case "input", "textarea", "select", "toggle", "slider", "checkbox":
		return s.buildField(b, vars)
	case "image":
		alt := s.str(n, "alt", vars)
		return &textWidget{spans: []span{{text: "[" + alt + "]", st: style{fg: "mute", attrs: attrItalic}}}, wrap: wrapNone}
	case "table":
		return s.buildTable(b, vars)
	case "tree":
		return s.buildTree(b, vars)
	case "bar", "line", "area", "sparkline", "gauge", "progress", "histogram", "heatmap", "map", "pie":
		return s.buildChart(b, vars)
	}
	return &textWidget{spans: []span{{text: "<" + n.Type + ">", st: style{fg: "mute"}}}, wrap: wrapNone}
}

func wrapModeOf(s string) wrapMode {
	switch s {
	case "char":
		return wrapChar
	case "none":
		return wrapNone
	}
	return wrapWord
}

func alignOf(s string) textAlign {
	switch s {
	case "center":
		return alignCenter
	case "right":
		return alignRight
	}
	return alignLeft
}

type textWidget struct {
	spans []span
	wrap  wrapMode
	align textAlign
	rule  bool
	press []tml.Action

	cacheW int
	lines  []line
}

func (t *textWidget) linesFor(w int) []line {
	if t.lines == nil || t.cacheW != w {
		t.lines = wrap(t.spans, w, t.wrap)
		t.cacheW = w
	}
	return t.lines
}

func (t *textWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	lines := t.linesFor(maxW)
	w := 0
	for _, l := range lines {
		w = max(w, l.width())
	}
	if t.rule {
		w = maxW
	}
	return min(w, maxW), len(lines)
}

func (t *textWidget) paint(s *Surface, _ *box, c *canvas, r Rect) {
	lines := t.linesFor(r.Dx())
	if len(lines) > r.Dy() && r.Dy() > 0 {
		if r.Dy() == 1 {
			lines = wrap(t.spans, r.Dx(), wrapNone)[:1]
		} else {
			lines = append([]line(nil), lines[:r.Dy()]...)
			last := lines[len(lines)-1]
			lines[len(lines)-1] = cutLine(append(last, span{text: " ", st: style{}}), min(last.width()+1, r.Dx()), s.g.ellipsis)
		}
	}
	for i, l := range lines {
		if i >= r.Dy() {
			break
		}
		c.drawLine(r.Min.X, r.Min.Y+i, r.Dx(), l, t.align)
		if t.rule && i == 0 {
			x := r.Min.X + l.width() + 1
			if x < r.Max.X {
				c.hline(x, r.Min.Y, r.Max.X-x, s.g.hline, style{fg: "edge"})
			}
		}
	}
}

func (s *Surface) buildHeading(b *box, vars map[string]any) widget {
	n := b.src
	level := s.count(n, "level", vars, 1, 1, 3)
	st := style{fg: s.roleOr(n, vars, "fg"), attrs: attrBold}
	if level >= 3 {
		st.fg = s.roleOr(n, vars, "dim")
	}
	return &textWidget{spans: s.inline(n, vars, st), wrap: wrapWord, rule: level == 2}
}

type badgeWidget struct {
	label string
	role  string
	block bool
	press []tml.Action
}

func (w *badgeWidget) measure(s *Surface, _ *box, maxW int) (int, int) {
	if w.block {
		return maxW, 1
	}
	return min(width(w.label)+2, maxW), 1
}

func (w *badgeWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, st := s.kitGround(b)
	f, prev, ok := c.kit(r, g, st)
	if !ok {
		return
	}
	tone := toneOf(w.role)
	switch {
	case !w.block:
		kit.Badge(f, r.Min.X, r.Min.Y, w.label, tone)
	case f.Flat():
		f.Text(r.Min.X+1, r.Min.Y, w.label, f.Style(ui.TextTone.Tone(tone), 0), r.Dx()-2)
	default:
		cp, body := f.Style(slotBadgeCap.Tone(tone), 0), f.Style(slotBadge.Tone(tone), 0)
		f.Fill(cell.Rect{X: r.Min.X + 1, Y: r.Min.Y, W: r.Dx() - 2, H: 1}, body)
		f.Set(r.Min.X, r.Min.Y, f.Glyph.CapL, cp)
		f.Set(r.Max.X-1, r.Min.Y, f.Glyph.CapR, cp)
		bold := f.Buf.Tab.StyleOf(body)
		bold.Attrs |= cell.Bold
		f.Text(r.Min.X+2, r.Min.Y, w.label, f.Buf.Tab.Style(bold), r.Dx()-4)
	}
	f.Restore(prev)
}

type statWidget struct {
	label, value, delta, role string
	press                     []tml.Action
}

func (w *statWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	n := width(w.value) + 1 + width(w.label)
	if w.delta != "" {
		n += 1 + width(w.delta)
	}
	return min(n, maxW), 1
}

func (w *statWidget) paint(s *Surface, _ *box, c *canvas, r Rect) {
	value := style{fg: w.role, attrs: attrBold}
	if r.Dy() >= 2 {
		c.fill(r, "surface")
		for y := r.Min.Y; y < r.Max.Y; y++ {
			c.text(r.Min.X, y, tileBar(s), style{fg: w.role}, 1)
		}
		in := r.Dx() - 2
		c.drawLine(r.Min.X+2, r.Min.Y, in, plainLine(w.label, style{fg: "dim"}), alignLeft)
		l := line{{text: w.value, st: value}}
		if w.delta != "" {
			l = append(l, span{text: " " + w.delta, st: style{fg: "mute"}})
		}
		c.drawLine(r.Min.X+2, r.Min.Y+1, in, l, alignLeft)
		return
	}
	l := line{{text: w.value, st: value}, {text: " " + w.label, st: style{fg: "dim"}}}
	if w.delta != "" {
		l = append(l, span{text: " " + w.delta, st: style{fg: "mute"}})
	}
	c.drawLine(r.Min.X, r.Min.Y, r.Dx(), l, alignLeft)
}

func tileBar(s *Surface) string {
	if s.pal.Depth == ASCII {
		return "|"
	}
	return "▎"
}

type kvWidget struct {
	keys, vals []string
	roles      []string

	cacheW int
	lines  [][]line
}

func (s *Surface) buildKV(b *box, vars map[string]any) widget {
	w := &kvWidget{}
	for _, c := range b.src.Children {
		if c.Type != "item" {
			continue
		}
		v := vars
		if !s.truthy(c, "if", v) {
			continue
		}
		w.keys = append(w.keys, s.str(c, "k", v))
		w.vals = append(w.vals, s.str(c, "v", v))
		w.roles = append(w.roles, s.roleOr(c, v, "fg"))
	}
	return w
}

func (w *kvWidget) keyW() int {
	n := 0
	for _, k := range w.keys {
		n = max(n, width(k))
	}
	return n + 2
}

func (w *kvWidget) linesFor(width int) (int, [][]line) {
	kw := min(w.keyW(), width/2)
	if w.lines == nil || w.cacheW != width {
		w.lines = make([][]line, len(w.vals))
		for i, v := range w.vals {
			w.lines[i] = wrap([]span{{text: v, st: style{fg: w.roles[i]}}}, max(width-kw, 1), wrapWord)
		}
		w.cacheW = width
	}
	return kw, w.lines
}

func (w *kvWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	vw := 0
	for _, v := range w.vals {
		vw = max(vw, width(v))
	}
	_, lines := w.linesFor(maxW)
	h := 0
	for _, l := range lines {
		h += len(l)
	}
	return min(w.keyW()+vw, maxW), h
}

func (w *kvWidget) paint(_ *Surface, _ *box, c *canvas, r Rect) {
	kw, lines := w.linesFor(r.Dx())
	y := r.Min.Y
	for i := range w.keys {
		if y >= r.Max.Y {
			return
		}
		c.drawLine(r.Min.X, y, kw-1, plainLine(w.keys[i], style{fg: "dim"}), alignLeft)
		for _, l := range lines[i] {
			if y >= r.Max.Y {
				return
			}
			c.drawLine(r.Min.X+kw, y, r.Dx()-kw, l, alignLeft)
			y++
		}
	}
}

type codeWidget struct {
	lines  []string
	from   int
	number bool
	diff   bool
}

func (s *Surface) buildCode(b *box, vars map[string]any) widget {
	n := b.src
	var raw strings.Builder
	for _, c := range n.Children {
		if c.IsText() {
			raw.WriteString(c.Text)
		}
	}
	text := strings.ReplaceAll(raw.String(), "\t", "    ")
	text = strings.TrimSuffix(strings.TrimPrefix(text, "\n"), "\n")
	w := &codeWidget{lines: strings.Split(text, "\n"), diff: n.Type == "diff"}
	w.number = s.flag(n, "lines", vars, false)
	w.from = s.count(n, "from", vars, 1, 1, 1e9)
	return w
}

func (w *codeWidget) gutter() int {
	if !w.number {
		return 0
	}
	return len(strconv.Itoa(w.from+len(w.lines)-1)) + 1
}

func (w *codeWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	return maxW, len(w.lines)
}

func (w *codeWidget) paint(_ *Surface, _ *box, c *canvas, r Rect) {
	c.fill(r, "canvas")
	g := w.gutter()
	for i, l := range w.lines {
		y := r.Min.Y + i
		if y >= r.Max.Y {
			return
		}
		x := r.Min.X + 1
		if g > 0 {
			num := strconv.Itoa(w.from + i)
			c.textRight(x+g-1, y, num, style{fg: "mute"})
			x += g
		}
		st := style{fg: "fg"}
		if w.diff {
			switch {
			case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
				st.fg = "dim"
				st = st.with(attrBold)
			case strings.HasPrefix(l, "+"):
				st.fg = "success"
			case strings.HasPrefix(l, "-"):
				st.fg = "error"
			case strings.HasPrefix(l, "@@"):
				st.fg = "info"
			}
		}
		c.drawLine(x, y, r.Max.X-x-1, plainLine(l, st), alignLeft)
	}
}

type buttonWidget struct {
	label, key      string
	primary, danger bool
	disabled        bool
	press           []tml.Action
}

func (w *buttonWidget) width() int { return kit.ButtonKeyWidth(w.key, w.label) }

func (w *buttonWidget) measure(s *Surface, _ *box, maxW int) (int, int) {
	return min(w.width(), maxW), 1
}

func (w *buttonWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, st := s.kitGround(b)
	f, prev, ok := c.kit(r, g, st)
	if !ok {
		return
	}
	kind, state := kit.Secondary, token.State(0)
	switch {
	case w.primary:
		kind = kit.Primary
	case w.danger:
		kind = kit.Danger
	}
	if w.disabled {
		state |= token.Disabled
	}
	kit.ButtonKey(f, r.Min.X, r.Min.Y, w.key, w.label, kind, state)
	f.Restore(prev)
}

type statusWidget struct {
	state, label string
}

var statusLook = map[string][4]string{
	"working":       {"»", "~", "busy", "working"},
	"needs_input":   {"●", "!", "attention", "needs input"},
	"idle":          {"○", "o", "mute", "idle"},
	"done":          {"✓", "v", "success", "done"},
	"errored":       {"✕", "x", "error", "errored"},
	"limit_reached": {"▼", "=", "warning", "limit reached"},
	"spinner":       {"⠹", "*", "accent-bright", ""},
}

func (w *statusWidget) look() [4]string {
	if l, ok := statusLook[w.state]; ok {
		return l
	}
	return [4]string{"?", "?", "mute", "unknown"}
}

func (w *statusWidget) line(s *Surface) line {
	l := w.look()
	glyph := l[0]
	if s.pal.Depth == ASCII {
		glyph = l[1]
	}
	label := w.label
	if label == "" {
		label = l[3]
	}
	return line{{text: glyph, st: style{fg: l[2]}}, {text: " " + label, st: style{fg: "dim"}}}
}

func (w *statusWidget) measure(s *Surface, _ *box, maxW int) (int, int) {
	return min(w.line(s).width(), maxW), 1
}

func (w *statusWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	if w.state != "spinner" {
		c.drawLine(r.Min.X, r.Min.Y, r.Dx(), w.line(s), alignLeft)
		return
	}
	g, _ := s.kitGround(b)
	f, prev, ok := c.kit(r, g, 0)
	if !ok {
		return
	}
	kit.Spinner(f, r.Min.X, r.Min.Y, time.Time{}, ui.Accent)
	f.TextCut(r.Min.X+2, r.Min.Y, w.label, f.Style(ui.TextMuted, 0), r.Dx()-2)
	f.Restore(prev)
}

type fieldWidget struct {
	kind, label, value, placeholder string
	options                         []string
	on, disabled                    bool
	num, lo, hi                     float64
	rows                            int
	key, bind                       string
	caret                           int
}

const fieldLabelW = 14

func (s *Surface) buildField(b *box, vars map[string]any) widget {
	n := b.src
	w := &fieldWidget{kind: n.Type, label: s.str(n, "label", vars), placeholder: s.str(n, "placeholder", vars),
		disabled: s.flag(n, "disabled", vars, false), rows: s.count(n, "rows", vars, 3, 1, 100)}
	w.key, w.bind = b.base, n.AttrString("bind")
	var v any
	if p := w.bind; p != "" {
		if ptr, err := tml.PathPointer(p); err == nil {
			v = s.store.Get(ptr)
		}
	} else if t, ok := s.view.Text[w.key]; ok {
		v = t
	}
	if v == nil {
		v, _ = s.value(n, "value", vars)
	}
	switch n.Type {
	case "toggle", "checkbox":
		if str, ok := v.(string); ok {
			w.on = str == "true"
		} else {
			w.on = tml.Truthy(v)
		}
	case "slider":
		w.lo = s.num(n, "min", vars, 0)
		w.hi = s.num(n, "max", vars, 100)
		w.num = s.num(n, "value", vars, w.lo)
		if f, ok := v.(float64); ok {
			w.num = f
		}
	case "select":
		for _, o := range s.data(n, "options", vars) {
			w.options = append(w.options, tml.Stringify(o))
		}
		w.value = tml.Stringify(v)
		if v == nil && len(w.options) > 0 {
			w.value = w.options[0]
		}
	default:
		if v != nil {
			w.value = tml.Stringify(v)
		}
		w.caret = utf8.RuneCountInString(w.value)
		if c, ok := s.view.Caret[w.key]; ok {
			w.caret = clampInt(c, 0, w.caret)
		}
	}
	return w
}

func (w *fieldWidget) well() bool {
	return w.kind == "input" || w.kind == "textarea" || w.kind == "select"
}

func (w *fieldWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	switch {
	case w.kind == "textarea":
		return maxW, w.rows + 2
	case w.well():
		return maxW, 3
	}
	return maxW, 1
}

func (w *fieldWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	g, _ := s.kitGround(b)
	f, prev, ok := c.kit(r, g, 0)
	if !ok {
		return
	}
	defer f.Restore(prev)
	focused := w.editable() && s.focused() == b
	var st token.State
	if w.disabled {
		st = token.Disabled
	}
	x, y := r.Min.X, r.Min.Y
	if w.kind == "checkbox" {
		kit.Checkbox(f, x, y, w.label, w.on, st)
		return
	}
	if w.well() {
		y++
	}
	if w.label != "" {
		lw := min(fieldLabelW, r.Dx()/2)
		label := ui.TextMuted
		if focused {
			label = ui.TextTone
		}
		f.TextCut(x, y, w.label, f.Style(label, 0), lw-1)
		x += lw
	}
	cr := cell.Rect{X: x, Y: y, W: r.Max.X - x, H: 1}
	if w.well() {
		cr.X, cr.W = cr.X+1, cr.W-2
	}
	switch w.kind {
	case "input":
		in := kit.Input{Placeholder: w.placeholder, Disabled: w.disabled}
		in.SetValue(strings.ReplaceAll(w.value, "\n", " "))
		in.SetCaret(len(string([]rune(w.value)[:clampInt(w.caret, 0, utf8.RuneCountInString(w.value))])))
		if focused {
			st |= token.Focused
		}
		in.Draw(f, cr, st)
	case "textarea":
		ta := kit.Textarea{Placeholder: w.placeholder, Disabled: w.disabled}
		ta.SetValue(w.value)
		ta.SetCaret(len(string([]rune(w.value)[:clampInt(w.caret, 0, utf8.RuneCountInString(w.value))])))
		if focused {
			st |= token.Focused
		}
		cr.H = w.rows
		ta.Draw(f, cr, st)
	case "select":
		sel := kit.Select{Options: w.options, Value: slices.Index(w.options, w.value), Disabled: w.disabled}
		sel.Draw(f, cr)
	case "toggle":
		label := "off"
		if w.on {
			label = "on"
		}
		kit.Switch(f, cr.X, cr.Y, label, w.on, st)
	case "slider":
		if math.IsNaN(w.num) || math.IsInf(w.num, 0) {
			w.num = w.lo
		}
		sl := kit.Slider{Min: w.lo, Max: w.hi, Value: w.num, Format: plot.Compact, Disabled: w.disabled}
		sl.Draw(f, cr)
	}
}

type treeWidget struct {
	rows []treeRow
}

type treeRow struct {
	depth  int
	label  string
	branch bool
	open   bool
}

func (s *Surface) buildTree(b *box, vars map[string]any) widget {
	n := b.src
	label := n.AttrString("label")
	if label == "" {
		label = "name"
	}
	kids := n.AttrString("children")
	if kids == "" {
		kids = "children"
	}
	open := s.count(n, "open", vars, 1, 0, 32)
	w := &treeWidget{}
	var walk func(items []any, depth int)
	walk = func(items []any, depth int) {
		for _, it := range items {
			if len(w.rows) >= 2000 {
				return
			}
			m, _ := it.(map[string]any)
			sub, _ := m[kids].([]any)
			row := treeRow{depth: depth, label: tml.Stringify(m[label]), branch: len(sub) > 0, open: depth < open}
			w.rows = append(w.rows, row)
			if row.branch && row.open && depth < 32 {
				walk(sub, depth+1)
			}
		}
	}
	walk(s.data(n, "items", vars), 0)
	return w
}

func (w *treeWidget) measure(_ *Surface, _ *box, maxW int) (int, int) {
	mw := 0
	for _, r := range w.rows {
		mw = max(mw, 2*r.depth+2+width(r.label))
	}
	return min(mw, maxW), len(w.rows)
}

func (w *treeWidget) paint(s *Surface, _ *box, c *canvas, r Rect) {
	for i, row := range w.rows {
		y := r.Min.Y + i
		if y >= r.Max.Y {
			return
		}
		x := r.Min.X + 2*row.depth
		mark := " "
		if row.branch {
			mark = s.g.foldShut
			if row.open {
				mark = s.g.foldOpen
			}
		}
		c.text(x, y, mark, style{fg: "mute"}, 1)
		c.drawLine(x+2, y, r.Max.X-x-2, plainLine(row.label, style{fg: "fg"}), alignLeft)
	}
}
