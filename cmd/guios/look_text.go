package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/markdown"
	"github.com/Gaurav-Gosain/mygo/ui/markdown/parser"

	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const mdMax = 4 << 20

type lookMD struct {
	src    string
	err    string
	opts   markdown.Options
	scroll ui.ScrollState
	viewH  float32
	dark   bool
	inner  markdown.Options
	flows  map[string]preview.Flow
}

func (a *App) startMD(l *fileLook) {
	if l.md != nil {
		return
	}
	m := &lookMD{}
	l.md = m
	ctx, p, html := l.ctx, l.path, l.kind == preview.HTML
	go func() {
		data, err := readCapped(p, mdMax)
		var htmlSrc string
		if html && err == nil {
			htmlSrc = preview.HTMLToMarkdown(strings.ToValidUTF8(string(data), "\uFFFD"))
		}
		a.update(func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				m.err = lookErrText(err)
				return
			}
			m.src = preview.HTMLIslands(detabFences(strings.ToValidUTF8(string(data), "\uFFFD")))
			if html {
				m.src = htmlSrc
			}
			l.mark("read")
		})
	}()
}

func detabFences(src string) string {
	if !strings.Contains(src, "\t") {
		return src
	}
	lines := strings.SplitAfter(src, "\n")
	fence := ""
	for i, ln := range lines {
		t := strings.TrimLeft(ln, " ")
		if fence == "" {
			if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
				fence = t[:3]
			}
			continue
		}
		if strings.HasPrefix(t, fence) {
			fence = ""
			continue
		}
		if strings.Contains(ln, "\t") {
			lines[i] = expandTabs(ln, 4)
		}
	}
	return strings.Join(lines, "")
}

func expandTabs(s string, width int) string {
	var b strings.Builder
	col := 0
	for _, r := range s {
		if r == '\t' {
			n := width - col%width
			b.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		b.WriteRune(r)
		col++
	}
	return b.String()
}

func (a *App) mdTheme(c *ui.Context, pal *palette) *markdown.Theme {
	t := markdown.DefaultTheme(c.Theme())
	t.FontSize = 14
	t.LineHeight = 1.6
	t.CodeFont = a.termFamily()
	t.Text, t.Muted, t.Link, t.Strong = pal.text, pal.textMuted, pal.accent, pal.text
	t.Code, t.CodeBackground = pal.text, pal.chip
	t.CodeSize = 0.86
	t.BlockSpacing = 0.9
	t.QuoteBar, t.QuoteText = pal.divider.Alpha(1).Mix(pal.textFaint, 0.5), pal.textMuted
	t.Rule = pal.divider
	t.CodeBlockBackground, t.CodeBlockBorder = ckCodeBg(pal), ui.Transparent
	t.CodeBlockRadius = 8
	t.CodeColors = a.codeTheme(c, pal)
	t.TableBorder, t.TableHeader = pal.divider.Mix(pal.textFaint, 0.25), pal.chip
	t.Checkbox = pal.accent
	sizes := [6]float32{2, 1.5, 1.25, 1.05, 0.95, 0.9}
	for i := range t.Headings {
		h := &t.Headings[i]
		h.Size, h.Weight = sizes[i], 600
		h.Top, h.Bottom = 1.5, 0.6
		h.Rule = i < 2
		if i == 5 {
			h.Color = pal.textMuted
		}
	}
	return t
}

func (a *App) mdView(c *ui.Context, pal *palette, l *fileLook) {
	m := l.md
	switch {
	case m == nil || m.src == "" && m.err == "":
		if m != nil && m.src == "" && m.err == "" && !l.busy && l.size == 0 {
			lookFailed(c, pal, locales.LookEmpty())
			return
		}
		lookWaiting(c, pal, l)
		return
	case m.err != "":
		lookFailed(c, pal, m.err)
		return
	}
	if m.opts.Theme == nil || m.dark != pal.dark {
		m.dark = pal.dark
		th := a.mdTheme(c, pal)
		dir := filepath.Dir(l.path)
		load, link := docImages(dir), func(url string) { a.mdLink(l, url) }
		m.opts = markdown.Options{Theme: th, LoadImage: load, OnLink: link}
		m.inner = markdown.Options{Theme: th, LoadImage: load, OnLink: link}
		m.opts.Block = func(c *ui.Context, d *parser.Document, i int) bool { return a.mdAlert(c, pal, m, d, i) }
		m.opts.HTML = func(c *ui.Context, html string) { a.mdHTML(c, pal, m, html) }
	}
	sc := ui.Scroll(c.Key("md")).TrackScroll(&m.scroll).Grow(1).MinHeight(0)
	if b := sc.Bounds(); b.H > 0 {
		m.viewH = b.H
	}
	if b := sc.Bounds(); b.W > 0 && m.opts.Theme != nil {
		ems := min(max(float32(int((min(b.W, 760+56)-56)/14/2.2/2))*2, 8), 24)
		if m.opts.Theme.TableMaxColumn != ems {
			m.opts.Theme.TableMaxColumn, m.inner.Theme.TableMaxColumn = ems, ems
		}
	}
	sc.Children(func() {
		ui.Column(c).Padding(24, 28, 40, 28).AlignItems(ui.Center).Children(func() {
			ui.Column(c).MaxWidth(760).AlignSelf(ui.Stretch).Children(func() {
				markdown.View(c.Key("doc"), m.src, &m.opts)
			})
		})
	})
}

func (a *App) mdLink(l *fileLook, url string) {
	switch {
	case strings.HasPrefix(url, "#"):
		if l.md != nil {
			l.md.opts.Anchor = url
			l.md.opts.AnchorVersion++
		}
	case strings.Contains(url, "://") || strings.HasPrefix(url, "mailto:"):
		if ui.SafeToOpen(url) {
			a.openExternal(url)
		}
	default:
		p := url
		if i := strings.IndexAny(p, "#?"); i >= 0 {
			p = p[:i]
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(l.path), filepath.FromSlash(p))
		}
		if _, err := os.Stat(p); err == nil {
			a.openPath(p)
		}
	}
}

