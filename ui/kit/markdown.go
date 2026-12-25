package kit

import (
	"path/filepath"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	md "tuios.dev/ui/markdown"
)

var (
	slotMd       = ui.DefineSlot("markdown", ui.Spec{Fg: ui.Ink, Bg: ui.Fill})
	slotMdH1     = ui.DefineSlot("markdown.h1", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent, Attrs: cell.Bold})
	slotMdH2     = ui.DefineSlot("markdown.h2", ui.Spec{Fg: ui.Ink, Bg: ui.Fill, Attrs: cell.Bold})
	slotMdH3     = ui.DefineSlot("markdown.h3", ui.Spec{Fg: ui.Muted, Bg: ui.Fill, Attrs: cell.Bold})
	slotMdCode   = ui.DefineSlot("markdown.code", ui.Spec{Fg: ui.Ink, Bg: ui.Step})
	slotMdLink   = ui.DefineSlot("markdown.link", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Tone: ui.Accent, Line: cell.SingleUnderline})
	slotMdMarker = ui.DefineSlot("markdown.marker", ui.Spec{Fg: ui.Text, Bg: ui.Tint, Tone: ui.Info})
	slotMdBullet = ui.DefineSlot("markdown.bullet", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	slotMdQuote  = ui.DefineSlot("markdown.quote", ui.Spec{Fg: ui.Border, Bg: ui.Fill})
	slotMdQuoteT = ui.DefineSlot("markdown.quote.text", ui.Spec{Fg: ui.Muted, Bg: ui.Fill})
	slotMdAlert  = ui.DefineSlot("markdown.alert", ui.Spec{Fg: ui.Text, Bg: ui.Fill, Attrs: cell.Bold})
	slotMdRule   = ui.DefineSlot("markdown.rule", ui.Spec{Fg: ui.Border, Bg: ui.Fill})
	slotMdFocus  = ui.DefineSlot("markdown.link.focus", ui.Spec{Fg: ui.OnSolid, Bg: ui.Solid, Tone: ui.Accent})
)

type mdKind uint8

const (
	mdLine mdKind = iota
	mdCodeBlock
	mdTableBlock
	mdImageBlock
	mdRuleLine
	mdEmbedBlock
)

type mdSpan struct {
	text  string
	style md.Style
	link  int
}

type mdBar struct {
	x    int
	tone ui.Tone
}

type mdItem struct {
	kind   mdKind
	y, h   int
	x, w   int
	base   ui.Slot
	prefix string
	pslot  ui.Slot
	px     int
	bars   []mdBar
	spans  []mdSpan
	widget int
}

// Embed is a live part that a Markdown text draws in place of a fenced
// block, such as a TML document for a tml fence.
type Embed interface {
	// Height is the rows the part takes at width w.
	Height(f *ui.Frame, w int) int
	// Draw draws the part in r.
	Draw(f *ui.Frame, r cell.Rect)
}

type mdEmbed struct {
	lang, src string
	part      Embed
}

// MarkdownLink is a link of a Markdown text.
type MarkdownLink struct {
	Label, URL string
}

// Markdown shows a Markdown text: headings, paragraphs, lists and task
// lists, quotes and GitHub alerts, code blocks (through Code), tables
// (through Table), pictures (through Image) and links. It scrolls.
//
// Keys: arrows and page keys scroll, tab and shift+tab move between links,
// enter opens the link. A click opens a link. Update returns Activate with
// the link's URL as Text and its number as Index.
type Markdown struct {
	ID   hit.ID
	Name string
	// Source is the text.
	Source string
	// Image, when set, gives the picture for a URL, such as Picture of an
	// Image, or nil to show the words. PicturesIn reads them from a folder.
	Image func(url, alt string) Embed
	// Embed, when set, gives a live part for a fenced block by its language
	// and text. It returns nil to keep the code block. It is called once for
	// each fence whose text changed.
	Embed   func(lang, src string) Embed
	Focused bool

	scroll  Scroll
	src     string
	blocks  []md.Block
	items   []mdItem
	laidW   int
	laidOut bool
	height  int
	links   []MarkdownLink
	linkAt  [][]cell.Rect
	focus   int
	codes   []*Code
	tables  []*Table[[]string]
	rows    [][][]string
	images  []Embed
	embeds  []mdEmbed
	byURL   map[string]Embed
	styles  map[mdStyleKey]uint16
	tabGen  uint32
	tab     *cell.Table
	view    cell.Rect
	pending bool
	first   int
	fitIn   int
	fitH    int
	fitTo   int
	sel     mdSelect
}

