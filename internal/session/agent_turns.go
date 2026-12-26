package session

import (
	"time"

	"tuios.dev/vt"
)

const agentMinTurn = 5 * time.Second

const jobEndSettle = 1500 * time.Millisecond

type agentTurn struct {
	since   int64
	workEnd int64
	overJob bool
	counted bool
	byJob   bool
	none    bool
}

func (s *Session) restsWithoutTurn(window string) bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return s.agentTurns[window].none
}

func agentStateFinishes(state AgentState) bool {
	return state == AgentStateIdle || state == AgentStateDone || state == AgentStateUnknown
}

func (s *Session) setTurnLocked(window string, turn agentTurn) {
	if s.agentTurns == nil {
		s.agentTurns = make(map[string]agentTurn)
	}
	s.agentTurns[window] = turn
}

func jobEnded(before, after string, state AgentState) bool {
	return before != "" && after == "" && (state == AgentStateIdle || state == AgentStateDone)
}

func (s *Session) noteAgentTurnsLocked(before lifecycleSnapshot, now int64) {
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		idx, ok := before.find(i, w.ID)
		if !ok {
			continue
		}
		prev := before.windows[idx]
		if by, ok := s.talked.Load(w.ID); ok && w.AgentState != prev.agentState {
			w.AgentTalked, _ = by.(bool)
		}
		if w.AgentState == AgentStateWorking && (prev.agentState != w.AgentState || prev.agentStateAt != w.AgentStateAt) {
			c := s.agentClaims[w.ID]
			c.quietAt = quietTick(time.Now())
			if prev.agentState != w.AgentState || c.turnAt == 0 {
				c.turnAt = c.quietAt
			}
			s.setAgentClaim(w.ID, c)
		}
		turn, running := s.agentTurns[w.ID]
		if jobEnded(prev.waitsOn, w.ShownWaitsOn(), w.AgentState) {
			if !turn.counted {
				s.countTurnLocked(w)
				s.setTurnLocked(w.ID, agentTurn{counted: true, byJob: true})
			}
			continue
		}
		if w.AgentState == prev.agentState {
			continue
		}
		running = running && !turn.counted
		overJob := w.ShownWaitsOn() != ""
		switch {
		case w.AgentState == AgentStateWorking:
			if prev.agentState != AgentStateNeedsInput || !running {
				since := now
				if running && turn.overJob {
					since = turn.since
				}
				s.setTurnLocked(w.ID, agentTurn{since: since})
				s.timeMarkSoon(w.PTYID, vt.MarkerAgentPrompt, now)
			}
		case prev.agentState == AgentStateWorking && agentStateFinishes(w.AgentState):
			since := turn.since
			if !running || since == 0 {
				since = prev.agentStateAt
			}
			end := now
			if turn.workEnd > 0 {
				end = turn.workEnd
			}
			switch {
			case turn.none:
			case overJob:
				s.setTurnLocked(w.ID, agentTurn{since: since, overJob: true})
			case w.AgentState == AgentStateDone || end-since >= int64(agentMinTurn):
				s.countTurnLocked(w)
				s.setTurnLocked(w.ID, agentTurn{counted: true})
			default:
				delete(s.agentTurns, w.ID)
			}
			s.timeMarkSoon(w.PTYID, vt.MarkerAgentDone, now)
		case w.AgentState == AgentStateDone && s.agentClaims[w.ID].source == AgentSourceProgram:
			if !overJob && !turn.byJob {
				s.countTurnLocked(w)
				s.setTurnLocked(w.ID, agentTurn{counted: true})
			}
		case overJob && running:
		case turn.counted && agentStateFinishes(w.AgentState):
			s.setTurnLocked(w.ID, agentTurn{counted: true})
		case w.AgentState != AgentStateNeedsInput:
			delete(s.agentTurns, w.ID)
		}
	}
	if len(s.agentTurns) > len(s.state.Windows) {
		live := make(map[string]struct{}, len(s.state.Windows))
		for i := range s.state.Windows {
			live[s.state.Windows[i].ID] = struct{}{}
		}
		for id := range s.agentTurns {
			if _, ok := live[id]; !ok {
				delete(s.agentTurns, id)
			}
		}
	}
}

