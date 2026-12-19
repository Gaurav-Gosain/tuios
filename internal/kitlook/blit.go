package kitlook

import (
	"image/color"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
)

// FlagBeneath marks a cell of a blitted kit frame whose background is
// whatever is under the frame, such as the lower half of a lip. The
// compositor fills it from the cell it covers and clears the flag.
const FlagBeneath uint8 = 1 << 7

// Blitter copies kit cells into a buffer on another table. It keeps the id
// of each style and cluster it has moved, so a warm copy neither allocates
// nor interns.
type Blitter struct {
	from, to       *cell.Table
	fromGen, toGen uint32
	styles         []uint16
	clusters       map[uint32]uint32
}

func (b *Blitter) use(from, to *cell.Table) {
	if b.from == from && b.to == to && b.fromGen == from.Gen() && b.toGen == to.Gen() {
		return
	}
	b.from, b.to, b.fromGen, b.toGen = from, to, from.Gen(), to.Gen()
	clear(b.styles)
	clear(b.clusters)
}

func (b *Blitter) style(id uint16) uint16 {
	if id == 0 || b.from == b.to {
		return id
	}
	if int(id) >= len(b.styles) {
		b.styles = append(b.styles, make([]uint16, int(id)+64-len(b.styles))...)
	}
	if v := b.styles[id]; v != 0 {
		return v - 1
	}
	st := b.from.StyleOf(id)
	if st.Link != 0 {
		l := b.from.LinkOf(st.Link)
		st.Link = b.to.Link(l.URI, l.ID)
	}
	v := b.to.Style(st)
	b.styles[id] = v + 1
	return v
}

func (b *Blitter) cluster(id uint32) uint32 {
	if b.from == b.to {
		return id
	}
	if v, ok := b.clusters[id]; ok {
		return v
	}
	if b.clusters == nil {
		b.clusters = make(map[uint32]uint32, 16)
	}
	v := b.to.Cluster(b.from.ClusterOf(id))
	b.clusters[id] = v
	return v
}

// Blit copies src into dst with its top left corner at x, y. Cells that fall
// outside dst are dropped. A cell with a zero rune is clear: it becomes the
// zero cell, so the compositor keeps what is under it. A lip half block on
// the default background takes FlagBeneath.
func (b *Blitter) Blit(dst *cell.Buffer, x, y int, src *cell.Buffer) {
	b.use(src.Tab, dst.Tab)
	for row := range src.H {
		ly := y + row
		if ly < 0 || ly >= dst.H {
			continue
		}
		line := dst.Row(ly)
		for col, c := range src.Row(row) {
			lx := x + col
			if lx < 0 || lx >= len(line) {
				continue
			}
			switch {
			case c.Width == 0:
				line[lx] = cell.Cell{Style: b.style(c.Style)}
				continue
			case c.Rune == 0 && c.Flags == 0:
				line[lx] = cell.Cell{}
				continue
			}
			lip := (c.Rune == '▀' || c.Rune == '▄') && c.Flags == 0 && b.from.StyleOf(c.Style).Bg == cell.Default
			if c.Flags&cell.FlagCluster != 0 {
				c.Rune = b.cluster(c.Rune)
			}
			c.Style = b.style(c.Style)
			if lip {
				c.Flags |= FlagBeneath
			}
			line[lx] = c
		}
		dst.Touch(ly)
	}
}

// CellColor converts a chrome colour to a cell colour. A colour with no
// alpha, or none at all, is the terminal default.
func CellColor(c color.Color) cell.Color {
	switch v := c.(type) {
	case nil:
		return cell.Default
	case ansi.BasicColor:
		return cell.ANSI(uint8(v))
	case ansi.IndexedColor:
		return cell.Index(uint8(v))
	}
	r, g, b, a := c.RGBA()
	if a == 0 {
		return cell.Default
	}
	return cell.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// Color converts a cell colour to the colour the compositor draws.
func Color(c cell.Color) color.Color { return cellconv.ToColor(c) }
