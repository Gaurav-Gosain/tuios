package main

import (
	"fmt"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui/token"
)

func (v *rexBlockView) colorReply(data []byte) bool {
	if len(data) < 3 || data[0] != 27 {
		return false
	}
	s := string(data)
	if s == "\x1b[?997;1n" || s == "\x1b[?997;2n" {
		_, _ = v.stream.Write([]byte("\x1b]10;?\a\x1b]11;?\a\x1b]4;4;?\a"))
		return true
	}
	for i, p := range []string{"\x1b]10;rgb:", "\x1b]11;rgb:", "\x1b]4;4;rgb:"} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			var r, g, b uint16
			if n, _ := fmt.Sscanf(rest, "%x/%x/%x", &r, &g, &b); n == 3 {
				v.colors[i] = token.RGB{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8)}
				if i == 2 {
					v.fit()
					v.resize(v.frame.Buf.W, v.frame.Buf.H)
				}
			}
			return true
		}
	}
	return false
}

func (v *rexBlockView) fit() {
	t, _ := token.Derive(token.Seeds{Ground: v.colors[1], Ink: v.colors[0], Accent: v.colors[2]})
	v.theme = t.Fit(token.TrueColor)
}

func rexColor(c token.RGB) cell.Color { return cell.RGB(c.R, c.G, c.B) }

func (v *rexBlockView) styles() {
	fg, bg, accent := v.colors[0], v.colors[1], v.colors[2]
	if token.Contrast(bg, accent) < 3 {
		accent = token.Mix(accent, fg, .45)
	}
	soft := rexColor(token.Mix(bg, fg, .065))
	ink := rexColor(token.Mix(bg, fg, .66))
	tab := v.frame.Buf.Tab
	v.bold = tab.Style(cell.Style{Attrs: cell.Bold})
	v.line = tab.Style(cell.Style{Fg: rexColor(token.Mix(bg, fg, .20))})
	v.dim = tab.Style(cell.Style{Fg: ink})
	v.accent = tab.Style(cell.Style{Fg: rexColor(accent), Attrs: cell.Bold})
	v.active = tab.Style(cell.Style{Fg: rexColor(bg), Bg: rexColor(accent), Attrs: cell.Bold})
	v.selectedRow = tab.Style(cell.Style{Bg: rexColor(token.Mix(bg, accent, .14))})
	v.panel = tab.Style(cell.Style{Bg: soft})
	v.muted = tab.Style(cell.Style{Fg: ink, Bg: soft})
	v.key = tab.Style(cell.Style{Fg: rexColor(accent), Bg: soft, Attrs: cell.Bold})
	green, red, lit := token.Hex("#69cda4"), token.Hex("#f79c95"), token.Hex("#eab783")
	if token.Luminance(bg) > .4 {
		green, red, lit = token.Hex("#147455"), token.Hex("#b73740"), token.Hex("#905120")
	}
	v.good = tab.Style(cell.Style{Fg: rexColor(green), Bg: soft})
	v.bad = tab.Style(cell.Style{Fg: rexColor(red), Bg: soft})
	v.literal = tab.Style(cell.Style{Fg: rexColor(lit), Bg: soft})
	v.code = tab.Style(cell.Style{Fg: rexColor(token.Mix(accent, fg, .12)), Bg: soft})
}

func (v *rexBlockView) fill(x, y, w, h int, st uint16) {
	v.frame.Fill(cell.Rect{X: x, Y: y, W: w, H: h}, st)
}

func (v *rexBlockView) chrome(title, count string, split int) {
	w, h := v.frame.Buf.W, v.frame.Buf.H
	v.text(2, 1, 6, "tuios", v.accent)
	v.text(9, 1, w-12-cellstr.Width(count), title, v.bold)
	v.text(w-2-cellstr.Width(count), 1, cellstr.Width(count), count, v.dim)
	rule := strings.Repeat("─", w-4)
	v.text(2, 2, w-4, rule, v.line)
	v.text(2, h-3, w-4, rule, v.line)
	if split > 0 {
		v.text(split, 2, 1, "┬", v.line)
		for y := 3; y < h-3; y++ {
			v.text(split, y, 1, "│", v.line)
		}
		v.text(split, h-3, 1, "┴", v.line)
	}
}
