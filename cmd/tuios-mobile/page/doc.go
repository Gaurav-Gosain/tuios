// Package page shows Markdown and HTML as native views, as GitHub shows them.
// Scripts, styles and forms of a document do nothing.
package page

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown/parser"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const deepest = 24

// Doc is a document that View can show. It does not change.
type Doc struct {
	parts   []block
	anchors map[string]int
}

type kind uint8

const (
	paragraph kind = iota
	heading
	code
	quote
	alert
	list
	item
	table
	details
	rule
	math
)

type block struct {
	kind  kind
	level int
	align s.Alignment
	ids   []string
	runs  []run
	kids  []block
	head  []block
	text  string
	lang  string
	mark  string
	task  int
	open  bool
	loose bool
	cells [][]cell
	cols  int
}

type cell struct {
	kids       []block
	head       bool
	col        int
	wide, tall int
}

type look uint16

const (
	bold look = 1 << iota
	italic
	struck
	under
	mono
	key
	raised
	lowered
	small
	marked
	kept
)

type run struct {
	text string
	look look
	link string
	pic  *picture
	br   bool
}

type length struct {
	v   float32
	pct bool
}

type picture struct {
	from          []source
	alt           string
	width, height length
	drawing       []byte
}

type source struct {
	src    string
	scheme string
}

func (p *picture) pick(dark bool) string {
	want := "light"
	if dark {
		want = "dark"
	}
	for _, f := range p.from {
		if f.scheme == "" || f.scheme == want {
			return f.src
		}
	}
	return ""
}

// Markdown reads Markdown with the parts that GitHub adds to it.
func Markdown(src string) *Doc {
	d := parser.New(parser.GFM | parser.ExtFootnotes | parser.ExtMath | parser.ExtAlerts | parser.ExtFrontmatter)
	d.Append(src)
	front := ""
	for i := range d.Children(0) {
		if d.Block(i).Kind == parser.Frontmatter {
			front = strings.TrimSuffix(d.Lines(i), "\n")
		}
		break
	}
	doc := read(d.HTML(), true)
	if front != "" {
		doc.parts = slices.Insert(doc.parts, 0, block{kind: code, lang: "yaml", text: front})
		for id := range doc.anchors {
			doc.anchors[id]++
		}
	}
	return doc
}

// HTML reads the text, the lists, the tables and the pictures of a page.
func HTML(src string) *Doc { return read(src, false) }

func read(src string, github bool) *Doc {
	d := &Doc{anchors: map[string]int{}}
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		d.parts = []block{{kind: code, lang: "html", text: src}}
		return d
	}
	b := &builder{slugs: map[string]int{}, emoji: github}
	body := root
	for n := range root.Descendants() {
		if n.DataAtom == atom.Body {
			body = n
			break
		}
	}
	d.parts = b.blocks(body, flow{})
	for i := range d.parts {
		d.note(&d.parts[i], i)
	}
	return d
}

func (d *Doc) note(b *block, at int) {
	for _, id := range b.ids {
		if _, ok := d.anchors[id]; !ok {
			d.anchors[id] = at
		}
	}
	for i := range b.kids {
		d.note(&b.kids[i], at)
	}
	for i := range b.head {
		d.note(&b.head[i], at)
	}
	for _, r := range b.cells {
		for _, c := range r {
			for i := range c.kids {
				d.note(&c.kids[i], at)
			}
		}
	}
}

// Empty reports whether the document has nothing to show.
func (d *Doc) Empty() bool { return len(d.parts) == 0 }

type flow struct {
	align           s.Alignment
	look            look
	link            string
	deep            int
	bullets, counts int
}

type builder struct {
	slugs map[string]int
	ids   []string
	emoji bool
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func has(n *html.Node, name string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == name })
}

func class(n *html.Node, name string) bool {
	return slices.Contains(strings.Fields(attr(n, "class")), name)
}

