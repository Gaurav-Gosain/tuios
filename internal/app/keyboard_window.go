package app

import "github.com/Gaurav-Gosain/tuios/internal/config"

// OpenPaneMenu opens the menu of the focused pane, the menu that a
// right-click on the pane opens. With no pane it opens the desktop menu.
func (m *OS) OpenPaneMenu() {
	w := m.GetFocusedWindow()
	if w == nil {
		ax, ay := m.ScreenPoint(m.GetRenderWidth()/2, m.GetRenderHeight()/2)
		cm := &ContextMenu{Target: CtxTargetDesktop, WindowIndex: -1, AnchorX: ax, AnchorY: ay}
		cm.Title, cm.Items = m.desktopMenu()
		cm.home()
		m.ContextMenu = cm
		return
	}
	ax, ay := m.ScreenPoint(w.X+2, w.Y+1)
	cm := &ContextMenu{Target: CtxTargetPane, WindowIndex: m.FocusedWindow, paneID: w.ID, AnchorX: ax, AnchorY: ay}
	cm.Title, cm.Items = m.paneMenu(m.FocusedWindow)
	cm.home()
	m.ContextMenu = cm
}

// NudgeFocused moves the focused floating window by dx, dy cells and
// resizes it by dw, dh cells. The window stays inside the pane area. It
// reports false when the focused window is tiled.
func (m *OS) NudgeFocused(dx, dy, dw, dh int) bool {
	w := m.GetFocusedWindow()
	if w == nil || w.Minimized || !m.CanSnapFocused() {
		return false
	}
	if w.Zoomed {
		return true
	}
	if a := m.snapInFlight(w); a != nil {
		a.Finish()
		m.CancelSnapAnimation(w)
	}
	left, top := m.PaneLeft(), m.PaneTop()
	right, bottom := left+m.PaneWidth(), top+m.PaneHeight()
	width := min(max(w.Width+dw, config.DefaultWindowWidth), right-left)
	height := min(max(w.Height+dh, config.DefaultWindowHeight), bottom-top)
	w.X = max(min(w.X+dx, right-width), left)
	w.Y = max(min(w.Y+dy, bottom-height), top)
	if width != w.Width || height != w.Height {
		w.Resize(width, height)
	}
	w.MarkPositionDirty()
	m.MarkAllDirty()
	return true
}
