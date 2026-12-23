package loom

import (
	"slices"
	"strconv"

	"tuios.dev/tml"
)

type cardWidget struct {
	title, meta, role string
	folded            bool
	modal             bool
	indent            int
	press             []tml.Action
	foldable          bool
	border            bool
	tile, airy        bool
}

func (s *Surface) buildCard(b *box, vars map[string]any) widget {
	n := b.src
	w := &cardWidget{title: s.str(n, "title", vars), meta: s.str(n, "meta", vars),
		role: s.roleOr(n, vars, "accent-bright"), modal: n.Type == "modal", press: s.actionsOf(n, "on-press"),
		foldable: n.AttrString("fold") != ""}
	if w.border = !w.modal && s.app(); w.border {
		w.role = s.roleOr(n, vars, "edge")
	}
	if f, ok := lookup(s.view.Fold, b); ok {
		w.folded = f
	} else {
		w.folded = s.flag(n, "fold", vars, false)
	}
	if !w.folded {
		b.kids = s.buildChildren(n, b.ptr, b.scope, b)
	}
	w.indent = 2
	if w.border {
		w.indent = 6
		w.tile = loneNumber(n) != nil
		w.airy = w.tile || s.h >= lowPage && loneRows(n)
		return w
	}
	if len(b.kids) > 0 {
		switch k := b.kids[0].w.(type) {
		case *tableWidget:
			if k.selectable {
				w.indent = 0
			}
		case *listWidget:
			if k.selectable {
				w.indent = 0
			}
		}
	}
	return w
}

func loneRows(card *tml.Node) bool {
	return len(card.Children) == 1 && (card.Children[0].Type == "table" || card.Children[0].Type == "list")
}

func loneNumber(card *tml.Node) *tml.Node {
	var found *tml.Node
	for _, n := range card.Children {
		if n.Type == "row" {
			n = loneNumber(n)
		}
		if n == nil || n.Type != "stat" {
			continue
		}
		if found != nil || n.AttrString("each") != "" {
			return nil
		}
		found = n
	}
	return found
}

func (b *box) cardAbove() *box {
	p := b.parent
	for p != nil && p.kind == "row" {
		p = p.parent
	}
	if p == nil || p.kind != "card" {
		return nil
	}
	return p
}

func besideNumber(b *box) bool {
	card := b.cardAbove()
	return card != nil && b.parent != card && loneNumber(card.src) != nil
}

func (w *cardWidget) framed() bool { return w.modal || w.border && !w.folded }

func (w *cardWidget) head() int {
	if w.airy {
		return 2
	}
	return 1
}

func (w *cardWidget) side() int {
	if w.modal {
		return 2
	}
	return 3
}

func (w *cardWidget) body(in Rect) Rect {
	if w.framed() {
		side := w.side()
		top := w.head()
		return rect(in.Min.X+side, in.Min.Y+top, in.Dx()-2*side, in.Dy()-top-1)
	}
	return rect(in.Min.X+w.indent, in.Min.Y+1, in.Dx()-w.indent, in.Dy()-1)
}

func (w *cardWidget) measure(s *Surface, b *box, maxW int) (int, int) {
	if w.framed() {
		side := 2 * w.side()
		cw, ch := s.measureCol(b.kids, max(maxW-side, 0), b.gap)
		return min(max(cw+side, width(w.title)+6), maxW), ch + w.head() + 1
	}
	if w.folded {
		return min(4+width(w.title)+width(w.meta), maxW), 1
	}
	cw, ch := s.measureCol(b.kids, max(maxW-w.indent, 0), b.gap)
	return min(max(cw+w.indent, width(w.title)+4+width(w.meta)), maxW), ch + 1
}

func (w *cardWidget) place(s *Surface, b *box, in Rect) {
	if !w.folded {
		s.placeCol(b, w.body(in))
	}
}