func (f flow) within(n *html.Node) flow {
	switch n.DataAtom {
	case atom.B, atom.Strong, atom.Th:
		f.look |= bold
	case atom.I, atom.Em, atom.Cite, atom.Var, atom.Dfn, atom.Address:
		f.look |= italic
	case atom.S, atom.Del, atom.Strike:
		f.look |= struck
	case atom.U, atom.Ins:
		f.look |= under
	case atom.Code, atom.Tt, atom.Samp:
		f.look |= mono
	case atom.Kbd:
		f.look |= key
	case atom.Sup:
		f.look |= raised
	case atom.Sub:
		f.look |= lowered
	case atom.Small:
		f.look |= small
	case atom.Mark:
		f.look |= marked
	case atom.Textarea:
		f.look |= kept
	case atom.Center:
		f.align = s.Center
	case atom.A:
		if to := strings.TrimSpace(attr(n, "href")); to != "" {
			f.link = to
		}
	}
	if n.DataAtom == atom.Img {
		return f
	}
	way := strings.ToLower(attr(n, "align"))
	for rule := range strings.SplitSeq(strings.ToLower(attr(n, "style")), ";") {
		if name, v, ok := strings.Cut(rule, ":"); ok && strings.TrimSpace(name) == "text-align" {
			way = strings.TrimSpace(v)
		}
	}
	switch way {
	case "center", "middle":
		f.align = s.Center
	case "right", "end":
		f.align = s.End
	case "left", "start", "justify":
		f.align = s.Start
	}
	return f
}

func hidden(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Template, atom.Head, atom.Title, atom.Noscript, atom.Iframe, atom.Object, atom.Embed, atom.Select, atom.Datalist, atom.Canvas, atom.Link, atom.Meta, atom.Source, atom.Track, atom.Colgroup:
		return true
	}
	return has(n, "hidden") || strings.Contains(strings.ReplaceAll(strings.ToLower(attr(n, "style")), " ", ""), "display:none")
}

func isBlock(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Address, atom.Article, atom.Aside, atom.Blockquote, atom.Center, atom.Details, atom.Dialog, atom.Dd, atom.Div, atom.Dl, atom.Dt,
		atom.Fieldset, atom.Figcaption, atom.Figure, atom.Footer, atom.Form, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Header,
		atom.Hgroup, atom.Hr, atom.Legend, atom.Li, atom.Main, atom.Menu, atom.Nav, atom.Ol, atom.P, atom.Pre, atom.Section, atom.Summary, atom.Table, atom.Ul, atom.Body, atom.Html:
		return true
	}
	return false
}

func holdsBlocks(n *html.Node) bool {
	for c := range n.Descendants() {
		if c.Type == html.ElementNode && isBlock(c) {
			return true
		}
	}
	return false
}

func (b *builder) mark(n *html.Node) {
	for _, name := range []string{"id", "name"} {
		if name == "name" && n.DataAtom != atom.A {
			continue
		}
		if id := attr(n, name); id != "" {
			b.ids = append(b.ids, id)
		}
	}
}

func (b *builder) blocks(n *html.Node, f flow) []block {
	var out []block
	var runs []run
	add := func(more ...block) {
		if len(more) > 0 && len(b.ids) > 0 {
			more[0].ids = append(more[0].ids, b.ids...)
			b.ids = nil
		}
		out = append(out, more...)
	}
	var walk func(n *html.Node, f flow)
	walk = func(n *html.Node, f flow) {
		flush := func() {
			if runs = b.tidy(runs); len(runs) > 0 {
				add(block{kind: paragraph, align: f.align, runs: runs})
			}
			runs = nil
		}
		for c := range n.ChildNodes() {
			switch {
			case c.Type == html.TextNode:
				runs = append(runs, run{text: c.Data, look: f.look, link: f.link})
			case c.Type != html.ElementNode || hidden(c):
			case isBlock(c):
				flush()
				b.mark(c)
				add(b.block(c, f.within(c))...)
			case holdsBlocks(c):
				flush()
				b.mark(c)
				walk(c, f.within(c))
			default:
				runs = b.inline(runs, c, f)
			}
		}
		flush()
	}
	walk(n, f)
	return out
}

