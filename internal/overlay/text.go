package overlay

import (
	"image/color"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ColorStyle sets both panel colors. Keep these combinations out of line
// so the compiler shares the copies of the large Lip Gloss style.
//
//go:noinline
func ColorStyle(bg, fg color.Color) lipgloss.Style {
	return Style(bg).Foreground(fg)
}

// BoldStyle sets both panel colors and the weight of the text.
//
//go:noinline
func BoldStyle(bg, fg color.Color, bold bool) lipgloss.Style {
	return ColorStyle(bg, fg).Bold(bold)
}

const (
	spanBold uint8 = 1 << iota
	spanItalic
	spanFaint
)

func isNoColor(c color.Color) bool {
	if c == nil {
		return true
	}
	_, ok := c.(lipgloss.NoColor)
	return ok
}

func appendSGRColor(dst []byte, c color.Color, bg bool) []byte {
	switch v := c.(type) {
	case ansi.BasicColor:
		if v < 8 {
			if bg {
				return strconv.AppendInt(dst, int64(40+v), 10)
			}
			return strconv.AppendInt(dst, int64(30+v), 10)
		}
		if v < 16 {
			if bg {
				return strconv.AppendInt(dst, int64(100+v-8), 10)
			}
			return strconv.AppendInt(dst, int64(90+v-8), 10)
		}
		if bg {
			dst = append(dst, "48;5;"...)
		} else {
			dst = append(dst, "38;5;"...)
		}
		return strconv.AppendInt(dst, int64(v), 10)
	case ansi.IndexedColor:
		if bg {
			dst = append(dst, "48;5;"...)
		} else {
			dst = append(dst, "38;5;"...)
		}
		return strconv.AppendInt(dst, int64(v), 10)
	default:
		r, g, b, _ := c.RGBA()
		if bg {
			dst = append(dst, "48;2;"...)
		} else {
			dst = append(dst, "38;2;"...)
		}
		dst = strconv.AppendUint(dst, uint64(r>>8), 10)
		dst = append(dst, ';')
		dst = strconv.AppendUint(dst, uint64(g>>8), 10)
		dst = append(dst, ';')
		return strconv.AppendUint(dst, uint64(b>>8), 10)
	}
}

func styledSpan(bg, fg color.Color, attrs uint8, text string) string {
	for i := range len(text) {
		switch text[i] {
		case '\n', '\r', '\t':
			st := ColorStyle(bg, fg)
			if attrs&spanBold != 0 {
				st = st.Bold(true)
			}
			if attrs&spanItalic != 0 {
				st = st.Italic(true)
			}
			if attrs&spanFaint != 0 {
				st = st.Faint(true)
			}
			return st.Render(text)
		}
	}
	hasFg := !isNoColor(fg)
	hasBg := !isNoColor(bg)
	if attrs == 0 && !hasFg && !hasBg {
		return text
	}
	var prefixBuf [64]byte
	p := append(prefixBuf[:0], "\x1b["...)
	sep := false
	if attrs&spanBold != 0 {
		p = append(p, '1')
		sep = true
	}
	if attrs&spanFaint != 0 {
		if sep {
			p = append(p, ';')
		}
		p = append(p, '2')
		sep = true
	}
	if attrs&spanItalic != 0 {
		if sep {
			p = append(p, ';')
		}
		p = append(p, '3')
		sep = true
	}
	if hasFg {
		if sep {
			p = append(p, ';')
		}
		p = appendSGRColor(p, fg, false)
		sep = true
	}
	if hasBg {
		if sep {
			p = append(p, ';')
		}
		p = appendSGRColor(p, bg, true)
	}
	p = append(p, 'm')
	const reset = "\x1b[m"
	var out strings.Builder
	out.Grow(len(p) + len(text) + len(reset))
	out.Write(p)
	out.WriteString(text)
	out.WriteString(reset)
	return out.String()
}

// Text renders text in the two panel colors.
func Text(bg, fg color.Color, text string) string {
	return styledSpan(bg, fg, 0, text)
}

// BoldText renders text with an explicit weight.
func BoldText(bg, fg color.Color, bold bool, text string) string {
	if bold {
		return styledSpan(bg, fg, spanBold, text)
	}
	return styledSpan(bg, fg, 0, text)
}

// PlainText renders text with only the panel background.
func PlainText(bg color.Color, text string) string {
	return styledSpan(bg, nil, 0, text)
}

// ItalicText renders italic text in the two panel colors.
func ItalicText(bg, fg color.Color, text string) string {
	return styledSpan(bg, fg, spanItalic, text)
}

// FaintText renders faint text in the two panel colors.
func FaintText(bg, fg color.Color, text string) string {
	return styledSpan(bg, fg, spanFaint, text)
}
