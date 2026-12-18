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

tuios **0.15** brings pictures to the kit. A part shows a picture with
*kitty graphics* or sixel when the terminal has them, and block glyphs when
it does not. Read the [kit guide](https://tuios.dev/ui) or the
[changelog](https://tuios.dev/changelog).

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
	doc    kit.Markdown
	opened string
}

func newMarkdownDemo() Demo {
	d := &markdownDemo{}
	d.doc = kit.Markdown{ID: hit.Key("gallery.markdown"), Name: "notes", Source: sampleMarkdown, Focused: true, MaxImageRows: 8,
		Image: func(url, alt string) *kit.Image {
			if url == "mark.png" {
				return &kit.Image{Data: markPNG, Alt: alt}
			}
			return nil
		}}
	return d
}

func (d *markdownDemo) Draw(f *ui.Frame, r cell.Rect) {
	area := layout.Inset(r, 1, 2, 1, 2)
	foot := cell.Rect{X: area.X, Y: area.Y + area.H - 1, W: area.W, H: 1}
	card := cell.Rect{X: area.X + 2, Y: area.Y + 1, W: min(area.W-4, 96), H: area.H - 3}
	prev := kit.Card(f, card, token.Surface)
	d.doc.Draw(f, layout.Inset(card, 1, 2, 1, 2))
	f.Restore(prev)
	note := "tab moves between links, enter opens one, the arrows scroll."
	if d.opened != "" {
		note = "Opened " + d.opened
	}
	f.TextCut(foot.X+2, foot.Y, note, f.Style(ui.TextFaint, 0), foot.W-2)
}

func (d *markdownDemo) Update(ev ui.Event) ui.Action {
	a := d.doc.Update(ev)
	if a.Kind == ui.Activate {
		d.opened = a.Text
	}
	return a
}