func (b *builder) inline(runs []run, n *html.Node, f flow) []run {
	b.mark(n)
	f = f.within(n)
	switch n.DataAtom {
	case atom.Br:
		return append(runs, run{br: true})
	case atom.Img:
		if p := image(n, nil); p != nil {
			runs = append(runs, run{pic: p, link: f.link, look: f.look})
		}
		return runs
	case atom.Picture:
		if p := pictureOf(n); p != nil {
			runs = append(runs, run{pic: p, link: f.link, look: f.look})
		}
		return runs
	case atom.Video, atom.Audio:
		src := attr(n, "src")
		for c := range n.Descendants() {
			if src == "" && c.DataAtom == atom.Source {
				src = attr(c, "src")
			}
		}
		if src == "" {
			return runs
		}
		word := "Play the video"
		if n.DataAtom == atom.Audio {
			word = "Play the sound"
		}
		return append(runs, run{text: word, look: f.look, link: src})
	case atom.Svg:
		var w strings.Builder
		if html.Render(&w, n) != nil {
			return runs
		}
		return append(runs, run{pic: &picture{drawing: []byte(w.String()), width: size(attr(n, "width")), height: size(attr(n, "height"))}, link: f.link, look: f.look})
	case atom.Input:
		if attr(n, "type") == "checkbox" {
			mark := "☐ "
			if has(n, "checked") {
				mark = "✓ "
			}
			return append(runs, run{text: mark, look: f.look})
		}
		return runs
	case atom.Q:
		runs = append(runs, run{text: "“", look: f.look, link: f.link})
		runs = b.inlines(runs, n, f)
		return append(runs, run{text: "”", look: f.look, link: f.link})
	}
	if class(n, "math") {
		f.look |= mono
	}
	return b.inlines(runs, n, f)
}

func (b *builder) inlines(runs []run, n *html.Node, f flow) []run {
	for c := range n.ChildNodes() {
		switch {
		case c.Type == html.TextNode:
			runs = append(runs, run{text: c.Data, look: f.look, link: f.link})
		case c.Type == html.ElementNode && !hidden(c):
			runs = b.inline(runs, c, f)
		}
	}
	return runs
}

func size(v string) length {
	v = strings.TrimSpace(v)
	pct := strings.HasSuffix(v, "%")
	n, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(v, "%"), "px")), 32)
	if err != nil || n <= 0 || n > 10000 {
		return length{}
	}
	return length{float32(n), pct}
}

func pictureOf(n *html.Node) *picture {
	var from []source
	var out *picture
	for c := range n.Descendants() {
		switch c.DataAtom {
		case atom.Source:
			kind := strings.ToLower(attr(c, "type"))
			if strings.Contains(kind, "avif") || strings.Contains(kind, "jxl") {
				continue
			}
			f := source{src: firstOf(attr(c, "srcset"))}
			switch strings.ReplaceAll(strings.ToLower(attr(c, "media")), " ", "") {
			case "", "all", "screen":
			case "(prefers-color-scheme:dark)":
				f.scheme = "dark"
			case "(prefers-color-scheme:light)":
				f.scheme = "light"
			default:
				continue
			}
			if f.src != "" {
				from = append(from, f)
			}
		case atom.Img:
			if out == nil {
				out = image(c, from)
			}
		}
	}
	return out
}

func firstOf(set string) string {
	if fields := strings.Fields(set); len(fields) > 0 {
		return strings.TrimSuffix(fields[0], ",")
	}
	return ""
}

func image(n *html.Node, from []source) *picture {
	src := strings.TrimSpace(attr(n, "src"))
	if src == "" {
		src = firstOf(attr(n, "srcset"))
	}
	p := &picture{from: from, alt: strings.TrimSpace(attr(n, "alt")), width: size(attr(n, "width")), height: size(attr(n, "height"))}
	for rule := range strings.SplitSeq(attr(n, "style"), ";") {
		switch name, v, _ := strings.Cut(rule, ":"); strings.ToLower(strings.TrimSpace(name)) {
		case "width":
			p.width = size(v)
		case "height":
			p.height = size(v)
		}
	}
	if src != "" {
		f := source{src: src}
		if to, ok := strings.CutSuffix(src, "#gh-dark-mode-only"); ok {
			f = source{to, "dark"}
		}
		if to, ok := strings.CutSuffix(src, "#gh-light-mode-only"); ok {
			f = source{to, "light"}
		}
		p.from = append(p.from, f)
	}
	if len(p.from) == 0 {
		return nil
	}
	return p
}

