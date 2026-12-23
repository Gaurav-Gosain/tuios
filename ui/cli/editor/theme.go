package editor

import (
	"image/color"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
	"tuios.dev/loom"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// The themes of the editor. ThemeOwn takes the colours of the terminal.
const (
	ThemeNight = "night"
	ThemeDay   = "day"
	ThemeOwn   = "own"
)

type hues struct {
	bg, ink, dim, line, on                  token.RGB
	coral, yellow, green, blue, pink, lilac token.RGB
}

var (
	night = hues{
		bg: token.Hex("#17162a"), ink: token.Hex("#f4f0ff"), dim: token.Hex("#9b95b8"), line: token.Hex("#46426a"), on: token.Hex("#17162a"),
		coral: token.Hex("#ff7a6b"), yellow: token.Hex("#ffc14d"), green: token.Hex("#56d191"), blue: token.Hex("#5aa2ff"), pink: token.Hex("#f07ccb"), lilac: token.Hex("#b19cff"),
	}
	day = hues{
		bg: token.Hex("#fbf6ec"), ink: token.Hex("#2f2719"), dim: token.Hex("#82745f"), line: token.Hex("#cfc0a8"), on: token.Hex("#ffffff"),
		coral: token.Hex("#e5483a"), yellow: token.Hex("#e09a00"), green: token.Hex("#1f9d61"), blue: token.Hex("#2b74e6"), pink: token.Hex("#cc4aa3"), lilac: token.Hex("#8566e8"),
	}
)

func ownHues(t *token.Fitted) hues {
	h := night
	if !t.Dark() {
		h = day
	}
	fam := func(f token.Family) token.RGB { return t.Shown(t.Family(f, token.Canvas, 0).Text.Color) }
	ink := t.Ink(token.Canvas, 0)
	h.bg, h.ink, h.dim = t.Shown(t.Fill(token.Canvas, 0).Bg), t.Shown(ink.Fg.Color), t.Shown(ink.Muted.Color)
	h.line = t.Shown(t.Lines(token.Canvas).Border)
	h.on = h.bg
	h.coral, h.yellow, h.green, h.blue = fam(token.Danger), fam(token.Warning), fam(token.Success), fam(token.Info)
	h.pink, h.lilac = t.Shown(t.Series(4)), t.Shown(t.Series(5))
	return h
}

func (h hues) readable(c, ground token.RGB) token.RGB {
	out := c
	for k := 0.1; k < 1 && token.Contrast(out, ground) < 4.6; k += 0.1 {
		out = token.Mix(c, h.ink, k)
	}
	return out
}

func (h hues) swatches() []token.RGB {
	return []token.RGB{h.yellow, h.coral, h.green, h.blue, h.pink}
}

func (h hues) columns() []token.RGB {
	return []token.RGB{h.lilac, h.yellow, h.green, h.pink, h.coral}
}

var swatchRoles = []string{"warning", "error", "success", "info", "series5"}

type paint struct {
	f     *ui.Frame
	h     hues
	depth token.Depth
	plain bool
	ids   map[penKey]uint16
	gen   uint32
}

type penKey struct {
	fg, bg token.RGB
	attrs  cell.Attr
}

func (p *paint) begin(f *ui.Frame, h hues) {
	gen := f.Buf.Tab.Gen()
	if p.f != f || p.h != h || p.gen != gen || p.depth != f.Depth() {
		p.f, p.h, p.gen, p.depth = f, h, gen, f.Depth()
		p.plain = f.Glyph == &ui.ASCIIGlyphs
		p.ids = map[penKey]uint16{}
	}
}

func (p *paint) pen(fg, bg token.RGB, attrs cell.Attr) uint16 {
	k := penKey{fg, bg, attrs}
	if id, ok := p.ids[k]; ok {
		return id
	}
	st := cell.Style{Fg: p.fit(fg), Bg: p.fit(bg), Attrs: attrs}
	if p.depth == token.NoColor {
		st.Fg, st.Bg = 0, 0
		if bg != p.h.bg {
			st.Attrs |= cell.Reverse
		}
	}
	id := p.f.Buf.Tab.Style(st)
	p.ids[k] = id
	return id
}

func (p *paint) fit(c token.RGB) cell.Color {
	switch p.depth {
	case token.TrueColor:
		return cell.RGB(c.R, c.G, c.B)
	case token.Color256:
		return cell.Index(token.To256(c))
	case token.NoColor:
		return cell.Default
	}
	return slot16(p.h, c)
}

func slot16(h hues, c token.RGB) cell.Color {
	dark := token.Luminance(h.bg) < 0.4
	bright := func(n uint8) cell.Color {
		if dark {
			return cell.ANSI(n + 8)
		}
		return cell.ANSI(n)
	}
	switch c {
	case h.bg, h.ink:
		return cell.Default
	case h.line:
		return cell.ANSI(8)
	case h.dim:
		if dark {
			return cell.ANSI(7)
		}
		return cell.ANSI(8)
	case h.coral:
		return bright(1)
	case h.yellow:
		return bright(3)
	case h.green:
		return bright(2)
	case h.blue:
		return bright(4)
	case h.pink, h.lilac:
		return bright(5)
	case token.RGB{R: 255, G: 255, B: 255}:
		return cell.ANSI(15)
	}
	if token.Luminance(c) > 0.4 {
		return bright(6)
	}
	return cell.ANSI(0)
}

func (p *paint) palette() *loom.Palette {
	d := loom.TrueColor
	switch p.depth {
	case token.Color256:
		d = loom.Color256
	case token.Color16:
		d = loom.Color16
	case token.NoColor:
		d = loom.ASCII
	}
	return palette(p.h, d, p.fit)
}

// Palette returns the colours of a theme of the editor, so an app that a
// person made in the editor looks the same outside of it.
func Palette(theme string, d loom.Depth) *loom.Palette {
	h := night
	if theme == ThemeDay {
		h = day
	}
	p := paint{h: h, depth: map[loom.Depth]token.Depth{loom.TrueColor: token.TrueColor, loom.Color256: token.Color256, loom.Color16: token.Color16, loom.ASCII: token.NoColor}[d]}
	return palette(h, d, p.fit)
}

func palette(h hues, d loom.Depth, fit func(token.RGB) cell.Color) *loom.Palette {
	col := func(c token.RGB) color.Color {
		v := fit(c)
		switch v >> 24 {
		case 1:
			return ansi.BasicColor(v & 15)
		case 2:
			return ansi.IndexedColor(v & 255)
		case 3:
			return color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}
		}
		return nil
	}
	lift := func(k float64) color.Color { return col(token.Mix(h.bg, h.line, k)) }
	tint := func(c token.RGB) color.Color { return col(token.Mix(h.bg, c, 0.25)) }
	if d == loom.Color16 {
		lift = func(float64) color.Color { return nil }
		tint = func(token.RGB) color.Color { return nil }
	}
	return loom.NewPalette(d, map[string]color.Color{
		"panel": col(h.bg), "canvas": lift(0.15), "surface": lift(0.35), "card": lift(0.25),
		"fg": col(h.ink), "dim": col(h.dim), "mute": col(token.Mix(h.dim, h.line, 0.4)), "edge": col(h.line), loom.RoleTrack: col(h.line),
		"accent": col(h.coral), "accent-bright": col(h.coral), loom.RolePill: col(h.on), loom.RoleCursor: lift(0.5),
		"success": col(h.green), "warning": col(h.yellow), "error": col(h.coral), "info": col(h.blue),
		"attention": col(h.yellow), "busy": col(h.blue),
		"accent-tint": tint(h.coral), "success-tint": tint(h.green), "warning-tint": tint(h.yellow), "error-tint": tint(h.coral),
		"series1": col(h.coral), "series2": col(h.yellow), "series3": col(h.green), "series4": col(h.blue), "series5": col(h.pink), "series6": col(h.lilac),
	}).Exact()
}

