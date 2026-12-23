package editor

import (
	"math"

	"tuios.dev/cell"
	"tuios.dev/plot"
	"tuios.dev/ui/token"
)

type art struct {
	w, h int
	px   []token.RGB
	on   []bool
}

func newArt(w, rows int) *art {
	return &art{w: w, h: rows * 2, px: make([]token.RGB, w*rows*2), on: make([]bool, w*rows*2)}
}

func (a *art) dotAt(x, y int, c token.RGB) {
	if x >= 0 && y >= 0 && x < a.w && y < a.h {
		a.px[y*a.w+x], a.on[y*a.w+x] = c, true
	}
}

func (a *art) rect(x, y, w, h int, c token.RGB) {
	for j := range h {
		for i := range w {
			a.dotAt(x+i, y+j, c)
		}
	}
}

func (a *art) ring(cx, cy, r, hole, from, to float64, c token.RGB) {
	for y := range a.h {
		for x := range a.w {
			hits := 0
			for _, u := range [...]float64{0.17, 0.5, 0.83} {
				for _, v := range [...]float64{0.17, 0.5, 0.83} {
					dx, dy := float64(x)+u-cx, float64(y)+v-cy
					d := math.Hypot(dx, dy)
					turn := math.Mod(math.Atan2(dx, -dy)/(2*math.Pi)+1, 1)
					if d >= hole && d <= r && turn >= from && turn <= to {
						hits++
					}
				}
			}
			if hits >= 5 {
				a.dotAt(x, y, c)
			}
		}
	}
}

func (a *art) sprite(x, y int, rows []string, pal map[byte]token.RGB) {
	for j, row := range rows {
		for i := range len(row) {
			if c, ok := pal[row[i]]; ok {
				a.dotAt(x+i, y+j, c)
			}
		}
	}
}

func (a *art) draw(p *paint, x0, y0 int) {
	for y := 0; y < a.h; y += 2 {
		for x := range a.w {
			top, bot := a.on[y*a.w+x], a.on[(y+1)*a.w+x]
			ct, cb := a.px[y*a.w+x], a.px[(y+1)*a.w+x]
			var r rune
			fg, bg := ct, p.h.bg
			switch {
			case top && bot && ct == cb:
				r = '█'
			case top && bot:
				r, bg = '▀', cb
			case top:
				r = '▀'
			case bot:
				r, fg = '▄', cb
			default:
				continue
			}
			if p.plain {
				r, bg = '#', p.h.bg
			}
			if x0+x < p.f.Buf.W && y0+y/2 < p.f.Buf.H {
				p.f.Set(x0+x, y0+y/2, r, p.pen(fg, bg, 0))
			}
		}
	}
}

func (p *paint) digits(x, y int, s string, c token.RGB) {
	if p.plain {
		p.text(x, y+1, s, c, true)
		return
	}
	g := plot.Digits{Text: s}.DrawTo(nil, plot.Braille)
	for j := range g.H {
		for i := range g.W {
			if t := g.At(i, j).Text; t != "" {
				p.text(x+i, y+j, t, c, false)
			}
		}
	}
}

func (p *paint) picture(name string, x, y int) {
	h, a := p.h, newArt(12, 4)
	switch name {
	case "Number":
		p.digits(x+1, y+1, "128", h.coral)
	case "Bars":
		for i, v := range []int{3, 5, 4, 6} {
			a.rect(i*3, 7-v, 2, v, []token.RGB{h.blue, h.green, h.yellow, h.coral}[i])
		}
	case "Ring":
		a.ring(6, 3.5, 3.9, 2.1, 0, 1, h.line)
		a.ring(6, 3.5, 3.9, 2.1, 0, 0.7, h.green)
	case "List":
		for i, c := range []token.RGB{h.green, h.yellow, h.blue} {
			a.rect(1, 1+i*2, 2, 1, c)
			a.rect(4, 1+i*2, []int{7, 5, 6}[i], 1, h.dim)
		}
	case "Table":
		for r := range 3 {
			for c := range 3 {
				ink := h.line
				if r == 0 {
					ink = h.blue
				}
				a.rect(c*4, 1+r*2, 3, 1, ink)
			}
		}
	case "Button":
		p.pill(x+2, y+1, "  Go  ", h.coral, h.on)
	case "Switch":
		p.pill(x+2, y+1, "      ", h.green, h.on)
		p.over(x+7, y+1, string(p.dot()), token.RGB{R: 255, G: 255, B: 255}, h.green, false)
	case "Checkbox":
		p.text(x+2, y+1, string(p.f.Glyph.Check)+" Done", h.green, true)
	case "Text box":
		p.text(x, y, "Milk", h.ink, true)
		p.over(x+4, y, " ", h.ink, h.ink, false)
		p.text(x, y+2, string(p.f.Glyph.Check)+" Bread", h.green, false)
		p.text(x, y+3, string(p.f.Glyph.Box)+" Apples", h.dim, false)
	case "Words":
		p.text(x+3, y+1, "Hello!", h.ink, true)
	case "Picture":
		a.rect(0, 1, 12, 6, token.Hex("#7cc8ff"))
		a.rect(8, 2, 2, 1, token.Hex("#ffe07a"))
		for i, n := range []int{1, 2, 2, 3, 4, 3, 2, 1, 1, 2, 1, 1} {
			a.rect(i, 7-n, 1, n, token.Hex("#3fae74"))
		}
	case "Level":
		a.rect(0, 3, 12, 2, h.line)
		a.rect(0, 3, 8, 2, h.pink)
	}
	a.draw(p, x, y)
}

