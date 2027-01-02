package diffview

import (
	"image/color"

	"charm.land/tone"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/charmbracelet/x/ansi"
)

// Palette is what a Theme is built from: the ground the diff is drawn on,
// the text colour, and the colours that mean something.
type Palette struct {
	// Depth is the colour depth the diff is drawn for. It has to be the depth
	// overlay is set to, because the inks are measured as that depth shows
	// them.
	Depth chromekit.Depth
	// Ground is the background of everything the view draws.
	Ground color.Color
	// Fg is the colour of plain text.
	Fg color.Color
	// Accent tints the row under the cursor.
	Accent color.Color
	// Add and Delete tint added and removed lines.
	Add, Delete color.Color
	// Move tints the lines of a block that moved.
	Move color.Color
	// Syntax is each class's colour. A nil entry is drawn in Fg. At 16
	// colours it is not read: the classes take the terminal's own slots.
	Syntax [NumClasses]color.Color
}

const (
	tintLine       = 0.12
	tintGutter     = 0.22
	tintWord       = 0.40
	tintCursor     = 0.24
	tintQuiet      = 0.05
	tintMove       = 0.06
	tintMoveGutter = 0.14
)

const (
	add256Dark      = ansi.IndexedColor(22)
	addWord256Dark  = ansi.IndexedColor(28)
	del256Dark      = ansi.IndexedColor(52)
	delWord256Dark  = ansi.IndexedColor(88)
	add256Light     = ansi.IndexedColor(194)
	addWord256Light = ansi.IndexedColor(157)
	del256Light     = ansi.IndexedColor(224)
	delWord256Light = ansi.IndexedColor(217)
)

const (
	slotRed   = 1
	slotGreen = 2
	slotCyan  = 6
	slotMuted = 8
)

const (
	floorCode  = chromekit.ContrastFloor
	floorQuiet = chromekit.MarkFloor
)

type attrs uint8

const (
	attrBold attrs = 1 << iota
	attrItalic
	attrUnderline
)

// Theme is a Palette worked out into the sequences every cell is drawn
// with: a ground per kind of line, the cursor's version of each, and each
// class's ink measured against the ground it sits on so it stays legible on
// a tinted line in any theme. It is built once per palette; drawing a row
// only looks sequences up.
//
// What it draws depends on the depth. In truecolor the grounds are tints of
// the theme's colours. At 256 colours they are fixed palette entries. At 16
// colours there are no grounds at all: an added line's number and sign are
// green and a removed line's red, the changed words are bold and underlined,
// and the cursor is left to the caller, which reverses the gutter.
type Theme struct {
	pal      Palette
	code     [numKinds][2][2][NumClasses]string
	gutterBg [numKinds][2]color.Color
	gutter   [numKinds][2]string
	sign     [numKinds][2]string
}

type grounds struct {
	line, word, gutter color.Color
}

// NewTheme works a palette out into a Theme. A nil colour in the palette
// falls back to a readable default, so a theme missing a slot still draws.
func NewTheme(p Palette) *Theme {
	if p.Depth == chromekit.Depth16 {
		return newTheme16(p)
	}
	if p.Ground == nil || chromekit.IsNoColor(p.Ground) {
		p.Ground = tone.Char
	}
	p.Ground = solid(p.Ground)
	if p.Fg == nil || chromekit.IsNoColor(p.Fg) {
		p.Fg = chromekit.ContrastText(p.Ground)
	}
	p.Fg = chromekit.Readable(solid(p.Fg), p.Ground)
	if p.Accent == nil {
		p.Accent = tone.Charple
	}
	if p.Add == nil {
		p.Add = tone.Julep
	}
	if p.Delete == nil {
		p.Delete = tone.Cherry
	}
	if p.Move == nil {
		p.Move = tone.Malibu
	}
	p.Accent, p.Add, p.Delete, p.Move = solid(p.Accent), solid(p.Add), solid(p.Delete), solid(p.Move)

	t := &Theme{pal: p}
	var g [numKinds][2]grounds
	if p.Depth == chromekit.Depth256 {
		g = grounds256(p)
	} else {
		g = groundsTrueColor(p)
	}
	type readableKey struct {
		fg, bg color.Color
		floor  float64
	}
	readMemo := make(map[readableKey]color.Color, 64)
	readableAt := func(fg, bg color.Color, floor float64) color.Color {
		k := readableKey{fg: fg, bg: bg, floor: floor}
		if c, ok := readMemo[k]; ok {
			return c
		}
		c := chromekit.ReadableAt(fg, bg, floor)
		readMemo[k] = c
		return c
	}
	for k := range numKinds {
		for c := range 2 {
			l, w, gut := g[k][c].line, g[k][c].word, g[k][c].gutter
			t.gutterBg[k][c] = gut
			for wi, bg := range []color.Color{l, w} {
				for class := range NumClasses {
					fg := t.pal.Syntax[class]
					if fg == nil {
						fg = t.pal.Fg
					}
					floor := floorCode
					if Class(class) == Comment || Class(class) == Meta {
						floor = floorQuiet
					}
					t.code[k][c][wi][class] = seq(readableAt(solid(fg), bg, floor), bg, classAttrs(Class(class))|attrs(wi)*attrBold)
				}
			}
			numFg := readableAt(chromekit.MixColors(p.Fg, gut, 0.45), gut, floorQuiet)
			signFg := p.Fg
			switch Kind(k) {
			case Add:
				numFg = readableAt(p.Add, gut, floorQuiet)
				signFg = readableAt(p.Add, l, floorQuiet)
			case Delete:
				numFg = readableAt(p.Delete, gut, floorQuiet)
				signFg = readableAt(p.Delete, l, floorQuiet)
			case MovedFrom, MovedTo:
				numFg = readableAt(p.Move, gut, floorQuiet)
				signFg = readableAt(p.Move, l, floorQuiet)
			}
			t.gutter[k][c] = seq(numFg, gut, 0)
			t.sign[k][c] = seq(signFg, l, attrBold)
		}
	}
	return t
}