type mdStyleKey struct {
	id    uint16
	style md.Style
}

// Links is the links of the text, in order.
func (m *Markdown) Links() []MarkdownLink {
	m.parse()
	return m.links
}

func (m *Markdown) parse() {
	if m.blocks != nil && m.src == m.Source {
		return
	}
	m.src = m.Source
	m.blocks, _ = md.ParseWith(m.Source, md.Options{Images: true})
	if m.blocks == nil {
		m.blocks = []md.Block{}
	}
	m.laidOut = false
	m.focus = -1
}

// Height is the rows the text takes at width w.
func (m *Markdown) Height(f *ui.Frame, w int) int {
	m.layout(f, w)
	return m.height
}

// Size is the cells the text takes inside at most w by h cells.
func (m *Markdown) Size(f *ui.Frame, w, h int) (cw, ch int) {
	m.layout(f, w)
	cw = 0
	for _, it := range m.items {
		switch it.kind {
		case mdLine:
			n := it.x - 0
			for _, s := range it.spans {
				n += ui.Width(s.text)
			}
			cw = max(cw, n)
		default:
			cw = w
		}
	}
	return min(w, max(cw, 1)), min(h, m.height)
}

func (m *Markdown) fit(f *ui.Frame, r cell.Rect) {
	m.parse()
	if m.laidOut && m.fitIn == r.W && m.fitH == r.H && m.laidW == m.fitTo {
		return
	}
	m.layout(f, max(1, r.W))
	if m.height > r.H && r.W > 1 {
		m.layout(f, r.W-1)
	}
	m.fitIn, m.fitH, m.fitTo = r.W, r.H, m.laidW
}

func (m *Markdown) layout(f *ui.Frame, w int) {
	m.parse()
	if m.laidOut && m.laidW == w {
		return
	}
	m.laidOut, m.laidW = true, w
	m.items = m.items[:0]
	m.links = m.links[:0]
	m.height = 0
	ncode, ntable, nimage, nembed := 0, 0, 0, 0
	l := mdLayout{m: m, f: f, code: &ncode, table: &ntable, image: &nimage, embed: &nembed}
	l.blocks(m.blocks, 0, max(1, w), nil, false)
	m.height = l.y
	m.codes, m.tables, m.rows, m.images = m.codes[:ncode], m.tables[:ntable], m.rows[:ntable], m.images[:nimage]
	m.embeds = m.embeds[:nembed]
}

type mdLayout struct {
	m                  *Markdown
	f                  *ui.Frame
	y                  int
	code, table, image *int
	embed              *int
}

func (l *mdLayout) add(it mdItem) int {
	it.y = l.y
	if it.h == 0 {
		it.h = 1
	}
	l.y += it.h
	l.m.items = append(l.m.items, it)
	return len(l.m.items) - 1
}

func (l *mdLayout) blocks(bs []md.Block, x, w int, bars []mdBar, tight bool) {
	for i, b := range bs {
		if i > 0 && !tight && !(b.Kind == md.Item && bs[i-1].Kind == md.Item) {
			l.y++
		}
		l.block(b, x, w, bars)
	}
}

func headingSlot(level int) ui.Slot {
	switch level {
	case 1:
		return slotMdH1
	case 2:
		return slotMdH2
	}
	return slotMdH3
}

var alertTones = map[string]ui.Tone{"NOTE": ui.Info, "TIP": ui.Success, "IMPORTANT": ui.Accent, "WARNING": ui.Warning, "CAUTION": ui.Danger}

