package app

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type ckDispatchMsg struct {
	st      session.DispatchStatus
	project string
	err     error
	set     bool
	host    string
	gen     uint64
}

func (m *OS) cockpitDispatchCmd() tea.Cmd {
	ck := &m.Inbox.ck
	ck.dispatchGen++
	gen := ck.dispatchGen
	ck.dispatch, ck.dispatchBoard, ck.dispatchBusy = nil, "", false
	ck.dispatchSteps, ck.dispatchThen = 0, ""
	if m.SessionName == "" || (m.DaemonClient == nil && m.Inbox.call == nil) {
		return nil
	}
	call, sess, host := m.inboxActCaller(), m.SessionName, m.AttachedHost
	dir, win := "", ""
	switch {
	case m.AttachedHost != "":
		if w := m.GetFocusedWindow(); w != nil {
			win = w.ID
		}
	case !m.BrowserClient && (!m.RemoteClient || m.SSHIsLoopback):
		dir = m.spawnFolder()
	}
	return func() tea.Msg {
		project := session.FolderProject(dir)
		params := map[string]any{"session": sess}
		switch {
		case project != "":
			params = map[string]any{"project": project}
		case win != "":
			params["window"] = win
		}
		raw, err := call("get-task-dispatch", params, 5*time.Second)
		msg := ckDispatchMsg{project: project, err: err, host: host, gen: gen}
		if err == nil {
			msg.err = jsonx.Unmarshal(raw, &msg.st)
		}
		return msg
	}
}

func (m *OS) applyDispatch(msg ckDispatchMsg) {
	ck := &m.Inbox.ck
	if msg.host != m.AttachedHost || msg.gen != ck.dispatchGen {
		return
	}
	if msg.set {
		ck.dispatchBusy = false
	}
	if msg.err != nil {
		if msg.set {
			m.ShowNotification("Dispatch did not change: "+printableTitle(inboxActErr(msg.err, m.AttachedHost)), "error", m.Settings.NotificationDuration)
		}
		return
	}
	st := msg.st
	if b := st.Board; msg.set && b != nil && b.Preset != nil && b.Mode == session.DispatchAuto {
		m.ShowNotification("Auto starts "+printableTitle(b.Preset.Agent)+" for each open card. ctrl+x pauses it.", "info", m.Settings.NotificationDuration)
	}
	ck.dispatch = &st
	if st.Board != nil {
		ck.dispatchBoard = st.Board.Board
	}
	m.cockpitTouch()
}

func (m *OS) applyDispatchEvent(action, reason string, st *session.DispatchStatus) {
	ck := &m.Inbox.ck
	next := *st
	next.Board = nil
	if ck.dispatchBoard != "" {
		row := session.DispatchBoardRow{Board: ck.dispatchBoard, Mode: session.DispatchManual}
		if ck.dispatch != nil && ck.dispatch.Board != nil {
			row = *ck.dispatch.Board
			row.Mode, row.Failures, row.Stopped = session.DispatchManual, 0, ""
		}
		for _, b := range st.Boards {
			if b.Board == ck.dispatchBoard {
				row = b
			}
		}
		next.Board = &row
	}
	ck.dispatch = &next
	if action == "stopped" && reason != "" {
		m.ShowNotification("Task dispatch stopped: "+printableTitle(reason)+". Press ctrl+x on the board to start it again.", "warning", m.Settings.NotificationDuration*2)
	}
	m.cockpitTouch()
}

func dispatchCounts(b *session.DispatchBoardRow) string {
	if b == nil || b.Mode != session.DispatchAuto {
		return ""
	}
	out := strconv.Itoa(b.Running) + " running"
	if b.Waiting > 0 {
		out += ", " + strconv.Itoa(b.Waiting) + " waiting for a free machine"
	}
	return out
}

func dispatchHeld(st *session.DispatchStatus) string {
	switch {
	case st == nil:
		return ""
	case st.Paused:
		return "Paused"
	case st.Stopped != "":
		return "Stopped: " + st.Stopped
	case st.Board != nil && st.Board.Stopped != "":
		return "Stopped: " + st.Board.Stopped
	case st.QuietNow:
		return "Quiet hours"
	}
	return ""
}

func (m *OS) setDispatch(params map[string]any, nonce string) tea.Cmd {
	ck := &m.Inbox.ck
	ck.dispatchBusy = true
	gen := ck.dispatchGen
	params["human_nonce"] = nonce
	call, host := m.inboxActCaller(), m.AttachedHost
	project := ""
	if ck.dispatch != nil && ck.dispatch.Board != nil {
		project = ck.dispatch.Board.Project
	}
	return func() tea.Msg {
		raw, err := call("set-task-dispatch", params, 5*time.Second)
		msg := ckDispatchMsg{project: project, err: err, set: true, host: host, gen: gen}
		if err == nil {
			msg.err = jsonx.Unmarshal(raw, &msg.st)
		}
		return msg
	}
}

