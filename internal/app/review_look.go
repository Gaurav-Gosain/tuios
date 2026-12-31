package app

import (
	"image/color"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

type reviewLook struct {
	key            string
	pal            *chromekit.Palette
	dv             *diffview.Theme
	hunkBg, noteBg color.Color
}

func diffTheme(pal *chromekit.Palette, ground color.Color) *diffview.Theme {
	syntax := diffview.DefaultSyntax()
	if t := theme.Current(); t != nil {
		var slots [16]color.Color
		for i, c := range theme.ANSIOrder(t) {
			if c != nil {
				slots[i] = c
			}
		}
		syntax = diffview.SyntaxFromANSI(slots)
	}
	return diffview.NewTheme(diffview.Palette{Depth: pal.Depth, Ground: ground, Fg: pal.Fg, Accent: pal.Accent,
		Add: pal.Success, Delete: pal.Warn, Syntax: syntax})
}

func (m *OS) reviewLook() *reviewLook {
	g := m.paneGround()
	key := strconv.FormatUint(theme.Generation(), 10) + "\x00" + g.key + "\x00" + theme.Depth().String()
	if l := m.review.look; l != nil && l.key == key {
		return l
	}
	l := newReviewLook(g)
	l.key = key
	m.review.look = l
	return l
}

func newReviewLook(g ground) *reviewLook {
	pal := theme.UIPtr()
	t := theme.Current()
	ground, fg := pal.Surface, pal.Fg
	switch {
	case g.on():
		ground = g.bg
		switch {
		case g.fg != nil:
			fg = g.fg
		case t != nil && !isNilColor(theme.TerminalFg()):
			fg = theme.TerminalFg()
		default:
			fg = chromekit.ContrastText(ground)
		}
	case t != nil && !isNilColor(theme.TerminalBg()):
		ground = theme.TerminalBg()
		if c := theme.TerminalFg(); !isNilColor(c) {
			fg = c
		}
	}
	ground = solidColor(ground)
	switch {
	case pal.Depth == chromekit.Depth16:
		ground = pal.Surface
	case ground != solidColor(pal.Surface):
		pal = reviewPaletteOn(pal, ground, solidColor(fg))
	}
	l := &reviewLook{pal: pal}
	l.dv = diffTheme(pal, ground)
	l.hunkBg, l.noteBg = pal.Surface, pal.Surface
	if pal.Depth != chromekit.Depth16 {
		l.hunkBg = chromekit.Shown(chromekit.MixColors(ground, pal.Info, 0.12))
		l.noteBg = chromekit.Shown(chromekit.MixColors(ground, pal.Warning, 0.10))
	}
	return l
}

func reviewPaletteOn(pal *chromekit.Palette, ground, fg color.Color) *chromekit.Palette {
	p := *pal
	p.Canvas, p.Panel, p.Surface = ground, ground, ground
	p.Fg = chromekit.Readable(fg, ground)
	p.FgDim = chromekit.ReadableAt(chromekit.MixColors(p.Fg, ground, 0.3), ground, chromekit.ContrastFloor)
	p.FgMute = chromekit.ReadableAt(chromekit.MixColors(p.Fg, ground, 0.5), ground, chromekit.MarkFloor)
	p.Accent = chromekit.ReadableAt(pal.Accent, ground, chromekit.MarkFloor)
	p.AccentBright = chromekit.Readable(pal.AccentBright, ground)
	p.Selected = p.Accent
	p.Success = chromekit.Readable(pal.Success, ground)
	p.Warn = chromekit.Readable(pal.Warn, ground)
	p.Info = chromekit.Readable(pal.Info, ground)
	p.Warning = chromekit.Readable(pal.Warning, ground)
	p.RowSel = chromekit.MixColors(ground, pal.Accent, 0.22)
	p.Card = chromekit.MixColors(ground, p.Fg, 0.08)
	p.RowSelQuiet, p.Hover = nil, nil
	out := chromekit.Derive(p)
	return &out
}

const reviewHighlightChunk = 64

type reviewHunkLook struct {
	text    []string
	kinds   []diffview.Kind
	pairs   []diffview.Pair
	partner []int32
	changed [][]diffview.Range
	spans   [][]diffview.Span
	done    []bool
}

func (r *reviewState) reviewHunk(f *review.File, h, line int) *reviewHunkLook {
	if r.hunks == nil {
		r.hunks = map[*review.File][]*reviewHunkLook{}
	}
	looks := r.hunks[f]
	if looks == nil {
		looks = make([]*reviewHunkLook, len(f.Hunks))
		r.hunks[f] = looks
	}
	hl := looks[h]
	if hl == nil {
		lines := f.Hunks[h].Lines
		n := len(lines)
		hl = &reviewHunkLook{
			text:    make([]string, n),
			kinds:   make([]diffview.Kind, n),
			partner: make([]int32, n),
			changed: make([][]diffview.Range, n),
			spans:   make([][]diffview.Span, n),
			done:    make([]bool, (n+reviewHighlightChunk-1)/reviewHighlightChunk),
		}
		hl.pairs = hl.fill(lines, 0, n)
		looks[h] = hl
	}
	if line >= 0 && line < len(hl.text) {
		if c := line / reviewHighlightChunk; !hl.done[c] {
			hl.done[c] = true
			from, to := c*reviewHighlightChunk, min((c+1)*reviewHighlightChunk, len(hl.text))
			hl.words(from, to)
			hl.highlight(f, from, to)
		}
	}
	return hl
}

func (hl *reviewHunkLook) fill(lines []review.Line, from, to int) []diffview.Pair {
	for i := from; i < to; i++ {
		hl.text[i] = reviewText(lines[i].Text)
		hl.kinds[i] = opKind(lines[i])
	}
	n := len(hl.kinds)
	for {
		was := [2]int{from, to}
		from -= from % reviewHighlightChunk
		for from > 0 && hl.kinds[from-1] != diffview.Context {
			from--
		}
		for to < n && (to%reviewHighlightChunk != 0 || hl.kinds[to] != diffview.Context) {
			to++
		}
		if was == [2]int{from, to} {
			break
		}
	}
	clear(hl.changed[from:to])
	clear(hl.spans[from:to])
	clear(hl.partner[from:to])
	clear(hl.done[from/reviewHighlightChunk : (to+reviewHighlightChunk-1)/reviewHighlightChunk])
	pairs := diffview.Pairs(hl.kinds[from:to])
	for _, p := range pairs {
		if p.Left >= 0 && p.Right >= 0 && p.Left != p.Right {
			hl.partner[from+p.Left], hl.partner[from+p.Right] = int32(from+p.Right+1), -int32(from+p.Left+1)
		}
	}
	return pairs
}

func (hl *reviewHunkLook) words(from, to int) {
	for i := from; i < to; i++ {
		p := int(hl.partner[i])
		if p == 0 {
			continue
		}
		old, new := i, p-1
		if p < 0 {
			old, new = -p-1, i
		}
		hl.partner[old], hl.partner[new] = 0, 0
		hl.changed[old], hl.changed[new] = diffview.Words(hl.text[old], hl.text[new])
	}
}

func (hl *reviewHunkLook) highlight(f *review.File, from, to int) {
	if !diffview.Enabled {
		return
	}
	oldPath := f.Path
	if f.OldPath != "" {
		oldPath = f.OldPath
	}
	for _, side := range []struct {
		path string
		skip diffview.Kind
	}{{oldPath, diffview.Add}, {f.Path, diffview.Delete}} {
		var idx []int
		var text []string
		for i := from; i < to; i++ {
			if hl.kinds[i] != side.skip {
				idx = append(idx, i)
				text = append(text, hl.text[i])
			}
		}
		for j, spans := range diffview.Highlight(side.path, text) {
			hl.spans[idx[j]] = spans
		}
	}
}
