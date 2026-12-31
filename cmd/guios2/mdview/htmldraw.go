package mdview

import (
	"path"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

type pic struct {
	img  *ui.Signal[ui.ImageSource]
	done *ui.Signal[bool]
}

func (d *Doc) picture(srcs []string) *pic {
	key := strings.Join(srcs, "\n")
	if p, ok := d.pics[key]; ok {
		return p
	}
	if len(d.pics) > 256 {
		clear(d.pics)
	}
	p := &pic{img: ui.NewSignal[ui.ImageSource](nil), done: ui.NewSignal(false)}
	d.pics[key] = p
	if len(srcs) == 0 {
		p.done.Set(true)
		return p
	}
	c := ui.Current()
	go func() {
		var img ui.ImageSource
		for _, u := range srcs {
			if got, err := d.load(u); err == nil && got != nil {
				img = got
				break
			}
		}
		c.Post(func() {
			p.img.Set(img)
			p.done.Set(true)
		})
	}()
	return p
}

func (d *Doc) tree(src string) *hNode {
	if t, ok := d.trees[src]; ok {
		return t
	}
	if len(d.trees) > 256 {
		clear(d.trees)
	}
	t := parseHTMLBlock(src)
	d.trees[src] = t
	return t
}

type hText struct {
	size   float32
	weight s.Weight
	color  s.Color
}

func (a hAlign) style() s.Alignment {
	switch a {
	case alignCenter:
		return s.Center
	case alignEnd:
		return s.End
	}
	return s.Start
}

func (d *Doc) html(src string) {
	th := d.md.Theme
	d.block(d.tree(src), hText{size: th.FontSize, weight: 400, color: s.Palette.Text})
}

func (d *Doc) block(n *hNode, t hText) {
	th := d.md.Theme
	if n.kind == hTableRow {
		ui.Row().Style(s.AlignSelf(s.Stretch), s.Align(s.Stretch)).Children(func() {
			for _, k := range n.kids {
				if k.kind == hTableCell || k.kind == hBlock {
					d.block(k, t)
				}
			}
		})
		return
	}
	gap := th.FontSize * 0.5
	if len(n.kids) > 0 && n.kids[0].kind == hTableRow {
		gap = 0
	}
	col := ui.Column().Style(s.AlignSelf(s.Stretch), s.Align(n.align.style()), s.Gap(gap))
	if n.kind == hTableCell {
		col.Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(6, 13), s.BorderWidth(1), s.BorderColor(th.TableBorder))
	}
	if n.kind == hHeading {
		h := th.Headings[n.level-1]
		t = hText{size: th.FontSize * h.Size, weight: h.Weight, color: h.Color}
		if !t.color.IsSet() {
			t.color = th.Text
		}
		col.Role(ui.RoleHeading).Level(n.level)
		if h.Rule {
			col.Style(s.BorderWidth(0, 0, 1, 0), s.BorderColor(th.Rule), s.Padding(0, 0, th.FontSize*0.3, 0))
		}
	}
	col.Children(func() {
		for _, k := range n.kids {
			switch k.kind {
			case hRun:
				d.run(k, n.align, t)
			case hRule:
				ui.Box().Style(s.Height(1), s.Background(th.Rule), s.AlignSelf(s.Stretch))
			default:
				d.block(k, t)
			}
		}
	})
}

func (d *Doc) run(n *hNode, align hAlign, t hText) {
	lines := hLines(n.items)
	if len(lines) == 0 {
		return
	}
	ui.Column().Style(s.AlignSelf(s.Stretch), s.Align(align.style()), s.Gap(4)).Children(func() {
		for _, ln := range lines {
			d.line(ln, align, t)
		}
	})
}