func (w *cardWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	if w.modal {
		s.frame(c, r, w.title, "", "edge")
		return
	}
	if w.framed() && r.Dy() >= 2 {
		s.frame(c, r, "", w.meta, w.role)
		st := style{fg: "fg", attrs: attrBold}
		if w.tile && w.role != "edge" {
			st.fg = w.role
		}
		if holdsFocus(s, b) && focusable(s, b) {
			st.fg = "accent"
		}
		if room := r.Dx() - 4; w.title != "" && room > 2 {
			c.text(r.Min.X+2, r.Min.Y, truncate(" "+w.title+" ", room, s.g.ellipsis), st, -1)
		}
		return
	}
	mark := s.g.foldOpen
	if w.folded {
		mark = s.g.foldShut
	}
	markRole, titleRole := "mute", "fg"
	if holdsFocus(s, b) {
		markRole, titleRole = "accent", "accent"
	}
	l := line{{text: mark + " ", st: style{fg: markRole}}, {text: w.title, st: style{fg: titleRole, attrs: attrBold}}}
	if w.meta != "" {
		l = append(l, span{text: "  " + w.meta, st: style{fg: w.role, attrs: attrBold}})
	}
	c.drawLine(r.Min.X, r.Min.Y, r.Dx(), l, alignLeft)
}

func holdsFocus(s *Surface, b *box) bool {
	for f := s.focused(); f != nil; f = f.parent {
		if f == b {
			return true
		}
	}
	return false
}

func (s *Surface) markFocusCards() {
	key := ""
	if f := s.focused(); f != nil {
		key = f.key
	}
	if key == s.litFocus {
		return
	}
	old := s.litFocus
	s.litFocus = key
	var walk func(b *box) bool
	walk = func(b *box) bool {
		holds := b.key != "" && (b.key == key || b.key == old)
		for _, k := range b.kids {
			if walk(k) {
				holds = true
			}
		}
		if _, ok := b.w.(*cardWidget); ok && holds {
			b.dirty = true
		}
		return holds
	}
	walk(s.root)
}

func (s *Surface) frame(c *canvas, r Rect, title, right, edge string) {
	if r.Dx() < 2 || r.Dy() < 2 {
		return
	}
	g := s.g
	st := style{fg: edge}
	c.text(r.Min.X, r.Min.Y, g.tl, st, 1)
	c.hline(r.Min.X+1, r.Min.Y, r.Dx()-2, g.hline, st)
	c.text(r.Max.X-1, r.Min.Y, g.tr, st, 1)
	for y := r.Min.Y + 1; y < r.Max.Y-1; y++ {
		c.text(r.Min.X, y, g.vline, st, 1)
		c.text(r.Max.X-1, y, g.vline, st, 1)
	}
	c.text(r.Min.X, r.Max.Y-1, g.bl, st, 1)
	c.hline(r.Min.X+1, r.Max.Y-1, r.Dx()-2, g.hline, st)
	c.text(r.Max.X-1, r.Max.Y-1, g.br, st, 1)
	room := r.Dx() - 4
	if right != "" && room > 8 {
		rt := truncate(" "+right+" ", room/2, g.ellipsis)
		c.textRight(r.Max.X-2, r.Min.Y, rt, style{fg: "dim"})
		room -= width(rt) + 1
	}
	if title != "" && room > 2 {
		c.text(r.Min.X+2, r.Min.Y, truncate(" "+title+" ", room, g.ellipsis), style{fg: "fg", attrs: attrBold}, -1)
	}
}

type tabsWidget struct {
	ids, titles []string
	active      int
	statePath   string
	change      []tml.Action
	spans       [][2]int
}

