package app

import (
	"strings"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/layout"
	"tuios.dev/ui/token"
)

func init() {
	register(Page{Name: "markdown", Order: 27, New: newMarkdownDemo})
}

var sampleMarkdown = strings.ReplaceAll(`# Release notes

tuios **0.15** brings pictures to the kit. A part shows a picture with *kitty graphics* or sixel when the terminal has them, and block glyphs when it does not. Read the [kit guide](https://tuios.dev/ui) or the [changelog](https://tuios.dev/changelog).

![The tuios mark](mark.png)

## What is new

- An §Image§ part for PNG, JPEG, GIF and WebP
- Animated pictures that play only while on screen
- A code block with line numbers and a copy button
  - It highlights with glint
  - It wraps on w
- [x] Markdown, with tables and pictures
- [ ] Video

> [!NOTE]
> An animation stops when it leaves the screen, so an idle app does not wake.

## Numbers

| Part | Decode | Memory |
| :--- | ---: | ---: |
| JPEG, 320 by 180 | 6.5 ms | 30 KB |
| PNG, 128 with alpha | 1.7 ms | 16 KB |
| GIF, 12 frames | 13.2 ms | 35 KB |

## Example

§§§go
img := &kit.Image{Data: png, Alt: "The tuios mark"}
img.Draw(f, cell.Rect{X: 2, Y: 2, W: 40, H: 12})
§§§

---

Questions go to the [discussions](https://github.com/Gaurav-Gosain/tuios/discussions).
`, "§", "`")

type markdownDemo struct {
	doc     kit.Markdown
	src     kit.Textarea
	ver     uint64
	editing bool
	split   bool
	srcR    cell.Rect
	docR    cell.Rect
	opened  string
}

func newMarkdownDemo() Demo {
	d := &markdownDemo{}
	d.doc = kit.Markdown{ID: hit.Key("gallery.markdown"), Name: "notes", Source: sampleMarkdown, Focused: true,
		Image: func(url, alt string) kit.Embed {
			if url == "mark.png" {
				return kit.Picture(&kit.Image{Data: markPNG, Alt: alt}, 6)
			}
			return nil
		}}
	d.src = kit.Textarea{ID: hit.Key("gallery.markdown.source"), SubmitKey: "ctrl+s", MinRows: 1, MaxRows: 400}
	d.src.SetValue(sampleMarkdown)
	d.src.SetCaret(0)
	d.ver = d.src.Ver()
	return d
}

func (d *markdownDemo) Draw(f *ui.Frame, r cell.Rect) {
	if v := d.src.Ver(); v != d.ver {
		d.ver = v
		d.doc.Source = d.src.Value()
	}
	area := layout.Inset(r, 1, 2, 1, 2)
	foot := cell.Rect{X: area.X, Y: area.Y + area.H - 1, W: area.W, H: 1}
	body := cell.Rect{X: area.X + 2, Y: area.Y + 1, W: area.W - 4, H: area.H - 3}
	d.split = body.W >= 100
	if !d.split && d.editing {
		d.focus(false)
	}
	d.srcR = cell.Rect{}
	d.docR = body
	if d.split {
		sw := body.W * 2 / 5
		d.srcR = cell.Rect{X: body.X, Y: body.Y, W: sw, H: body.H}
		d.docR = cell.Rect{X: body.X + sw + 3, Y: body.Y, W: body.W - sw - 3, H: body.H}
		prev := d.pane(f, d.srcR, "Source", "esc leaves", d.editing)
		d.src.Draw(f, layout.Inset(d.srcR, 3, 2, 1, 2), d.state(d.editing))
		f.Restore(prev)
	}
	prev := d.pane(f, d.docR, "Preview", "tab moves between links", !d.editing)
	d.doc.Draw(f, layout.Inset(d.docR, 3, 2, 1, 2))
	f.Restore(prev)
	note := "Edit the source on the left. The preview follows each key. Esc leaves the editor."
	switch {
	case d.opened != "":
		note = "Opened " + d.opened
	case !d.split:
		note = "Tab moves between links, enter opens one, the arrows scroll."
	}
	f.TextCut(foot.X+2, foot.Y, note, f.Style(ui.TextFaint, 0), foot.W-2)
}

func (d *markdownDemo) state(on bool) token.State {
	if on {
		return token.Focused
	}
	var st token.State
	return st
}

func (d *markdownDemo) pane(f *ui.Frame, r cell.Rect, title, hint string, on bool) ui.Ctx {
	prev := kit.Card(f, r, token.Surface)
	ts := f.Style(ui.TextMuted, 0)
	if on {
		ts = f.Style(ui.TextStrong, 0)
	}
	f.TextCut(r.X+2, r.Y+1, title, ts, r.W-4)
	if on {
		f.TextR(r.X+r.W-2, r.Y+1, hint, f.Style(ui.TextFaint, 0))
	}
	return prev
}

func (d *markdownDemo) focus(editing bool) {
	d.editing = editing && d.split
	d.doc.Focused = !d.editing
}

func (d *markdownDemo) Update(ev ui.Event) ui.Action {
	if ev.Kind == ui.MouseEvent && ev.Mouse.Action == ui.Press {
		switch {
		case inRect(d.srcR, ev.Mouse.X, ev.Mouse.Y):
			d.focus(true)
		case inRect(d.docR, ev.Mouse.X, ev.Mouse.Y):
			d.focus(false)
		}
	}
	if d.editing {
		if ev.Kind == ui.KeyEvent {
			switch {
			case ev.Is("esc"):
				d.focus(false)
				return ui.Action{Kind: ui.Handled}
			case ev.Is("ctrl+t", "ctrl+d", "ctrl+k"):
				return ui.Action{}
			case ev.Is("tab"):
				d.src.Insert("  ")
				return ui.Action{Kind: ui.Handled}
			}
		}
		if ev.Kind == ui.MouseEvent && !inRect(d.srcR, ev.Mouse.X, ev.Mouse.Y) {
			return d.doc.Update(ev)
		}
		d.opened = ""
		a := d.src.Update(ev)
		if a.Kind == ui.None {
			a.Kind = ui.Handled
		}
		return a
	}
	if ev.Kind == ui.MouseEvent && inRect(d.srcR, ev.Mouse.X, ev.Mouse.Y) {
		return d.src.Update(ev)
	}
	a := d.doc.Update(ev)
	if a.Kind == ui.Activate {
		d.opened = a.Text
	}
	return a
}
