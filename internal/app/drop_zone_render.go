package app

import (
	"image"
	"image/color"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	kcell "tuios.dev/cell"

	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

func (m *OS) applyDropZone(canvas *frameCanvas, id string) {
	held := m.LiveWindowDrag()
	if !m.dropZoneShown || m.dropZone == nil || held == nil || held.ID != id {
		return
	}
	land := m.dropZone.Land
	rect := image.Rect(land.X, land.Y, land.X+land.W, land.Y+land.H)
	area := canvas.Bounds()
	if v := m.sessionView; v.on {
		rect = rect.Add(image.Pt(v.dx, v.dy))
		area = area.Intersect(v.clip)
	}
	clip := rect.Intersect(area)
	if clip.Empty() {
		return
	}
	if theme.Depth() == chromekit.Depth16 {
		drawDropRingReverse(canvas, rect, clip)
		return
	}
	look := m.dropZoneLook()
	fill := m.Settings.DropPreview != config.DropPreviewOutline
	border := dropRingBorder(&m.Settings)
	ringStyle := kcell.Style{Fg: cellconv.Color(look.ring), Bg: cellconv.Color(look.ringBg)}
	if fill {
		ringStyle.Bg = cellconv.Color(look.tint)
	}
	ring := canvas.Tab.Style(ringStyle)
	m.dropMapsAt(canvas.Tab, look)
	for y := clip.Min.Y; y < clip.Max.Y && y < canvas.H; y++ {
		row := canvas.Row(y)
		for x := clip.Min.X; x < clip.Max.X && x < len(row); x++ {
			if g := dropRingGlyph(&border, rect, x, y); g != "" {
				canvas.Set(x, y, canvas.Tab.TextCell(g, 1, ring))
				continue
			}
			if fill {
				m.washDropCell(canvas.Tab, &row[x], look)
			}
		}
	}
}

func drawDropRingReverse(canvas *frameCanvas, rect, clip image.Rectangle) {
	for y := clip.Min.Y; y < clip.Max.Y && y < canvas.H; y++ {
		row := canvas.Row(y)
		for x := clip.Min.X; x < clip.Max.X && x < len(row); x++ {
			if x == rect.Min.X || x == rect.Max.X-1 || y == rect.Min.Y || y == rect.Max.Y-1 {
				st := canvas.Tab.StyleOf(row[x].Style)
				st.Fg, st.Bg = kcell.Default, kcell.Default
				st.Attrs |= kcell.Reverse
				row[x].Style = canvas.Tab.Style(st)
			}
		}
	}
}

func dropRingBorder(s *config.Settings) lipgloss.Border {
	b := s.GetBorderForStyle()
	if b.Top == "" || b.Top == " " || b.Left == "" || b.Left == " " {
		if s.UseASCIIOnly {
			return lipgloss.ASCIIBorder()
		}
		return lipgloss.RoundedBorder()
	}
	return lipgloss.Border(b)
}

func dropRingGlyph(b *lipgloss.Border, rect image.Rectangle, x, y int) string {
	left, right := x == rect.Min.X, x == rect.Max.X-1
	top, bottom := y == rect.Min.Y, y == rect.Max.Y-1
	switch {
	case !left && !right && !top && !bottom:
		return ""
	case rect.Dx() == 1:
		return b.Left
	case rect.Dy() == 1:
		return b.Top
	case top && left:
		return b.TopLeft
	case top && right:
		return b.TopRight
	case bottom && left:
		return b.BottomLeft
	case bottom && right:
		return b.BottomRight
	case top:
		return b.Top
	case bottom:
		return b.Bottom
	}
	if left {
		return b.Left
	}
	return b.Right
}

type dropLook struct {
	key                     [6]uint32
	tint, ink, ring, ringBg color.Color
	fg, bg                  color.Color
	wash                    [dropWashSize]dropWashEntry
}

type dropWashEntry struct {
	key uint64
	out color.Color
}

const (
	dropWashBits   = 6
	dropWashSize   = 1 << dropWashBits
	dropWashProbes = 4
)

const dropWashMix = 0.85

func (m *OS) dropZoneLook() *dropLook {
	pal := theme.UIPtr()
	fg, bg := pal.Fg, pal.Surface
	if theme.CurrentThemeID() != "" {
		if f, b := theme.TerminalFg(), theme.TerminalBg(); !isNilColor(f) && !isNilColor(b) {
			fg, bg = f, b
		}
	}
	var ground color.Color
	if g := m.paneGround(); g.on() {
		ground, bg = g.bg, g.bg
		if !isNilColor(g.fg) {
			fg = g.fg
		}
	}
	key := [6]uint32{
		1<<31 | packColor8(pal.AccentTint), packColor8(pal.Accent),
		packColor8(fg), packColor8(bg), packColor8(ground), packColor8(pal.FgMute),
	}
	if l := &m.dropLook; l.key != key || isNilColor(l.tint) {
		*l = dropLook{key: key, tint: pal.AccentTint, fg: fg, bg: bg, ringBg: ground}
		l.ink = theme.ReadableAt(pal.FgMute, pal.AccentTint, theme.MarkFloor)
		ink := theme.ReadableAt(pal.Accent, pal.AccentTint, theme.MarkFloor)
		l.ring = theme.ReadableAt(ink, bg, theme.MarkFloor)
	}
	return &m.dropLook
}

func (m *OS) washDropCell(tab *kcell.Table, c *kcell.Cell, look *dropLook) {
	if c.Width == 0 {
		return
	}
	wash := &m.dropWashMap
	switch {
	case kittyCell(c):
		c.Style = m.dropTintMap.id(c.Style, func(st *kcell.Style) { st.Bg = cellconv.Color(look.tint) })
	case c.Flags == 0 && solidRune(rune(c.Rune)):
		c.Style = m.dropSolidMap.id(c.Style, func(st *kcell.Style) {
			st.Fg, st.Bg = cellconv.Color(look.tint), cellconv.Color(look.tint)
			st.Ul = kcell.Default
			st.Attrs &^= kcell.Reverse | kcell.Faint | kcell.Blink | kcell.RapidBlink | kcell.Conceal
		})
	default:
		c.Style = wash.id(c.Style, func(st *kcell.Style) {
			src := cellconv.ToColor(st.Fg)
			if st.Attrs&kcell.Reverse != 0 {
				src = cellconv.ToColor(st.Bg)
				if isNilColor(src) {
					src = look.bg
				}
			} else if isNilColor(src) {
				src = look.fg
			}
			st.Fg = cellconv.Color(m.dropWash(src, look))
			st.Bg = cellconv.Color(look.tint)
			st.Ul = kcell.Default
			st.Attrs &^= kcell.Reverse | kcell.Faint | kcell.Blink | kcell.RapidBlink | kcell.Conceal
		})
	}
}

func (m *OS) dropMapsAt(tab *kcell.Table, look *dropLook) {
	m.dropWashMap.at(tab, look.key)
	m.dropTintMap.at(tab, look.key)
	m.dropSolidMap.at(tab, look.key)
}

func solidRune(r rune) bool {
	var b [4]byte
	return solidGlyph(string(utf8.AppendRune(b[:0], r)))
}

func (m *OS) dropWash(c color.Color, look *dropLook) color.Color {
	key := 1<<63 | uint64(packColor8(c))
	home := (key * 0x9e3779b97f4a7c15) >> (64 - dropWashBits)
	slot := home
	for p := range uint64(dropWashProbes) {
		e := &look.wash[(home+p)%dropWashSize]
		if e.key == key {
			return e.out
		}
		if e.key == 0 {
			slot = (home + p) % dropWashSize
			break
		}
	}
	out := theme.ReadableAt(chromekit.MixColors(c, look.ink, dropWashMix), look.tint, theme.MarkFloor)
	look.wash[slot] = dropWashEntry{key: key, out: out}
	return out
}

func solidGlyph(s string) bool {
	if len(s) < 3 || s[0] < 0xe2 {
		return false
	}
	switch s[0] {
	case 0xe2:
		return s[1] == 0x96 && s[2] >= 0x80 && s[2] <= 0x9f
	case 0xee:
		return (s[1] == 0x82 && s[2] >= 0xb0) || (s[1] == 0x83 && s[2] <= 0x97)
	}
	return false
}
