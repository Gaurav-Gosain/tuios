package kit

import (
	"tuios.dev/cell"
	"tuios.dev/cellstr"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// Align is where text sits in its space.
type Align uint8

const (
	// AlignAuto puts text that reads as a number at the end and the rest at
	// the start.
	AlignAuto Align = iota
	// AlignStart puts text at the start.
	AlignStart
	// AlignEnd puts text at the end.
	AlignEnd
	// AlignCenter centres text.
	AlignCenter
)

// Ink is a text tier.
type Ink uint8

const (
	// InkFg is body text: values.
	InkFg Ink = iota
	// InkMuted is secondary text: labels, column heads.
	InkMuted
	// InkFaint is quiet text: times, counts, keys.
	InkFaint
)

// numeric reports whether s reads as a number, a duration, a size or a
// price, which tables put at the end of a column.
func numeric(s string) bool {
	if s == "" {
		return false
	}
	switch c := s[0]; {
	case c >= '0' && c <= '9':
		return true
	case c == '-' || c == '+' || c == '$' || c == '.':
		return len(s) == 1 || (s[1] >= '0' && s[1] <= '9')
	}
	return false
}

// textIn draws s in a span of w cells at x, aligned, cut with an ellipsis
// when it does not fit. It returns the cells written.
func textIn(f *ui.Frame, x, y, w int, s string, st uint16, a Align) int {
	if w <= 0 {
		return 0
	}
	n := cellstr.Width(s)
	if n > w {
		k := f.Text(x, y, s, st, w-1)
		f.Set(x+k, y, glyph(f).ellipsis, st)
		return k + 1
	}
	if a == AlignAuto {
		a = AlignStart
		if numeric(s) {
			a = AlignEnd
		}
	}
	switch a {
	case AlignEnd:
		x += w - n
	case AlignCenter:
		x += (w - n) / 2
	}
	return f.Text(x, y, s, st, n)
}

// fillRow paints a row in state st. At 16 colours hover is an underline,
// which on a whole row reads as a rule, so the fill leaves it to the text.
func fillRow(f *ui.Frame, r cell.Rect, s ui.Slot, st token.State) {
	if f.Flat() {
		st &^= token.Hover
	}
	f.Fill(r, f.StyleOn(s, f.G, f.S|st))
}

func inside(r cell.Rect, x, y int) bool {
	return x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
}

// dataGlyphs are the glyphs the data parts draw. They come from the
// frame's glyph set, with defaults for the ones it leaves out.
type dataGlyphs struct {
	ellipsis, bar, capL, capR, dot   rune
	chevR, chevD, folder, folderOpen rune
	file, guide, sortUp, sortDown    rune
	arrowL, arrowR                   rune
	thumb, thumbTop, thumbBottom     rune
	grip, gripH, rule                rune
	plain                            bool
}

var (
	nerdGlyphs = dataGlyphs{
		ellipsis: '…', bar: '▎', capL: '\ue0b6', capR: '\ue0b4', dot: '●',
		chevR: '\uf054', chevD: '\uf078', folder: '\uf07b', folderOpen: '\uf07c',
		file: '\uf15b', guide: '│', sortUp: '↑', sortDown: '↓',
		arrowL: '\uf053', arrowR: '\uf054',
		thumb: '┃', thumbTop: '╻', thumbBottom: '╹',
		grip: '┃', gripH: '━', rule: '─',
	}
	plainGlyphs = dataGlyphs{
		ellipsis: '~', bar: '|', capL: ' ', capR: ' ', dot: '*',
		chevR: '>', chevD: 'v', folder: '+', folderOpen: '-',
		file: '-', guide: '|', sortUp: '^', sortDown: 'v',
		arrowL: '<', arrowR: '>',
		thumb: '#', thumbTop: '#', thumbBottom: '#',
		grip: '|', gripH: '-', rule: '-', plain: true,
	}
)

func pick(r, def rune) rune {
	if r != 0 {
		return r
	}
	return def
}

func glyph(f *ui.Frame) dataGlyphs {
	gs := f.Glyph
	if gs == nil {
		return nerdGlyphs
	}
	d := nerdGlyphs
	if gs.CapL == ' ' {
		d = plainGlyphs
		d.thumbTop, d.thumbBottom = pick(gs.Thumb, d.thumbTop), pick(gs.Thumb, d.thumbBottom)
	}
	d.ellipsis = pick(gs.Ellipsis, d.ellipsis)
	d.bar = pick(gs.Bar, d.bar)
	d.capL, d.capR = pick(gs.CapL, d.capL), pick(gs.CapR, d.capR)
	d.dot = pick(gs.Dot, d.dot)
	d.chevR, d.chevD = pick(gs.Closed, d.chevR), pick(gs.Open, d.chevD)
	d.folder, d.file = pick(gs.Folder, d.folder), pick(gs.File, d.file)
	d.guide = pick(gs.Guide, d.guide)
	d.sortUp, d.sortDown = pick(gs.SortUp, d.sortUp), pick(gs.SortDown, d.sortDown)
	d.arrowL, d.arrowR = pick(gs.Left, d.arrowL), pick(gs.Right, d.arrowR)
	d.thumb, d.grip = pick(gs.Thumb, d.thumb), pick(gs.Grip, d.grip)
	d.rule = pick(gs.Rule, d.rule)
	return d
}