func groundsTrueColor(p Palette) [numKinds][2]grounds {
	var g [numKinds][2]grounds
	quiet := chromekit.MixColors(p.Ground, p.Fg, tintQuiet)
	for k := range numKinds {
		var base grounds
		switch Kind(k) {
		case Add:
			base = grounds{
				chromekit.MixColors(p.Ground, p.Add, tintLine),
				chromekit.MixColors(p.Ground, p.Add, tintWord),
				chromekit.MixColors(p.Ground, p.Add, tintGutter),
			}
		case Delete:
			base = grounds{
				chromekit.MixColors(p.Ground, p.Delete, tintLine),
				chromekit.MixColors(p.Ground, p.Delete, tintWord),
				chromekit.MixColors(p.Ground, p.Delete, tintGutter),
			}
		case MovedFrom, MovedTo:
			line := chromekit.MixColors(p.Ground, p.Move, tintMove)
			base = grounds{line, line, chromekit.MixColors(p.Ground, p.Move, tintMoveGutter)}
		case Missing:
			base = grounds{quiet, quiet, quiet}
		default:
			base = grounds{p.Ground, p.Ground, quiet}
		}
		g[k][0] = base
		g[k][1] = grounds{
			chromekit.MixColors(base.line, p.Accent, tintCursor),
			chromekit.MixColors(base.word, p.Accent, tintCursor),
			chromekit.MixColors(base.gutter, p.Accent, tintCursor+0.1),
		}
	}
	return g
}

func grounds256(p Palette) [numKinds][2]grounds {
	ground := chromekit.Shown(p.Ground)
	light := chromekit.ContrastRatio(ground, color.Black) > chromekit.ContrastRatio(ground, color.White)
	add := grounds{add256Dark, addWord256Dark, add256Dark}
	del := grounds{del256Dark, delWord256Dark, del256Dark}
	if light {
		add = grounds{add256Light, addWord256Light, add256Light}
		del = grounds{del256Light, delWord256Light, del256Light}
	}
	quiet := chromekit.Shown(chromekit.MixColors(p.Ground, p.Fg, tintQuiet))
	if quiet == ground {
		if light {
			quiet = chromekit.Shown(chromekit.Darker(p.Ground, 1.12))
		} else {
			quiet = chromekit.Shown(chromekit.Lighter(p.Ground, 1.25))
		}
	}
	move := grounds{quiet, quiet, quiet}
	cursorLine := chromekit.Shown(chromekit.MixColors(p.Ground, p.Accent, tintCursor))
	cursorGutter := chromekit.Shown(chromekit.MixColors(quiet, p.Accent, tintCursor+0.1))

	var g [numKinds][2]grounds
	for k := range numKinds {
		switch Kind(k) {
		case Add:
			g[k][0], g[k][1] = add, grounds{add.line, add.word, cursorGutter}
		case Delete:
			g[k][0], g[k][1] = del, grounds{del.line, del.word, cursorGutter}
		case MovedFrom, MovedTo:
			g[k][0], g[k][1] = move, grounds{move.line, move.word, cursorGutter}
		case Missing:
			g[k][0] = grounds{quiet, quiet, quiet}
			g[k][1] = grounds{cursorLine, cursorLine, cursorGutter}
		default:
			g[k][0] = grounds{ground, ground, quiet}
			g[k][1] = grounds{cursorLine, cursorLine, cursorGutter}
		}
	}
	return g
}