func (m *OS) dispatchReady() bool {
	ck := &m.Inbox.ck
	if !ck.board {
		return false
	}
	if ck.dispatch == nil || ck.dispatch.Board == nil {
		m.ShowNotification("This tuios cannot dispatch task cards, or the board is not read yet.", "info", m.Settings.NotificationDuration)
		return false
	}
	return true
}

// CockpitDispatchMode is ctrl+t on the board: the shown board from manual to
// pull, to auto, and back to manual. Auto starts the board's preset agent for
// each open card; a board with no preset yet takes the New agent sheet's
// saved preset (ctrl+s there), else Claude Code on this machine, with the
// agent's own permission mode. A press before the daemon has answered the
// last change counts too: it moves the board on once the answer is here.
func (m *OS) CockpitDispatchMode() tea.Cmd {
	if !m.dispatchReady() {
		return nil
	}
	nonce, ok := m.tmlNonce()
	if !ok {
		return nil
	}
	if m.Inbox.ck.dispatchBusy {
		m.Inbox.ck.dispatchSteps++
		return nil
	}
	return m.stepDispatchMode(1, nonce)
}

func (m *OS) dispatchNext() tea.Cmd {
	ck := &m.Inbox.ck
	if ck.dispatchBusy {
		return nil
	}
	if action := ck.dispatchThen; action != "" {
		ck.dispatchThen = ""
		return m.setDispatch(map[string]any{"action": action}, m.inboxNonce())
	}
	steps := ck.dispatchSteps
	ck.dispatchSteps = 0
	if steps == 0 || ck.dispatch == nil || ck.dispatch.Board == nil {
		return nil
	}
	return m.stepDispatchMode(steps, m.inboxNonce())
}

func (m *OS) stepDispatchMode(steps int, nonce string) tea.Cmd {
	b := m.Inbox.ck.dispatch.Board
	modes := []string{session.DispatchManual, session.DispatchPull, session.DispatchAuto}
	mode := modes[(max(slices.Index(modes, b.Mode), 0)+steps)%len(modes)]
	if mode == b.Mode {
		return nil
	}
	params := map[string]any{"action": "mode", "mode": mode}
	if mode == session.DispatchAuto && b.Preset == nil {
		params["agent"] = "claude"
		if pr := m.Inbox.ck.spawnPreset; pr != nil {
			params["agent"], params["model"], params["effort"], params["permission_mode"], params["machine"] = cmp.Or(pr.Agent, "claude"), pr.Model, pr.Effort, pr.Permission, pr.Host
			if pr.Host != "" && pr.Host == m.AttachedHost {
				params["machine"] = ""
			}
		}
	}
	if b.Project != "" {
		params["project"] = b.Project
	} else {
		params["session"] = b.Session
	}
	return m.setDispatch(params, nonce)
}

// CockpitDispatchPause is ctrl+x on the board, and the palette's row: pause
// all dispatch, or start it again when a pause or a stop holds it. Before the
// daemon has answered the last change, it waits for that answer.
func (m *OS) CockpitDispatchPause() tea.Cmd {
	ck := &m.Inbox.ck
	resume := dispatchHeld(ck.dispatch) != "" && dispatchHeld(ck.dispatch) != "Quiet hours"
	var nonce string
	var ok bool
	if resume {
		nonce, ok = m.tmlNonce()
	} else {
		nonce, ok = m.signedNonce()
	}
	if !ok {
		return nil
	}
	action := "pause"
	if resume {
		action = "resume"
	}
	if ck.dispatchBusy {
		ck.dispatchThen = action
		return nil
	}
	return m.setDispatch(map[string]any{"action": action}, nonce)
}

// DispatchSet is the palette's pause and resume rows. They act from
// anywhere, so they do not need the board open.
func (m *OS) DispatchSet(action string) tea.Cmd {
	if m.SessionName == "" || (m.DaemonClient == nil && m.Inbox.call == nil) {
		m.ShowNotification("Task dispatch needs a daemon session.", "info", m.Settings.NotificationDuration)
		return nil
	}
	nonce, ok := m.signedNonce()
	if action == "resume" {
		nonce, ok = m.tmlNonce()
	}
	if !ok {
		return nil
	}
	cmd := m.setDispatch(map[string]any{"action": action}, nonce)
	word := map[string]string{"pause": "paused", "resume": "on again"}[action]
	m.ShowNotification("Task dispatch is "+word+".", "info", m.Settings.NotificationDuration)
	return cmd
}
