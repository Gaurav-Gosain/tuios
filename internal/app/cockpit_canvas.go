package app

import (
	"image/color"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/charmbracelet/x/ansi"
)

type ckCanvas struct {
	w, h int
	tab  *kcell.Table
	buf  *kcell.Buffer
	tmp  *kcell.Buffer
	line cellconv.Renderer
	out  []byte
}

const ckMaxStyles = 8192

type ckSeg struct {
	t      string
	fg, bg color.Color
	attrs  uint8
	source bool
	link   string
}

const (
	ckBold   = uint8(kcell.Bold)
	ckItalic = uint8(kcell.Italic)
	ckStrike = uint8(kcell.Strikethrough)
)

func (c *ckCanvas) reset(w, h int, bg color.Color) *ckCanvas {
	if c == nil {
		c = &ckCanvas{}
	}
	if c.tab == nil {
		c.tab = kcell.NewTable()
	}
	if c.tab.Full() || c.tab.Styles() > ckMaxStyles {
		c.tab.Reset()
	}
	if c.buf == nil || c.w != w || c.h != h {
		c.w, c.h = w, h
		c.buf, c.tmp = kcell.NewBuffer(w, h, c.tab), kcell.NewBuffer(w, 1, c.tab)
	}
	c.fill(0, 0, w, h, bg)
	return c
}

var ckASCII = func() (t [128]string) {
	for i := 32; i < 127; i++ {
		t[i] = string(rune(i))
	}
	return t
}()

func ckColor(c color.Color) color.Color {
	if noColor(c) {
		return nil
	}
	return c
}

func (c *ckCanvas) fill(x, y, w, h int, bg color.Color) {
	cell := kcell.BlankStyle(c.tab.Style(kcell.Style{Bg: cellconv.Color(ckColor(bg))}))
	for j := max(y, 0); j < min(y+h, c.h); j++ {
		line := c.buf.Row(j)
		for i := max(x, 0); i < min(x+w, c.w); i++ {
			line[i] = cell
		}
	}
}

func (c *ckCanvas) text(x, y, limit int, segs ...ckSeg) int {
	if limit <= 0 || limit > c.w {
		limit = c.w
	}
	if y < 0 || y >= c.h {
		return x
	}
	for _, s := range segs {
		fg, bg := ckColor(s.fg), ckColor(s.bg)
		for _, r := range s.t {
			var cl string
			w := 1
			switch {
			case r < 0x20 || r == 0x7f || r >= 0x80 && r < 0xa0:
				continue
			case r < 0x80:
				cl = ckASCII[r]
			default:
				cl = string(r)
				w = ansi.StringWidth(cl)
			}
			if w == 0 {
				if x > 0 && x <= limit && x-1 < c.w {
					prev := &c.buf.Row(y)[x-1]
					*prev = c.tab.TextCell(c.tab.Text(*prev)+cl, int(prev.Width), prev.Style)
				}
				continue
			}
			if x+w > limit {
				return x
			}
			if x >= 0 {
				line := c.buf.Row(y)
				st := kcell.Style{Fg: cellconv.Color(fg), Bg: cellconv.Color(bg), Attrs: kcell.Attr(s.attrs)}
				if bg == nil && x < c.w {
					st.Bg = c.tab.StyleOf(line[x].Style).Bg
				}
				if s.link != "" {
					st.Underline = kcell.SingleUnderline
					st.Link = c.tab.Link(s.link, "")
				}
				line[x] = c.tab.TextCell(cl, w, c.tab.Style(st))
				for k := 1; k < w && x+k < c.w; k++ {
					line[x+k] = kcell.Cell{}
				}
			}
			x += w
		}
	}
	return x
}

func (c *ckCanvas) cluster(x, y int, s string, fg color.Color) bool {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return false
	}
	cell := &c.buf.Row(y)[x]
	*cell = c.tab.TextCell(s, 1, c.tab.Style(kcell.Style{Fg: cellconv.Color(fg), Bg: c.tab.StyleOf(cell.Style).Bg}))
	return true
}

func (c *ckCanvas) textR(right, y int, segs ...ckSeg) int {
	x := right - ckWidth(segs...)
	c.text(x, y, right, segs...)
	return x
}

func (c *ckCanvas) draw(x, y, w int, s string) {
	if y < 0 || y >= c.h || w <= 0 {
		return
	}
	w = min(w, c.w)
	tmp := c.tmp
	tmp.Resize(w, 1)
	tmp.Clear()
	tmp.Parse(0, 0, s, 0)
	src := tmp.Row(0)
	for i := 0; i < w && x+i < c.w; i++ {
		if x+i < 0 {
			continue
		}
		cp := src[i]
		if cp.Width == 0 {
			if i == 0 || x+i-1 < 0 {
				c.buf.Set(x+i, y, kcell.BlankStyle(cp.Style))
			}
			continue
		}
		if st := c.tab.StyleOf(cp.Style); st.Bg.IsDefault() {
			if bg := c.tab.StyleOf(c.buf.Row(y)[x+i].Style).Bg; !bg.IsDefault() {
				st.Bg = bg
				cp.Style = c.tab.Style(st)
			}
		}
		c.buf.Set(x+i, y, cp)
	}
}

func (c *ckCanvas) hline(x, y, w int, glyph string, fg color.Color) {
	if w > 0 {
		c.text(x, y, x+w, ckSeg{t: strings.Repeat(glyph, w), fg: fg})
	}
}

func (c *ckCanvas) mark(pal chromekit.Palette, x, y, w, h int, st chromekit.RowState) {
	if fn := pal.MarkCell(st); fn != nil {
		c.restyle(x, y, w, h, fn)
	}
}

func (c *ckCanvas) restyle(x, y, w, h int, fn func(text string, s *kcell.Style)) {
	for j := max(y, 0); j < min(y+h, c.h); j++ {
		line := c.buf.Row(j)
		for i := max(x, 0); i < min(x+w, c.w); i++ {
			if cell := &line[i]; cell.Width > 0 {
				st := c.tab.StyleOf(cell.Style)
				fn(c.tab.Text(*cell), &st)
				cell.Style = c.tab.Style(st)
			}
		}
	}
}

func (c *ckCanvas) render() string {
	out := c.out[:0]
	for y := 0; y < c.h; y++ {
		if y > 0 {
			out = append(out, '\n')
		}
		out = c.line.AppendLine(out, c.tab, c.buf.Row(y))
	}
	c.out = out
	return string(out)
}

func ckWidth(segs ...ckSeg) int {
	n := 0
	for _, s := range segs {
		n += ansi.StringWidth(s.t)
	}
	return n
}

func ckTrunc(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= n {
		return s
	}
	return ansi.Truncate(s, n, chromekit.Ellipsis())
}

func ckPad(s string, n int) string {
	s = ckTrunc(s, n)
	if w := ansi.StringWidth(s); w < n {
		s += strings.Repeat(" ", n-w)
	}
	return s
}
