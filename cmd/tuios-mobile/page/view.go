package page

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	longDoc           = 300
	loadsAtOnce       = 4
	pictureCacheBytes = 8 << 20
	pictureCacheCount = 64
	widestCell        = 300
)

// Look is the colours and the fonts of a page.
type Look struct {
	Text, Muted, Link, Line, Fill, Ground, Mark s.Color
	Font, CodeFont                              string
}

// Options say how View shows a document.
type Options struct {
	// Size is the size of the text.
	Size float32
	Look Look
	// Open gets the address of a link, or of a picture without one, as the
	// document writes it. A link to a place in the document does not come here.
	Open func(to string)
	// Load reads a picture. It runs on a goroutine of its own.
	Load func(ctx context.Context, from string) ([]byte, error)
	// Code makes a block of code. Nil makes a plain one.
	Code func(language, code string)
	// Icon makes an icon by its Lucide name. Nil makes none.
	Icon func(name string, size float32, c s.Color)
}

// Picture is a picture or a film without sound. One of the two is set.
type Picture struct {
	Still ui.ImageSource
	Film  *ui.VideoPlayer
	// Width and Height are the size in pixels.
	Width, Height float32
}

// Decode reads a picture of any kind that this device draws. GIF and PNG with
// more than one frame become a film, which the caller must close.
func Decode(data []byte) (Picture, error) {
	still, err := ui.DecodeImage(drawWords(data))
	if err != nil {
		return Picture{}, err
	}
	out := Picture{Still: still}
	out.Width, out.Height = ui.ImageSize(still)
	var frames ui.VideoDecoder
	switch {
	case bytes.HasPrefix(data, []byte("GIF8")) && moves(data):
		frames, err = ui.NewGIFDecoder(data)
	case bytes.HasPrefix(data, []byte("\x89PNG")) && bytes.Contains(data[:min(len(data), 4096)], []byte("acTL")):
		frames, err = ui.NewAPNGDecoder(data)
	default:
		return out, nil
	}
	if err != nil {
		return out, nil
	}
	if film, err := ui.NewVideoPlayer(frames); err == nil {
		film.SetLoop(true)
		out.Still, out.Film = nil, film
	}
	return out, nil
}

func moves(gif []byte) bool { return bytes.Count(gif, []byte{0x21, 0xF9, 0x04}) > 1 }

// Close ends the film of the picture.
func (p Picture) Close() {
	if p.Film != nil {
		p.Film.Close()
	}
}

// View makes the element of the picture.
func (p Picture) View() *ui.ImageElement {
	if p.Film != nil {
		return ui.Video(p.Film)
	}
	return ui.Image(func() ui.ImageSource { return p.Still })
}

type view struct {
	*Options
	d     *Doc
	c     *ui.Context
	width ui.Reader[ui.Size]
	jump  func(at int)
	slots chan struct{}

	mu     sync.Mutex
	made   map[string]ui.Element
	data   map[string][]byte
	cached int
}

// View shows the document. It scrolls and fills the room that its parent
// leaves. Its text is one text to select and copy.
func View(d *Doc, o *Options) ui.Element {
	v := &view{Options: o, d: d, c: ui.Current(), slots: make(chan struct{}, loadsAtOnce), made: map[string]ui.Element{}, data: map[string][]byte{}}
	fill := s.Of(s.Grow(1), s.Basis(0), s.MinHeight(0))
	text := s.Of(s.Font(o.Look.Font), s.FontSize(o.Size), s.LineHeight(1.5), s.TextColor(o.Look.Text))
	if len(d.parts) > longDoc {
		at := make([]int, len(d.parts))
		for i := range at {
			at[i] = i
		}
		out := ui.Column().Style(fill, text)
		v.width = out.Size()
		return out.Children(func() {
			l := ui.List(at, func(i int) int { return i }, func(i int, _ ui.ListRow) {
				ui.Column().Selectable().Style(s.Width(s.Fill)).Children(func() { v.part(d.parts, i, 0) })
			}).EstimatedRowHeight(o.Size * 4)
			l.Style(fill)
			v.jump = func(i int) { l.ScrollTo(i, s.Start) }
		})
	}
	return ui.ScrollView().Style(fill).Children(func() {
		out := ui.Column().Selectable().Style(text, s.Padding(4, 0, 24, 0))
		v.width = out.Size()
		out.Children(func() { v.blocks(d.parts, 0) })
	})
}

