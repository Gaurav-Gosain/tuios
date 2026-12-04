//go:build nolipgloss

package chromekit

import "image/color"

type noColor struct{}

func (noColor) RGBA() (r, g, b, a uint32) { return 0, 0, 0, 0xFFFF }

// NoColor is the terminal's own default colour: no SGR is written for it, so
// the terminal paints it from its own settings. Under the nolipgloss tag it is
// a type of this package. See nocolor.go for the build with lipgloss.
var NoColor color.Color = noColor{}

func isNoColor(c color.Color) bool {
	switch c.(type) {
	case nil, noColor, *noColor:
		return true
	}
	return false
}