func (p *paint) text(x, y int, s string, fg token.RGB, bold bool) int {
	return p.over(x, y, s, fg, p.h.bg, bold)
}

func (p *paint) over(x, y int, s string, fg, bg token.RGB, bold bool) int {
	var a cell.Attr
	if bold {
		a = cell.Bold
	}
	if x >= p.f.Buf.W || y < 0 || y >= p.f.Buf.H {
		return 0
	}
	return p.f.Text(x, y, s, p.pen(fg, bg, a), max(p.f.Buf.W-x, 0))
}

func (p *paint) center(x, y, w int, s string, fg token.RGB, bold bool) {
	n := ui.Width(s)
	p.text(x+max(w-n, 0)/2, y, s, fg, bold)
}

func (p *paint) fill(r cell.Rect) {
	p.f.Fill(r.Intersect(p.f.Rect()), p.pen(p.h.ink, p.h.bg, 0))
}

func (p *paint) set(x, y int, r rune, fg token.RGB) {
	if x < 0 || y < 0 || x >= p.f.Buf.W || y >= p.f.Buf.H {
		return
	}
	p.f.Set(x, y, r, p.pen(fg, p.h.bg, 0))
}

type lineSet struct{ h, v, tl, tr, bl, br rune }

var (
	solidLine = lineSet{'─', '│', '╭', '╮', '╰', '╯'}
	dashLine  = lineSet{'╌', '╎', '╭', '╮', '╰', '╯'}
	asciiLine = lineSet{'-', '|', '+', '+', '+', '+'}
)

func (p *paint) box(r cell.Rect, c token.RGB, title string, ink token.RGB, l lineSet) {
	if r.W < 2 || r.H < 2 {
		return
	}
	if p.plain {
		l = asciiLine
	}
	x1, y1 := r.X+r.W-1, r.Y+r.H-1
	for x := r.X + 1; x < x1; x++ {
		p.set(x, r.Y, l.h, c)
		p.set(x, y1, l.h, c)
	}
	for y := r.Y + 1; y < y1; y++ {
		p.set(r.X, y, l.v, c)
		p.set(x1, y, l.v, c)
	}
	p.set(r.X, r.Y, l.tl, c)
	p.set(x1, r.Y, l.tr, c)
	p.set(r.X, y1, l.bl, c)
	p.set(x1, y1, l.br, c)
	if title != "" && r.W > 8 {
		t := cut(title, r.W-6)
		p.text(r.X+2, r.Y, " "+t+" ", ink, true)
	}
}

func (p *paint) pill(x, y int, s string, bg, fg token.RGB) int {
	return p.pillOn(x, y, s, bg, fg, p.h.bg)
}

func (p *paint) pillOn(x, y int, s string, bg, fg, ground token.RGB) int {
	if fg == p.h.on && token.Contrast(fg, bg) < 3 {
		fg = p.h.ink
	}
	st := p.pen(bg, ground, 0)
	p.f.Set(x, y, p.f.Glyph.CapL, st)
	n := p.over(x+1, y, s, fg, bg, true)
	p.f.Set(x+1+n, y, p.f.Glyph.CapR, st)
	return n + 2
}

func (p *paint) dot() rune {
	if p.plain {
		return 'o'
	}
	return '●'
}

func cut(s string, n int) string {
	if ui.Width(s) <= n {
		return s
	}
	out, w := "", 0
	for _, r := range s {
		k := ui.Width(string(r))
		if w+k > n-1 {
			break
		}
		out, w = out+string(r), w+k
	}
	return out + "…"
}
