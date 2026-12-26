package app

import (
	"image/color"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"tuios.dev/ui/token"
)

func (m *OS) overlayUI() *chromekit.Palette {
	base := theme.UIPtr()
	g := m.overlayGround()
	frame := m.overlayFrameInk()
	if g == nil && frame == nil && !m.stackedOverlays {
		return base
	}
	var p chromekit.Palette
	if g != nil {
		p = theme.PaneUI(g)
		p.Framed = true
	} else {
		p = *base
	}
	p.Frame = frame
	if m.stackedOverlays {
		p = theme.Stacked(p)
		if m.navigator.open && chromekit.CurrentLook() == (token.Look{}) {
			p.Framed = true
		}
	}
	return &p
}

func (m *OS) overlayGround() color.Color {
	if !m.Settings.PaneOverlays || theme.Depth() == chromekit.Depth16 || !overlay.FrameDrawn() {
		return nil
	}
	if g := m.paneGround(); g.on() {
		return g.bg
	}
	if theme.Current() == nil && m.host.bg == nil {
		return nil
	}
	return solidColor(m.terminalBg())
}

func (m *OS) overlayFrameInk() color.Color {
	if c := theme.ConfigColor(m.Settings.OverlayBorderColor); !isNilColor(c) {
		return c
	}
	if !m.Settings.PaneOverlays {
		return nil
	}
	return m.focusedBorderColor(m.focusedStateBorder(m.GetFocusedWindow()))
}
