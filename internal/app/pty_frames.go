package app

import (
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func (m *OS) takeFrames(window *terminal.Window, ptyID string, tapped bool) {
	client := m.DaemonClient
	if tapped || !client.HasFeature(session.FeaturePTYFrames) || !client.HasFeature(session.FeatureRemoteHistory) {
		client.OnPTYFrame(ptyID, nil)
		window.SetLagReporter(nil)
		window.SetDrawnReporter(nil)
		return
	}
	client.OnPTYFrame(ptyID, func(state *session.TerminalState) {
		applyPTYFrame(window, state)
	})
	window.SetLagReporter(func() { client.ReportPTYLag(ptyID) })
	if client.HasFeature(session.FeaturePTYFrameAcks) {
		window.SetDrawnReporter(func(seq int64) { client.ReportPTYFrameDrawn(ptyID, seq) })
	} else {
		window.SetDrawnReporter(nil)
	}
}

func applyPTYFrame(w *terminal.Window, state *session.TerminalState) {
	w.DiscardPendingOutput()
	w.ResizeEmulatorToSnapshot(state.Width, state.Height)
	w.LockIO()
	if w.Terminal != nil {
		w.Terminal.ClearScrollback()
		session.ApplyTerminalState(w.Terminal, state)
		w.NoteDaemonHistory(state.ScrollbackBase, state.ScrollbackEpoch, state.ScrollbackNumbered)
	}
	w.UnlockIO()
	w.SetAltScreen(state.IsAltScreen)
	w.FrameApplied(state.Seq)
}
