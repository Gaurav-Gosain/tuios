package fang

import (
	"strings"

	"charm.land/lipgloss/v2"
	"tuios.dev/cellstr"
)

// RenderErrorText renders s in style, wrapping it at the style's width only
// between words.
//
// lipgloss wraps a word longer than the width by cutting it, and the words
// that run long in an error are paths, socket names and commands. A path cut
// in two cannot be copied back out of the terminal, and a test or a person
// searching the output for it does not find it. A word longer than the width
// here stays whole on a line of its own and the terminal soft-wraps it, which
// copies back as one piece.
//
// Each line is rendered on its own. lipgloss pads every line of a block to the
// block's widest, so one long path would pad every other line past the
// terminal's edge too, and each would wrap onto a blank row.
func RenderErrorText(style lipgloss.Style, s string) string {
	if transform := style.GetTransform(); transform != nil {
		s = transform(s)
		style = style.UnsetTransform()
	}
	limit := style.GetWidth() - style.GetHorizontalPadding() - style.GetHorizontalBorderSize()
	if limit > 0 {
		s = wrapWords(s, limit)
	}
	style = style.UnsetWidth()
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = style.Render(line)
	}
	return strings.Join(lines, "\n")
}

func wrapWords(s string, limit int) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = wrapLine(line, limit)
	}
	return strings.Join(lines, "\n")
}

func wrapLine(line string, limit int) string {
	if cellstr.Width(line) <= limit {
		return line
	}
	body := strings.TrimLeft(line, " ")
	indent := line[:len(line)-len(body)]
	words := cellstr.WrapWords(strings.FieldsSeq(body), limit-len(indent), "")
	return indent + strings.Join(words, "\n"+indent)
}
