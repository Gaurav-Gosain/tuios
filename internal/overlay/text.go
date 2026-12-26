package overlay

import (
	"image/color"

	"charm.land/lipgloss/v2"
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

// Text renders text in the two panel colors.
func Text(bg, fg color.Color, text string) string {
	return ColorStyle(bg, fg).Render(text)
}

// BoldText renders text with an explicit weight.
func BoldText(bg, fg color.Color, bold bool, text string) string {
	return BoldStyle(bg, fg, bold).Render(text)
}

// PlainText renders text with only the panel background.
func PlainText(bg color.Color, text string) string {
	return Style(bg).Render(text)
}

// ItalicText renders italic text in the two panel colors.
func ItalicText(bg, fg color.Color, text string) string {
	return ColorStyle(bg, fg).Italic(true).Render(text)
}

// FaintText renders faint text in the two panel colors.
func FaintText(bg, fg color.Color, text string) string {
	return ColorStyle(bg, fg).Faint(true).Render(text)
}
