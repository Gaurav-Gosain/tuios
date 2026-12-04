//go:build !nolipgloss

package chromekit

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// NoColor is the terminal's own default colour: no SGR is written for it, so
// the terminal paints it from its own settings. It is what a 16-colour ground
// is, and what a 16-colour primary ink is.
//
// It is lipgloss's own NoColor, because lipgloss tells it apart from black by
// that type. A build with the nolipgloss tag has no lipgloss to hand colours
// to, and uses a type of this package instead (nocolor_nolipgloss.go).
var NoColor color.Color = lipgloss.NoColor{}

func isNoColor(c color.Color) bool {
	switch c.(type) {
	case nil, lipgloss.NoColor, *lipgloss.NoColor:
		return true
	}
	return false
}
