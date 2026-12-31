package app

import (
	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

type resultTarget struct {
	session, window, pty, id, nonce string
}

func (m *OS) resultTarget() *resultTarget {
	w := m.GetFocusedWindow()
	if w == nil || w.ResultID == "" || w.PTYID == "" || m.learnFiles() || !m.IsDaemonSession {
		return nil
	}
	if place := m.paneFilesPlace(w); place.host != "" || place.why != "" {
		return nil
	}
	nonce := m.inboxNonce()
	if nonce == "" {
		return nil
	}
	return &resultTarget{m.SessionName, w.ID, w.PTYID, w.ResultID, nonce}
}

func (m *OS) resultCurrent(t *resultTarget) bool {
	current := m.resultTarget()
	return current != nil && *current == *t
}

func (m *OS) openResultLog() tea.Cmd {
	key := m.resultTarget()
	if key == nil {
		m.ShowNotification("No result is available. Select a local pane with a result.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	m.CloseQuickLook()
	t := quickLookTarget{name: "Result log", result: key}
	ql := &m.quickLook
	ql.open, ql.free, ql.inside, ql.target = true, true, true, t
	call, ascii := m.inboxCaller(), chromekit.UseASCII()
	summary := printableTitle(m.GetFocusedWindow().ResultSummary)
	return func() tea.Msg {
		raw, err := call("preview-result", map[string]any{"session": key.session, "window": key.window, "result_id": key.id, "human_nonce": key.nonce}, paneLogTimeout)
		r := &quickLookResult{target: t, kind: "error", note: "Cannot read the log. Check the tool report."}
		var reply struct {
			Text      string `json:"text"`
			Truncated bool   `json:"truncated"`
		}
		if err != nil {
			r.note = quickLookErrorText(t, err)
		} else if jsonx.Unmarshal(raw, &reply) == nil {
			r.kind, r.note, r.stopped = "text", "", true
			r.size, r.endOff, r.firstLine = int64(len(reply.Text)), int64(len(reply.Text)), 1
			if reply.Truncated {
				r.target.name = "Result log (first 256 KiB)"
			}
			r.lines, r.spans, r.cutLong = quickLookLines("", reply.Text, ascii)
		}
		if r.kind == "error" {
			r.note = summary + ". " + r.note
		}
		return quickLookMsg{res: r}
	}
}