func docImages(dir string) func(url string) (ui.ImageSource, error) {
	root := dir
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			root = d
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	return func(url string) (ui.ImageSource, error) {
		if strings.HasPrefix(url, "https://") {
			p, svg, err := preview.FetchImage(context.Background(), url, webImageDir())
			if err != nil {
				return nil, err
			}
			return imageAt(p, svg)
		}
		if strings.Contains(url, "://") || strings.HasPrefix(url, "data:") || strings.HasPrefix(url, "//") {
			return nil, errors.New("web images do not load")
		}
		p := strings.TrimPrefix(url, "file:")
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, filepath.FromSlash(p))
		}
		p = filepath.Clean(p)
		if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") {
			return nil, errors.New("the image is outside the document's folder")
		}
		return imageAt(p, strings.EqualFold(filepath.Ext(p), ".svg"))
	}
}

func imageAt(p string, svg bool) (ui.ImageSource, error) {
	if svg {
		data, err := readCapped(p, 4<<20)
		if err != nil {
			return nil, err
		}
		return ui.ParseSVG(data)
	}
	pic, err := preview.DecodeImage(context.Background(), p, 2048)
	if err != nil {
		return nil, err
	}
	if pic.Img != nil {
		return packBitmap(pic.Img)
	}
	return bitmapOf(pic)
}

func webImageDir() string {
	if os.Getenv("GUIOS_HOME") == "" {
		if base, err := os.UserCacheDir(); err == nil {
			return filepath.Join(base, proto.Name(), "web-images")
		}
	}
	return filepath.Join(proto.Dir(), "web-images")
}

func alertTitle(kind string) string {
	switch kind {
	case "TIP":
		return locales.LookAlertTip()
	case "IMPORTANT":
		return locales.LookAlertImportant()
	case "WARNING":
		return locales.LookAlertWarning()
	case "CAUTION":
		return locales.LookAlertCaution()
	}
	return locales.LookAlertNote()
}

var alertMark = regexp.MustCompile(`^\s*\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\]\s*$`)

func (a *App) mdAlert(c *ui.Context, pal *palette, m *lookMD, d *parser.Document, i int) bool {
	b := d.Block(i)
	if b.Kind != parser.Quote {
		return false
	}
	src := d.Source()[b.Start:b.End]
	lines := strings.Split(src, "\n")
	var body []string
	kind := ""
	for k, ln := range lines {
		ln = strings.TrimPrefix(strings.TrimLeft(ln, " "), ">")
		ln = strings.TrimPrefix(ln, " ")
		if k == 0 {
			mt := alertMark.FindStringSubmatch(ln)
			if mt == nil {
				return false
			}
			kind = mt[1]
			continue
		}
		body = append(body, ln)
	}
	col := alertColor(pal, kind)
	ui.Row(c.Key("alert")).AlignItems(ui.Stretch).Margin(4, 0).Children(func() {
		ui.Box(c).Width(3).Shrink(0).Radius(1.5).Background(col)
		ui.Column(c).Grow(1).MinWidth(0).Padding(2, 0, 2, 14).Gap(4).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, alertIcon(kind)).Size(15, 15).TextColor(col)
				ui.Text(c, alertTitle(kind)).FontSize(14).FontWeight(wSemibold).TextColor(col)
			})
			markdown.View(c.Key("body"), strings.Join(body, "\n"), &m.inner)
		})
	})
	return true
}

