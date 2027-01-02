package app

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
)

func (m *OS) agentSeen(windowID string, seq uint64) bool {
	return m.SidebarAgentSeen[windowID] && m.SidebarAgentSeenSeq[windowID] >= seq
}

// RailAgentState is the state the rail and the agents view show for a pane, and
// whether its finished turn has been seen: railAgentState, for a renderer that
// draws them from this model (tuios gui-bridge).
func (m *OS) RailAgentState(windowID, state string, seq uint64) (string, bool) {
	return m.railAgentState(windowID, state, seq)
}

// AgentSeenWindows lists the panes whose finished turn has been seen, in every
// session: the same bits the agents view groups other sessions' panes by.
func (m *OS) AgentSeenWindows() []string {
	out := make([]string, 0, len(m.SidebarAgentSeen))
	for _, w := range m.Windows {
		if w != nil && m.agentSeen(w.ID, w.AgentCompletionSeq) {
			out = append(out, w.ID)
		}
	}
	if m.DaemonClient != nil {
		for _, s := range m.DaemonClient.CachedSessions() {
			if s.Name == m.SessionName {
				continue
			}
			for i := range s.Windows {
				if w := &s.Windows[i]; w.DoneSeen || m.agentSeen(w.ID, w.CompletionSeq) {
					out = append(out, w.ID)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

func (m *OS) markAgentSeen(windowID string) {
	if windowID == "" || m.SidebarAgentSeen[windowID] {
		return
	}
	if m.SidebarAgentSeen == nil {
		m.SidebarAgentSeen = make(map[string]bool, 1)
	}
	m.SidebarAgentSeen[windowID] = true
	m.saveSidebarState()
}

func agentTransitionNotice(to string) (string, string) {
	switch to {
	case "needs_input":
		return sidebarStateWords(to), "warning"
	case "errored":
		return "errored", "error"
	case "done":
		return sidebarStateWords(to), "success"
	case "working":
		return "working", "info"
	case "idle":
		return "idle", "info"
	}
	return "", ""
}

func (m *OS) noteAgentState(w *terminal.Window, to string) {
	if w == nil || w.AgentState == to {
		return
	}
	from := w.AgentState
	w.AgentState = to
	m.noteAgentsSeen()
	focused := m.GetFocusedWindow() == w

	switch {
	case to != "done":
		if m.SidebarAgentSeen[w.ID] {
			delete(m.SidebarAgentSeen, w.ID)
			m.saveSidebarState()
		}
	case focused:
		m.markAgentSeen(w.ID)
	}
	if focused {
		m.markAgentSeenSeq(w.ID, w.AgentCompletionSeq)
	}
	m.noteThreadViewedLive(w)

	m.considerAgentAlert(w, from, to)
}

func (m *OS) noteAgentTurnWithin(w *terminal.Window) {
	if w == nil {
		return
	}
	m.noteAgentsSeen()
	if m.GetFocusedWindow() == w {
		if w.AgentState == "done" {
			m.markAgentSeen(w.ID)
		}
		m.markAgentSeenSeq(w.ID, w.AgentCompletionSeq)
	} else if m.SidebarAgentSeen[w.ID] {
		delete(m.SidebarAgentSeen, w.ID)
		m.saveSidebarState()
	}
	m.noteThreadViewedLive(w)
	m.considerAgentAlert(w, "working", w.AgentState)
}

func (m *OS) markFocusedAgentSeen(i int) {
	if i < 0 || i >= len(m.Windows) {
		return
	}
	w := m.Windows[i]
	if w == nil {
		return
	}
	m.noteAgentReturn(w)
	if w.AgentState == "done" {
		m.markAgentSeen(w.ID)
	}
	m.markAgentSeenSeq(w.ID, w.AgentCompletionSeq)
	m.markAgentSeenAt(w)
}

func (m *OS) markSwitchSeen() {
	if !m.switchSeenPending {
		return
	}
	m.switchSeenPending = false
	m.markFocusedAgentSeen(m.FocusedWindow)
	if w := m.GetFocusedWindow(); w != nil && w.AgentCompletionSeq > 0 {
		m.SyncStateToDaemon()
	}
}

var agentSeenAtNow = func() int64 { return time.Now().UnixNano() }

func (m *OS) markAgentSeenAt(w *terminal.Window) {
	if w == nil || w.ID == "" || (w.AgentState == "" && w.AgentCompletionSeq == 0) {
		return
	}
	if m.SidebarAgentSeenAt == nil {
		m.SidebarAgentSeenAt = make(map[string]int64, 1)
	}
	m.SidebarAgentSeenAt[w.ID] = agentSeenAtNow()
	m.saveSidebarState()
}

func (m *OS) agentAwaySince(windowID string) (int64, bool) {
	at, ok := m.SidebarAgentSeenAt[windowID]
	return at, ok && at > 0
}

func (m *OS) markAgentSeenSeq(windowID string, seq uint64) {
	if windowID == "" || seq == 0 || m.SidebarAgentSeenSeq[windowID] >= seq {
		return
	}
	if m.SidebarAgentSeenSeq == nil {
		m.SidebarAgentSeenSeq = make(map[string]uint64, 1)
	}
	m.SidebarAgentSeenSeq[windowID] = seq
	m.saveSidebarState()
}

func (m *OS) agentFinishedUnread(windowID, state string, seq uint64) bool {
	if seq == 0 || (state != "idle" && state != "unknown") {
		return false
	}
	return seq > m.SidebarAgentSeenSeq[windowID]
}

func (m *OS) railAgentState(windowID, state string, seq uint64) (string, bool) {
	if _, ok := m.paneAsk(windowID); ok {
		return "needs_input", false
	}
	if m.agentFinishedUnread(windowID, state, seq) {
		return "done", false
	}
	return state, m.agentSeen(windowID, seq)
}

func (m *OS) paneAsk(windowID string) (session.AttentionItem, bool) {
	if windowID == "" {
		return session.AttentionItem{}, false
	}
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		if it.Kind == session.AttentionAsk && it.Host == "" && !it.Stale && it.Window == windowID {
			return *it, true
		}
	}
	return session.AttentionItem{}, false
}

func (m *OS) paneAskNote(windowID, message, kind string) (string, string) {
	it, ok := m.paneAsk(windowID)
	if !ok || message != "" {
		return message, m.paneApprovalWord(windowID, kind)
	}
	return it.Summary, harness.PromptKindQuestion
}

func (m *OS) paneInboxMaps() (ask, word map[string]string) {
	for i := range m.Inbox.Items {
		it := &m.Inbox.Items[i]
		if it.Host != "" || it.Window == "" {
			continue
		}
		if it.Kind == session.AttentionAsk && !it.Stale {
			if ask == nil {
				ask = make(map[string]string)
			}
			if _, exists := ask[it.Window]; !exists {
				ask[it.Window] = it.Summary
			}
		}
		switch {
		case it.Kind == session.AttentionPlan:
			if word == nil {
				word = make(map[string]string)
			}
			if _, exists := word[it.Window]; !exists {
				word[it.Window] = inboxWordPlan
			}
		case it.Kind == session.AttentionApproval && len(it.Risk) > 0:
			if word == nil {
				word = make(map[string]string)
			}
			if _, exists := word[it.Window]; !exists {
				word[it.Window] = inboxWordRisky
			}
		}
	}
	return ask, word
}

func paneAskNoteFrom(ask, word map[string]string, windowID, message, kind string) (string, string) {
	if windowID != "" {
		if summary, ok := ask[windowID]; ok && message == "" {
			return summary, harness.PromptKindQuestion
		}
		if w, ok := word[windowID]; ok {
			return message, w
		}
	}
	return message, kind
}