func newTheme16(p Palette) *Theme {
	p.Ground, p.Fg = chromekit.NoColor, chromekit.NoColor
	p.Accent, p.Add, p.Delete = chromekit.Slot(5), chromekit.Slot(slotGreen), chromekit.Slot(slotRed)
	var slots [16]color.Color
	for i := range slots {
		slots[i] = chromekit.Slot(i)
	}
	p.Syntax = SyntaxFromANSI(slots)
	t := &Theme{pal: p}
	for k := range numKinds {
		num, sign := chromekit.Slot(slotMuted), color.Color(nil)
		switch Kind(k) {
		case Add:
			num, sign = p.Add, p.Add
		case Delete:
			num, sign = p.Delete, p.Delete
		case MovedFrom, MovedTo:
			num, sign = chromekit.Slot(slotCyan), chromekit.Slot(slotCyan)
		}
		for c := range 2 {
			t.gutterBg[k][c] = chromekit.NoColor
			t.gutter[k][c] = seq(num, nil, 0)
			t.sign[k][c] = seq(sign, nil, attrBold)
			for class := range NumClasses {
				fg, a := p.Syntax[class], classAttrs(Class(class))
				t.code[k][c][0][class] = seq(fg, nil, a)
				t.code[k][c][1][class] = seq(fg, nil, a|attrBold|attrUnderline)
			}
		}
	}
	return t
}

func classAttrs(class Class) attrs {
	switch class {
	case Comment, Meta:
		return attrItalic
	case Heading:
		return attrBold
	}
	return 0
}

// MoveInk is the colour that marks a moved line.
func (t *Theme) MoveInk() color.Color {
	if t.pal.Depth == chromekit.Depth16 {
		return chromekit.Slot(slotCyan)
	}
	return t.pal.Move
}

// GutterBg is the ground of a line's number column.
func (t *Theme) GutterBg(kind Kind, cursor bool) color.Color {
	return t.gutterBg[kind][b2i(cursor)]
}

// SyntaxFromANSI maps a terminal theme's sixteen colours onto the classes,
// the way most editor themes built on a terminal palette do: keywords in
// magenta, strings in green, numbers in yellow, functions in blue, types in
// cyan and comments in the dim grey. A nil slot leaves its class plain.
func SyntaxFromANSI(pal [16]color.Color) [NumClasses]color.Color {
	var s [NumClasses]color.Color
	s[Keyword] = pal[5]
	s[Type] = pal[6]
	s[Func] = pal[4]
	s[Builtin] = pal[6]
	s[String] = pal[2]
	s[Number] = pal[3]
	s[Comment] = pal[8]
	s[Preproc] = pal[3]
	s[Tag] = pal[1]
	s[Attr] = pal[3]
	s[Heading] = pal[4]
	s[Meta] = pal[8]
	return s
}

// DefaultSyntax is the classes' colours when no terminal theme is set, from
// the charmtone palette the rest of tuios's chrome is drawn in.
func DefaultSyntax() [NumClasses]color.Color {
	var s [NumClasses]color.Color
	s[Keyword] = tone.Mauve
	s[Type] = tone.Guppy
	s[Func] = tone.Malibu
	s[Builtin] = tone.Turtle
	s[String] = tone.Cumin
	s[Number] = tone.Tang
	s[Comment] = tone.Squid
	s[Operator] = tone.Salmon
	s[Preproc] = tone.Bengal
	s[Tag] = tone.Mauve
	s[Attr] = tone.Hazy
	s[Heading] = tone.Malibu
	s[Meta] = tone.Squid
	return s
}

func seq(fg, bg color.Color, a attrs) string {
	st := ansi.Style{}.Reset().ForegroundColor(emit(fg)).BackgroundColor(emit(bg))
	if a&attrBold != 0 {
		st = st.Bold()
	}
	if a&attrItalic != 0 {
		st = st.Italic(true)
	}
	if a&attrUnderline != 0 {
		st = st.Underline(true)
	}
	return st.String()
}

func emit(c color.Color) color.Color {
	if c == nil || chromekit.IsNoColor(c) {
		return nil
	}
	switch c.(type) {
	case ansi.BasicColor, ansi.IndexedColor:
		return c
	}
	return solid(c)
}

func solid(c color.Color) color.Color {
	if c == nil {
		return nil
	}
	r, g, b, _ := c.RGBA()
	return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 0xFF}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