func (l *mdLayout) block(b md.Block, x, w int, bars []mdBar) {
	m := l.m
	switch b.Kind {
	case md.Paragraph, md.Heading:
		base := slotMd
		if b.Kind == md.Heading {
			base = headingSlot(b.Level)
		} else if len(bars) > 0 {
			base = slotMdQuoteT
		}
		for _, line := range l.wrap(md.Inline(b.Text), w) {
			l.add(mdItem{kind: mdLine, x: x, w: w, base: base, bars: bars, spans: line})
		}
	case md.Item:
		first := len(m.items)
		pre := "•"
		if len(bars)%2 == 1 || x >= 4 {
			pre = "◦"
		}
		if b.Ordered {
			pre = b.Number
		}
		pslot := slotMdBullet
		switch b.Task {
		case 1:
			pre, pslot = string(l.f.Glyph.Box), slotCheckOff
			if l.f.Glyph.Box == ' ' {
				pre = "[ ]"
			}
		case 2:
			pre, pslot = string(l.f.Glyph.Check), slotCheckOn
			if l.f.Glyph.Check == 'x' {
				pre = "[x]"
			}
		}
		pw := ui.Width(pre) + 1
		if len(b.Children) == 0 {
			l.add(mdItem{kind: mdLine, x: x + pw, w: w - pw, base: slotMd, bars: bars})
		}
		l.blocks(b.Children, x+pw, max(1, w-pw), bars, true)
		if first < len(m.items) {
			m.items[first].prefix, m.items[first].px, m.items[first].pslot = pre, x, pslot
		}
	case md.Quote:
		tone := ui.Neutral
		if t, ok := alertTones[b.Alert]; ok {
			tone = t
		}
		nb := append(append([]mdBar(nil), bars...), mdBar{x: x, tone: tone})
		if b.Alert != "" {
			title := strings.ToUpper(b.Alert[:1]) + strings.ToLower(b.Alert[1:])
			l.add(mdItem{kind: mdLine, x: x + 2, w: w - 2, base: slotMdAlert.Tone(tone), bars: nb,
				spans: []mdSpan{{text: title, link: -1}}})
		}
		l.blocks(b.Children, x+2, max(1, w-2), nb, false)
	case md.Code:
		if e := l.embedPart(b); e != nil {
			k := *l.embed - 1
			l.add(mdItem{kind: mdEmbedBlock, x: x, w: w, h: max(1, e.Height(l.f, w)), widget: k, bars: bars})
			return
		}
		k := *l.code
		*l.code++
		if k == len(m.codes) {
			m.codes = append(m.codes, &Code{})
		}
		c := m.codes[k]
		c.ID = m.ID.Sub(1000 + k)
		c.Source, c.Lang = strings.Join(b.Lines, "\n"), b.Lang
		l.add(mdItem{kind: mdCodeBlock, x: x, w: w, h: c.Height(w), widget: k, bars: bars})
	case md.Table:
		k := *l.table
		*l.table++
		if k == len(m.tables) {
			m.tables = append(m.tables, &Table[[]string]{})
			m.rows = append(m.rows, nil)
		}
		t := m.tables[k]
		rows := make([][]string, len(b.Rows))
		for i, r := range b.Rows {
			rows[i] = make([]string, len(r))
			for j, c := range r {
				rows[i][j] = plainInline(c)
			}
		}
		m.rows[k] = rows
		t.ID = m.ID.Sub(2000 + k)
		t.Columns = t.Columns[:0]
		for j, h := range b.Header {
			col := Column[[]string]{Title: plainInline(h), Text: func(r []string) string {
				if j < len(r) {
					return r[j]
				}
				return ""
			}}
			if j < len(b.Align) {
				switch b.Align[j] {
				case md.AlignRight:
					col.Align = AlignEnd
				case md.AlignCenter, md.AlignLeft:
					col.Align = AlignStart
				}
			}
			t.Columns = append(t.Columns, col)
		}
		t.Cursor = -1
		t.Row = func(i int) []string { return m.rows[k][i] }
		t.Len = func() int { return len(m.rows[k]) }
		l.add(mdItem{kind: mdTableBlock, x: x, w: w, h: len(rows) + 1, widget: k, bars: bars})
	case md.Image:
		im := l.picture(b.URL, b.Text)
		if im == nil {
			l.add(mdItem{kind: mdLine, x: x, w: w, base: slotMd, bars: bars,
				spans: []mdSpan{{text: cmpText(b.Text, b.URL), style: md.Link, link: l.link(b.Text, b.URL)}}})
			return
		}
		k := *l.image
		*l.image++
		if k == len(m.images) {
			m.images = append(m.images, nil)
		}
		m.images[k] = im
		l.add(mdItem{kind: mdImageBlock, x: x, w: w, h: max(im.Height(l.f, w), 1), widget: k, bars: bars})
	case md.Rule:
		l.add(mdItem{kind: mdRuleLine, x: x, w: w, bars: bars})
	}
}

