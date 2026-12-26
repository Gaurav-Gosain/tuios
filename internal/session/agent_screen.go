package session

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

const screenScanInterval = 250 * time.Millisecond

const screenSettleDelay = 400 * time.Millisecond

func screenVerdict(pty *PTY, hid string, reg *harness.Registry) (v agentVerdict, looked bool) {
	lines := reg.ScreenLines(hid)
	if lines <= 0 {
		return agentVerdict{}, false
	}
	return screenVerdictOn(pty.tailText(lines), hid, reg)
}

//go:noinline
func screenVerdictOn(rawTail []string, hid string, reg *harness.Registry) (v agentVerdict, looked bool) {
	tail := harness.DialogRows(hid, rawTail)
	if len(tail) == 0 {
		return agentVerdict{}, false
	}
	state, rule, ok := reg.Classify(hid, tail)
	if !ok {
		return agentVerdict{}, true
	}
	msg, kind := screenRuleMessage(reg, hid, rule, tail), reg.RuleKind(hid, rule)
	if hid == "antigravity" && AgentState(state) == AgentStateNeedsInput {
		if p, ok := reg.ScreenPrompt(hid, tail, tail); ok && p.Answerable() && !p.FolderTrust {
			msg = p.Kind + ": " + p.Message
		}
	}
	if AgentState(state) == AgentStateLimitReached {
		kind = ""
		line := strings.TrimLeft(reg.RulePrompt(hid, rule, tail), "⎿ ")
		if line == "" {
			line = reg.RuleMessage(hid, rule)
		}
		msg = harness.LimitMessage(line, reg.RuleLimitReset(hid, rule, tail))
	}
	return agentVerdict{
		ok:      true,
		state:   AgentState(state),
		message: msg,
		kind:    kind,
		source:  AgentSourceScreen,
	}, true
}

func promptBoxEmpty(pty *PTY, hid string, reg *harness.Registry) bool {
	if !reg.HasBoxRule(hid) {
		return true
	}
	if pty == nil {
		return false
	}
	box := readBox(pty, hid, reg)
	return box.Known && !box.Draft
}

func screenBlocked(pty *PTY, hid string, reg *harness.Registry) (agentVerdict, bool) {
	if pty == nil {
		return agentVerdict{}, false
	}
	v, _ := screenVerdict(pty, hid, reg)
	return v, v.state == AgentStateNeedsInput
}

func (s *Session) releaseScreenIdle(windowID string) {
	if claim, held := s.agentClaimHeld(windowID); !held || claim.source != AgentSourceScreen {
		return
	}
	if state, _ := s.windowAgentState(windowID); state != AgentStateIdle {
		return
	}
	s.yieldAgentClaim(windowID, AgentSourceScreen)
}

func screenRuleMessage(reg *harness.Registry, hid string, rule int, tail []string) string {
	if prompt := reg.RulePrompt(hid, rule, tail); prompt != "" {
		if kind := reg.RuleKind(hid, rule); kind != "" && !(reg.RuleShowsDialog(hid, rule) && strings.HasPrefix(prompt, "approve ")) {
			return kind + ": " + prompt
		}
		return prompt
	}
	return reg.RuleMessage(hid, rule)
}

func (s *Session) agentHarnessOf(ptyID string) (windowID, harnessID string) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	for i := range s.state.Windows {
		if w := &s.state.Windows[i]; w.PTYID == ptyID {
			if !s.agentInPane(w) {
				return w.ID, ""
			}
			return w.ID, w.AgentHarness
		}
	}
	return "", ""
}

func (p *PTY) tailText(lines int) []string {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	if p.terminal == nil {
		return nil
	}
	return p.terminal.TailText(lines)
}

func (p *PTY) screenScanDue(now int64) bool {
	if now-p.lastScreenScan.Load() < int64(screenScanInterval) {
		return false
	}
	p.lastScreenScan.Store(now)
	return true
}

func (p *PTY) hasScreenLook() bool {
	return p.screenLookSet.Load()
}

func (p *PTY) setScreenLook(f func()) {
	p.screenSettleMu.Lock()
	p.screenLook = f
	p.screenLookSet.Store(f != nil)
	p.screenSettleMu.Unlock()
}

func (p *PTY) armScreenSettle() {
	p.armScreenSettleAt(time.Now().UnixNano())
}

func (p *PTY) armScreenSettleAt(now int64) {
	if !p.screenLookSet.Load() {
		return
	}
	p.settleAt.Store(now)
	if p.settleArmed.Load() {
		return
	}
	p.screenSettleMu.Lock()
	defer p.screenSettleMu.Unlock()
	if p.screenLook == nil || p.settleArmed.Load() {
		return
	}
	p.settleArmed.Store(true)
	if p.screenSettle == nil {
		p.screenSettle = time.AfterFunc(screenSettleDelay, p.onScreenSettle)
		return
	}
	p.screenSettle.Reset(screenSettleDelay)
}

