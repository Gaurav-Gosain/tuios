package phone

import (
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

type rtlSpan struct {
	row, from, to int
	layout        *ui.TextLayout
	edges         []float32
}

func arabicLetter(r rune) bool {
	return r >= 0x600 && unicode.Is(unicode.Arabic, r) && unicode.IsLetter(r)
}

func (v *paneView) arabic(pt *ui.Painter, row int, runs []termview.Run) (rtlSpan, int) {
	first := runs[0]
	n := 1
	for i, r := range runs[1:] {
		if r.Col != first.Col+i+1 || r.Cells != 1 || r.Bold != first.Bold || r.Italic != first.Italic || r.Link != first.Link || inkOf(r) != inkOf(first) || r.Bg != first.Bg || r.Strike != first.Strike || r.Underline != first.Underline || r.UnderlineColor != first.UnderlineColor {
			break
		}
		if r.Text == " " {
			continue
		}
		c, _ := utf8.DecodeRuneInString(r.Text)
		if !arabicLetter(c) {
			break
		}
		n = i + 2
	}
	if n < 2 {
		return rtlSpan{}, 0
	}
	var b strings.Builder
	for _, r := range runs[:n] {
		b.WriteString(r.Text)
	}
	first.Text, first.Cells = b.String(), n
	c, _ := utf8.DecodeRuneInString(first.Text)
	l := v.faces.shape(pt, first, c)
	if l.Width <= 0 {
		return rtlSpan{}, 0
	}
	span := rtlSpan{row: row, from: first.Col, to: first.Col + n, layout: l, edges: make([]float32, n+1)}
	span.edges[0] = float32(span.to)
	index := 0
	for i, r := range runs[:n-1] {
		index += utf8.RuneCountInString(r.Text)
		x, _, _ := l.Caret(index)
		span.edges[i+1] = float32(first.Col) + x/l.Width*float32(n)
	}
	span.edges[n] = float32(first.Col)
	return span, n
}

func (p rtlSpan) draw(pt *ui.Painter, x, base, w float32, ink s.Color) {
	scale := w * float32(p.to-p.from) / p.layout.Width
	pt.Transform(ui.Scaling(scale, 1).Then(ui.Translation(x+float32(p.from)*w, base)), func() {
		paintLine(pt, p.layout, 0, 0, ink)
	})
}

func (ps *paneState) edge(row, col int, end bool) float32 {
	for _, p := range ps.rtl {
		if row == p.row && col >= p.from && col < p.to {
			n := col - p.from
			if end {
				n++
			}
			return p.edges[n]
		}
	}
	if end {
		col++
	}
	return float32(col)
}

func (ps *paneState) selectionRanges(row, from, to int, fill func(float32, float32)) {
	for _, p := range ps.rtl {
		if row != p.row || p.to <= from || p.from >= to {
			continue
		}
		if from < p.from {
			fill(float32(from), float32(p.from))
		}
		fill(p.edges[min(to, p.to)-p.from], p.edges[max(from, p.from)-p.from])
		from = p.to
	}
	if from < to {
		fill(float32(from), float32(to))
	}
}