func (b *builder) tidy(in []run) []run {
	var out []run
	open := true
	for _, r := range in {
		switch {
		case r.br:
			if k := len(out) - 1; k >= 0 && out[k].pic == nil && out[k].look&kept == 0 {
				out[k].text = strings.TrimRight(out[k].text, " ")
			}
			out, open = append(out, r), true
			continue
		case r.pic != nil:
			out, open = append(out, r), false
			continue
		case r.look&kept != 0:
			open = strings.HasSuffix(r.text, "\n")
		default:
			var w strings.Builder
			for _, c := range r.text {
				if strings.ContainsRune(" \t\n\r\f", c) {
					if !open {
						w.WriteByte(' ')
					}
					open = true
					continue
				}
				w.WriteRune(c)
				open = false
			}
			r.text = w.String()
			if b.emoji && r.look&mono == 0 {
				r.text = shortcodes(r.text)
			}
		}
		if r.text == "" {
			continue
		}
		if k := len(out) - 1; k >= 0 && out[k].pic == nil && !out[k].br && out[k].look == r.look && out[k].link == r.link {
			out[k].text += r.text
			continue
		}
		out = append(out, r)
	}
	for len(out) > 0 && out[len(out)-1].pic == nil {
		k := len(out) - 1
		if out[k].text = strings.TrimRight(out[k].text, " \n"); out[k].text != "" {
			break
		}
		out = out[:k]
	}
	for len(out) > 0 && out[0].br {
		out = out[1:]
	}
	return out
}

func words(n *html.Node) string {
	var w strings.Builder
	for c := range n.Descendants() {
		if c.Type == html.TextNode {
			w.WriteString(c.Data)
		}
		if c.DataAtom == atom.Br {
			w.WriteByte('\n')
		}
	}
	return w.String()
}

func (b *builder) block(n *html.Node, f flow) []block {
	f.deep++
	if f.deep > deepest {
		runs := b.tidy([]run{{text: words(n)}})
		if len(runs) == 0 {
			return nil
		}
		return []block{{kind: paragraph, runs: runs}}
	}
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return b.heading(n, f)
	case atom.Hr:
		return []block{{kind: rule}}
	case atom.Pre:
		return []block{{kind: code, lang: language(n), text: strings.TrimSuffix(words(n), "\n")}}
	case atom.Blockquote:
		if kids := b.blocks(n, f); len(kids) > 0 {
			return []block{{kind: quote, kids: kids}}
		}
		return nil
	case atom.Ul, atom.Ol, atom.Menu:
		return b.list(n, f)
	case atom.Dd:
		return []block{{kind: item, kids: b.blocks(n, f)}}
	case atom.Dt:
		f.look |= bold
	case atom.Table:
		return b.table(n, f)
	case atom.Details:
		out := block{kind: details, open: has(n, "open")}
		for c := range n.ChildNodes() {
			if c.DataAtom == atom.Summary {
				out.head = b.blocks(c, f)
				n.RemoveChild(c)
				break
			}
		}
		out.kids = b.blocks(n, f)
		return []block{out}
	}
	if class(n, "markdown-alert") {
		for _, name := range []string{"note", "tip", "important", "warning", "caution"} {
			if !class(n, "markdown-alert-"+name) {
				continue
			}
			for c := range n.ChildNodes() {
				if class(c, "markdown-alert-title") {
					n.RemoveChild(c)
					break
				}
			}
			return []block{{kind: alert, lang: name, kids: b.blocks(n, f)}}
		}
	}
	if class(n, "math") {
		return []block{{kind: math, text: strings.TrimSpace(words(n))}}
	}
	return b.blocks(n, f)
}

