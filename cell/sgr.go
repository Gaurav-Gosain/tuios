package cell

import "strconv"

// appendColor appends the SGR parameters for colour c as base 30 (fg), 40
// (bg) or 50 (underline colour, 58 and 59).
func appendColor(p []byte, c Color, base int) []byte {
	kind := uint32(c) & kindMask
	v := uint32(c) &^ kindMask
	switch {
	case kind == kindDefault:
		return strconv.AppendInt(p, int64(base+9), 10)
	case kind == kindANSI && base != 50:
		if v < 8 {
			return strconv.AppendInt(p, int64(base+int(v)), 10)
		}
		return strconv.AppendInt(p, int64(base+60+int(v)-8), 10)
	case kind == kindANSI || kind == kindIndex:
		p = strconv.AppendInt(p, int64(base+8), 10)
		p = append(p, ";5;"...)
		return strconv.AppendUint(p, uint64(v&0xff), 10)
	}
	p = strconv.AppendInt(p, int64(base+8), 10)
	p = append(p, ";2;"...)
	p = strconv.AppendUint(p, uint64(v>>16&0xff), 10)
	p = append(p, ';')
	p = strconv.AppendUint(p, uint64(v>>8&0xff), 10)
	p = append(p, ';')
	return strconv.AppendUint(p, uint64(v&0xff), 10)
}

var attrOn = [...]struct {
	a    Attr
	code string
}{
	{Bold, "1"}, {Faint, "2"}, {Italic, "3"}, {Blink, "5"}, {RapidBlink, "6"},
	{Reverse, "7"}, {Conceal, "8"}, {Strikethrough, "9"}, {Overline, "53"},
}

func sep(p []byte) []byte {
	if len(p) > 0 {
		return append(p, ';')
	}
	return p
}

func appendUnderline(p []byte, u Underline, styled bool) []byte {
	p = sep(p)
	switch {
	case u == NoUnderline:
		return append(p, "24"...)
	case u == SingleUnderline || !styled:
		return append(p, '4')
	case u == DoubleUnderline:
		return append(p, "4:2"...)
	}
	return append(p, '4', ':', byte('0'+u))
}

// fullParams appends the parameters that set s from a reset.
func fullParams(p []byte, s *Style, styled bool) []byte {
	for _, a := range attrOn {
		if s.Attrs&a.a != 0 {
			p = append(sep(p), a.code...)
		}
	}
	if s.Underline != 0 {
		p = appendUnderline(p, s.Underline, styled)
	}
	if s.Fg != 0 {
		p = appendColor(sep(p), s.Fg, 30)
	}
	if s.Bg != 0 {
		p = appendColor(sep(p), s.Bg, 40)
	}
	if s.Ul != 0 && styled {
		p = appendColor(sep(p), s.Ul, 50)
	}
	return p
}

// deltaParams appends the parameters that change from into to without a
// reset.
func deltaParams(p []byte, from, to *Style, styled bool) []byte {
	off := from.Attrs &^ to.Attrs
	on := to.Attrs &^ from.Attrs
	// 22 turns off bold and faint together, 25 both blinks.
	if off&(Bold|Faint) != 0 {
		p = append(sep(p), "22"...)
		on |= to.Attrs & (Bold | Faint)
	}
	if off&Italic != 0 {
		p = append(sep(p), "23"...)
	}
	if off&(Blink|RapidBlink) != 0 {
		p = append(sep(p), "25"...)
		on |= to.Attrs & (Blink | RapidBlink)
	}
	if off&Reverse != 0 {
		p = append(sep(p), "27"...)
	}
	if off&Conceal != 0 {
		p = append(sep(p), "28"...)
	}
	if off&Strikethrough != 0 {
		p = append(sep(p), "29"...)
	}
	if off&Overline != 0 {
		p = append(sep(p), "55"...)
	}
	for _, a := range attrOn {
		if on&a.a != 0 {
			p = append(sep(p), a.code...)
		}
	}
	if from.Underline != to.Underline && (styled || (from.Underline == 0) != (to.Underline == 0)) {
		p = appendUnderline(p, to.Underline, styled)
	}
	if from.Fg != to.Fg {
		p = appendColor(sep(p), to.Fg, 30)
	}
	if from.Bg != to.Bg {
		p = appendColor(sep(p), to.Bg, 40)
	}
	if from.Ul != to.Ul && styled {
		p = appendColor(sep(p), to.Ul, 50)
	}
	return p
}