func (p *paint) tile(r cell.Rect, name string, hot bool) {
	edge := p.h.line
	if hot {
		edge = p.h.green
	}
	p.fill(r)
	p.box(r, edge, name, p.h.ink, solidLine)
	p.picture(name, r.X+(r.W-12)/2, r.Y+1)
}

var tilly = []string{
	"...a......a...", "...p......p...", "..pppppppppp..", ".pppppppppppp.", "ppkkkkkkkkkkpp", "ppkcckkkkcckpp",
	"ppkcckkkkcckpp", "ppkkkkkkkkkkpp", "ppkkkwwwwkkkpp", "ppkkkkkkkkkkpp", ".pppppppppppp.", "...pp....pp...",
}

func (p *paint) tilly(x, y int) {
	a := newArt(14, 6)
	a.sprite(0, 0, tilly, map[byte]token.RGB{'p': p.h.lilac, 'k': p.h.on, 'c': token.Hex("#7de3ff"), 'w': token.Hex("#ffd36b"), 'a': token.Hex("#ffd36b")})
	a.draw(p, x, y)
}

func (p *paint) ideaPicture(name string, r cell.Rect) {
	h, a := p.h, newArt(r.W-2, r.H-3)
	b := a.h
	if b >= 18 {
		b -= 1
	}
	switch name {
	case "My shop":
		x := (a.w - 31) / 2
		for j, v := range []int{4, 7, 10, 14, 9, 6, 8, 5} {
			c := h.yellow
			if j == 3 {
				c = h.coral
			}
			a.rect(x+j*4, b-v, 3, v, c)
		}
	case "My day":
		a.ring(9, float64(b)-7, 5, 0, 0, 1, h.yellow)
		for j, s := range []string{"Water plants", "Call mum", "Buy milk"} {
			mark, c, ink := "✓", h.green, h.dim
			if j == 2 {
				mark, c, ink = "○", h.dim, h.ink
			}
			p.text(r.X+20, r.Y+3+j*2, mark, c, true)
			p.text(r.X+23, r.Y+3+j*2, s, ink, false)
		}
	case "My computer":
		a.ring(11, float64(b)-7, 7, 4, 0, 1, h.line)
		a.ring(11, float64(b)-7, 7, 4, 0, 0.62, h.coral)
		p.digits(r.X+24, r.Y+5, "62%", h.coral)
	case "Quiz night":
		p.text(r.X+3, r.Y+2, "Which planet has the most moons?", h.ink, false)
		for j, q := range []string{"     Mars      ", "    Saturn     ", "     Venus     ", "     Earth     "} {
			p.pill(r.X+3+(j%2)*19, r.Y+5+(j/2)*2, q, []token.RGB{h.coral, h.blue, h.yellow, h.green}[j], h.on)
		}
	case "My garden":
		for j, v := range []int{8, 12, 7, 10} {
			x := 5 + j*9
			a.rect(x+1, b-v, 1, v, h.green)
			a.rect(x+2, b-3, 1, 1, h.green)
			a.rect(x, b-4, 1, 1, h.green)
			a.sprite(x-1, b-v-2, []string{"..f..", ".fff.", "ffwff", ".fff."},
				map[byte]token.RGB{'f': []token.RGB{h.pink, h.yellow, h.coral, h.blue}[j], 'w': {R: 255, G: 255, B: 255}})
		}
	default:
		a.rect(a.w/2-3, b-9, 6, 2, h.dim)
		a.rect(a.w/2-1, b-11, 2, 6, h.dim)
	}
	a.draw(p, r.X+1, r.Y+1)
}
