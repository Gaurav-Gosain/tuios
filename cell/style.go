package cell

// Color is a packed colour. The top byte is the kind, the low 24 bits the
// value. The zero Color is the terminal default.
type Color uint32

const (
	kindDefault = 0
	kindANSI    = 1 << 24
	kindIndex   = 2 << 24
	kindRGB     = 3 << 24
	kindMask    = 0xff << 24
)

// Default is the terminal's default colour.
const Default Color = 0

// ANSI returns one of the 16 ANSI colours, 0-15. It writes as SGR 30-37 or
// 90-97.
func ANSI(n uint8) Color { return Color(kindANSI | uint32(n&15)) }

// Index returns a colour of the 256-colour palette.
func Index(n uint8) Color { return Color(kindIndex | uint32(n)) }

// RGB returns a 24-bit colour.
func RGB(r, g, b uint8) Color { return Color(kindRGB | uint32(r)<<16 | uint32(g)<<8 | uint32(b)) }

// IsDefault reports whether c is the default colour.
func (c Color) IsDefault() bool { return c == 0 }

// Attr is a set of text attributes.
type Attr uint16

const (
	Bold Attr = 1 << iota
	Faint
	Italic
	Blink
	RapidBlink
	Reverse
	Conceal
	Strikethrough
	Overline
)

// Underline is an underline style.
type Underline uint8

const (
	NoUnderline Underline = iota
	SingleUnderline
	DoubleUnderline
	CurlyUnderline
	DottedUnderline
	DashedUnderline
)

// Style is the look of a cell. It is comparable, so a Table interns it with
// a map.
type Style struct {
	Fg, Bg, Ul Color
	Attrs      Attr
	Underline  Underline
	// Link is 0 for no hyperlink, else an index into the Table's links.
	Link uint32
}

// erasable reports whether a blank in this style looks the same as what an
// erase in this style leaves: only the background shows.
func (s *Style) erasable() bool {
	return s.Attrs&(Reverse|Overline|Strikethrough|Conceal) == 0 && s.Underline == 0 && s.Link == 0
}