func (l *mdLayout) embedPart(b md.Block) Embed {
	m := l.m
	if m.Embed == nil || b.Lang == "" {
		return nil
	}
	src := strings.Join(b.Lines, "\n")
	k := *l.embed
	*l.embed++
	if k < len(m.embeds) && m.embeds[k].lang == b.Lang && m.embeds[k].src == src {
		return m.embeds[k].part
	}
	e := mdEmbed{lang: b.Lang, src: src, part: m.Embed(b.Lang, src)}
	if k < len(m.embeds) {
		m.embeds[k] = e
	} else {
		m.embeds = append(m.embeds, e)
	}
	return e.part
}

func cmpText(text, url string) string {
	if text != "" {
		return text
	}
	return url
}

func (l *mdLayout) picture(url, alt string) Embed {
	m := l.m
	if m.Image == nil {
		return nil
	}
	if m.byURL == nil {
		m.byURL = make(map[string]Embed)
	}
	if im, ok := m.byURL[url]; ok {
		return im
	}
	im := m.Image(url, alt)
	m.byURL[url] = im
	return im
}

// Picture shows im as a picture of a Markdown text, at most rows rows high.
// Zero rows is 16.
func Picture(im *Image, rows int) Embed {
	if rows <= 0 {
		rows = 16
	}
	return picture{im: im, rows: rows}
}

// PicturesIn reads the pictures of a Markdown text from files under dir,
// at most rows rows high. A URL with a scheme shows as words.
func PicturesIn(dir string, rows int) func(url, alt string) Embed {
	return func(url, alt string) Embed {
		if strings.Contains(url, "://") || strings.HasPrefix(url, "data:") {
			return nil
		}
		p := url
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, filepath.FromSlash(url))
		}
		return Picture(&Image{Path: p, Alt: alt}, rows)
	}
}

type picture struct {
	im   *Image
	rows int
}

func (p picture) Height(f *ui.Frame, w int) int {
	_, h := p.im.Size(f, w, p.rows)
	return h
}

func (p picture) Draw(f *ui.Frame, r cell.Rect) {
	w, h := p.im.Size(f, r.W, r.H)
	p.im.Draw(f, cell.Rect{X: r.X, Y: r.Y, W: w, H: h})
}

func plainInline(s string) string {
	var b strings.Builder
	for _, r := range md.Inline(s) {
		b.WriteString(r.Text)
	}
	return b.String()
}

func (l *mdLayout) link(label, url string) int {
	l.m.links = append(l.m.links, MarkdownLink{Label: label, URL: url})
	return len(l.m.links) - 1
}

type mdAtom struct {
	text  string
	w     int
	style md.Style
	link  int
	space bool
	brk   bool
}

func (l *mdLayout) wrap(runs []md.Run, w int) [][]mdSpan {
	var atoms []mdAtom
	for _, r := range runs {
		link := -1
		if r.Style&md.Link != 0 {
			link = l.link(r.Text, r.URL)
		}
		text := r.Text
		if r.Style&md.Marker != 0 {
			text = " " + text + " "
		}
		for g, gw := range cellstr.Graphemes(text) {
			a := mdAtom{text: g, w: gw, style: r.Style, link: link}
			switch {
			case g == "\n":
				a.brk, a.w = true, 0
			case g == " " && r.Style&(md.CodeSpan|md.Marker) == 0:
				a.space = true
			}
			atoms = append(atoms, a)
		}
	}
	var lines [][]mdSpan
	var cur []mdAtom
	col := 0
	flush := func() {
		for len(cur) > 0 && cur[len(cur)-1].space {
			cur = cur[:len(cur)-1]
		}
		lines = append(lines, spansOf(cur))
		cur, col = nil, 0
	}
	for i := 0; i < len(atoms); {
		a := atoms[i]
		if a.brk {
			flush()
			i++
			continue
		}
		if a.space {
			if col > 0 {
				cur = append(cur, a)
				col += a.w
			}
			i++
			continue
		}
		j, ww := i, 0
		for j < len(atoms) && !atoms[j].space && !atoms[j].brk {
			ww += atoms[j].w
			j++
		}
		if col+ww > w && col > 0 {
			flush()
		}
		for k := i; k < j; k++ {
			if col+atoms[k].w > w && col > 0 {
				flush()
			}
			cur = append(cur, atoms[k])
			col += atoms[k].w
		}
		i = j
	}
	if len(cur) > 0 || len(lines) == 0 {
		flush()
	}
	return lines
}

func spansOf(atoms []mdAtom) []mdSpan {
	var out []mdSpan
	var b strings.Builder
	for i, a := range atoms {
		b.WriteString(a.text)
		if i == len(atoms)-1 || atoms[i+1].style != a.style || atoms[i+1].link != a.link {
			out = append(out, mdSpan{text: b.String(), style: a.style, link: a.link})
			b.Reset()
		}
	}
	return out
}

