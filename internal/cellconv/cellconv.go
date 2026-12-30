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
// and come out as spaces, and every row ends with the pen reset. It keeps the
// SGR of each pair of styles it has written.
type Renderer struct {
	// Link writes the OSC 8 that opens a hyperlink. nil writes ansi's.
	Link  func(uri, params string) string
	diffs map[[2]cell.Style]string
}

const maxDiffMemo = 4096

func (r *Renderer) diff(from, to *cell.Style) string {
	key := [2]cell.Style{*from, *to}
	if s, ok := r.diffs[key]; ok {
		return s
	}
	if r.diffs == nil || len(r.diffs) >= maxDiffMemo {
		r.diffs = make(map[[2]cell.Style]string, 64)
	}
	s := StyleDiff(from, to)
	r.diffs[key] = s
	return s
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
				out = append(out, r.diff(&pen, &st)...)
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

// StyleDiff is the SGR that turns from into to, written as Ultraviolet's
// StyleDiff wrote it, so text rendered from cells keeps its bytes.
func StyleDiff(from, to *cell.Style) string {
	if *from == *to {
		return ""
	}
	if *to == (cell.Style{}) {
		return ansi.ResetStyle
	}
	var b ansi.Style
	if from.Fg != to.Fg {
		b = b.ForegroundColor(ToColor(to.Fg))
	}
	if from.Bg != to.Bg {
		b = b.BackgroundColor(ToColor(to.Bg))
	}
	if from.Ul != to.Ul {
		b = b.UnderlineColor(ToColor(to.Ul))
	}
	has := func(s *cell.Style, a cell.Attr) bool { return s.Attrs&a != 0 }
	fromBold, toBold := has(from, cell.Bold), has(to, cell.Bold)
	fromFaint, toFaint := has(from, cell.Faint), has(to, cell.Faint)
	fromItalic, toItalic := has(from, cell.Italic), has(to, cell.Italic)
	fromUnderline, toUnderline := from.Underline != cell.NoUnderline, to.Underline != cell.NoUnderline
	fromBlink, toBlink := has(from, cell.Blink), has(to, cell.Blink)
	fromRapid, toRapid := has(from, cell.RapidBlink), has(to, cell.RapidBlink)
	fromReverse, toReverse := has(from, cell.Reverse), has(to, cell.Reverse)
	fromConceal, toConceal := has(from, cell.Conceal), has(to, cell.Conceal)
	fromStrike, toStrike := has(from, cell.Strikethrough), has(to, cell.Strikethrough)

	boldChanged := fromBold != toBold
	faintChanged := fromFaint != toFaint
	if (boldChanged || faintChanged) && (fromBold && !toBold || fromFaint && !toFaint) {
		b = b.Normal()
		boldChanged, faintChanged = true, true
	}
	italicChanged := fromItalic != toItalic
	if italicChanged && !toItalic {
		b = b.Italic(false)
	}
	underlineChanged := fromUnderline != toUnderline || from.Underline != to.Underline
	if underlineChanged && !toUnderline {
		b = b.Underline(false)
	}
	blinkChanged := fromBlink != toBlink
	rapidChanged := fromRapid != toRapid
	if (blinkChanged || rapidChanged) && (fromBlink && !toBlink || fromRapid && !toRapid) {
		b = b.Blink(false)
		blinkChanged, rapidChanged = true, true
	}
	reverseChanged := fromReverse != toReverse
	if reverseChanged && !toReverse {
		b = b.Reverse(false)
	}
	concealChanged := fromConceal != toConceal
	if concealChanged && !toConceal {
		b = b.Conceal(false)
	}
	strikeChanged := fromStrike != toStrike
	if strikeChanged && !toStrike {
		b = b.Strikethrough(false)
	}
	if boldChanged && toBold {
		b = b.Bold()
	}
	if faintChanged && toFaint {
		b = b.Faint()
	}
	if italicChanged && toItalic {
		b = b.Italic(true)
	}
	if underlineChanged && toUnderline && to.Underline == cell.SingleUnderline {
		b = b.Underline(true)
	}
	if blinkChanged && toBlink {
		b = b.Blink(true)
	}
	if rapidChanged && toRapid {
		b = b.RapidBlink(true)
	}
	if reverseChanged && toReverse {
		b = b.Reverse(true)
	}
	if concealChanged && toConceal {
		b = b.Conceal(true)
	}
	if strikeChanged && toStrike {
		b = b.Strikethrough(true)
	}
	if underlineChanged && toUnderline && to.Underline != cell.SingleUnderline {
		b = b.UnderlineStyle(ansi.Underline(to.Underline))
	}
	return b.String()
}
