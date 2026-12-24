package app

import (
	"strings"
	"testing"
)

// TestHoverHelpTakesTheFastPathAway. A lone fullscreen pane skips the
// compositor, and the explainer is a layer the compositor draws. A client
// that writes string frames drew the pane alone and no explainer.
func TestHoverHelpTakesTheFastPathAway(t *testing.T) {
	win := newTestWindow(t, "hover-help-fast", 80, 24)
	m := newTestOS(win)
	m.Width, m.Height = 80, 26
	win.X, win.Y = 0, m.GetTopMargin()
	win.Width, win.Height = m.GetRenderWidth(), m.GetUsableHeight()
	if _, ok := m.fullscreenFastWindow(); !ok {
		t.Fatal("the geometry is not on the fast path, so this proves nothing")
	}
	m.ToggleHoverHelp()
	cur := helpComponentByID(m.helpComponents(), m.hoverHelp.target)
	if cur == nil || cur.title == "" {
		t.Fatal("hover help is on with no component to explain, so this proves nothing")
	}
	if _, ok := m.fullscreenFastWindow(); ok {
		t.Error("the fast path stayed eligible with hover help on, so the explainer would not be drawn")
	}
	m.MarkAllDirty()
	if frame := string(m.composeView()); !strings.Contains(frame, cur.title) {
		t.Errorf("the frame with hover help on has no explainer for %q", cur.title)
	}
}
