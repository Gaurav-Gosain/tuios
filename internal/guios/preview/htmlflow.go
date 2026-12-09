package preview

import (
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Flow is the HTML of a Markdown document laid out as GitHub shows it: lines
// of text, links and pictures, each line left or centred. Scripts, styles,
// frames and forms do not show.
type Flow struct {
	Lines []FlowLine
}

// FlowLine is one line of a Flow: a paragraph, a heading or the pictures
// between two breaks.
type FlowLine struct {
	Center  bool
	Heading int // 1 to 6, or 0 for body text
	Summary bool
	Items   []FlowItem
}

// FlowItem is a run of text or a picture. Link is the href of the link
// around it, if any.
type FlowItem struct {
	Text   string
	Bold   bool
	Italic bool
	Code   bool
	Link   string
	Pic    *FlowPic
}

// FlowPic is an img, or a picture with sources for dark and light. Width
// and Height are in CSS pixels, WidthPct a percentage of the line; zero
// means the picture's own size.
type FlowPic struct {
	Src, Dark, Light string
	Alt              string
	Width, Height    float32
	WidthPct         float32
}

// Source returns the picture to show in dark or light appearance.
func (p *FlowPic) Source(dark bool) string {
	switch {
	case dark && p.Dark != "":
		return p.Dark
	case !dark && p.Light != "":
		return p.Light
	}
	return p.Src
}

const flowNodesMax = 20_000

// ParseFlow lays out an HTML fragment of a Markdown document.
func ParseFlow(src string) Flow {
	body := &html.Node{Type: html.ElementNode, Data: "body", DataAtom: atom.Body}
	nodes, err := html.ParseFragment(strings.NewReader(src), body)
	f := &flowWriter{}
	if err != nil {
		f.text(src)
		f.flush()
		return Flow{Lines: f.lines}
	}
	for _, n := range nodes {
		f.walk(n, flowStyle{})
	}
	f.flush()
	return Flow{Lines: f.lines}
}

type flowStyle struct {
	center, bold, italic, code, summary bool
	heading                             int
	link                                string
}

type flowWriter struct {
	lines []FlowLine
	cur   FlowLine
	at    flowStyle
	nodes int
}

func (f *flowWriter) flush() {
	items := f.cur.Items
	for len(items) > 0 && items[len(items)-1].Pic == nil && strings.TrimSpace(items[len(items)-1].Text) == "" {
		items = items[:len(items)-1]
	}
	if len(items) > 0 {
		if items[0].Pic == nil {
			items[0].Text = strings.TrimLeft(items[0].Text, " ")
		}
		last := &items[len(items)-1]
		if last.Pic == nil {
			last.Text = strings.TrimRight(last.Text, " ")
		}
		f.cur.Items = items
		f.lines = append(f.lines, f.cur)
	}
	f.cur = FlowLine{Center: f.at.center, Heading: f.at.heading, Summary: f.at.summary}
}

func (f *flowWriter) begin(st flowStyle) {
	f.flush()
	f.at = st
	f.cur = FlowLine{Center: st.center, Heading: st.heading, Summary: st.summary}
}

var spaces = regexp.MustCompile(`\s+`)

func (f *flowWriter) text(s string) {
	s = spaces.ReplaceAllString(s, " ")
	if s == "" || s == " " && len(f.cur.Items) == 0 {
		return
	}
	st := f.at
	if n := len(f.cur.Items); n > 0 {
		last := &f.cur.Items[n-1]
		if last.Pic == nil && last.Bold == st.bold && last.Italic == st.italic && last.Code == st.code && last.Link == st.link {
			last.Text += s
			return
		}
	}
	f.cur.Items = append(f.cur.Items, FlowItem{Text: s, Bold: st.bold, Italic: st.italic, Code: st.code, Link: st.link})
}

func (f *flowWriter) pic(p *FlowPic) {
	f.cur.Items = append(f.cur.Items, FlowItem{Pic: p, Link: f.at.link})
}

var blockTags = map[atom.Atom]bool{
	atom.Div: true, atom.P: true, atom.Center: true, atom.H1: true, atom.H2: true, atom.H3: true,
	atom.H4: true, atom.H5: true, atom.H6: true, atom.Ul: true, atom.Ol: true, atom.Li: true,
	atom.Blockquote: true, atom.Table: true, atom.Tr: true, atom.Details: true, atom.Summary: true,
	atom.Section: true, atom.Header: true, atom.Footer: true, atom.Pre: true, atom.Hr: true,
}

var skipTags = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Iframe: true, atom.Object: true, atom.Embed: true,
	atom.Form: true, atom.Input: true, atom.Button: true, atom.Select: true, atom.Textarea: true,
	atom.Noscript: true, atom.Template: true, atom.Svg: true, atom.Math: true, atom.Video: true, atom.Audio: true,
}