func (s *Surface) buildTabs(b *box, vars map[string]any) widget {
	n := b.src
	w := &tabsWidget{statePath: n.AttrString("value"), change: s.actionsOf(n, "on-change")}
	var tabs []*tml.Node
	var ptrs []string
	for i, c := range n.Children {
		if c.Type != "tab" || !s.truthy(c, "if", vars) {
			continue
		}
		tabs = append(tabs, c)
		ptrs = append(ptrs, b.ptr+"/children/"+strconv.Itoa(i))
		w.ids = append(w.ids, c.ID())
		w.titles = append(w.titles, s.str(c, "title", vars))
	}
	open := ""
	if w.statePath != "" {
		if ptr, err := tml.PathPointer(w.statePath); err == nil {
			open = tml.Stringify(s.store.Get(ptr))
		}
	} else {
		open, _ = lookup(s.view.Tabs, b)
	}
	for i, id := range w.ids {
		if id == open {
			w.active = i
		}
	}
	if len(tabs) > 0 {
		if t := s.buildOne(tabs[w.active], ptrs[w.active], b.scope, b); t != nil {
			b.kids = []*box{t}
		}
	}
	return w
}

func (w *tabsWidget) measure(s *Surface, b *box, maxW int) (int, int) {
	_, ch := s.measureCol(b.kids, maxW, 0)
	return maxW, 3 + ch
}

func (w *tabsWidget) place(s *Surface, b *box, in Rect) {
	for _, k := range b.kids {
		s.place(k, rect(in.Min.X, in.Min.Y+3, in.Dx(), in.Dy()-3))
	}
}

func (w *tabsWidget) paint(s *Surface, _ *box, c *canvas, r Rect) {
	x := r.Min.X
	w.spans = w.spans[:0]
	for i, t := range w.titles {
		st := style{fg: "mute"}
		if i == w.active {
			st = style{fg: "fg", attrs: attrBold}
		}
		end := c.text(x, r.Min.Y, t, st, r.Max.X-x)
		w.spans = append(w.spans, [2]int{x, end})
		if i == w.active {
			c.hline(x, r.Min.Y+1, end-x, s.g.tabRule, style{fg: "accent"})
		}
		x = end + 4
	}
	for xx := r.Min.X; xx < r.Max.X; xx++ {
		if i := w.titleAt(xx); i < 0 || i != w.active {
			c.text(xx, r.Min.Y+1, s.g.ruleSoft, style{fg: "edge"}, 1)
		}
	}
}

func (w *tabsWidget) titleAt(x int) int {
	for i, sp := range w.spans {
		if x >= sp[0] && x < sp[1] {
			return i
		}
	}
	return -1
}

const listItem = "list-item"

type listWidget struct {
	selectable bool
	items      []any
	cursor     int
	offset     int
}

func (s *Surface) buildList(b *box, vars map[string]any) widget {
	n := b.src
	w := &listWidget{selectable: n.AttrString("select") == "single" || n.AttrString("select") == "multi"}
	w.items = s.data(n, "items", vars)
	alias := n.AttrString("as")
	if alias == "" {
		alias = "item"
	}
	rows := b.scope.place(n.AttrString("items"))
	for i, it := range w.items {
		if !s.exp.Take(1) {
			w.items = w.items[:i]
			break
		}
		g := &box{kind: listItem, src: n, ptr: b.ptr, key: b.key + "#" + strconv.Itoa(i), base: b.base, parent: b, scope: b.scope.row(alias, it, i, rows), dirty: true}
		g.kids = s.buildChildren(n, b.ptr, g.scope, g)
		b.kids = append(b.kids, g)
	}
	if cur, ok := lookup(s.view.Cursor, b); ok {
		w.cursor, _ = strconv.Atoi(cur)
	}
	w.cursor = clampInt(w.cursor, 0, max(len(w.items)-1, 0))
	w.offset, _ = lookup(s.view.Scroll, b)
	return w
}

func (w *listWidget) indent() int {
	if w.selectable {
		return 2
	}
	return 0
}

func (w *listWidget) measure(s *Surface, b *box, maxW int) (int, int) {
	cw, ch := s.measureCol(b.kids, max(maxW-w.indent(), 0), b.gap)
	return min(cw+w.indent(), maxW), ch
}

