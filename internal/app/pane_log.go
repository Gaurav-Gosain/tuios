package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

const paneLogBadge = "[log]"

const paneLogTimeout = 10 * time.Second

type paneLogDoneMsg struct {
	started bool
	path    string
	err     error
}

type paneLogRequest struct {
	Session, Window, Host, Build string
}

// TogglePaneLog starts a log of the focused pane in the folder
// daemon.pane_log_dir names, or stops the pane's pipe when it has one, as
// tmux pipe-pane -o does. The daemon writes the log, so it goes on after this
// client detaches, and every client of the session sees the title badge.
func (m *OS) TogglePaneLog() tea.Cmd {
	w := m.GetFocusedWindow()
	if w == nil {
		m.ShowNotification("No pane is open. Open a pane to log it.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	if !m.IsDaemonSession || m.DaemonClient == nil {
		m.ShowNotification("Pane logs need a daemon session. Start one with tuios new.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	req := paneLogRequest{
		Session: m.SessionName,
		Window:  w.ID,
		Host:    m.AttachedHost,
		Build:   m.DaemonClient.ClientVersion(),
	}
	return func() tea.Msg { return togglePaneLogInDaemon(req) }
}

func togglePaneLogInDaemon(req paneLogRequest) paneLogDoneMsg {
	c, err := dialSessionDaemon(req.Host, req.Build)
	if err != nil {
		return paneLogDoneMsg{err: err}
	}
	defer func() { _ = c.Close() }()
	raw, err := c.CallWithTimeout("pipe-pane", map[string]any{
		"session": req.Session,
		"window":  req.Window,
		"log":     true,
		"toggle":  true,
	}, paneLogTimeout)
	if err != nil {
		return paneLogDoneMsg{err: err}
	}
	var res struct {
		Type    string `json:"type"`
		Path    string `json:"path"`
		Command string `json:"command"`
	}
	_ = jsonx.Unmarshal(raw, &res)
	return paneLogDoneMsg{started: res.Type == "pipe_open", path: res.Path}
}

func (m *OS) applyPaneLogDone(msg paneLogDoneMsg) {
	d := m.Settings.NotificationDuration
	switch {
	case msg.err != nil:
		m.LogError("Could not change the pane log: %v", msg.err)
		note := "tuios cannot change the pane log: " + msg.err.Error()
		if refusal := linkRefusal("", msg.err); refusal != "" {
			note = refusal
		}
		m.ShowNotification(note, "warning", d)
	case msg.started:
		m.ShowNotification("The pane log is on. File: "+shortenHome(msg.path), "info", d)
	case msg.path != "":
		m.ShowNotification("The pane log is off. File: "+shortenHome(msg.path), "info", d)
	default:
		m.ShowNotification("The pane pipe is off.", "info", d)
	}
}
