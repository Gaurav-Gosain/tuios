package chromekit

import "sync/atomic"

var framePanels atomic.Bool

// SetFramePanels records whether every panel is framed. Derive reads it into
// Palette.Framed.
func SetFramePanels(on bool) { framePanels.Store(on) }

// FramePanels reports what SetFramePanels last recorded, so a host that
// memoises a palette can key it on the answer.
func FramePanels() bool { return framePanels.Load() }
