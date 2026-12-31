package app

import (
	"errors"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	lastOutputNoMarks    = "No command marks. Turn on shell integration."
	lastOutputNoCommand  = "No command has finished in this pane yet."
	lastOutputEmpty      = "The last command printed no output."
	lastOutputNoPane     = "No pane is open. Open a pane and run a command."
	lastOutputCutWarning = " The start is no longer in the scrollback."
)

type lastOutputMsg struct {
	seq       uint64
	text      string
	truncated bool
	reason    string
	err       error
}

// CopyLastCommandOutput copies what the focused pane's last finished command
// printed, as tuios capture-pane --last-command reads it, to the clipboard.
// A daemon session asks the daemon, which holds the whole scrollback. A
// standalone session reads the pane's own emulator.
func (m *OS) CopyLastCommandOutput() tea.Cmd {
	w := m.GetFocusedWindow()
	if w == nil || w.Terminal == nil {
		m.ShowNotification(lastOutputNoPane, "warning", m.Settings.NotificationDuration)
		return nil
	}
	m.CancelPendingCopy()
	seq := m.selectionSeq
	if m.IsDaemonSession && m.DaemonClient != nil {
		req := scrollbackCaptureRequest{
			Session: m.SessionName,
			Window:  w.ID,
			Host:    m.AttachedHost,
			Build:   m.DaemonClient.ClientVersion(),
		}
		return func() tea.Msg {
			msg := captureLastOutput(req)
			msg.seq = seq
			return msg
		}
	}
	w.RLockIO()
	text, truncated, ok := session.LastCommandText(w.Terminal, true)
	marks := w.Terminal.SemanticMarkers()
	hasMarks := marks != nil && marks.Len() > 0
	w.RUnlockIO()
	msg := lastOutputMsg{seq: seq, text: text, truncated: truncated}
	switch {
	case !ok && hasMarks:
		msg.reason = lastOutputNoCommand
	case !ok:
		msg.reason = lastOutputNoMarks
	}
	return m.applyLastOutput(msg)
}

func captureLastOutput(req scrollbackCaptureRequest) lastOutputMsg {
	c, err := dialSessionDaemon(req.Host, req.Build)
	if err != nil {
		return lastOutputMsg{err: err}
	}
	defer func() { _ = c.Close() }()
	raw, err := c.CallWithTimeout("capture-pane", map[string]any{
		"session": req.Session,
		"window":  req.Window,
		"source":  "last-command-output",
		"unwrap":  true,
	}, scrollbackCaptureTimeout)
	if err != nil {
		if verr, ok := errors.AsType[*session.VerbCallError](err); ok && verr.Code == session.ErrVerbNoShellIntegration {
			if strings.HasPrefix(verr.Message, "no command has finished") {
				return lastOutputMsg{reason: lastOutputNoCommand}
			}
			return lastOutputMsg{reason: lastOutputNoMarks}
		}
		return lastOutputMsg{err: err}
	}
	var res struct {
		Content   string `json:"content"`
		Truncated bool   `json:"truncated"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return lastOutputMsg{err: err}
	}
	return lastOutputMsg{text: res.Content, truncated: res.Truncated}
}

func (m *OS) applyLastOutput(msg lastOutputMsg) tea.Cmd {
	if msg.seq != m.selectionSeq {
		return nil
	}
	dur := m.Settings.NotificationDuration
	switch {
	case msg.err != nil:
		m.LogError("Could not read the last command output: %v", msg.err)
		m.ShowNotification("tuios cannot read the last command output: "+msg.err.Error(), "error", dur)
		return nil
	case msg.reason != "":
		m.ShowNotification(msg.reason, "info", dur*2)
		return nil
	}
	text := strings.TrimRight(msg.text, "\n")
	if strings.TrimSpace(text) == "" {
		m.ShowNotification(lastOutputEmpty, "info", dur)
		return nil
	}
	lines := strings.Count(text, "\n") + 1
	note := "Copied " + strconv.Itoa(lines) + " lines of the last command output."
	if lines == 1 {
		note = "Copied 1 line of the last command output."
	}
	if msg.truncated {
		note += lastOutputCutWarning
	}
	m.CancelPendingCopy()
	m.NoteCopyFlash(m.GetFocusedWindow())
	m.ShowNotification(note, "success", dur)
	return batchCmds(m.clipboardWriteCmd(text), m.SaveToPasteBuffers(text))
}