// Draw draws the text in r.
func (m *Markdown) Draw(f *ui.Frame, r cell.Rect) {
	if r.Empty() || r.Intersect(f.ClipRect()).Empty() {
		return
	}
	f.FillSlot(r, slotMd, 0)
	m.fit(f, r)
	if m.styles == nil {
		m.styles = make(map[mdStyleKey]uint16)
		m.tab, m.tabGen = f.Buf.Tab, f.Buf.Tab.Gen()
	} else if m.tab != f.Buf.Tab || m.tabGen != f.Buf.Tab.Gen() {
		clear(m.styles)
		m.tab, m.tabGen = f.Buf.Tab, f.Buf.Tab.Gen()
	}
	if len(m.linkAt) < len(m.links) {
		m.linkAt = append(m.linkAt, make([][]cell.Rect, len(m.links)-len(m.linkAt))...)
	}
	for i := range m.linkAt {
		m.linkAt[i] = m.linkAt[i][:0]
	}
	m.scroll.ID = m.ID
	m.scroll.Content = m.height
	if m.pending {
		m.pending = false
		m.reveal(r.H)
	}
	m.scroll.Draw(f, r, func(f *ui.Frame, v cell.Rect, first int) {
		m.view, m.first = v, first
		prev := f.Cut(v)
		for i := range m.items {
			it := &m.items[i]
			if it.y+it.h <= first || it.y >= first+v.H {
				continue
			}
			m.drawItem(f, it, v.X, v.Y+it.y-first)
		}
		if m.sel.on || m.sel.press.Held {
			m.keepRows(f, v.Intersect(f.ClipRect()), first+max(f.ClipRect().Y-v.Y, 0))
		}
		m.drawSelection(f, v, first)
		f.Restore(prev)
	})
	m.report(f, r)
}

func (m *Markdown) drawItem(f *ui.Frame, it *mdItem, ox, y int) {
	for _, b := range it.bars {
		st := f.Style(slotMdQuote, 0)
		if b.tone != ui.Neutral {
			st = f.Style(ui.TextTone.Tone(b.tone), 0)
		}
		for k := range it.h {
			f.Set(ox+b.x, y+k, '│', st)
		}
	}
	x := ox + it.x
	if it.prefix != "" {
		f.Text(ox+it.px, y, it.prefix, f.Style(it.pslot, 0), it.x-it.px)
	}
	switch it.kind {
	case mdLine:
		base := f.Style(it.base, 0)
		for _, s := range it.spans {
			st := m.spanStyle(f, base, s)
			n := f.Text(x, y, s.text, st, ox+it.x+it.w-x)
			if s.link >= 0 && s.link < len(m.linkAt) {
				rect := cell.Rect{X: x, Y: y, W: n, H: 1}
				m.linkAt[s.link] = append(m.linkAt[s.link], rect)
				f.Region(hit.Region{ID: m.ID.Sub(3000 + s.link), Rect: rect, Kind: hit.Button, Cursor: hit.CursorPointer, Index: s.link})
			}
			x += n
		}
	case mdRuleLine:
		fillRuneRow(f, x, x+it.w, y, '─', f.Style(slotMdRule, 0))
	case mdCodeBlock:
		m.codes[it.widget].Draw(f, cell.Rect{X: x, Y: y, W: it.w, H: it.h})
	case mdTableBlock:
		m.tables[it.widget].Draw(f, cell.Rect{X: x, Y: y, W: it.w, H: it.h})
	case mdEmbedBlock:
		m.embeds[it.widget].part.Draw(f, cell.Rect{X: x, Y: y, W: it.w, H: it.h})
	case mdImageBlock:
		m.images[it.widget].Draw(f, cell.Rect{X: x, Y: y, W: it.w, H: it.h})
	}
}

func (m *Markdown) spanStyle(f *ui.Frame, base uint16, s mdSpan) uint16 {
	switch {
	case s.link >= 0 && s.link == m.focus && m.Focused:
		base = f.Style(slotMdFocus, 0)
	case s.link >= 0 && f.Hovered(m.ID.Sub(3000+s.link)):
		base = f.Style(slotMdLink, 0)
		return m.withAttrs(f, base, md.Strong)
	case s.style&md.Link != 0:
		base = f.Style(slotMdLink, 0)
	case s.style&md.CodeSpan != 0:
		base = f.Style(slotMdCode, 0)
	case s.style&md.Marker != 0:
		base = f.Style(slotMdMarker, 0)
	}
	return m.withAttrs(f, base, s.style&(md.Strong|md.Emphasis|md.Strike))
}

