package plot

import (
	"unicode/utf8"

	"tuios.dev/cell"
)

// Styler gives the style id of a cell drawn in role fg on role bg, bold or
// not, in the table of the buffer a grid paints into. bg is None for a cell
// with no background of its own. A host keeps the ids it hands out, so a
// warm Styler does not allocate.
type Styler interface {
	Style(fg, bg Role, bold bool) uint16
}

// Paint writes the grid into b with its top left at x, y, and clips it to
// b. A blank cell with no background is left as it is, so the chart shows
// the ground under it. A text cell with no role is drawn in Fg.
func (g *Grid) Paint(b *cell.Buffer, x, y int, s Styler) {
	if g == nil || b == nil || s == nil {
		return
	}
	var lastFg, lastBg Role
	var lastBold, lastOK bool
	var lastSt uint16
	for gy := range g.H {
		by := y + gy
		if by < 0 || by >= b.H {
			continue
		}
		for gx, c := range g.Cells[gy*g.W : (gy+1)*g.W] {
			if c.Width == 0 || c.Text == "" && c.Bg == None {
				continue
			}
			bx := x + gx
			if bx < 0 || bx+int(c.Width) > b.W {
				continue
			}
			fg := c.Role
			if fg == None {
				fg = Fg
			}
			var st uint16
			if lastOK && lastFg == fg && lastBg == c.Bg && lastBold == c.Bold {
				st = lastSt
			} else {
				st = s.Style(fg, c.Bg, c.Bold)
				lastFg, lastBg, lastBold, lastSt, lastOK = fg, c.Bg, c.Bold, st, true
			}
			b.Set(bx, by, cellOf(b.Tab, c, st))
		}
	}
}

func cellOf(tab *cell.Table, c Cell, st uint16) cell.Cell {
	out := cell.Cell{Rune: ' ', Style: st, Width: c.Width}
	if c.Text == "" {
		out.Width = 1
		return out
	}
	r, n := utf8.DecodeRuneInString(c.Text)
	if n == len(c.Text) && r != utf8.RuneError {
		out.Rune = uint32(r)
		return out
	}
	out.Rune = tab.Cluster(c.Text)
	out.Flags = cell.FlagCluster
	return out
}

// Palette is a Styler for a host with no theme of its own: a colour for
// each role, interned in Tab once. Faded roles take the colour of their
// base role.
type Palette struct {
	Tab *cell.Table
	// Color is the colour of a role. Nil means ANSI.
	Color func(Role) cell.Color

	ids map[paletteKey]uint16
	gen uint32
}

type paletteKey struct {
	fg, bg Role
	bold   bool
}

// Style implements Styler.
func (p *Palette) Style(fg, bg Role, bold bool) uint16 {
	if p.ids == nil || p.gen != p.Tab.Gen() {
		p.ids = make(map[paletteKey]uint16, 32)
		p.gen = p.Tab.Gen()
	}
	k := paletteKey{fg, bg, bold}
	if id, ok := p.ids[k]; ok {
		return id
	}
	color := p.Color
	if color == nil {
		color = ANSI
	}
	st := cell.Style{Fg: color(fg)}
	if bg != None {
		st.Bg = color(bg)
	}
	if bold {
		st.Attrs = cell.Bold
	}
	id := p.Tab.Style(st)
	p.ids[k] = id
	return id
}

var ansiSlots = map[Role]uint8{
	Fg: 15, Dim: 7, Mute: 8, Edge: 8, Track: 8,
	Accent: 5, AccentBright: 13,
	Success: 10, Error: 9, Warning: 11, Info: 12,
	Series1: 13, Series2: 12, Series3: 10, Series4: 11, Series5: 9, Series6: 14,
	Heat1: 4, Heat2: 12, Heat3: 6, Heat4: 5, Heat5: 13,
}

// ANSI is the colour of a role in the 16 ANSI colours, or the default
// colour for a role it does not know. A fade of a bright colour takes its
// normal slot.
func ANSI(r Role) cell.Color {
	base, k := r.Faded()
	n, ok := ansiSlots[base]
	if !ok {
		return cell.Default
	}
	if k >= 1 && n >= 9 && n <= 14 {
		n -= 8
	}
	return cell.ANSI(n)
}
