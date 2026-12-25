package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const keyFrameWait = 8 * time.Millisecond

type keyFrameDueMsg struct{}

// KeyWentToPane tells the model that the key it handles now went to a pane.
// The frame for the key then waits for the pane's answer, and is drawn after a
// few milliseconds if no answer comes. Until the pane answers, the frame has
// nothing new to show, and the answer would wait behind it.
func (m *OS) KeyWentToPane() {
	m.frameRate.paneKey = true
}

func (m *OS) holdKeyFrame() {
	fr := &m.frameRate
	if !fr.paneKey {
		return
	}
	fr.paneKey = false
	if m.renderSkipped || m.screen == nil || fr.program == nil {
		return
	}
	m.renderSkipped = true
	if fr.keyWaiting {
		return
	}
	fr.keyWaiting = true
	if fr.keyTimer != nil {
		fr.keyTimer.Reset(keyFrameWait)
		return
	}
	p := fr.program
	fr.keyTimer = time.AfterFunc(keyFrameWait, func() { p.Send(keyFrameDueMsg{}) })
}

func (m *OS) keyFrameHeld(msg tea.Msg) bool {
	_, key := msg.(tea.KeyPressMsg)
	return key && m.renderSkipped && m.frameRate.keyWaiting
}

func (m *OS) keyFrameDrawn() {
	if m.frameRate.keyWaiting {
		m.frameRate.keyWaiting = false
		m.frameRate.keyTimer.Stop()
	}
}
