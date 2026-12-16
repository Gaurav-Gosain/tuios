package app

import (
	"image/color"
	"reflect"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type sgrStyle struct {
	fg, bg color.Color
	bold   bool
}

type sgrKey struct {
	st            sgrStyle
	pre, rep, suf string
	n             int
}

type sideKey struct {
	col         color.Color
	left, right string
}

type sideCells struct{ left, right string }

const sgrCacheMax = 4096

var sgrCache = struct {
	sync.Mutex
	runs  map[sgrKey]string
	sides map[sideKey]sideCells
}{}

func comparableColor(c color.Color) bool {
	return c == nil || reflect.TypeOf(c).Comparable()
}

func (st sgrStyle) render(s string) string {
	style := lipgloss.NewStyle()
	if st.fg != nil {
		style = style.Foreground(st.fg)
	}
	if st.bg != nil {
		style = style.Background(st.bg)
	}
	if st.bold {
		style = style.Bold(true)
	}
	return style.Render(s)
}

func sgrRun(st sgrStyle, pre, rep string, n int, suf string) string {
	n = max(n, 0)
	if !comparableColor(st.fg) || !comparableColor(st.bg) {
		return st.render(pre + strings.Repeat(rep, n) + suf)
	}
	k := sgrKey{st: st, pre: pre, rep: rep, suf: suf, n: n}
	sgrCache.Lock()
	out, ok := sgrCache.runs[k]
	sgrCache.Unlock()
	if ok {
		return out
	}
	out = st.render(pre + strings.Repeat(rep, n) + suf)
	sgrCache.Lock()
	if sgrCache.runs == nil || len(sgrCache.runs) >= sgrCacheMax {
		sgrCache.runs = make(map[sgrKey]string, 64)
	}
	sgrCache.runs[k] = out
	sgrCache.Unlock()
	return out
}

func sgrFg(fg color.Color, s string) string {
	return sgrRun(sgrStyle{fg: fg}, s, "", 0, "")
}

func cachedSideCells(col color.Color, left, right string) (string, string) {
	if !comparableColor(col) {
		var style ansi.Style
		style = style.ForegroundColor(ansi.Color(col))
		return style.Styled(left), style.Styled(right)
	}
	k := sideKey{col: col, left: left, right: right}
	sgrCache.Lock()
	c, ok := sgrCache.sides[k]
	sgrCache.Unlock()
	if ok {
		return c.left, c.right
	}
	var style ansi.Style
	style = style.ForegroundColor(ansi.Color(col))
	c = sideCells{left: style.Styled(left), right: style.Styled(right)}
	sgrCache.Lock()
	if sgrCache.sides == nil || len(sgrCache.sides) >= sgrCacheMax {
		sgrCache.sides = make(map[sideKey]sideCells, 16)
	}
	sgrCache.sides[k] = c
	sgrCache.Unlock()
	return c.left, c.right
}