func (v *view) em(by float32) float32 { return v.Size * by }

func (v *view) blocks(list []block, inset float32) {
	for i := range list {
		v.part(list, i, inset)
	}
}

func (v *view) part(list []block, i int, inset float32) {
	b := &list[i]
	above := float32(0)
	if i > 0 {
		above = v.em(0.8)
		if b.kind == heading {
			above = v.em(1.4)
		}
		if list[i-1].kind == heading && b.kind != heading {
			above = v.em(0.6)
		}
	}
	el := ui.Column().Style(s.PaddingTop(above), s.NoShrink(true), s.Width(s.Fill)).Children(func() { v.block(b, inset) })
	for _, id := range b.ids {
		v.made[id] = el
	}
}

func (v *view) block(b *block, inset float32) {
	switch b.kind {
	case paragraph:
		if len(b.runs) == 1 && b.runs[0].pic != nil {
			r := b.runs[0]
			ui.Row().Style(s.Width(s.Fill), s.Justify(b.align)).Children(func() { v.picture(r.pic, r.link, inset) })
			return
		}
		v.words(b, inset)
	case heading:
		size := []float32{1.6, 1.35, 1.17, 1, 0.92, 0.88}[b.level-1]
		el := v.words(b, inset).Role(ui.RoleHeading).Level(b.level)
		el.Style(s.FontSize(v.em(size)), s.FontWeight(s.Semibold), s.LineHeight(1.28))
		if b.level == 6 {
			el.Style(s.TextColor(v.Look.Muted))
		}
		if b.level < 3 {
			v.line().Style(s.Margin(v.em(0.4), 0, 0, 0))
		}
	case rule:
		v.line().Style(s.Height(2), s.Margin(v.em(0.5), 0))
	case code:
		if v.Code != nil {
			v.Code(b.lang, b.text)
			return
		}
		v.plain(b.text)
	case math:
		v.plain(b.text)
	case quote:
		v.barred(v.Look.Line, func() {
			ui.Column().Style(s.TextColor(v.Look.Muted)).Children(func() { v.blocks(b.kids, inset+v.em(1.1)) })
		})
	case alert:
		k := alerts[b.lang]
		v.barred(k.color, func() {
			ui.Row().Style(s.Gap(v.em(0.45)), s.Align(s.Center), s.PaddingBottom(v.em(0.35))).Children(func() {
				v.icon(k.icon, v.em(1.1), k.color)
				ui.Text(k.title).Style(s.TextColor(k.color), s.FontWeight(s.Semibold))
			})
			v.blocks(b.kids, inset+v.em(1.1))
		})
	case list:
		v.list(b, inset)
	case item:
		ui.Column().Style(s.PaddingLeft(v.em(1.4))).Children(func() { v.blocks(b.kids, inset+v.em(1.4)) })
	case details:
		v.details(b, inset)
	case table:
		v.table(b)
	}
}

type alertLook struct {
	title, icon string
	color       s.Color
}

var alerts = map[string]alertLook{
	"note":      {"Note", "info", s.LightDark(s.Hex("#0969da"), s.Hex("#4493f8"))},
	"tip":       {"Tip", "lightbulb", s.LightDark(s.Hex("#1a7f37"), s.Hex("#3fb950"))},
	"important": {"Important", "message-square-warning", s.LightDark(s.Hex("#8250df"), s.Hex("#ab7df8"))},
	"warning":   {"Warning", "triangle-alert", s.LightDark(s.Hex("#9a6700"), s.Hex("#d29922"))},
	"caution":   {"Caution", "octagon-alert", s.LightDark(s.Hex("#cf222e"), s.Hex("#f85149"))},
}

func (v *view) icon(name string, size float32, c s.Color) {
	if v.Icon != nil {
		v.Icon(name, size, c)
	}
}