func alertColor(pal *palette, kind string) ui.Color {
	switch kind {
	case "TIP":
		return pal.done.Mix(ui.Hex("#2da44e"), 0.85)
	case "IMPORTANT":
		return pal.accent.Mix(ui.Hex("#8250df"), 0.8)
	case "WARNING":
		return pal.attention
	case "CAUTION":
		return pal.danger
	}
	return pal.accent
}

var (
	alertNote      = icon(`<circle cx="8" cy="8" r="6"/><path d="M8 7.2v3.6M8 5.2v.1"/>`)
	alertTip       = icon(`<path d="M5.6 10.4a4 4 0 1 1 4.8 0c-.5.4-.8 1-.8 1.6H6.4c0-.6-.3-1.2-.8-1.6zM6.4 14h3.2"/>`)
	alertImportant = icon(`<path d="M2.5 3.5h11v7.5H8l-3 2.5V11H2.5z"/><path d="M8 5.5v2.5M8 9.6v.1"/>`)
	alertWarning   = icon(`<path d="M8 2.2l6.2 11H1.8z"/><path d="M8 6.5v3M8 11.4v.1"/>`)
	alertCaution   = icon(`<path d="M5.5 1.8h5l3.7 3.7v5l-3.7 3.7h-5l-3.7-3.7v-5z"/><path d="M8 5v3.4M8 10.6v.1"/>`)
)

func alertIcon(kind string) *ui.SVG {
	switch kind {
	case "TIP":
		return alertTip
	case "IMPORTANT":
		return alertImportant
	case "WARNING":
		return alertWarning
	case "CAUTION":
		return alertCaution
	}
	return alertNote
}

func (a *App) mdHTML(c *ui.Context, pal *palette, m *lookMD, src string) {
	fl, ok := m.flows[src]
	if !ok {
		if m.flows == nil {
			m.flows = map[string]preview.Flow{}
		}
		fl = preview.ParseFlow(src)
		m.flows[src] = fl
	}
	ui.Column(c.Key("html")).Gap(10).AlignItems(ui.Stretch).Children(func() {
		for i, ln := range fl.Lines {
			a.flowLine(c.Key(i), pal, m, ln)
		}
	})
}

var flowHeadings = [6]float32{2, 1.5, 1.25, 1.05, 0.95, 0.9}

func (a *App) flowLine(c *ui.Context, pal *palette, m *lookMD, ln preview.FlowLine) {
	justify := ui.Start
	if ln.Center {
		justify = ui.Center
	}
	size, weight := float32(14), 400
	if ln.Heading > 0 {
		size, weight = 14*flowHeadings[ln.Heading-1], 600
	}
	if ln.Summary {
		weight = wMedium
	}
	ui.Row(c).Wrap().Gap(6).Justify(justify).AlignItems(ui.Center).Children(func() {
		var spans []ui.Span
		flush := func() {
			if len(spans) == 0 {
				return
			}
			t := ui.RichText(c, spans...).LineHeight(1.6).MaxWidthPercent(100).MinWidth(0)
			if ln.Center {
				t.TextAlign(ui.Center)
			}
			spans = nil
		}
		for k, it := range ln.Items {
			switch {
			case it.Pic != nil:
				flush()
				a.flowPic(c.Key(k), pal, m, it)
			case strings.TrimSpace(it.Text) == "":
			case it.Link != "":
				flush()
				href := it.Link
				b := ui.ButtonBase(c.Key(k)).Tooltip(href)
				b.Children(func() {
					ui.Text(c, strings.TrimSpace(it.Text)).FontSize(size).FontWeight(weight).TextColor(pal.accent)
				})
				if b.Clicked() && m.opts.OnLink != nil {
					m.opts.OnLink(href)
				}
			default:
				sp := ui.Span{Text: it.Text, Size: size, Weight: weight, Italic: it.Italic, Color: pal.text}
				if it.Bold {
					sp.Weight = 600
				}
				if it.Code {
					sp.Font, sp.Size, sp.Background, sp.Radius = a.termFamily(), size*0.86, pal.chip, 4
				}
				if ln.Summary {
					sp.Color = pal.textMuted
				}
				spans = append(spans, sp)
			}
		}
		flush()
	})
}