func (w *listWidget) place(s *Surface, b *box, in Rect) {
	inner := rect(in.Min.X+w.indent(), in.Min.Y, in.Dx()-w.indent(), in.Dy())
	heights := make([]int, len(b.kids))
	tops := make([]int, len(b.kids))
	y := 0
	for i, k := range b.kids {
		_, heights[i] = s.measure(k, inner.Dx())
		tops[i] = y
		y += heights[i] + b.gap
	}
	if w.cursor < len(b.kids) {
		top, bottom := tops[w.cursor], tops[w.cursor]+heights[w.cursor]
		if top < w.offset {
			w.offset = top
		}
		if bottom > w.offset+in.Dy() {
			w.offset = bottom - in.Dy()
		}
	}
	w.offset = clampInt(w.offset, 0, max(y-b.gap-in.Dy(), 0))
	s.view.Scroll[b.key] = w.offset
	for i, k := range b.kids {
		k.ground = b.ground
		if w.selectable && i == w.cursor && s.pal.grounded() {
			k.ground = RoleCursor
		}
		s.place(k, rect(inner.Min.X, inner.Min.Y+tops[i]-w.offset, inner.Dx(), heights[i]))
	}
}

func (w *listWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	if !w.selectable || w.cursor >= len(b.kids) {
		return
	}
	g := b.kids[w.cursor]
	row := rect(r.Min.X, g.rect.Min.Y, r.Dx(), g.rect.Dy())
	cursorGround(s, c, row)
	for y := row.Min.Y; y < row.Max.Y; y++ {
		c.text(r.Min.X, y, s.g.cursor, style{fg: "accent"}, 1)
	}
}

func cursorGround(s *Surface, c *canvas, r Rect) {
	if s.pal.grounded() {
		c.fill(r, RoleCursor)
	}
}

type scrollWidget struct {
	content int
	over    bool
}

func (w *scrollWidget) measure(s *Surface, b *box, maxW int) (int, int) {
	return s.measureCol(b.kids, maxW, b.gap)
}

func (w *scrollWidget) place(s *Surface, b *box, in Rect) {
	_, ch := s.measureCol(b.kids, in.Dx(), b.gap)
	w.over = ch > in.Dy()
	width := in.Dx()
	if w.over {
		width--
		_, ch = s.measureCol(b.kids, width, b.gap)
	}
	w.content = ch
	limit := max(ch-in.Dy(), 0)
	off, ok := lookup(s.view.Scroll, b)
	if !ok && b.src.AttrString("follow") == "end" || ok && off < 0 {
		off = limit
	}
	off = clampInt(off, 0, limit)
	mark := len(s.focus)
	s.placeCol(b, rect(in.Min.X, in.Min.Y-off, width, ch))
	if f := focusedIn(s, b); f != nil {
		want := off
		switch {
		case f.rect.Min.Y < in.Min.Y:
			want = off - (in.Min.Y - f.rect.Min.Y)
		case f.rect.Max.Y > in.Max.Y:
			want = off + min(f.rect.Max.Y-in.Max.Y, f.rect.Min.Y-in.Min.Y)
		}
		want = clampInt(want, 0, limit)
		if want != off {
			off = want
			s.focus = s.focus[:mark]
			s.placeCol(b, rect(in.Min.X, in.Min.Y-off, width, ch))
		}
	}
	if b.src.AttrString("follow") == "end" && ok && off >= limit {
		s.view.Scroll[b.key] = -1
	} else {
		s.view.Scroll[b.key] = off
	}
}

func focusedIn(s *Surface, b *box) *box {
	if s.view.Focus == "" || !s.focusMoved {
		return nil
	}
	var found *box
	var walk func(x *box)
	walk = func(x *box) {
		if found != nil {
			return
		}
		if x != b && x.key == s.view.Focus {
			found = x
			return
		}
		for _, k := range x.kids {
			walk(k)
		}
	}
	walk(b)
	return found
}

func (w *scrollWidget) offset(s *Surface, b *box) int {
	off, _ := lookup(s.view.Scroll, b)
	if off < 0 {
		return max(w.content-b.inner().Dy(), 0)
	}
	return off
}

func (w *scrollWidget) paint(s *Surface, b *box, c *canvas, r Rect) {
	if w.over {
		paintBar(s, c, r, w.content, w.offset(s, b))
	}
}

