package mdview

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)

var htmlOpenLine = regexp.MustCompile(`(?i)^ {0,3}<(div|p|center|picture|table|h[1-6])\b`)

var htmlParaLine = regexp.MustCompile(`(?i)^ {0,3}<(a|img|picture)[\s>/]`)

var htmlTagRe = map[string][2]*regexp.Regexp{}

func init() {
	for _, t := range []string{"div", "p", "center", "picture", "table", "h1", "h2", "h3", "h4", "h5", "h6"} {
		htmlTagRe[t] = [2]*regexp.Regexp{
			regexp.MustCompile(`(?i)<` + t + `[\s>/]`),
			regexp.MustCompile(`(?i)</` + t + `\s*>`),
		}
	}
}

func mergeHTMLBlocks(src string) string {
	if !strings.Contains(src, "<") {
		return src
	}
	lines := strings.SplitAfter(src, "\n")
	out := make([]string, 0, len(lines))
	fence := ""
	blank := true
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		t := strings.TrimLeft(ln, " ")
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			out = append(out, ln)
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			out = append(out, ln)
			blank = false
			continue
		}
		if m := htmlOpenLine.FindStringSubmatch(ln); m != nil {
			tag := strings.ToLower(m[1])
			if end := htmlSpanEnd(lines, i, tag); end > i {
				if tag == "picture" {
					out = append(out, "<div>\n")
				}
				for _, l := range lines[i : end+1] {
					if strings.TrimSpace(l) != "" {
						out = append(out, l)
					}
				}
				if !strings.HasSuffix(out[len(out)-1], "\n") {
					out[len(out)-1] += "\n"
				}
				i = end
				blank = false
				continue
			}
		}
		if blank && htmlParaLine.MatchString(ln) && htmlOnlyPara(lines[i:]) {
			out = append(out, "<div>\n")
		}
		out = append(out, ln)
		blank = strings.TrimSpace(ln) == ""
	}
	return strings.Join(out, "")
}

func htmlSpanEnd(lines []string, i int, tag string) int {
	re := htmlTagRe[tag]
	depth := 0
	for j := i; j < len(lines) && j < i+400; j++ {
		t := strings.TrimSpace(lines[j])
		if t == "" {
			continue
		}
		if t[0] != '<' {
			return -1
		}
		depth += len(re[0].FindAllStringIndex(t, -1)) - len(re[1].FindAllStringIndex(t, -1))
		if depth <= 0 {
			return j
		}
	}
	return -1
}

func htmlOnlyPara(lines []string) bool {
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			return true
		}
		if t[0] != '<' || strings.Contains(t, "](") || strings.Contains(t, "**") || strings.Contains(t, "`") {
			return false
		}
	}
	return true
}

type hAlign uint8

const (
	alignStart hAlign = iota
	alignCenter
	alignEnd
)

type hKind uint8

const (
	hBlock hKind = iota
	hHeading
	hRun
	hRule
	hTableRow
	hTableCell
)

type hStyle uint8

const (
	hBold hStyle = 1 << iota
	hItalic
	hCode
)

type hNode struct {
	kind  hKind
	align hAlign
	level int
	kids  []*hNode
	items []hItem
}

type hItem struct {
	text  string
	style hStyle
	href  string
	br    bool
	img   *hImg
}

type hImg struct {
	srcs []hSrc
	alt  string
	w, h float32
	pct  float32
}

const (
	schemeAny = iota
	schemeDark
	schemeLight
)

type hSrc struct {
	url    string
	scheme int
}

func (im *hImg) pick(dark bool) []string {
	want := schemeLight
	if dark {
		want = schemeDark
	}
	var out []string
	for _, s := range im.srcs {
		if s.url != "" && (s.scheme == schemeAny || s.scheme == want) {
			out = append(out, s.url)
		}
	}
	return out
}

const hNodesMax = 5000

var htmlDropped = map[string]bool{"script": true, "style": true, "head": true, "template": true, "noscript": true,
	"iframe": true, "object": true, "embed": true, "svg": true, "canvas": true, "math": true, "source": true,
	"input": true, "button": true, "select": true, "textarea": true}

var htmlBlocks = map[string]bool{"div": true, "p": true, "center": true, "section": true, "article": true,
	"header": true, "footer": true, "main": true, "aside": true, "nav": true, "figure": true, "figcaption": true,
	"blockquote": true, "details": true, "summary": true, "table": true, "thead": true, "tbody": true,
	"tr": true, "td": true, "th": true, "ul": true, "ol": true, "li": true, "dl": true, "dt": true, "dd": true,
	"pre": true, "address": true, "hgroup": true}

