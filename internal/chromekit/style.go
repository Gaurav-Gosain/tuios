package chromekit

import (
	"sync/atomic"

	"tuios.dev/ui/token"
)

var look atomic.Pointer[token.Look]

// SetLook records the style that menus, popups, dialogs, pickers and toasts
// draw in. Palettes key their memo on it, so a change redraws them.
func SetLook(l token.Look) {
	if cur := look.Load(); cur != nil && *cur == l {
		return
	}
	look.Store(&l)
}

// CurrentLook is the style SetLook last recorded. The zero Look draws the
// panels as they were before styles. At 16 colours a style has no tones to
// work with, so the panels keep the zero Look.
func CurrentLook() token.Look {
	if CurrentDepth() == Depth16 {
		return token.Look{}
	}
	if p := look.Load(); p != nil {
		return *p
	}
	return token.Look{}
}