func (m *Markdown) withAttrs(f *ui.Frame, id uint16, s md.Style) uint16 {
	if s == 0 {
		return id
	}
	k := mdStyleKey{id, s}
	if v, ok := m.styles[k]; ok {
		return v
	}
	st := f.Buf.Tab.StyleOf(id)
	if s&md.Strong != 0 {
		st.Attrs |= cell.Bold
	}
	if s&md.Emphasis != 0 {
		st.Attrs |= cell.Italic
	}
	if s&md.Strike != 0 {
		st.Attrs |= cell.Strikethrough
	}
	v := f.Buf.Tab.Style(st)
	m.styles[k] = v
	return v
}

func (m *Markdown) reveal(h int) {
	if m.focus < 0 {
		return
	}
	for _, it := range m.items {
		for _, s := range it.spans {
			if s.link != m.focus {
				continue
			}
			top := m.scroll.Offset
			switch {
			case it.y < top:
				m.scroll.To(it.y)
			case it.y >= top+h:
				m.scroll.To(it.y - h + 1)
			}
			return
		}
	}
}

func (m *Markdown) report(f *ui.Frame, r cell.Rect) {
	if !f.Reporting() {
		return
	}
	nd := ui.Node{ID: m.ID, Name: m.Name, Kind: "markdown", Rect: r, Acts: ui.CanSelect,
		Total: len(m.links), Cursor: m.focus, Prev: "shift+tab", Next: "tab", Commit: "enter"}
	for _, b := range m.blocks {
		if b.Kind == md.Heading {
			nd.Label = plainInline(b.Text)
			break
		}
	}
	nd.Value = m.Source
	if m.Focused {
		nd.Flags |= ui.NodeFocused
	}
	items := make([]ui.Item, min(len(m.links), maxItems))
	for i := range items {
		items[i] = ui.Item{Label: m.links[i].Label}
		if i < len(m.linkAt) && len(m.linkAt[i]) > 0 {
			items[i].Rect = m.linkAt[i][0]
		}
	}
	nd.Items = items
	f.Report(&nd)
}

// Update handles a key, a click or the wheel.
func (m *Markdown) Update(ev ui.Event) ui.Action {
	m.parse()
	switch ev.Kind {
	case ui.KeyEvent:
		if m.sel.on {
			switch {
			case ev.Is("ctrl+c"):
				text, _ := m.Selection()
				return ui.Action{Kind: ui.Copy, Text: text}
			case ev.Is("esc"):
				m.sel.on = false
				return ui.Action{Kind: ui.Handled}
			}
		}
		if !m.Focused {
			return ui.Action{}
		}
		switch {
		case ev.Is("tab") && len(m.links) > 0:
			m.focus = (m.focus + 1) % len(m.links)
			m.pending = true
			return ui.Action{Kind: ui.Select, Index: m.focus}
		case ev.Is("shift+tab") && len(m.links) > 0:
			m.focus = (m.focus - 1 + len(m.links)) % len(m.links)
			if m.focus < 0 {
				m.focus = len(m.links) - 1
			}
			m.pending = true
			return ui.Action{Kind: ui.Select, Index: m.focus}
		case ev.Is("enter") && m.focus >= 0 && m.focus < len(m.links):
			return ui.Action{Kind: ui.Activate, Index: m.focus, Text: m.links[m.focus].URL}
		}
		return m.scroll.Update(ev)
	case ui.MouseEvent:
		mo := ev.Mouse
		if mo.Action == ui.Press && mo.Button == ui.Left {
			for i, rs := range m.linkAt {
				for _, rr := range rs {
					if inside(rr, mo.X, mo.Y) && i < len(m.links) {
						m.focus = i
						return ui.Action{Kind: ui.Activate, Index: i, Text: m.links[i].URL}
					}
				}
			}
			for _, c := range m.codes {
				if a := c.Update(ev); a.Used() {
					return a
				}
			}
		}
		if a := m.scroll.Update(ev); a.Used() {
			return a
		}
		if a, ok := m.selectMouse(mo); ok {
			return a
		}
		return ui.Action{}
	}
	return ui.Action{}
}