func parseHTMLBlock(src string) *hNode {
	root := &hNode{kind: hBlock, align: alignStart}
	src = htmlComment.ReplaceAllString(src, "")
	ctx := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(src), ctx)
	if err != nil {
		return root
	}
	b := &hBuilder{}
	for _, n := range nodes {
		b.walk(root, n, hCtx{})
	}
	return root
}

type hBuilder struct{ nodes int }

type hCtx struct {
	style hStyle
	href  string
}

func (b *hBuilder) run(p *hNode) *hNode {
	if k := len(p.kids); k > 0 && p.kids[k-1].kind == hRun {
		return p.kids[k-1]
	}
	r := &hNode{kind: hRun}
	p.kids = append(p.kids, r)
	return r
}

func (b *hBuilder) walk(p *hNode, n *html.Node, cx hCtx) {
	if b.nodes++; b.nodes > hNodesMax {
		return
	}
	switch n.Type {
	case html.TextNode:
		b.text(p, n.Data, cx)
		return
	case html.ElementNode:
	default:
		return
	}
	tag := strings.ToLower(n.Data)
	if htmlDropped[tag] {
		return
	}
	switch tag {
	case "br":
		r := b.run(p)
		r.items = append(r.items, hItem{br: true})
		return
	case "hr":
		p.kids = append(p.kids, &hNode{kind: hRule})
		return
	case "img":
		b.image(p, n, nil, cx)
		return
	case "picture":
		b.picture(p, n, cx)
		return
	case "a":
		if h := htmlAttr(n, "href"); h != "" {
			cx.href = h
		}
	case "strong", "b":
		cx.style |= hBold
	case "em", "i", "cite":
		cx.style |= hItalic
	case "code", "kbd", "samp", "tt":
		cx.style |= hCode
	case "h1", "h2", "h3", "h4", "h5", "h6":
		h := &hNode{kind: hHeading, level: int(tag[1] - '0'), align: htmlAlign(n, p.align)}
		p.kids = append(p.kids, h)
		b.kids(h, n, cx)
		return
	}
	if htmlBlocks[tag] {
		blk := &hNode{kind: hBlock, align: htmlAlign(n, p.align)}
		switch tag {
		case "tr":
			blk.kind = hTableRow
		case "td", "th":
			blk.kind = hTableCell
		}
		if tag == "summary" || tag == "th" {
			cx.style |= hBold
		}
		p.kids = append(p.kids, blk)
		b.kids(blk, n, cx)
		return
	}
	b.kids(p, n, cx)
}

func (b *hBuilder) kids(p *hNode, n *html.Node, cx hCtx) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.walk(p, c, cx)
	}
}

func (b *hBuilder) text(p *hNode, s string, cx hCtx) {
	s = collapseSpace(s)
	if s == "" {
		return
	}
	r := b.run(p)
	if k := len(r.items); k > 0 {
		last := &r.items[k-1]
		if last.img == nil && !last.br && last.style == cx.style && last.href == cx.href {
			last.text += s
			return
		}
	}
	r.items = append(r.items, hItem{text: s, style: cx.style, href: cx.href})
}

func collapseSpace(s string) string {
	var sb strings.Builder
	space := false
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\f':
			if !space {
				sb.WriteByte(' ')
			}
			space = true
		default:
			sb.WriteRune(r)
			space = false
		}
	}
	return sb.String()
}

func (b *hBuilder) image(p *hNode, n *html.Node, srcs []hSrc, cx hCtx) {
	im := &hImg{alt: strings.TrimSpace(htmlAttr(n, "alt")), srcs: append(srcs, hSrc{url: strings.TrimSpace(htmlAttr(n, "src"))})}
	im.w, im.pct = htmlLength(htmlAttr(n, "width"))
	im.h, _ = htmlLength(htmlAttr(n, "height"))
	if m := styleWidth.FindStringSubmatch(htmlAttr(n, "style")); m != nil {
		im.w, im.pct = htmlLength(m[1])
	}
	if len(im.pick(true)) == 0 && len(im.pick(false)) == 0 && im.alt == "" {
		return
	}
	r := b.run(p)
	r.items = append(r.items, hItem{img: im, href: cx.href})
}

var htmlImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/svg+xml": true}

func (b *hBuilder) picture(p *hNode, n *html.Node, cx hCtx) {
	var srcs []hSrc
	var img *html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}
		switch strings.ToLower(c.Data) {
		case "img":
			if img == nil {
				img = c
			}
		case "source":
			if t := strings.ToLower(strings.TrimSpace(htmlAttr(c, "type"))); t != "" && !htmlImageTypes[t] {
				continue
			}
			url := firstSrcset(htmlAttr(c, "srcset"))
			if url == "" {
				continue
			}
			media := strings.ToLower(strings.Join(strings.Fields(htmlAttr(c, "media")), ""))
			switch {
			case media == "":
				srcs = append(srcs, hSrc{url: url})
			case strings.Contains(media, "prefers-color-scheme:dark"):
				srcs = append(srcs, hSrc{url: url, scheme: schemeDark})
			case strings.Contains(media, "prefers-color-scheme:light"):
				srcs = append(srcs, hSrc{url: url, scheme: schemeLight})
			}
		}
	}
	if img == nil {
		if len(srcs) == 0 {
			return
		}
		r := b.run(p)
		r.items = append(r.items, hItem{img: &hImg{srcs: srcs}, href: cx.href})
		return
	}
	b.image(p, img, srcs, cx)
}

func firstSrcset(s string) string {
	first, _, _ := strings.Cut(s, ",")
	if f := strings.Fields(first); len(f) > 0 {
		return f[0]
	}
	return ""
}

var styleWidth = regexp.MustCompile(`(?i)(?:^|;)\s*width\s*:\s*([\d.]+\s*(?:px|%)?)`)

func htmlLength(s string) (px, pct float32) {
	s = strings.TrimSpace(strings.ToLower(s))
	isPct := strings.HasSuffix(s, "%")
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(s, "%"), "px"))
	v, err := strconv.ParseFloat(s, 32)
	if err != nil || v <= 0 {
		return 0, 0
	}
	if isPct {
		return 0, float32(min(v, 100))
	}
	return float32(v), 0
}

func htmlAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

var styleAlign = regexp.MustCompile(`(?i)text-align\s*:\s*(left|center|right)`)

func htmlAlign(n *html.Node, inherit hAlign) hAlign {
	v := strings.ToLower(strings.TrimSpace(htmlAttr(n, "align")))
	if m := styleAlign.FindStringSubmatch(htmlAttr(n, "style")); m != nil {
		v = strings.ToLower(m[1])
	}
	if strings.EqualFold(n.Data, "center") {
		v = "center"
	}
	switch v {
	case "center":
		return alignCenter
	case "right":
		return alignEnd
	case "left":
		return alignStart
	}
	return inherit
}

func hLines(items []hItem) [][]hItem {
	var out [][]hItem
	var cur []hItem
	end := func() {
		for len(cur) > 0 && cur[0].img == nil {
			cur[0].text = strings.TrimLeft(cur[0].text, " ")
			if cur[0].text != "" {
				break
			}
			cur = cur[1:]
		}
		for len(cur) > 0 && cur[len(cur)-1].img == nil {
			k := len(cur) - 1
			cur[k].text = strings.TrimRight(cur[k].text, " ")
			if cur[k].text != "" {
				break
			}
			cur = cur[:k]
		}
		out = append(out, cur)
		cur = nil
	}
	for _, it := range items {
		if it.br {
			end()
			continue
		}
		cur = append(cur, it)
	}
	end()
	for len(out) > 0 && len(out[0]) == 0 {
		out = out[1:]
	}
	for len(out) > 0 && len(out[len(out)-1]) == 0 {
		out = out[:len(out)-1]
	}
	return out
}

type hToken struct {
	item  *hItem
	word  string
	space bool
}

func hTokens(line []hItem) []hToken {
	var out []hToken
	for i := range line {
		it := &line[i]
		if it.img != nil {
			out = append(out, hToken{item: it})
			continue
		}
		if strings.HasPrefix(it.text, " ") && len(out) > 0 {
			out[len(out)-1].space = true
		}
		for w := range strings.FieldsSeq(it.text) {
			out = append(out, hToken{item: it, word: w, space: true})
		}
		if len(out) > 0 && out[len(out)-1].item == it && !strings.HasSuffix(it.text, " ") {
			out[len(out)-1].space = false
		}
	}
	return out
}
