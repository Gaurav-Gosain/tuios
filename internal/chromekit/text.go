package chromekit

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cellstr"
)

// Width is the width of s in cells: the widest of its lines, with escape
// sequences counted as nothing. It measures as lipgloss.Width does.
func Width(s string) (width int) {
	for line := range strings.SplitSeq(s, "\n") {
		width = max(width, cellstr.Width(line))
	}
	return width
}

// Fill pads s with spaces on bg out to width cells. A string already that
// wide or wider is returned as it is. The padding is written as
// lipgloss.NewStyle().Background(bg).Render writes it.
func Fill(s string, width int, bg color.Color) string {
	w := Width(s)
	if w >= width {
		return s
	}
	pad := strings.Repeat(" ", width-w)
	if bg == nil || bg == NoColor {
		return s + pad
	}
	return s + ansi.Style{}.BackgroundColor(bg).Styled(pad)
}

// Color reads a colour as lipgloss.Color does: #RGB or #RRGGBB, an ANSI index
// below 16, a 256-colour index, or a number taken as 0xRRGGBB. A negative
// number counts as its absolute value. Anything else is NoColor.
func Color(s string) color.Color {
	if strings.HasPrefix(s, "#") {
		c, ok := ParseHex(s)
		if !ok {
			return NoColor
		}
		return c
	}
	i, err := strconv.Atoi(s)
	if err != nil {
		return NoColor
	}
	if i < 0 {
		i = -i
	}
	if i < 16 {
		return ansi.BasicColor(i) //nolint:gosec // i is within [0, 15]
	} else if i < 256 {
		return ansi.IndexedColor(i) //nolint:gosec // i is within [16, 255]
	}
	r, g, b := uint8((i>>16)&0xff), uint8(i>>8&0xff), uint8(i&0xff) //nolint:gosec // each is masked to a byte
	return color.RGBA{R: r, G: g, B: b, A: 0xff}
}
