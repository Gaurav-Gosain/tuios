package vt

import (
	"image/color"
	"reflect"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

type cell struct {
	r     uint32
	style uint16
	w     uint8
	flags uint8
}

const (
	cellGrapheme uint8 = 1 << iota
	cellNoText
)

const runeBias = ' '

const (
	maxCellStyles   = 1 << 16
	maxCellClusters = 1 << 20
	maxRuneStrings  = 4096
)

func (c cell) blank() bool { return c == cell{} }

func (c cell) width() int { return int(c.w ^ 1) }

func (c cell) plainASCII() bool { return c.r < utf8.RuneSelf && c == cell{r: c.r} }

func (c cell) sameStyleASCII(id uint16) bool {
	return c.r < utf8.RuneSelf && c == cell{r: c.r, style: id}
}

func (c cell) spacer() bool { return c.w == 1 && c.flags&cellNoText != 0 }

type cellTables struct {
	styles   []cellStyle
	styleIdx map[styleKey]uint16
	colors   map[color.Color]uint32

	clusters   []string
	clusterIdx map[string]uint32

	runes map[rune]string
}

type cellStyle struct {
	style  uv.Style
	link   uv.Link
	packed packedStyle
	fixed  bool
}

func newCellStyle(st *uv.Style, l *uv.Link) cellStyle {
	s := cellStyle{style: *st, link: *l}
	fg, ok1 := packFixedColor(st.Fg)
	bg, ok2 := packFixedColor(st.Bg)
	ul, ok3 := packFixedColor(st.UnderlineColor)
	s.packed = packedStyle{fg: fg, bg: bg, ul: ul, attrs: st.Attrs, underline: uint8(st.Underline)}
	s.fixed = ok1 && ok2 && ok3
	return s
}

type styleKey struct {
	fg, bg, ul uint32
	underline  uint8
	attrs      uint8
	url        string
	params     string
}

func plainStyle(st *uv.Style, l *uv.Link) bool {
	return st.Fg == nil && st.Bg == nil && st.UnderlineColor == nil &&
		st.Underline == 0 && st.Attrs == 0 && l.URL == "" && l.Params == ""
}

func (t *cellTables) encode(c *uv.Cell) (cell, bool) {
	if c.Width < 0 || c.Width > 0xff {
		return cell{}, false
	}
	out := cell{w: uint8(c.Width) ^ 1}
	if c.Content == "" {
		out.flags = cellNoText
	} else if r, size := utf8.DecodeRuneInString(c.Content); size == len(c.Content) && (r != utf8.RuneError || size > 1) {
		out.r = uint32(r) ^ runeBias
	} else {
		id, ok := t.clusterID(c.Content)
		if !ok {
			return cell{}, false
		}
		out.r, out.flags = id, cellGrapheme
	}
	id, ok := t.styleID(&c.Style, &c.Link)
	if !ok {
		return cell{}, false
	}
	out.style = id
	return out, true
}

func (t *cellTables) decode(c cell) uv.Cell {
	out := uv.Cell{Width: c.width()}
	switch {
	case c.flags&cellNoText != 0:
	case c.flags&cellGrapheme != 0:
		out.Content = t.clusters[c.r]
	default:
		out.Content = t.runeString(rune(c.r ^ runeBias))
	}
	if c.style != 0 {
		s := &t.styles[c.style]
		out.Style, out.Link = s.style, s.link
	}
	return out
}

func (t *cellTables) runeString(r rune) string {
	if r >= 0 && r < utf8.RuneSelf {
		return asciiStr[r]
	}
	if r >= symbolFirst && r < symbolEnd {
		i := int(r-symbolFirst) * 3
		return symbolStr[i : i+3]
	}
	if s, ok := t.runes[r]; ok {
		return s
	}
	s := string(r)
	if len(t.runes) < maxRuneStrings {
		if t.runes == nil {
			t.runes = make(map[rune]string)
		}
		t.runes[r] = s
	}
	return s
}

func (t *cellTables) clusterID(s string) (uint32, bool) {
	if id, ok := t.clusterIdx[s]; ok {
		return id, true
	}
	if len(t.clusters) >= maxCellClusters {
		return 0, false
	}
	if t.clusterIdx == nil {
		t.clusterIdx = make(map[string]uint32)
	}
	id := uint32(len(t.clusters))
	t.clusters = append(t.clusters, s)
	t.clusterIdx[s] = id
	return id, true
}

func (t *cellTables) styleID(st *uv.Style, l *uv.Link) (uint16, bool) {
	if plainStyle(st, l) {
		return 0, true
	}
	k := styleKey{underline: uint8(st.Underline), attrs: st.Attrs, url: l.URL, params: l.Params}
	var known [3]bool
	var shared [3]bool
	for i, c := range [3]color.Color{st.Fg, st.Bg, st.UnderlineColor} {
		k.setColor(i, t.colorKey(c, &known[i], &shared[i]))
	}
	keyed := shared[0] && shared[1] && shared[2]
	if keyed && known[0] && known[1] && known[2] {
		if id, ok := t.styleIdx[k]; ok {
			return id, true
		}
	}
	if len(t.styles) == 0 {
		t.styles = append(t.styles, cellStyle{})
	}
	if len(t.styles) >= maxCellStyles {
		return 0, false
	}
	if keyed {
		for i, c := range [3]color.Color{st.Fg, st.Bg, st.UnderlineColor} {
			if !known[i] {
				k.setColor(i, t.internColor(c))
			}
		}
		if t.styleIdx == nil {
			t.styleIdx = make(map[styleKey]uint16)
		}
		t.styleIdx[k] = uint16(len(t.styles))
	}
	t.styles = append(t.styles, newCellStyle(st, l))
	return uint16(len(t.styles) - 1), true
}

func (k *styleKey) setColor(i int, v uint32) {
	switch i {
	case 0:
		k.fg = v
	case 1:
		k.bg = v
	default:
		k.ul = v
	}
}

func packFixedColor(c color.Color) (uint32, bool) {
	switch v := c.(type) {
	case nil:
		return colorNil, true
	case ansi.BasicColor:
		return colorBasic | uint32(v)<<colorTagBits, true
	case ansi.IndexedColor:
		return colorIndexed | uint32(v)<<colorTagBits, true
	case ansi.RGBColor:
		return colorTrue | (uint32(v.R)<<16|uint32(v.G)<<8|uint32(v.B))<<colorTagBits, true
	case color.RGBA:
		if v.A == 0xff {
			return colorRGB | (uint32(v.R)<<16|uint32(v.G)<<8|uint32(v.B))<<colorTagBits, true
		}
	}
	return 0, false
}

func (t *cellTables) colorKey(c color.Color, known, shared *bool) uint32 {
	if v, ok := packFixedColor(c); ok {
		*known, *shared = true, true
		return v
	}
	if !reflect.TypeOf(c).Comparable() {
		return 0
	}
	*shared = true
	i, ok := t.colors[c]
	*known = ok
	return colorInterned | i<<colorTagBits
}

func (t *cellTables) internColor(c color.Color) uint32 {
	if t.colors == nil {
		t.colors = make(map[color.Color]uint32)
	}
	i, ok := t.colors[c]
	if !ok {
		i = uint32(len(t.colors))
		t.colors[c] = i
	}
	return colorInterned | i<<colorTagBits
}

func (t *cellTables) reset() {
	t.styles = t.styles[:0]
	clear(t.styleIdx)
	clear(t.colors)
	clear(t.clusters)
	t.clusters = t.clusters[:0]
	clear(t.clusterIdx)
}

func (t *cellTables) compact(rows [][]cell) {
	next := cellTables{runes: t.runes}
	styleMap := make([]uint16, len(t.styles))
	clusterMap := make([]uint32, len(t.clusters))
	for _, row := range rows {
		for x := range row {
			c := &row[x]
			if c.style != 0 {
				if styleMap[c.style] == 0 {
					s := &t.styles[c.style]
					styleMap[c.style], _ = next.styleID(&s.style, &s.link)
				}
				c.style = styleMap[c.style]
			}
			if c.flags&cellGrapheme != 0 {
				if clusterMap[c.r] == 0 {
					id, _ := next.clusterID(t.clusters[c.r])
					clusterMap[c.r] = id + 1
				}
				c.r = clusterMap[c.r] - 1
			}
		}
	}
	*t = next
}
