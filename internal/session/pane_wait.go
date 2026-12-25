package session

import (
	"slices"
	"strings"
)

type paneWait struct {
	window string
	text   string
}

func waitSubject(condition string) string {
	switch condition {
	case "agent-message":
		return "mail"
	case waitFile, waitChanged:
		return "a file"
	case waitPid:
		return "a process"
	case "window-output":
		return "output"
	case "window-exit":
		return "a pane to close"
	case "window-idle":
		return "a quiet pane"
	case "agent-state":
		return "an agent"
	case "session-exists":
		return "a session"
	case "hold-released":
		return "a hold"
	case waitCommandFinished:
		return "a command"
	}
	return ""
}

// Keep the wait on the connection's lifetime. A snapshot shows it without
// changing the harness report, ending its turn or making it ready for input.
func (d *Daemon) showPaneWait(cs *connState, conditions ...string) func() {
	ref := d.callerPaneRef(cs)
	if ref == nil {
		return func() {}
	}
	s := d.sessionHoldingWindow(ref.Window)
	if s == nil {
		return func() {}
	}
	var subjects []string
	for _, condition := range conditions {
		if subject := waitSubject(condition); subject != "" && !slices.Contains(subjects, subject) {
			subjects = append(subjects, subject)
		}
	}
	if len(subjects) == 0 {
		return func() {}
	}
	wait := &paneWait{ref.Window, "for " + strings.Join(subjects, " or ")}
	_ = s.mutateState(func(st *SessionState) error {
		if w, ok := findWindowState(st, ref.Window); !ok || !isAgentWindow(w) {
			return errNoTaskMove
		}
		s.paneWaits = append(s.paneWaits, wait)
		return nil
	})
	return func() {
		_ = s.mutateState(func(*SessionState) error {
			i := slices.Index(s.paneWaits, wait)
			if i < 0 {
				return errNoTaskMove
			}
			s.paneWaits = slices.Delete(s.paneWaits, i, i+1)
			return nil
		})
	}
}

func (s *Session) showPaneWaitsLocked(state *SessionState) {
	if len(s.paneWaits) == 0 {
		return
	}
	for i := range state.Windows {
		s.showPaneWaitLocked(&state.Windows[i])
	}
}

//go:noinline
func (s *Session) showPaneWaitLocked(w *WindowState) {
	for _, wait := range s.paneWaits {
		if w.ID != wait.window {
			continue
		}
		switch w.AgentState {
		case AgentStateWorking, AgentStateIdle, AgentStateDone:
			w.AgentWaitsOn = wait.text
			if w.AgentReason == AgentReasonSilent {
				w.AgentReason = ""
			}
		}
	}
}
