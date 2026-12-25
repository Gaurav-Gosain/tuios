package cell

func appendU8(p []byte, v uint8) []byte {
	if v >= 100 {
		return append(p, '0'+v/100, '0'+(v/10)%10, '0'+v%10)
	}
	if v >= 10 {
		return append(p, '0'+v/10, '0'+v%10)
	}
	return append(p, '0'+v)
}

func appendColor(p []byte, c Color, base int) []byte {
	kind := uint32(c) & kindMask
	v := uint32(c) &^ kindMask
	switch {
	case kind == kindDefault:
		return appendU8(p, uint8(base+9))
	case kind == kindANSI && base != 50:
		if v < 8 {
			return appendU8(p, uint8(base+int(v)))
		}
		return appendU8(p, uint8(base+60+int(v)-8))
	case kind == kindANSI || kind == kindIndex:
		p = appendU8(p, uint8(base+8))
		p = append(p, ';', '5', ';')
		return appendU8(p, uint8(v))
	}
	p = appendU8(p, uint8(base+8))
	p = append(p, ';', '2', ';')
	p = appendU8(p, uint8(v>>16))
	p = append(p, ';')
	p = appendU8(p, uint8(v>>8))
	p = append(p, ';')
	return appendU8(p, uint8(v))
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

func deltaParams(p []byte, from, to *Style, styled bool) []byte {
	off := from.Attrs &^ to.Attrs
	on := to.Attrs &^ from.Attrs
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
