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
	rgb      map[uint32]color.Color
	plainIdx map[packedStyle]uint16
	links    []uv.Link
	extra    []uv.Style
	otherIdx map[otherStyle]uint16

	clusters   []string
	clusterIdx map[string]uint32

	runes map[rune]string
}

type otherStyle struct {
	style uv.Style
	link  uv.Link
}

type cellStyle struct {
	packed packedStyle
	link   uint16
	extra  uint16
}

func unpackFixedColorValue(v uint32) color.Color {
	payload := v >> colorTagBits
	switch v & colorTagMask {
	case colorBasic:
		return ansi.BasicColor(payload)
	case colorIndexed:
		return ansi.IndexedColor(payload)
	case colorTrue:
		return ansi.RGBColor{R: uint8(payload >> 16), G: uint8(payload >> 8), B: uint8(payload)}
	case colorRGB:
		return color.RGBA{R: uint8(payload >> 16), G: uint8(payload >> 8), B: uint8(payload), A: 0xff}
	}
	return nil
}

func (t *cellTables) rememberRGB(v uint32, c color.Color) {
	if tag := v & colorTagMask; tag != colorTrue && tag != colorRGB {
		return
	}
	if t.rgb == nil {
		t.rgb = make(map[uint32]color.Color)
	}
	t.rgb[v] = c
}

func (t *cellTables) fixedColor(v uint32) color.Color {
	if tag := v & colorTagMask; tag == colorTrue || tag == colorRGB {
		return t.rgb[v]
	}
	return unpackFixedColorValue(v)
}

func (t *cellTables) unpackFixedStyle(p packedStyle) uv.Style {
	return uv.Style{
		Fg:             t.fixedColor(p.fg),
		Bg:             t.fixedColor(p.bg),
		UnderlineColor: t.fixedColor(p.ul),
		Underline:      uv.Underline(p.underline),
		Attrs:          p.attrs,
	}
}

func (t *cellTables) decodeStyle(id uint16) (uv.Style, uv.Link) {
	if id == 0 {
		return uv.Style{}, uv.Link{}
	}
	s := t.styles[id]
	var st uv.Style
	if s.extra != 0 {
		st = t.extra[s.extra-1]
	} else {
		st = t.unpackFixedStyle(s.packed)
	}
	var l uv.Link
	if s.link != 0 {
		l = t.links[s.link-1]
	}
	return st, l
}

func (t *cellTables) styleZero(id uint16) bool {
	if id == 0 {
		return true
	}
	s := t.styles[id]
	if s.link != 0 {
		return false
	}
	if s.extra != 0 {
		return t.extra[s.extra-1].IsZero()
	}
	return s.packed == (packedStyle{})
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
		out.Style, out.Link = t.decodeStyle(c.style)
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
	fg, ok1 := packFixedColor(st.Fg)
	bg, ok2 := packFixedColor(st.Bg)
	ul, ok3 := packFixedColor(st.UnderlineColor)
	fixed := ok1 && ok2 && ok3
	hasLink := l.URL != "" || l.Params != ""
	p := packedStyle{fg: fg, bg: bg, ul: ul, attrs: st.Attrs, underline: uint8(st.Underline)}
	if fixed && !hasLink {
		if id, ok := t.plainIdx[p]; ok {
			return id, true
		}
		if len(t.styles) == 0 {
			t.styles = append(t.styles, cellStyle{})
		}
		if len(t.styles) >= maxCellStyles {
			return 0, false
		}
		if t.plainIdx == nil {
			t.plainIdx = make(map[packedStyle]uint16)
		}
		id := uint16(len(t.styles))
		t.plainIdx[p] = id
		t.rememberRGB(fg, st.Fg)
		t.rememberRGB(bg, st.Bg)
		t.rememberRGB(ul, st.UnderlineColor)
		t.styles = append(t.styles, cellStyle{packed: p})
		return id, true
	}
	key := otherStyle{*st, *l}
	indexed := (ok1 || comparableColor(st.Fg)) && (ok2 || comparableColor(st.Bg)) && (ok3 || comparableColor(st.UnderlineColor))
	if indexed {
		if id, ok := t.otherIdx[key]; ok {
			return id, true
		}
	}
	if len(t.styles) == 0 {
		t.styles = append(t.styles, cellStyle{})
	}
	if len(t.styles) >= maxCellStyles {
		return 0, false
	}
	id := uint16(len(t.styles))
	cs := cellStyle{packed: p}
	if fixed {
		t.rememberRGB(fg, st.Fg)
		t.rememberRGB(bg, st.Bg)
		t.rememberRGB(ul, st.UnderlineColor)
	}
	if hasLink {
		t.links = append(t.links, *l)
		cs.link = uint16(len(t.links))
	}
	if !fixed {
		t.extra = append(t.extra, *st)
		cs.extra = uint16(len(t.extra))
	}
	if indexed {
		if t.otherIdx == nil {
			t.otherIdx = make(map[otherStyle]uint16)
		}
		t.otherIdx[key] = id
	}
	t.styles = append(t.styles, cs)
	return id, true
}

func comparableColor(c color.Color) bool {
	switch c.(type) {
	case color.NRGBA, color.RGBA, color.NRGBA64, color.RGBA64, color.Gray, color.Gray16, color.Alpha, color.Alpha16:
		return true
	}
	return reflect.ValueOf(c).Comparable()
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

func (t *cellTables) reset() {
	t.styles = t.styles[:0]
	clear(t.plainIdx)
	clear(t.rgb)
	clear(t.otherIdx)
	clear(t.links)
	t.links = t.links[:0]
	clear(t.extra)
	t.extra = t.extra[:0]
	clear(t.clusters)
	t.clusters = t.clusters[:0]
	clear(t.clusterIdx)
}

func (t *cellTables) compact(rows [][]cell) {
	var stackStyles [1024]uint16
	styleMap := stackStyles[:0]
	if len(t.styles) <= len(stackStyles) {
		styleMap = stackStyles[:len(t.styles)]
	} else {
		styleMap = make([]uint16, len(t.styles))
	}
	var clusterMap []uint32
	if len(t.clusters) > 0 {
		clusterMap = make([]uint32, len(t.clusters))
	}
	next := cellTables{runes: t.runes}
	if len(rows) > 0 {
		if n := min(len(t.styles), minStyleCap); n > 0 {
			next.styles = make([]cellStyle, 1, n+1)
			next.plainIdx = make(map[packedStyle]uint16, min(n, len(t.plainIdx)))
			if len(t.rgb) > 64 {
				next.rgb = make(map[uint32]color.Color, min(n, len(t.rgb)))
			}
		}
	}
	for _, row := range rows {
		for x := range row {
			c := &row[x]
			if c.style != 0 {
				if styleMap[c.style] == 0 {
					s := t.styles[c.style]
					if s.link == 0 && s.extra == 0 {
						id := uint16(len(next.styles))
						next.styles = append(next.styles, s)
						next.plainIdx[s.packed] = id
						if len(t.rgb) != 0 {
							for _, v := range [...]uint32{s.packed.fg, s.packed.bg, s.packed.ul} {
								next.rememberRGB(v, t.rgb[v])
							}
						}
						styleMap[c.style] = id
					} else {
						st, l := t.decodeStyle(c.style)
						styleMap[c.style], _ = next.styleID(&st, &l)
					}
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
	if len(next.styles) == 1 {
		next.styles, next.plainIdx, next.rgb = nil, nil, nil
	}
	*t = next
}