func (d *Doc) line(ln []hItem, align hAlign, t hText) {
	if len(ln) == 0 {
		ui.Box().Style(s.Height(t.size * 0.8))
		return
	}
	if len(ln) == 1 && ln[0].img == nil && ln[0].href == "" {
		d.text(ln[0].text, ln[0].style, t).Style(s.TextAlign(align.style()), s.AlignSelf(s.Stretch))
		return
	}
	gap := t.size * 0.28
	ui.Row().Style(s.Wrap(true), s.Justify(align.style()), s.Align(s.Center), s.AlignSelf(s.Stretch)).Children(func() {
		for _, tk := range hTokens(ln) {
			var el ui.Element
			if tk.item.img != nil {
				el = d.image(tk.item.img, tk.item.href != "")
			} else {
				el = d.text(tk.word, tk.item.style, t)
				if tk.item.href != "" {
					el.Style(s.TextColor(d.md.Theme.Link))
				}
			}
			if href := tk.item.href; href != "" {
				el.Focusable().Role(ui.RoleLink).Tooltip(href).Style(s.Cursor(s.CursorPointer)).OnClick(func() { d.link(href) })
			}
			if tk.space {
				el.Style(s.MarginRight(gap))
			}
		}
	})
}

func (d *Doc) text(str string, st hStyle, t hText) ui.Element {
	th := d.md.Theme
	w := t.weight
	if st&hBold != 0 {
		w = max(w, s.Semibold)
	}
	el := ui.Text(str).Style(s.FontSize(t.size), s.TextColor(t.color), s.LineHeight(th.LineHeight), s.FontWeight(w))
	if st&hItalic != 0 {
		el.Style(s.Italic(true))
	}
	if st&hCode != 0 {
		el.Style(s.FontSize(t.size*th.CodeSize), s.TextColor(th.Code), s.Background(th.CodeBackground), s.Padding(0, 4), s.Radius(4))
		if th.CodeFont != "" {
			el.Style(s.Font(th.CodeFont))
		}
	}
	return el
}

func (d *Doc) image(im *hImg, link bool) ui.Element {
	dark := ui.NewMemo(func() bool { return ui.Current().Theme().Dark })
	box := ui.Box().Style(s.MaxWidth(s.Percent(100)))
	box.Children(func() {
		ui.Dynamic(func() {
			srcs := im.pick(dark.Get())
			p := d.picture(srcs)
			img, done := p.img.Get(), p.done.Get()
			switch {
			case img != nil:
				d.loaded(im, img)
			case !done:
				if (im.w > 0 || im.pct > 0) && im.h > 0 {
					el := ui.Box().Style(s.Height(im.h), s.MaxWidth(s.Percent(100)))
					if im.pct > 0 {
						el.Style(s.Width(s.Percent(im.pct)))
					} else {
						el.Style(s.Width(im.w))
					}
				}
			default:
				label := im.alt
				if label == "" && len(srcs) > 0 {
					label = path.Base(srcs[0])
				}
				col := s.Palette.TextMuted
				if link {
					col = d.md.Theme.Link
				}
				ui.Text(label).Style(s.FontSize(12), s.TextColor(col), s.Padding(2, 6), s.Background(s.Palette.Surface),
					s.Radius(6), s.SingleLine(true), s.MaxWidth(s.Percent(100)))
			}
		})
	})
	if im.pct > 0 {
		box.Style(s.Width(s.Percent(im.pct)))
	}
	return box
}

func (d *Doc) loaded(im *hImg, img ui.ImageSource) {
	el := ui.Image(func() ui.ImageSource { return img })
	el.Label(im.alt)
	el.Style(s.MaxWidth(s.Percent(100)))
	iw, ih := ui.ImageSize(img)
	ratio := float32(0)
	if iw > 0 && ih > 0 {
		ratio = iw / ih
	}
	switch {
	case im.pct > 0:
		el.Style(s.Width(s.Fill))
	case im.w > 0:
		el.Style(s.Width(im.w))
		if im.h > 0 {
			ratio = im.w / im.h
		}
	case im.h > 0 && ratio > 0:
		el.Style(s.Width(im.h * ratio))
	case iw > 0:
		el.Style(s.Width(iw))
	}
	if ratio > 0 {
		el.Style(s.Height(s.Auto), s.AspectRatio(ratio))
	}
}
