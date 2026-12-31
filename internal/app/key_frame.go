package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

const keyFrameWait = 8 * time.Millisecond

type keyFrameDueMsg struct{}

// KeyWentToPane tells the model that the key it handles now went to a pane.
// The frame for the key then waits for the pane's answer, and is drawn after a
// few milliseconds if no answer comes. Until the pane answers, the frame has
// nothing new to show, and the answer would wait behind it.
func (m *OS) KeyWentToPane() {
	fr := &m.frameRate
	fr.paneKey = true
	fr.lastAnswered = time.Time{}
	fr.replyUntil = time.Time{}
	w := m.GetFocusedWindow()
	if w == nil {
		return
	}
	fr.replyPane, fr.replyFrames = w.ID, terminal.ReplyReads
	fr.replyUntil = time.Now().Add(answerWindow)
	w.ExpectReply(fr.replyUntil)
}

func (m *OS) replyPending() bool {
	w := m.GetFocusedWindow()
	return w != nil && w.ID == m.frameRate.replyPane && w.HasNewOutput.Load()
}

func (m *OS) handleKeyFrameDue() tea.Cmd {
	if !m.frameRate.keyWaiting || !m.replyPending() {
		m.renderSkipped = !m.frameRate.keyWaiting
		return nil
	}
	m.frameRate.keyWaiting = false
	open, _, due := m.takePaneOutput(time.Now())
	m.renderSkipped = !open
	return due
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