func (v *view) line() ui.Element {
	return ui.Box().Style(s.Height(1), s.Width(s.Fill), s.Background(v.Look.Line), s.NoShrink(true))
}

func (v *view) plain(text string) {
	ui.Column().Style(s.Background(v.Look.Fill), s.Radius(12), s.Overflow(s.ScrollX), s.Align(s.Start)).Children(func() {
		ui.Text(text).Style(s.Font(v.Look.CodeFont), s.FontSize(v.em(0.86)), s.NoWrap(true), s.Padding(12, 14), s.NoShrink(true))
	})
}

func (v *view) barred(c s.Color, content func()) {
	ui.Row().Style(s.Gap(v.em(0.9)), s.Width(s.Fill), s.Align(s.Stretch)).Children(func() {
		ui.Box().Style(s.Width(3), s.Radius(2), s.Background(c), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.PaddingY(2)).Children(content)
	})
}

func (v *view) list(b *block, inset float32) {
	room := v.em(1.4)
	for _, it := range b.kids {
		room = max(room, v.em(0.62)*float32(len([]rune(it.mark))+1))
	}
	gap := v.em(0.25)
	if b.loose {
		gap = v.em(0.7)
	}
	ui.Column().Style(s.Gap(gap), s.Width(s.Fill)).Role(ui.RoleList).Children(func() {
		for i := range b.kids {
			it := &b.kids[i]
			if it.kind != item {
				v.block(it, inset)
				continue
			}
			el := ui.Row().Style(s.Width(s.Fill), s.Align(s.Start)).Role(ui.RoleListItem).Children(func() {
				ui.Row().Style(s.Width(room), s.NoShrink(true), s.Justify(s.End), s.PaddingRight(v.em(0.5))).Children(func() {
					if it.task == 0 || v.Icon == nil {
						ui.Text(it.mark).Style(s.TextColor(v.Look.Muted), s.NoWrap(true), s.FontFeatures("tnum")).Unselectable()
						return
					}
					name, c := "square", v.Look.Muted
					if it.task == 2 {
						name, c = "square-check", v.Look.Link
					}
					ui.Row().Style(s.Height(v.em(1.5)), s.Align(s.Center)).Children(func() { v.icon(name, v.em(1.05), c) })
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					for k := range it.kids {
						above := float32(0)
						if k > 0 {
							above = gap
						}
						ui.Column().Style(s.PaddingTop(above), s.Width(s.Fill)).Children(func() { v.block(&it.kids[k], inset+room) })
					}
				})
			})
			for _, id := range it.ids {
				v.made[id] = el
			}
		}
	})
}

func (v *view) details(b *block, inset float32) {
	open := ui.NewSignal(b.open)
	ui.ButtonBase().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(v.em(0.4)), s.MinHeight(44), s.Width(s.Fill)).Label("Details").
		OnClick(func() { open.Update(func(on bool) bool { return !on }) }).Children(func() {
		ui.DynamicOn(open.Get, func(on bool) {
			name := "chevron-right"
			if on {
				name = "chevron-down"
			}
			v.icon(name, v.em(1.05), v.Look.Muted)
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			if len(b.head) == 0 {
				ui.Text("Details")
			}
			v.blocks(b.head, inset+v.em(1.5))
		})
	})
	ui.Show(open.Get, func() {
		ui.Column().Style(s.PaddingLeft(v.em(0.5)), s.PaddingTop(4)).Children(func() { v.blocks(b.kids, inset+v.em(0.5)) })
	})
}

func (v *view) table(b *block) {
	ui.Column().Style(s.Overflow(s.ScrollX), s.Align(s.Start), s.Width(s.Fill)).Children(func() {
		most := widestCell * max(1, v.Size/17)
		ui.Box().Style(s.Columns(s.Repeat(b.cols, s.FitContent().Max(most))), s.Gap(1), s.BorderWidth(1), s.BorderColor(v.Look.Line), s.Radius(10), s.Overflow(s.Clip),
			s.Background(v.Look.Line), s.NoShrink(true)).Role(ui.RoleTable).Children(func() {
			for i, r := range b.cells {
				at := 0
				for _, c := range r {
					v.cell(c, i, i)
					at = c.col + c.wide
				}
				if at < b.cols {
					ui.Box().Style(s.RowStart(i+1), s.ColumnStart(at+1), s.ColumnSpan(b.cols-at), s.Background(v.Look.Ground))
				}
			}
		})
	})
}

