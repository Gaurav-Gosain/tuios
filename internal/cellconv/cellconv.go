// Package cellconv converts between the colours the app computes with
// (image/color and x/ansi) and the packed colours of tuios.dev/cell.
package cellconv

import (
	"image/color"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cell"
)

// Color packs c. nil is the default colour. A colour that is not one of the
// ansi kinds packs as its RGB value.
func Color(c color.Color) cell.Color {
	switch v := c.(type) {
	case nil:
		return cell.Default
	case ansi.BasicColor:
		return cell.ANSI(uint8(v))
	case ansi.IndexedColor:
		return cell.Index(uint8(v))
	case ansi.RGBColor:
		return cell.RGB(v.R, v.G, v.B)
	case color.RGBA:
		return cell.RGB(v.R, v.G, v.B)
	}
	r, g, b, _ := c.RGBA()
	return cell.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
}

// ToColor unpacks c. The default colour is nil.
func ToColor(c cell.Color) color.Color {
	v := uint32(c)
	switch v >> 24 {
	case 1:
		return ansi.BasicColor(v & 15)
	case 2:
		return ansi.IndexedColor(v & 0xff)
	case 3:
		return ansi.RGBColor{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v)}
	}
	return nil
}

// RGB returns the red, green and blue of an RGB colour, and false for any
// other kind.
func RGB(c cell.Color) (r, g, b uint8, ok bool) {
	v := uint32(c)
	if v>>24 != 3 {
		return 0, 0, 0, false
	}
	return uint8(v >> 16), uint8(v >> 8), uint8(v), true
}

// Profile steps s down to what profile p can show, as Ultraviolet's
// ConvertStyle and ConvertLink did: true colour keeps it, 256 and 16 colours
// convert each colour, ASCII drops the colours, and no TTY drops the style
// and the link.
func Profile(s cell.Style, p colorprofile.Profile) cell.Style {
	switch p {
	case colorprofile.TrueColor:
		return s
	case colorprofile.NoTTY:
		return cell.Style{}
	case colorprofile.Ascii:
		s.Fg, s.Bg, s.Ul = cell.Default, cell.Default, cell.Default
		return s
	}
	for _, c := range []*cell.Color{&s.Fg, &s.Bg, &s.Ul} {
		if *c != cell.Default {
			*c = Color(p.Convert(ToColor(*c)))
		}
	}
	return s
}

// Renderer writes rows of cells as text with SGR and OSC 8, the way
// Ultraviolet's Line.Render did: blanks in the default style reset the pen
// and come out as spaces, and every row ends with the pen reset.
type Renderer struct {
	// Link writes the OSC 8 that opens a hyperlink. nil writes ansi's.
	Link func(uri, params string) string
}

// AppendLine appends row, whose ids are in tab, to out.
func (r *Renderer) AppendLine(out []byte, tab *cell.Table, row []cell.Cell) []byte {
	var pen cell.Style
	var penID uint16
	var link uint32
	pending := 0
	for _, c := range row {
		if c.Width == 0 {
			continue
		}
		if c.Rune == ' ' && c.Flags == 0 && c.Width == 1 && c.Style == 0 {
			if pen != (cell.Style{}) {
				out = append(out, ansi.ResetStyle...)
				pen = cell.Style{}
			}
			if link != 0 {
				out = append(out, resetHyperlink...)
				link = 0
			}
			penID = 0
			pending++
			continue
		}
		for ; pending > 0; pending-- {
			out = append(out, ' ')
		}
		if c.Style != penID {
			penID = c.Style
			st := tab.StyleOf(c.Style)
			cl := st.Link
			st.Link = 0
			if st == (cell.Style{}) && pen != (cell.Style{}) {
				out = append(out, ansi.ResetStyle...)
				pen = cell.Style{}
			}
			if st != pen {
				out = AppendStyleDiff(out, &pen, &st)
				pen = st
			}
			if cl != link && link != 0 {
				out = append(out, resetHyperlink...)
				link = 0
			}
			if cl != link {
				lk := tab.LinkOf(cl)
				params := ""
				if lk.ID != "" {
					params = "id=" + lk.ID
				}
				if r.Link != nil {
					out = append(out, r.Link(lk.URI, params)...)
				} else {
					out = append(out, ansi.SetHyperlink(lk.URI, params)...)
				}
				link = cl
			}
		}
		if c.Flags == 0 && c.Rune < 0x80 {
			out = append(out, byte(c.Rune))
		} else {
			out = tab.AppendText(out, c)
		}
	}
	for ; pending > 0; pending-- {
		out = append(out, ' ')
	}
	if link != 0 {
		out = append(out, resetHyperlink...)
	}
	if pen != (cell.Style{}) {
		out = append(out, ansi.ResetStyle...)
	}
	return out
}

var resetHyperlink = ansi.ResetHyperlink()

func appendU8Dec(dst []byte, v uint8) []byte {
	if v >= 100 {
		return append(dst, '0'+v/100, '0'+(v/10)%10, '0'+v%10)
	}
	if v >= 10 {
		return append(dst, '0'+v/10, '0'+v%10)
	}
	return append(dst, '0'+v)
}

