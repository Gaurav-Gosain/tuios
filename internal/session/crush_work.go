package session

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

var crushChecks = []time.Duration{time.Second, 3 * time.Second, 6 * time.Second}

func (d *Daemon) checkCrushWork(window string, after []time.Duration) {
	sess := d.sessionHoldingWindow(window)
	if sess == nil || len(after) == 0 {
		return
	}
	at, ok := sess.crushWorkAt(window)
	if !ok {
		return
	}
	time.AfterFunc(after[0], func() {
		if now, ok := sess.crushWorkAt(window); !ok || now != at || d.ctx.Err() != nil || !d.windowRunsHarness(window, "crush") {
			return
		}
		pty, err := d.resolvePTYForTarget(sess, window)
		if err != nil {
			return
		}
		if _, rests := crushScreen(pty, d.agentMatcher.registry); !rests {
			d.checkCrushWork(window, after[1:])
			return
		}
		LogBasic("Crush waits at its empty box in window %s after it reported work", shortWindowID(window))
		sess.applyCrushState(window, at, AgentStateDone)
	})
}

func (s *Session) followCrush(window string, pty *PTY, reg *harness.Registry) {
	claim, held := s.agentClaimHeld(window)
	if !held || !claim.followScreen {
		return
	}
	busy, rests := crushScreen(pty, reg)
	state, _ := s.windowAgentState(window)
	switch {
	case busy && fanReadyStates[state.Name()]:
		s.applyCrushState(window, claim.herdrAt, AgentStateWorking)
	case rests && state == AgentStateWorking:
		s.applyCrushState(window, claim.herdrAt, AgentStateDone)
	}
}

func (s *Session) crushWorkAt(window string) (int64, bool) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	w, found := findWindowState(s.state, window)
	claim, held := s.agentClaims[window]
	return claim.herdrAt, found && held && claim.source == AgentSourceReport && claim.screenWins && w.AgentState == AgentStateWorking
}

func (s *Session) applyCrushState(window string, at int64, state AgentState) {
	prior, _ := s.agentClaimHeld(window)
	if prior.herdrAt != at {
		return
	}
	_, applied, err := s.ApplyAgentReport(window, AgentReport{State: state, Source: AgentSourceReport, Harness: "crush"})
	if err != nil || !applied {
		return
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	claim, held := s.agentClaims[window]
	if !held || claim.source != AgentSourceReport || claim.herdrAt != 0 {
		return
	}
	claim.herdrAt, claim.herdrAnchors, claim.screenWins, claim.followScreen = prior.herdrAt, prior.herdrAnchors, prior.screenWins, true
	s.agentClaims[window] = claim
}

func crushScreen(pty *PTY, reg *harness.Registry) (busy, rests bool) {
	tail, shown, below := pty.tailShownBelow(reg.ScreenLines("crush"))
	box := reg.ReadBox("crush", tail, shown, below)
	if !box.Known || box.Form || box.Blocked || len(shown) == 0 {
		return false, false
	}
	busy = strings.Contains(shown[len(shown)-1], "esc cancel")
	return busy, !busy && !box.Draft && !box.Cut
}
