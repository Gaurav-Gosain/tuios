// Package cell is a compact terminal cell buffer with interned styles, a
// row diff and an encoder that writes the fewest bytes it can.
//
// A Cell is 8 bytes: a code point (or the index of an interned grapheme
// cluster), a style id, a width and flags. Styles, clusters and hyperlinks
// live once in a Table that buffers share. A Buffer marks the rows it writes
// as dirty, and an Encoder turns the dirty rows into terminal output with
// cursor moves, SGR deltas, erases, repeats and scroll regions.
//
// The package does not detect terminal features. The caller says what the
// terminal supports with Caps.
package cell

// Cell is one screen cell.
type Cell struct {
	// Rune is the code point. With FlagCluster it is an index into the
	// Table's clusters. With FlagPlaceholder it packs a kitty image
	// placeholder, see Placeholder.
	Rune uint32
	// Style is an index into the Table's styles. 0 is the default style.
	Style uint16
	// Width is 1 or 2 for a cell that starts a character and 0 for the right
	// half of a wide character.
	Width uint8
	// Flags says how to read Rune.
	Flags uint8
}

const (
	// FlagCluster marks a cell whose Rune is a cluster index.
	FlagCluster uint8 = 1 << iota
	// FlagPlaceholder marks a kitty Unicode image placeholder.
	FlagPlaceholder
)

// Blank is a space in the default style.
var Blank = Cell{Rune: ' ', Width: 1}

// BlankStyle returns a space in style s.
func BlankStyle(s uint16) Cell { return Cell{Rune: ' ', Width: 1, Style: s} }

// IsBlank reports whether c is a space, in any style.
func (c Cell) IsBlank() bool { return c.Rune == ' ' && c.Flags == 0 && c.Width == 1 }

// Continuation reports whether c is the right half of a wide character.
func (c Cell) Continuation() bool { return c.Width == 0 }

// Placeholder values. A placeholder cell packs the row and column marks and
// the high byte of the image id, each 0-296, or NoMark when absent.
const NoMark = 511

// Placeholder returns a kitty image placeholder cell. Pass NoMark for a
// mark the cell does not carry. The image id low 24 bits go in the
// foreground colour of the style, as the protocol says.
func Placeholder(row, col, high int, style uint16) Cell {
	return Cell{
		Rune:  uint32(row&0x1ff) | uint32(col&0x1ff)<<9 | uint32(high&0x1ff)<<18,
		Style: style,
		Width: 1,
		Flags: FlagPlaceholder,
	}
}

// PlaceholderMarks returns the row, column and high-byte marks of a
// placeholder cell.
func (c Cell) PlaceholderMarks() (row, col, high int) {
	return int(c.Rune & 0x1ff), int(c.Rune >> 9 & 0x1ff), int(c.Rune >> 18 & 0x1ff)
}

// placeholderRune is U+10EEEE, the kitty placeholder character.
const placeholderRune = 0x10eeee

// Rect is a rectangle of cells.
type Rect struct{ X, Y, W, H int }

// Intersect returns the part of r inside o.
func (r Rect) Intersect(o Rect) Rect {
	x0, y0 := max(r.X, o.X), max(r.Y, o.Y)
	x1, y1 := min(r.X+r.W, o.X+o.W), min(r.Y+r.H, o.Y+o.H)
	if x1 <= x0 || y1 <= y0 {
		return Rect{}
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Empty reports whether r has no cells.
func (r Rect) Empty() bool { return r.W <= 0 || r.H <= 0 }