func (v *view) cell(c cell, row, stripe int) {
	bg := v.Look.Ground
	if c.head {
		bg = v.Look.Fill
	}
	ui.Column().Style(s.RowStart(row+1), s.ColumnStart(c.col+1), s.ColumnSpan(c.wide), s.RowSpan(c.tall), s.Background(v.Look.Ground)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Padding(7, 12), s.Background(bg), s.Justify(s.Center)).Children(func() { v.blocks(c.kids, 0) })
	})
}

func (v *view) words(b *block, inset float32) ui.Element {
	return ui.RichText(func() {
		for _, r := range b.runs {
			switch {
			case r.br:
				ui.Text("\n")
			case r.pic != nil:
				v.picture(r.pic, r.link, inset)
			case r.look&key != 0:
				v.key(r)
			default:
				v.run(r)
			}
		}
	}).Style(s.TextAlign(b.align), s.Width(s.Fill))
}

func (v *view) key(r run) {
	ui.Box().Style(s.Padding(1, 6), s.Radius(6), s.BorderWidth(1, 1, 2, 1), s.BorderColor(v.Look.Line), s.Background(v.Look.Fill)).Children(func() {
		ui.Text(r.text).Style(s.Font(v.Look.CodeFont), s.FontSize(v.em(0.78)), s.LineHeight(1.3))
	})
}

func (v *view) run(r run) {
	var a []s.Attr
	size := float32(1)
	if r.look&bold != 0 {
		a = append(a, s.FontWeight(s.Semibold))
	}
	if r.look&italic != 0 {
		a = append(a, s.Italic(true))
	}
	if r.look&struck != 0 {
		a = append(a, s.Strikethrough(true))
	}
	if r.look&under != 0 {
		a = append(a, s.Underline(true))
	}
	if r.look&marked != 0 {
		a = append(a, s.TextBackground(v.Look.Mark))
	}
	if r.look&mono != 0 {
		size = 0.88
		a = append(a, s.Font(v.Look.CodeFont), s.Background(v.Look.Fill), s.Radius(5), s.Padding(2, 5))
	}
	if r.look&small != 0 {
		size *= 0.85
	}
	if r.look&raised != 0 {
		size *= 0.75
		a = append(a, s.BaselineShift(v.em(0.35)))
	}
	if r.look&lowered != 0 {
		size *= 0.75
		a = append(a, s.BaselineShift(-v.em(0.15)))
	}
	if size != 1 {
		a = append(a, s.FontSize(v.em(size)))
	}
	if r.link == "" {
		ui.Text(r.text).Style(a...)
		return
	}
	ui.Link(r.text, "").OnClick(func() { v.follow(r.link) }).Style(append(a, s.TextColor(v.Look.Link))...)
}

func (v *view) follow(to string) {
	id, here := strings.CutPrefix(to, "#")
	if !here {
		if v.Open != nil {
			v.Open(to)
		}
		return
	}
	if plain, err := url.PathUnescape(id); err == nil {
		id = plain
	}
	v.show(id)
}

func (v *view) show(id string) {
	at, ok := v.d.anchors[id]
	for _, other := range []string{"user-content-" + id, strings.ToLower(id)} {
		if !ok {
			if at, ok = v.d.anchors[other]; ok {
				id = other
			}
		}
	}
	switch {
	case !ok:
	case v.jump != nil:
		v.jump(at)
	default:
		if el, ok := v.made[id]; ok {
			el.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Start})
		}
	}
}

type loaded struct {
	Picture
	err error
}