func (f *flowWriter) walk(n *html.Node, st flowStyle) {
	if f.nodes++; f.nodes > flowNodesMax {
		return
	}
	switch n.Type {
	case html.TextNode:
		f.text(n.Data)
		return
	case html.ElementNode:
	default:
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			f.walk(k, st)
		}
		return
	}
	if skipTags[n.DataAtom] {
		return
	}
	if a := flowAttr(n, "align"); strings.EqualFold(a, "center") || n.DataAtom == atom.Center {
		st.center = true
	} else if a != "" {
		st.center = false
	}
	switch n.DataAtom {
	case atom.Br:
		f.begin(f.at)
		return
	case atom.Img:
		f.pic(imgPic(n, nil))
		return
	case atom.Picture:
		f.pic(picturePic(n))
		return
	case atom.A:
		if h := flowAttr(n, "href"); h != "" {
			st.link = h
		}
	case atom.Strong, atom.B:
		st.bold = true
	case atom.Em, atom.I:
		st.italic = true
	case atom.Code, atom.Kbd, atom.Samp, atom.Tt:
		st.code = true
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		st.heading = int(n.Data[1] - '0')
	case atom.Summary:
		st.summary = true
	}
	block := blockTags[n.DataAtom]
	saved := f.at
	if block {
		f.begin(st)
	} else {
		f.at = st
	}
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		f.walk(k, st)
	}
	if block {
		f.begin(saved)
	} else {
		f.at = saved
	}
}

func flowAttr(n *html.Node, key string) string { return strings.TrimSpace(attr(n, key)) }

var cssWidth = regexp.MustCompile(`(?i)(?:^|;)\s*width\s*:\s*([\d.]+)(px|%)`)

func imgPic(n *html.Node, p *FlowPic) *FlowPic {
	if p == nil {
		p = &FlowPic{}
	}
	p.Src, p.Alt = flowAttr(n, "src"), flowAttr(n, "alt")
	w, h := flowAttr(n, "width"), flowAttr(n, "height")
	if m := cssWidth.FindStringSubmatch(flowAttr(n, "style")); m != nil && w == "" {
		w = m[1]
		if m[2] == "%" {
			w += "%"
		}
	}
	if pct, ok := strings.CutSuffix(w, "%"); ok {
		if v, err := strconv.ParseFloat(pct, 32); err == nil && v > 0 {
			p.WidthPct = float32(min(v, 100))
		}
	} else if v, err := strconv.ParseFloat(strings.TrimSuffix(w, "px"), 32); err == nil && v > 0 {
		p.Width = float32(v)
	}
	if v, err := strconv.ParseFloat(strings.TrimSuffix(h, "px"), 32); err == nil && v > 0 {
		p.Height = float32(v)
	}
	return p
}

func picturePic(n *html.Node) *FlowPic {
	p := &FlowPic{}
	for k := n.FirstChild; k != nil; k = k.NextSibling {
		if k.Type != html.ElementNode {
			continue
		}
		switch k.DataAtom {
		case atom.Source:
			src := firstSrc(flowAttr(k, "srcset"))
			media := strings.ToLower(flowAttr(k, "media"))
			switch {
			case strings.Contains(media, "prefers-color-scheme: dark"), strings.Contains(media, "prefers-color-scheme:dark"):
				p.Dark = src
			case strings.Contains(media, "prefers-color-scheme: light"), strings.Contains(media, "prefers-color-scheme:light"):
				p.Light = src
			}
		case atom.Img:
			imgPic(k, p)
		}
	}
	return p
}

func firstSrc(srcset string) string {
	first, _, _ := strings.Cut(srcset, ",")
	f := strings.Fields(first)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

var islandTags = map[string]bool{
	"div": true, "p": true, "picture": true, "a": true, "img": true, "center": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
}

var openTag = regexp.MustCompile(`^<([a-zA-Z][a-zA-Z0-9]*)\b`)

const islandLinesMax = 400

// HTMLIslands joins each run of HTML in Markdown into one HTML block. In
// CommonMark a blank line ends an HTML block, and a line of an a or an img
// tag starts a paragraph whose tags show as text. GitHub shows both as
// HTML. A run starts at a line that opens one of islandTags and ends where
// its tags close. Fenced code is left as it is.
func HTMLIslands(src string) string {
	lines := strings.Split(src, "\n")
	var out []string
	fence := ""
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
			continue
		}
		m := openTag.FindStringSubmatch(t)
		if m == nil || !islandTags[strings.ToLower(m[1])] || len(ln)-len(t) > 3 {
			out = append(out, ln)
			continue
		}
		depth, j := 0, i
		var run []string
		for ; j < len(lines) && j-i < islandLinesMax; j++ {
			s := strings.TrimSpace(lines[j])
			if s == "" {
				if depth <= 0 {
					break
				}
				continue
			}
			if j > i && depth <= 0 && !strings.HasPrefix(s, "<") {
				break
			}
			run = append(run, s)
			depth += tagDepth(s)
		}
		if len(run) == 0 {
			out = append(out, ln)
			continue
		}
		out = append(out, "<div>"+strings.Join(run, " ")+"</div>", "")
		i = j - 1
	}
	return strings.Join(out, "\n")
}

var voidTags = map[atom.Atom]bool{
	atom.Img: true, atom.Br: true, atom.Source: true, atom.Hr: true, atom.Meta: true, atom.Link: true,
	atom.Input: true, atom.Wbr: true, atom.Area: true, atom.Col: true, atom.Embed: true, atom.Track: true,
}

func tagDepth(s string) int {
	z := html.NewTokenizer(strings.NewReader(s))
	d := 0
	for {
		switch z.Next() {
		case html.ErrorToken:
			return d
		case html.StartTagToken:
			name, _ := z.TagName()
			if !voidTags[atom.Lookup(name)] {
				d++
			}
		case html.EndTagToken:
			d--
		}
	}
}