func (p *PTY) onScreenSettle() {
	p.screenSettleMu.Lock()
	if !p.settleArmed.Load() || p.screenSettle == nil {
		p.screenSettleMu.Unlock()
		return
	}
	elapsed := time.Now().UnixNano() - p.settleAt.Load()
	if rem := screenSettleDelay - time.Duration(elapsed); rem > 0 {
		p.screenSettle.Reset(rem)
		p.screenSettleMu.Unlock()
		return
	}
	p.settleArmed.Store(false)
	f := p.screenLook
	p.screenSettleMu.Unlock()
	p.flushPendingOutput()
	if f != nil {
		f()
	}
}

func (p *PTY) armOutputFlush(delay time.Duration) {
	if p.outputFlushArmed.Load() {
		return
	}
	if delay <= 0 {
		delay = time.Millisecond
	}
	p.outputFlushMu.Lock()
	if p.outputFlushArmed.Load() {
		p.outputFlushMu.Unlock()
		return
	}
	p.outputFlushArmed.Store(true)
	if p.outputFlushTimer == nil {
		p.outputFlushTimer = time.AfterFunc(delay, p.onOutputFlush)
	} else {
		p.outputFlushTimer.Reset(delay)
	}
	p.outputFlushMu.Unlock()
}

func (p *PTY) onOutputFlush() {
	p.outputFlushMu.Lock()
	if !p.outputFlushArmed.Load() {
		p.outputFlushMu.Unlock()
		return
	}
	p.outputFlushArmed.Store(false)
	p.outputFlushMu.Unlock()
	if flush := p.outputFlush.Load(); flush != nil {
		(*flush)()
	}
}

func (p *PTY) flushPendingOutput() {
	p.outputFlushMu.Lock()
	p.outputFlushArmed.Store(false)
	if p.outputFlushTimer != nil {
		p.outputFlushTimer.Stop()
	}
	p.outputFlushMu.Unlock()
	if flush := p.outputFlush.Load(); flush != nil {
		(*flush)()
	}
}

func (p *PTY) runScreenLook() {
	p.screenSettleMu.Lock()
	f := p.screenLook
	p.screenSettleMu.Unlock()
	if f != nil {
		f()
	}
}

func (p *PTY) stopScreenSettle() {
	p.screenSettleMu.Lock()
	p.settleArmed.Store(false)
	if p.screenSettle != nil {
		p.screenSettle.Stop()
		p.screenSettle = nil
	}
	p.screenSettleMu.Unlock()
	p.flushPendingOutput()
	p.outputFlushMu.Lock()
	if p.outputFlushTimer != nil {
		p.outputFlushTimer.Stop()
		p.outputFlushTimer = nil
	}
	p.outputFlushMu.Unlock()
}

func (s *Session) noteAgentWaitsOn(windowID, waits string) {
	s.stateMu.RLock()
	same, shown := false, false
	if w, ok := findWindowState(s.state, windowID); ok {
		same, shown = w.AgentWaitsOn == waits, w.ShownWaitsOn() != ""
	}
	s.stateMu.RUnlock()
	if waits == "" && shown {
		s.jobEndSoon(windowID)
		return
	}
	s.jobEndMu.Lock()
	if t := s.jobEnds[windowID]; t != nil {
		t.Stop()
		delete(s.jobEnds, windowID)
	}
	s.jobEndMu.Unlock()
	if !same {
		s.setAgentWaitsOn(windowID, waits)
	}
}

func (s *Session) jobEndSoon(windowID string) {
	s.jobEndMu.Lock()
	defer s.jobEndMu.Unlock()
	if s.jobEnds[windowID] != nil {
		return
	}
	if s.jobEnds == nil {
		s.jobEnds = make(map[string]*time.Timer)
	}
	var t *time.Timer
	t = time.AfterFunc(jobEndSettle, func() {
		s.jobEndMu.Lock()
		mine := s.jobEnds[windowID] == t
		if mine {
			delete(s.jobEnds, windowID)
		}
		s.jobEndMu.Unlock()
		if mine {
			s.setAgentWaitsOn(windowID, "")
		}
	})
	s.jobEnds[windowID] = t
}

func (s *Session) setAgentWaitsOn(windowID, waits string) {
	_ = s.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, windowID)
		if err != nil || st.Windows[i].AgentWaitsOn == waits {
			return errNoTaskMove
		}
		st.Windows[i].AgentWaitsOn = waits
		return nil
	})
}

// ShownWaitsOn is what the agent of a pane at rest still runs, such as
// "1 background shell", and "" in every state but done and idle.
func (w WindowState) ShownWaitsOn() string {
	switch w.ShownAgentState() {
	case AgentStateDone, AgentStateIdle:
		return w.AgentWaitsOn
	}
	return ""
}

func programSaysOnlyJob(claim agentClaim, w *WindowState) bool {
	return claim.source == AgentSourceProgram && w.AgentState == AgentStateWorking && w.AgentWaitsOn != ""
}

func (s *Session) programSaysOnlyJob(windowID string, claim agentClaim) bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	w, ok := findWindowState(s.state, windowID)
	return ok && programSaysOnlyJob(claim, &w)
}

func (s *Session) restsOverJob(windowID string) bool {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	claim, held := s.agentClaims[windowID]
	w, ok := findWindowState(s.state, windowID)
	return held && ok && claim.source == AgentSourceScreen && w.AgentState == AgentStateIdle && w.AgentWaitsOn != ""
}
