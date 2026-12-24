package app

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

//go:noinline
func foregroundStyle(fg color.Color) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(fg)
}

func coloredText(fg color.Color, text string) string {
	return foregroundStyle(fg).Render(text)
}

func boldText(fg color.Color, bold bool, text string) string {
	return foregroundStyle(fg).Bold(bold).Render(text)
}