func viewport(b *box) Rect {
	in := b.inner()
	switch w := b.w.(type) {
	case *scrollWidget:
		if w.over {
			in.Max.X--
		}
	case *pageWidget:
		if w.over {
			in.Max.X--
		}
	case *cardWidget:
		in = w.body(in).Intersect(in)
	case *tabsWidget:
		in.Min.Y = min(in.Min.Y+3, in.Max.Y)
	case *listWidget:
		in.Min.X = min(in.Min.X+w.indent(), in.Max.X)
	}
	return in
}

func scrolls(b *box) bool {
	switch b.w.(type) {
	case *scrollWidget, *listWidget:
		return true
	}
	return false
}

func needsPaint(b *box) bool {
	if b.dirty || b.rect != b.prev {
		return true
	}
	return slices.ContainsFunc(b.kids, needsPaint)
}

func (s *Surface) paint(b *box, c *canvas, force bool) {
	changed := force || b.dirty || b.rect != b.prev
	if !changed {
		for _, k := range b.kids {
			if k.rect != k.prev || (b.kind == "stack" || b.kind == "scroll") && needsPaint(k) {
				changed = true
				break
			}
		}
	}
	if !changed {
		if cw, ok := b.w.(*cardWidget); ok && cw.folded {
			return
		}
		prevClip := c.clip
		c.clip = prevClip.Intersect(viewport(b))
		for _, k := range b.kids {
			s.paint(k, c, false)
		}
		c.clip = prevClip
		return
	}
	prevClip := c.clip
	c.clip = prevClip.Intersect(b.rect)
	if !force {
		s.addDamage(c.clip)
		ground := s.ground()
		if b.parent != nil {
			ground = b.parent.ground
		}
		c.fill(b.rect, ground)
	}
	s.paintBox(b, c)
	c.clip = prevClip
}

func (s *Surface) paintBox(b *box, c *canvas) {
	b.prev, b.dirty = b.rect, false
	if b.hidden || b.collapsed {
		markPainted(b)
		return
	}
	if b.mo == nil {
		s.paintContent(b, c)
		return
	}
	if b.mo.skeleton {
		s.paintSkeleton(b, c)
		for _, k := range b.kids {
			markPainted(k)
		}
	} else {
		s.paintContent(b, c)
	}
	if b.mo.playing {
		s.playEnter(b, c)
	}
}

func (s *Surface) paintContent(b *box, c *canvas) {
	if b.w != nil && !c.clip.Empty() {
		b.w.paint(s, b, c, b.inner())
	}
	if cw, ok := b.w.(*cardWidget); ok && cw.folded {
		return
	}
	prevClip := c.clip
	vp := prevClip.Intersect(viewport(b))
	for _, k := range b.kids {
		c.clip = vp.Intersect(k.rect)
		s.paintBox(k, c)
	}
	c.clip = prevClip
}

func markPainted(b *box) {
	b.prev, b.dirty = b.rect, false
	for _, k := range b.kids {
		markPainted(k)
	}
}

// Frame draws the frame a host puts around a floating surface into buf: the
// ground, a rounded border, the title on the top edge and a label at its
// right, such as "from claude in api-auth". The document cannot draw over
// the frame, so a host uses it to name the owner. The surface draws inside
// r shrunk by one cell on each side.
func Frame(dst *Buffer, r Rect, title, label string, p *Palette, focused bool) {
	buf := dst.b
	if p == nil {
		p = DefaultPalette(TrueColor)
	}
	g := &unicodeGlyphs
	if p.Depth == ASCII {
		g = &asciiGlyphs
	}
	c := &canvas{buf: buf, pens: &pens{tab: buf.Tab}, clip: r.Intersect(rect(0, 0, buf.W, buf.H)), pal: p, g: g}
	c.fill(r, "panel")
	edge := "edge"
	if focused {
		edge = "accent"
	}
	s := &Surface{g: g, pal: p}
	s.frame(c, r, title, label, edge)
}
