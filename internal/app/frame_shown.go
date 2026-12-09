package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

// FrameShownMsg tells the model that the host drew the frames written so far.
// A host that calls SetFrameShown sends it after each frame it draws.
type FrameShownMsg struct{}

// SetFrameShown is for a host that draws at its own pace, as a browser draws
// once per animation frame. While shown reports false, the host has not drawn
// the last frame yet, so pane output and input wait for FrameShownMsg instead
// of composing a frame the host would never draw. A key that comes after the
// host drew still composes at once, so only a burst waits. A host that cannot
// draw, such as a hidden browser tab, still sends FrameShownMsg after a short
// wait, so the screen moves on at a few frames a second.
func (m *OS) SetFrameShown(shown func() bool) {
	m.frameShown = shown
}

func (m *OS) frameNotShown() bool {
	if m.frameShown == nil || m.frameShown() {
		return false
	}
	m.frameRate.shownWanted = true
	return true
}

func (m *OS) holdInputFrame() {
	if m.frameNotShown() {
		m.renderSkipped = true
		m.frameRate.inputWanted = true
	}
}

func (m *OS) handleFrameShown() tea.Cmd {
	if !m.frameRate.shownWanted {
		m.renderSkipped = true
		return nil
	}
	m.frameRate.shownWanted = false
	input := m.frameRate.inputWanted
	m.frameRate.inputWanted = false
	_, changed, due := m.takePaneOutput(time.Now())
	m.renderSkipped = !changed && !input
	return due
}