func (s *Session) countTurnLocked(w *WindowState) {
	w.CompletionSeq++
	s.transientSave = false
	if s.completionAt == nil {
		s.completionAt = make(map[string]int)
	}
	s.completionAt[w.ID] = s.state.Version + 1
}

type clientLook struct {
	window string
	base   int
	turn   uint64
}

func lookOf(push *SessionState) clientLook {
	l := clientLook{window: push.FocusedWindowID, base: push.BaseVersion}
	if w, ok := findWindowState(push, l.window); ok {
		l.turn = w.CompletionSeq
	}
	return l
}

func (s *Session) noteLookLocked(l clientLook) {
	w, ok := findWindowState(s.state, l.window)
	if !ok {
		return
	}
	heard := l.turn >= w.CompletionSeq
	if l.base != 0 {
		heard = l.base >= s.completionAt[l.window]
	}
	if heard {
		s.markCompletionSeenLocked(l.window)
	}
}

func (s *Session) noteWorkEndLocked(windowID string, at int64) {
	turn, ok := s.agentTurns[windowID]
	if !ok {
		return
	}
	turn.workEnd = at
	s.agentTurns[windowID] = turn
}

func (s *Session) markCompletionSeenLocked(windowID string) {
	if windowID == "" {
		return
	}
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		if w.ID != windowID {
			continue
		}
		if s.completionSeen[w.ID] >= w.CompletionSeq {
			return
		}
		if s.completionSeen == nil {
			s.completionSeen = make(map[string]uint64)
		}
		s.completionSeen[w.ID] = w.CompletionSeq
		s.emit(SessionEvent{Type: eventCompletionSeen, Window: w.ID, completionSeq: w.CompletionSeq})
		return
	}
}

// MarkCompletionSeen records that the person has seen every turn a window has
// finished so far, which is what showing the pane to the person says.
func (s *Session) MarkCompletionSeen(windowID string) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	s.markCompletionSeenLocked(windowID)
}

// MarkTurnSeen records that the person has seen turn of a window. It does
// nothing when the window has finished a later turn since.
func (s *Session) MarkTurnSeen(windowID string, turn uint64) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if w, ok := findWindowState(s.state, windowID); ok && turn >= w.CompletionSeq {
		s.markCompletionSeenLocked(windowID)
	}
}

// MarkCompletionUnseen forgets that the person saw a window's last finished
// turn, which is what marking it unread in the Inbox says: the next client
// push with the window focused marks it seen again. It reports whether the
// window has finished a turn at all.
func (s *Session) MarkCompletionUnseen(windowID string) bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	for i := range s.state.Windows {
		w := &s.state.Windows[i]
		if w.ID != windowID {
			continue
		}
		if w.CompletionSeq == 0 {
			return false
		}
		if s.completionSeen[w.ID] >= w.CompletionSeq {
			s.completionSeen[w.ID] = w.CompletionSeq - 1
			s.emit(SessionEvent{Type: eventCompletionUnseen, Window: w.ID, completionSeq: w.CompletionSeq})
		}
		return true
	}
	return false
}

func (s *Session) finishedUnread(w *WindowState) bool {
	if w.CompletionSeq == 0 || !agentStateFinishes(w.AgentState) {
		return false
	}
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	return w.CompletionSeq > s.completionSeen[w.ID]
}

func (s *Session) withWindowState(windowID string, fn func(w WindowState, found bool)) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	for i := range s.state.Windows {
		if s.state.Windows[i].ID == windowID {
			fn(s.state.Windows[i], true)
			return
		}
	}
	fn(WindowState{}, false)
}

func (s *Session) timeMarkSoon(ptyID string, t vt.SemanticMarkerType, nowNano int64) {
	if ptyID == "" {
		return
	}
	go func() {
		if p := s.GetPTY(ptyID); p != nil {
			p.addTimeMark(t, nowNano/1e6)
		}
	}()
}