func appendCellColorParam(dst []byte, c cell.Color, def, base, bright, ext uint8) []byte {
	v := uint32(c)
	switch v >> 24 {
	case 0:
		return appendU8Dec(dst, def)
	case 1:
		idx := uint8(v & 15)
		if base > 0 {
			if idx < 8 {
				return appendU8Dec(dst, base+idx)
			}
			return appendU8Dec(dst, bright+idx-8)
		}
		dst = appendU8Dec(dst, ext)
		dst = append(dst, ';', '5', ';')
		return appendU8Dec(dst, idx)
	case 2:
		dst = appendU8Dec(dst, ext)
		dst = append(dst, ';', '5', ';')
		return appendU8Dec(dst, uint8(v))
	case 3:
		dst = appendU8Dec(dst, ext)
		dst = append(dst, ';', '2', ';')
		dst = appendU8Dec(dst, uint8(v>>16))
		dst = append(dst, ';')
		dst = appendU8Dec(dst, uint8(v>>8))
		dst = append(dst, ';')
		return appendU8Dec(dst, uint8(v))
	default:
		return appendU8Dec(dst, def)
	}
}

// AppendStyleDiff appends the SGR that turns from into to, written as
// Ultraviolet's StyleDiff wrote it, directly to dst without allocating.
func AppendStyleDiff(dst []byte, from, to *cell.Style) []byte {
	if *from == *to {
		return dst
	}
	if *to == (cell.Style{}) {
		return append(dst, ansi.ResetStyle...)
	}
	mark := len(dst)
	dst = append(dst, "\x1b["...)
	if from.Fg != to.Fg {
		dst = appendCellColorParam(dst, to.Fg, 39, 30, 90, 38)
		dst = append(dst, ';')
	}
	if from.Bg != to.Bg {
		dst = appendCellColorParam(dst, to.Bg, 49, 40, 100, 48)
		dst = append(dst, ';')
	}
	if from.Ul != to.Ul {
		dst = appendCellColorParam(dst, to.Ul, 59, 0, 0, 58)
		dst = append(dst, ';')
	}
	if from.Attrs != to.Attrs || from.Underline != to.Underline {
		fromAttrs, toAttrs := from.Attrs, to.Attrs
		fromBold, toBold := fromAttrs&cell.Bold != 0, toAttrs&cell.Bold != 0
		fromFaint, toFaint := fromAttrs&cell.Faint != 0, toAttrs&cell.Faint != 0
		fromItalic, toItalic := fromAttrs&cell.Italic != 0, toAttrs&cell.Italic != 0
		toUnderline := to.Underline != cell.NoUnderline
		fromBlink, toBlink := fromAttrs&cell.Blink != 0, toAttrs&cell.Blink != 0
		fromRapid, toRapid := fromAttrs&cell.RapidBlink != 0, toAttrs&cell.RapidBlink != 0
		fromReverse, toReverse := fromAttrs&cell.Reverse != 0, toAttrs&cell.Reverse != 0
		fromConceal, toConceal := fromAttrs&cell.Conceal != 0, toAttrs&cell.Conceal != 0
		fromStrike, toStrike := fromAttrs&cell.Strikethrough != 0, toAttrs&cell.Strikethrough != 0

		boldChanged := fromBold != toBold
		faintChanged := fromFaint != toFaint
		if (boldChanged || faintChanged) && (fromBold && !toBold || fromFaint && !toFaint) {
			dst = append(dst, '2', '2', ';')
			boldChanged, faintChanged = true, true
		}
		italicChanged := fromItalic != toItalic
		if italicChanged && !toItalic {
			dst = append(dst, '2', '3', ';')
		}
		underlineChanged := from.Underline != to.Underline
		if underlineChanged && !toUnderline {
			dst = append(dst, '2', '4', ';')
		}
		blinkChanged := fromBlink != toBlink
		rapidChanged := fromRapid != toRapid
		if (blinkChanged || rapidChanged) && (fromBlink && !toBlink || fromRapid && !toRapid) {
			dst = append(dst, '2', '5', ';')
			blinkChanged, rapidChanged = true, true
		}
		reverseChanged := fromReverse != toReverse
		if reverseChanged && !toReverse {
			dst = append(dst, '2', '7', ';')
		}
		concealChanged := fromConceal != toConceal
		if concealChanged && !toConceal {
			dst = append(dst, '2', '8', ';')
		}
		strikeChanged := fromStrike != toStrike
		if strikeChanged && !toStrike {
			dst = append(dst, '2', '9', ';')
		}
		if boldChanged && toBold {
			dst = append(dst, '1', ';')
		}
		if faintChanged && toFaint {
			dst = append(dst, '2', ';')
		}
		if italicChanged && toItalic {
			dst = append(dst, '3', ';')
		}
		if underlineChanged && toUnderline && to.Underline == cell.SingleUnderline {
			dst = append(dst, '4', ';')
		}
		if blinkChanged && toBlink {
			dst = append(dst, '5', ';')
		}
		if rapidChanged && toRapid {
			dst = append(dst, '6', ';')
		}
		if reverseChanged && toReverse {
			dst = append(dst, '7', ';')
		}
		if concealChanged && toConceal {
			dst = append(dst, '8', ';')
		}
		if strikeChanged && toStrike {
			dst = append(dst, '9', ';')
		}
		if underlineChanged && toUnderline && to.Underline > cell.SingleUnderline && to.Underline <= cell.DashedUnderline {
			dst = append(dst, '4', ':', byte('0'+to.Underline), ';')
		}
	}
	if len(dst) == mark+2 {
		return append(dst, 'm')
	}
	dst[len(dst)-1] = 'm'
	return dst
}

// StyleDiff is the SGR that turns from into to, written as Ultraviolet's
// StyleDiff wrote it, so text rendered from cells keeps its bytes.
func StyleDiff(from, to *cell.Style) string {
	if *from == *to {
		return ""
	}
	if *to == (cell.Style{}) {
		return ansi.ResetStyle
	}
	var buf [64]byte
	return string(AppendStyleDiff(buf[:0], from, to))
}