func (a *App) flowPic(c *ui.Context, pal *palette, m *lookMD, it preview.FlowItem) {
	pic := it.Pic
	src := pic.Source(pal.dark)
	if src == "" {
		return
	}
	p := a.mdPic(m, src)
	if p.img == nil {
		switch {
		case !p.done && pic.Width > 0 && pic.Height > 0:
			ui.Box(c).Width(pic.Width).Height(pic.Height).MaxWidthPercent(100).Radius(rChip).Background(pal.chip)
		case pic.Alt != "":
			ui.Text(c, pic.Alt).FontSize(fsSmall).TextColor(pal.textFaint).Padding(2, 8).Background(pal.chip).Radius(rChip).SingleLine().Ellipsis("…").MaxWidth(320)
		}
		return
	}
	box := ui.ButtonBase(c.Key("pic")).MaxWidthPercent(100)
	if it.Link != "" {
		box.Tooltip(it.Link)
		if box.Clicked() && m.opts.OnLink != nil {
			m.opts.OnLink(it.Link)
		}
	}
	iw, ih := ui.ImageSize(p.img)
	if pic.WidthPct > 0 {
		box.WidthPercent(pic.WidthPct)
	}
	box.Children(func() {
		el := ui.Image(c, p.img).MaxWidthPercent(100)
		if iw <= 0 || ih <= 0 {
			return
		}
		switch {
		case pic.WidthPct > 0:
			el.WidthPercent(100).AspectRatio(iw / ih)
		case pic.Width > 0:
			el.Width(pic.Width).AspectRatio(iw / ih)
		case pic.Height > 0:
			el.Width(pic.Height * iw / ih).AspectRatio(iw / ih)
		default:
			el.Width(iw).AspectRatio(iw / ih)
		}
	})
}

func (a *App) mdPic(m *lookMD, src string) *mdPic {
	pics := mdPics(m)
	p, ok := pics[src]
	if !ok {
		p = &mdPic{}
		pics[src] = p
		load := m.opts.LoadImage
		go func() {
			img, err := load(src)
			a.update(func() { p.img, p.err, p.done = img, err, true })
		}()
	}
	return p
}

type mdPic struct {
	img  ui.ImageSource
	err  error
	done bool
}

var mdPicsOf = map[*lookMD]map[string]*mdPic{}

func mdPics(m *lookMD) map[string]*mdPic {
	if mdPicsOf[m] == nil {
		if len(mdPicsOf) > 8 {
			clear(mdPicsOf)
		}
		mdPicsOf[m] = map[string]*mdPic{}
	}
	return mdPicsOf[m]
}

const (
	promptNone = iota
	promptFind
	promptGoTo
)

type lookBig struct {
	tf        *preview.TextFile
	err       string
	list      ui.ListState
	wrap      bool
	prompt    int
	query     string
	find      string
	hit       int64
	searching bool
	note      string
	shown     [2]int
	cancel    context.CancelFunc
}

func (b *lookBig) rows() int { return max(b.shown[1]-b.shown[0], 1) }

func (b *lookBig) scrollBy(n int) {
	b.list.ScrollTo(max(b.shown[0]+n, 0), ui.Start)
}

func (a *App) startBig(l *fileLook) {
	if l.big != nil {
		return
	}
	b := &lookBig{hit: -1}
	l.big = b
	tf, err := preview.OpenText(l.path)
	if err != nil {
		b.err = lookErrText(err)
		return
	}
	b.tf = tf
	ctx := l.ctx
	go func() {
		_ = tf.Index(ctx, func() { a.update(func() { l.mark("first lines") }) })
		a.update(func() { l.mark("indexed") })
	}()
}