func (b *builder) heading(n *html.Node, f flow) []block {
	level := int(n.Data[1] - '0')
	if slug := markdown.Slug(strings.TrimSpace(words(n))); slug != "" {
		id := slug
		if k := b.slugs[slug]; k > 0 {
			id += "-" + strconv.Itoa(k)
		}
		b.ids = append(b.ids, id)
		b.slugs[slug]++
	}
	out := b.blocks(n, f)
	for i := range out {
		if out[i].kind == paragraph {
			out[i].kind, out[i].level = heading, level
		}
	}
	return out
}

func language(n *html.Node) string {
	if lang := attr(n, "lang"); lang != "" {
		return lang
	}
	of := func(n *html.Node) string {
		for name := range strings.FieldsSeq(attr(n, "class")) {
			for _, before := range []string{"language-", "highlight-source-", "highlight-text-", "lang-"} {
				if lang, ok := strings.CutPrefix(name, before); ok {
					return lang
				}
			}
		}
		return ""
	}
	if n.Parent != nil && class(n.Parent, "highlight") {
		if lang := of(n.Parent); lang != "" {
			return lang
		}
	}
	if lang := of(n); lang != "" {
		return lang
	}
	for c := range n.Descendants() {
		if lang := of(c); lang != "" {
			return lang
		}
	}
	return ""
}

func (b *builder) list(n *html.Node, f flow) []block {
	out := block{kind: list}
	ordered := n.DataAtom == atom.Ol
	at, style, bullet := 1, attr(n, "type"), []string{"•", "◦", "■"}[min(f.bullets, 2)]
	if v, err := strconv.Atoi(attr(n, "start")); err == nil {
		at = v
	}
	if ordered {
		if style == "" {
			style = []string{"1", "i", "a"}[min(f.counts, 2)]
		}
		f.counts++
	} else {
		f.bullets++
	}
	for c := range n.ChildNodes() {
		if c.Type != html.ElementNode || hidden(c) {
			continue
		}
		if c.DataAtom != atom.Li {
			out.kids = append(out.kids, b.block(c, f.within(c))...)
			continue
		}
		b.mark(c)
		it := block{kind: item, mark: bullet, ids: b.ids}
		b.ids = nil
		if ordered {
			if v, err := strconv.Atoi(attr(c, "value")); err == nil {
				at = v
			}
			it.mark = number(at, style) + "."
			at++
		}
		first := c.FirstChild
		for first != nil && first.Type == html.TextNode && strings.TrimSpace(first.Data) == "" {
			first = first.NextSibling
		}
		if first != nil && first.DataAtom == atom.P {
			out.loose = true
			if first.FirstChild != nil {
				first = first.FirstChild
			}
		}
		if first != nil && first.DataAtom == atom.Input && attr(first, "type") == "checkbox" {
			it.task = 1
			if has(first, "checked") {
				it.task = 2
			}
			first.Parent.RemoveChild(first)
		}
		it.kids = joinBack(b.blocks(c, f.within(c)))
		out.kids = append(out.kids, it)
	}
	if len(out.kids) == 0 {
		return nil
	}
	return []block{out}
}

func joinBack(kids []block) []block {
	k := len(kids) - 1
	if k < 1 || kids[k].kind != paragraph || kids[k-1].kind != paragraph || !strings.HasPrefix(kids[k].runs[0].link, "#fnref-") {
		return kids
	}
	kids[k-1].runs = append(append(kids[k-1].runs, run{text: " "}), kids[k].runs...)
	return kids[:k]
}

func number(n int, style string) string {
	out := ""
	switch {
	case n < 1 || n > 3999:
	case strings.EqualFold(style, "a"):
		for k := n; k > 0; k = (k - 1) / 26 {
			out = string(rune('a'+(k-1)%26)) + out
		}
	case strings.EqualFold(style, "i"):
		k := n
		for _, r := range []struct {
			v int
			s string
		}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
			for ; k >= r.v; k -= r.v {
				out += r.s
			}
		}
	}
	switch {
	case out == "":
		return strconv.Itoa(n)
	case style == strings.ToUpper(style):
		return strings.ToUpper(out)
	}
	return out
}

