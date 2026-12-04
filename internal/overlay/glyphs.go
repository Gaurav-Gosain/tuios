package overlay

import (
	"strings"
	"sync/atomic"
)

// Frame is the glyphs a dialog's border is drawn with, and a panel's when it
// is framed: four corners, the horizontal and the vertical. A host pushes the
// set its border style resolves to, for the same reason it pushes Chrome.
type Frame struct {
	TopLeft, TopRight, BottomLeft, BottomRight string
	Horizontal, Vertical                       string
}

var frame atomic.Pointer[Frame]

// SetFrame records the glyphs dialog and panel frames are drawn with. A host
// calls it every frame, so an unchanged set is not stored again, and is not
// copied to the heap either: only the stored copy escapes.
func SetFrame(f Frame) {
	if cur := frame.Load(); cur != nil && *cur == f {
		return
	}
	stored := f
	frame.Store(&stored)
}

// FrameDrawn reports whether a dialog's frame draws anything. Under the hidden
// border style it is blank, and a dialog's shaded fill is then its only edge,
// so a host that fills its overlays with what is behind them keeps the shade.
func FrameDrawn() bool {
	tl, tr, bl, br, h, v := dialogFrame()
	return strings.TrimSpace(tl+tr+bl+br+h+v) != ""
}