func (a *App) bigView(c *ui.Context, pal *palette, l *fileLook) {
	if l.big == nil {
		a.startBig(l)
	}
	b := l.big
	if b.err != "" {
		lookFailed(c, pal, b.err)
		return
	}
	n, done := b.tf.Count()
	if !done && n == 0 {
		lookWaiting(c, pal, l)
		return
	}
	mono := a.termFamily()
	digits := len(strconv.FormatInt(max(n, 1), 10))
	gutter := float32(digits)*7.6 + 18
	q := b.find
	fold := q == strings.ToLower(q)
	ui.Column(c.Key("big")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		if b.prompt != promptNone {
			a.bigPrompt(c, pal, l)
		}
		rows := int(n)
		ui.List(c.Key("lines"), &b.list, rows, func(i int) {
			line, ok := b.tf.Line(int64(i), func() { a.update(func() {}) })
			ui.Row(c).AlignItems(ui.Start).Children(func() {
				num := ui.Text(c, strconv.Itoa(i+1)).Font(mono).FontSize(fsSmall).TextColor(pal.textFaint).Width(gutter).Shrink(0).TextAlign(ui.End).Padding(0, 12, 0, 0).SingleLine()
				if int64(i) == b.hit {
					num.TextColor(pal.accent)
				}
				if !ok {
					return
				}
				spans := bigSpans(line, q, fold, pal, mono)
				t := ui.RichText(c, spans...).MinWidth(0).Grow(1)
				if !b.wrap && int64(i) != b.hit {
					t.SingleLine()
				}
			})
		}).Grow(1).MinHeight(0).Padding(8, 12, 8, 0)
		b.shown[0], b.shown[1] = b.list.Visible()
		if b.note != "" || !done {
			ui.Row(c).Height(26).Shrink(0).Padding(0, 14).AlignItems(ui.Center).Children(func() {
				msg := b.note
				if !done {
					msg = locales.LookCountingSoFar(groupDigits(int(n)))
				}
				ui.Text(c, msg).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
			})
		}
	})
}

func bigSpans(line, q string, fold bool, pal *palette, mono string) []ui.Span {
	if q == "" {
		return []ui.Span{{Text: line, Font: mono, Size: 12.5, Color: pal.text}}
	}
	hay := line
	if fold {
		hay = strings.ToLower(line)
	}
	var out []ui.Span
	for {
		i := strings.Index(hay, q)
		if i < 0 {
			break
		}
		if i > 0 {
			out = append(out, ui.Span{Text: line[:i], Font: mono, Size: 12.5, Color: pal.text})
		}
		out = append(out, ui.Span{Text: line[i : i+len(q)], Font: mono, Size: 12.5, Color: pal.text, Background: pal.attention.Alpha(0.35), Radius: 2})
		line, hay = line[i+len(q):], hay[i+len(q):]
	}
	if line != "" || len(out) == 0 {
		out = append(out, ui.Span{Text: line, Font: mono, Size: 12.5, Color: pal.text})
	}
	return out
}

func (a *App) bigPrompt(c *ui.Context, pal *palette, l *fileLook) {
	b := l.big
	label, hint := locales.LookFind(), locales.LookFindHint()
	if b.prompt == promptGoTo {
		label, hint = locales.LookGoToLine(), locales.LookGoToLineHint()
	}
	ui.Row(c.Key("prompt")).Height(40).Shrink(0).Padding(0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.textMuted).SingleLine().Shrink(0)
		in := ui.TextInput(c.Key("q"), &b.query).Grow(1).Height(26).FontSize(fsBody).Placeholder(hint).AutoFocus()
		if in.Submitted() {
			switch b.prompt {
			case promptFind:
				b.find = b.query
				b.hit = int64(b.shown[0]) - 1
				a.bigFind(l, false)
			case promptGoTo:
				if n, err := strconv.ParseInt(strings.TrimSpace(b.query), 10, 64); err == nil && n > 0 {
					b.hit = n - 1
					b.list.ScrollTo(int(n-1), ui.Center)
				}
			}
			b.prompt = promptNone
			a.focusViewer()
		}
		if in.Shortcut(0, ui.KeyEscape) {
			b.prompt = promptNone
			a.focusViewer()
		}
		if b.searching {
			ui.Spinner(c).Size(14, 14)
		}
	})
}

func (a *App) lookFind(l *fileLook) {
	if l.current() == viewText && l.big != nil {
		l.big.prompt, l.big.query = promptFind, l.big.find
	}
}

func (a *App) lookFindNext(l *fileLook, back bool) {
	if l.current() == viewText && l.big != nil && l.big.find != "" {
		a.bigFind(l, back)
	}
}

func (a *App) bigFind(l *fileLook, back bool) {
	b := l.big
	if b.cancel != nil {
		b.cancel()
	}
	ctx, cancel := context.WithCancel(l.ctx)
	b.cancel, b.searching, b.note = cancel, true, ""
	from := b.hit + 1
	if back {
		from = max(b.hit, 0)
	}
	q, tf := b.find, b.tf
	go func() {
		line, err := tf.Find(ctx, q, from, back)
		a.update(func() {
			if ctx.Err() != nil {
				return
			}
			b.searching = false
			switch {
			case errors.Is(err, preview.ErrNotFound):
				b.note = locales.LookNoMoreMatches(q)
			case err != nil:
				b.note = lookErrText(err)
			default:
				b.hit = line
				b.list.ScrollTo(int(line), ui.Center)
			}
		})
	}()
}