func (b *builder) table(n *html.Node, f flow) []block {
	out := block{kind: table}
	var before []block
	var taken []int
	var rows func(n *html.Node, f flow)
	rows = func(n *html.Node, f flow) {
		for c := range n.ChildNodes() {
			switch c.DataAtom {
			case atom.Thead, atom.Tbody, atom.Tfoot:
				rows(c, f.within(c))
			case atom.Caption:
				before = append(before, b.blocks(c, f)...)
			case atom.Tr:
				if cells := b.cells(c, f.within(c), &taken); len(cells) > 0 {
					last := cells[len(cells)-1]
					out.cols = max(out.cols, last.col+last.wide)
					out.cells = append(out.cells, cells)
				}
			}
		}
	}
	f.align = 0
	rows(n, f)
	if out.cols == 0 {
		return before
	}
	return append(before, out)
}

func (b *builder) cells(n *html.Node, f flow, taken *[]int) []cell {
	var out []cell
	at := 0
	for i := range *taken {
		(*taken)[i] = max(0, (*taken)[i]-1)
	}
	for c := range n.ChildNodes() {
		if c.DataAtom != atom.Td && c.DataAtom != atom.Th {
			continue
		}
		for at < len(*taken) && (*taken)[at] > 0 {
			at++
		}
		f := f.within(c)
		head := c.DataAtom == atom.Th
		if head && f.align == 0 {
			f.align = s.Center
		}
		k := cell{head: head, col: at, wide: span(attr(c, "colspan")), tall: span(attr(c, "rowspan"))}
		b.mark(c)
		k.kids = b.blocks(c, f)
		for len(*taken) < at+k.wide {
			*taken = append(*taken, 0)
		}
		for i := at; i < at+k.wide; i++ {
			(*taken)[i] = k.tall
		}
		at += k.wide
		out = append(out, k)
	}
	return out
}

func span(v string) int {
	n, err := strconv.Atoi(v)
	if err != nil {
		return 1
	}
	return min(max(n, 1), 50)
}

func shortcodes(t string) string {
	var w strings.Builder
	for {
		at := strings.IndexByte(t, ':')
		if at < 0 {
			w.WriteString(t)
			return w.String()
		}
		w.WriteString(t[:at])
		t = t[at+1:]
		if end := strings.IndexByte(t, ':'); end > 0 {
			if e, ok := emoji[t[:end]]; ok {
				w.WriteString(e)
				t = t[end+1:]
				continue
			}
		}
		w.WriteByte(':')
	}
}

// Outline returns the document as lines of plain text, one for each block,
// with the kind of what is not a paragraph.
func (d *Doc) Outline() string {
	var w strings.Builder
	var write func(list []block, deep int)
	write = func(list []block, deep int) {
		pad := strings.Repeat("  ", deep)
		for _, b := range list {
			switch b.kind {
			case paragraph, heading:
				w.WriteString(pad + strings.Repeat("#", b.level))
				if b.align == s.Center {
					w.WriteString("(center) ")
				}
				for _, r := range b.runs {
					switch {
					case r.br:
						w.WriteString("\n" + pad)
					case r.pic != nil:
						w.WriteString("[picture " + r.pic.alt + "]")
					default:
						w.WriteString(r.text)
					}
				}
				w.WriteByte('\n')
			case code, math:
				w.WriteString(pad + "[code " + b.lang + " " + strconv.Itoa(utf8.RuneCountInString(b.text)) + "]\n")
			case rule:
				w.WriteString(pad + "[rule]\n")
			case table:
				w.WriteString(pad + "[table " + strconv.Itoa(len(b.cells)) + " by " + strconv.Itoa(b.cols) + "]\n")
				for _, r := range b.cells {
					for _, c := range r {
						write(c.kids, deep+1)
					}
				}
			default:
				name := strings.TrimSpace(outlineNames[b.kind] + " " + b.lang + b.mark)
				w.WriteString(pad + "[" + name + "]\n")
				write(b.head, deep+1)
				write(b.kids, deep+1)
			}
		}
	}
	write(d.parts, 0)
	return w.String()
}

var outlineNames = map[kind]string{quote: "quote", alert: "alert", list: "list", item: "item", details: "details"}
