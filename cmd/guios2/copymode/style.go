package copymode

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/terminal"
	ms "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

type cellStyle struct {
	fg, bg                   ms.Color
	bold, dim, italic, under bool
	strike, reverse          bool
}

func styledLines(b []byte, th *terminal.Theme) ([][]rune, [][]cellStyle) {
	var lines [][]rune
	var styles [][]cellStyle
	var line []rune
	var ls []cellStyle
	var st cellStyle
	s := string(b)
	for i := 0; i < len(s); {
		ch := s[i]
		switch {
		case ch == '\r':
			i++
		case ch == '\n':
			lines, styles = append(lines, line), append(styles, ls)
			line, ls = nil, nil
			i++
		case ch == 0x1b && i+1 < len(s) && s[i+1] == '[':
			j := i + 2
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			if j >= len(s) {
				i = len(s)
				break
			}
			params := s[i+2 : j]
			switch s[j] {
			case 'm':
				st = applySGR(st, params, th)
			case 'C':
				n, _ := strconv.Atoi(params)
				for range max(n, 1) {
					line, ls = append(line, ' '), append(ls, st)
				}
			}
			i = j + 1
		case ch == 0x1b && i+1 < len(s) && s[i+1] == ']':
			j := i + 2
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j + 1
		case ch == 0x1b:
			i += 2
		case ch < 0x20:
			i++
		default:
			r, n := utf8.DecodeRuneInString(s[i:])
			line, ls = append(line, r), append(ls, st)
			i += n
		}
	}
	if len(line) > 0 {
		lines, styles = append(lines, line), append(styles, ls)
	}
	for k, l := range lines {
		n := len(l)
		for n > 0 && l[n-1] == ' ' && styles[k][n-1].bg == (ms.Color{}) {
			n--
		}
		lines[k], styles[k] = l[:n], styles[k][:n]
	}
	return lines, styles
}

func applySGR(st cellStyle, p string, th *terminal.Theme) cellStyle {
	if p == "" {
		return cellStyle{}
	}
	f := strings.FieldsFunc(p, func(r rune) bool { return r == ';' || r == ':' })
	num := func(k int) int {
		if k < len(f) {
			n, _ := strconv.Atoi(f[k])
			return n
		}
		return 0
	}
	for k := 0; k < len(f); k++ {
		n := num(k)
		switch {
		case n == 0:
			st = cellStyle{}
		case n == 1:
			st.bold = true
		case n == 2:
			st.dim = true
		case n == 3:
			st.italic = true
		case n == 4:
			st.under = true
		case n == 7:
			st.reverse = true
		case n == 9:
			st.strike = true
		case n == 22:
			st.bold, st.dim = false, false
		case n == 23:
			st.italic = false
		case n == 24:
			st.under = false
		case n == 27:
			st.reverse = false
		case n == 29:
			st.strike = false
		case n >= 30 && n <= 37:
			st.fg = th.Palette[n-30]
		case n >= 90 && n <= 97:
			st.fg = th.Palette[n-90+8]
		case n == 39:
			st.fg = ms.Color{}
		case n >= 40 && n <= 47:
			st.bg = th.Palette[n-40]
		case n >= 100 && n <= 107:
			st.bg = th.Palette[n-100+8]
		case n == 49:
			st.bg = ms.Color{}
		case n == 38 || n == 48 || n == 58:
			var c ms.Color
			switch num(k + 1) {
			case 5:
				c = indexColor(num(k+2), th)
				k += 2
			case 2:
				c = ms.RGB(uint8(num(k+2)), uint8(num(k+3)), uint8(num(k+4)))
				k += 4
			}
			switch n {
			case 38:
				st.fg = c
			case 48:
				st.bg = c
			}
		}
	}
	return st
}

func indexColor(i int, th *terminal.Theme) ms.Color {
	switch {
	case i < 0:
		return ms.Color{}
	case i < 16:
		return th.Palette[i]
	case i < 232:
		i -= 16
		v := func(n int) uint8 {
			if n == 0 {
				return 0
			}
			return uint8(55 + 40*n)
		}
		return ms.RGB(v(i/36), v(i/6%6), v(i%6))
	case i < 256:
		g := uint8(8 + 10*(i-232))
		return ms.RGB(g, g, g)
	}
	return ms.Color{}
}

func wrapStyled(lines [][]rune, styles [][]cellStyle, cols int) ([][]rune, [][]cellStyle, []bool) {
	cols = max(cols, 1)
	var rows [][]rune
	var rs [][]cellStyle
	var wraps []bool
	for k, l := range lines {
		s := styles[k]
		for len(l) > cols {
			rows, rs, wraps = append(rows, l[:cols]), append(rs, s[:cols]), append(wraps, true)
			l, s = l[cols:], s[cols:]
		}
		rows, rs, wraps = append(rows, l), append(rs, s), append(wraps, false)
	}
	if len(rows) == 0 {
		rows, rs, wraps = [][]rune{{}}, [][]cellStyle{{}}, []bool{false}
	}
	return rows, rs, wraps
}

func (st cellStyle) span(text string, fg, bg ms.Color, over ...ms.Attr) ui.Span {
	color, fill := st.fg, st.bg
	if color == (ms.Color{}) {
		color = fg
	}
	if st.reverse {
		b := fill
		if b == (ms.Color{}) {
			b = bg
		}
		color, fill = b, color
	}
	if st.dim {
		color = color.Mix(bg, 0.4)
	}
	attrs := []ms.Attr{ms.TextColor(color)}
	if fill != (ms.Color{}) {
		attrs = append(attrs, ms.Background(fill))
	}
	if st.bold {
		attrs = append(attrs, ms.FontWeight(ms.Semibold))
	}
	if st.italic {
		attrs = append(attrs, ms.Italic(true))
	}
	if st.under {
		attrs = append(attrs, ms.Underline(true))
	}
	if st.strike {
		attrs = append(attrs, ms.Strikethrough(true))
	}
	return ui.Span{Text: text, Style: ms.Of(append(attrs, over...)...)}
}
