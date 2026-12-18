package app

import (
	"image/color"

	uv "github.com/charmbracelet/ultraviolet"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type paneDimKey struct {
	t      float64
	text   bool
	fg, bg uint32
	pal    [16]uint32
	hasPal bool
}

type dimCells struct {
	key     paneDimKey
	tab     *kcell.Table
	gen     uint32
	ids     []uint32
	memo    blendMemo
	fg, bg  color.Color
	pal     *[16]color.Color
	t       float64
	text    bool
	scratch uv.Cell
}

func dimColorKey(c color.Color) uint32 {
	if isNilColor(c) {
		return 0
	}
	return 1<<24 | packColor8(c)
}

func (m *OS) paneDimParams(dim int) (fg, bg color.Color, pal *[16]color.Color, t float64, text bool) {
	fg, bg, pal = m.paneDimGround()
	t = float64(dim) / 100
	text = m.Settings.DimForeground
	if m.windowModeIndicator("tint") && theme.Depth() == chromekit.Depth16 {
		fg, bg, pal = nil, nil, nil
		text = true
	}
	return fg, bg, pal, t, text
}

func (p *dimCells) set(tab *kcell.Table, fg, bg color.Color, pal *[16]color.Color, t float64, text bool) bool {
	k := paneDimKey{t: t, text: text, fg: dimColorKey(fg), bg: dimColorKey(bg), hasPal: pal != nil}
	if pal != nil {
		for i, c := range pal {
			k.pal[i] = dimColorKey(c)
		}
	}
	if k == p.key && p.tab == tab && p.gen == tab.Gen() {
		return false
	}
	p.key, p.tab, p.gen = k, tab, tab.Gen()
	p.fg, p.bg, p.pal, p.t, p.text = fg, bg, pal, t, text
	clear(p.ids)
	return true
}

func (p *dimCells) style(id uint16) uint16 {
	if int(id) < len(p.ids) {
		if v := p.ids[id]; v != 0 {
			return uint16(v - 1)
		}
	} else {
		n := max(p.tab.Styles(), int(id)+1)
		p.ids = append(p.ids, make([]uint32, n-len(p.ids))...)
	}
	st := p.tab.StyleOf(id)
	src := uv.Cell{Content: " ", Width: 1, Style: uv.Style{
		Fg:             cellconv.ToColor(st.Fg),
		Bg:             cellconv.ToColor(st.Bg),
		UnderlineColor: cellconv.ToColor(st.Ul),
		Attrs:          uint8(st.Attrs),
		Underline:      uv.Underline(st.Underline),
	}}
	out := dimCell(&p.scratch, &src, p.fg, p.bg, p.pal, p.t, p.text, &p.memo)
	cs := uvStyle(&out.Style)
	cs.Link = st.Link
	v := p.tab.Style(cs)
	p.ids[id] = uint32(v) + 1
	return v
}

func (p *dimCells) applyExcept(row []kcell.Cell, skip []bool) {
	for x := range row {
		c := &row[x]
		if skip[x] || c.Flags&kcell.FlagPlaceholder != 0 || (c.Flags == 0 && c.Rune == kittyPlaceholderRune) {
			continue
		}
		c.Style = p.style(c.Style)
	}
}

func (p *dimCells) apply(row []kcell.Cell) {
	for x := range row {
		c := &row[x]
		if c.Flags&kcell.FlagPlaceholder != 0 || (c.Flags == 0 && c.Rune == kittyPlaceholderRune) {
			continue
		}
		c.Style = p.style(c.Style)
	}
}