func (v *view) picture(p *picture, link string, inset float32) {
	open := link
	name := p.alt
	if name == "" {
		name = "Picture"
	}
	dark := func() bool { return p.drawing == nil && v.c.Theme().Dark }
	if open == "" {
		if src := p.pick(ui.Untrack(dark)); src != "" && !strings.Contains(src, ":") {
			open = src
		}
	}
	box := ui.Box().Label(name)
	if open != "" {
		box.OnClick(func() { v.follow(open) })
	}
	box.Children(func() {
		ui.DynamicOn(func() string { return p.pick(dark()) }, func(src string) {
			got := ui.NewAsync(nil, func(ctx context.Context, _ struct{}) (loaded, error) {
				data, err := v.read(ctx, p, src)
				if err != nil {
					return loaded{err: err}, nil
				}
				pic, err := Decode(data)
				return loaded{pic, err}, nil
			})
			ui.OnCleanup(func() {
				if got.Err() == nil && !ui.IsPending(func() { got.Get() }) {
					got.Peek().Close()
				}
			})
			ui.Loading(func() { v.empty(p, name, inset) }, func() {
				ui.DynamicOn(func() bool { return got.Get().err == nil }, func(ok bool) {
					if !ok {
						v.empty(p, name, inset)
						return
					}
					pic := got.Peek().Picture
					w := func() float32 { w, _ := v.fit(p, pic.Width, pic.Height, inset); return w }
					h := func() float32 { _, h := v.fit(p, pic.Width, pic.Height, inset); return h }
					pic.View().Fit(ui.Contain).Label(name).Style(s.Width(w), s.Height(h))
				})
			})
		})
	})
}

func (v *view) fit(p *picture, wide, high, inset float32) (float32, float32) {
	room := v.width.Get().Width - inset
	if room <= 0 {
		room = 320
	}
	if wide <= 0 || high <= 0 {
		wide, high = 1, 1
	}
	at := func(l length, of float32) float32 {
		if l.pct {
			return of * l.v / 100
		}
		return l.v
	}
	w, h := at(p.width, room), float32(0)
	if !p.height.pct {
		h = p.height.v
	}
	switch {
	case w == 0 && h == 0:
		w, h = wide, high
	case w == 0:
		w = h * wide / high
	case h == 0:
		h = w * high / wide
	}
	if w > room {
		w, h = room, h*room/w
	}
	return w, h
}

func (v *view) empty(p *picture, name string, inset float32) {
	if p.width.v > 0 && p.height.v > 0 {
		ui.Box().Style(s.Width(func() float32 { w, _ := v.fit(p, p.width.v, p.height.v, inset); return w }),
			s.Height(func() float32 { _, h := v.fit(p, p.width.v, p.height.v, inset); return h }), s.Radius(6), s.Background(v.Look.Fill))
		return
	}
	ui.Text(name).Style(s.TextColor(v.Look.Muted), s.FontSize(v.em(0.85)))
}

var errNoPicture = errors.New("no picture")

func (v *view) read(ctx context.Context, p *picture, src string) ([]byte, error) {
	switch {
	case p.drawing != nil:
		return p.drawing, nil
	case strings.HasPrefix(src, "data:"):
		return inData(src)
	case src == "" || v.Load == nil:
		return nil, errNoPicture
	}
	v.mu.Lock()
	data := v.data[src]
	v.mu.Unlock()
	if data != nil {
		return data, nil
	}
	select {
	case v.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-v.slots }()
	ctx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	data, err := v.Load(ctx, src)
	if err != nil {
		return nil, err
	}
	if len(data) > 0 && len(data) <= pictureCacheBytes {
		v.mu.Lock()
		if v.data[src] == nil {
			if len(v.data) >= pictureCacheCount || v.cached+len(data) > pictureCacheBytes {
				clear(v.data)
				v.cached = 0
			}
			v.data[src] = data
			v.cached += len(data)
		}
		v.mu.Unlock()
	}
	return data, nil
}

func inData(src string) ([]byte, error) {
	head, body, ok := strings.Cut(strings.TrimPrefix(src, "data:"), ",")
	if !ok {
		return nil, errNoPicture
	}
	if strings.HasSuffix(head, ";base64") {
		return base64.StdEncoding.DecodeString(strings.Join(strings.Fields(body), ""))
	}
	text, err := url.PathUnescape(body)
	return []byte(text), err
}

// Has reports whether there is a picture.
func (p Picture) Has() bool { return p.Still != nil || p.Film != nil }
