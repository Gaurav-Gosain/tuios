package session

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

type agentVerdict struct {
	ok      bool
	state   AgentState
	message string
	kind    string
	source  AgentSource
}

func titleVerdict(pty *PTY, hid string, reg *harness.Registry) agentVerdict {
	title := pty.Title()
	progress := ""
	if reg.HasProgressRules(hid) {
		progress = pty.ProgressText()
	}
	if title == "" && progress == "" {
		return agentVerdict{}
	}
	state, rule, ok := reg.ClassifyOSC(hid, title, progress)
	if !ok {
		return agentVerdict{}
	}
	return agentVerdict{
		ok:      true,
		state:   AgentState(state),
		message: reg.TitleRuleMessage(hid, rule),
		kind:    reg.TitleRuleKind(hid, rule),
		source:  AgentSourceOSC,
	}
}

func (s *Session) scanTitleForAgent(ptyID string, reg *harness.Registry) bool {
	return s.lookAtPane(ptyID, reg, paneLook{title: true})
}

type paneLook struct {
	title, screen bool
	stalled       bool
}

func (s *Session) scanPaneForAgent(ptyID string, reg *harness.Registry) bool {
	return s.lookAtPane(ptyID, reg, paneLook{title: true, screen: true})
}

func (s *Session) scanStalledPane(ptyID string, reg *harness.Registry) bool {
	return s.lookAtPane(ptyID, reg, paneLook{title: true, screen: true, stalled: true})
}

func (s *Session) lookAtPane(ptyID string, reg *harness.Registry, look paneLook) bool {
	if reg == nil {
		return false
	}
	pty := s.GetPTY(ptyID)
	if pty == nil {
		return false
	}
	winID, hid := s.agentHarnessOf(ptyID)
	if hid == "" {
		return false
	}
	s.idle.noteHarnessSeen(winID, hid, pty.typedSeq.Load(), time.Now())
	if hid == "crush" && look.screen {
		s.followCrush(winID, pty, reg)
	}

	var title, screen agentVerdict
	if look.title {
		title = titleVerdict(pty, hid, reg)
		if look.stalled && title.ok && title.state == AgentStateWorking {
			title.ok = false
		}
	}
	screenLooked, boxRest := false, false
	if look.screen {
		lines := reg.ScreenLines(hid)
		if lines > 0 {
			rests := reg.EmptyBoxIsRest(hid)
			needBox := reg.HasBoxRule(hid) && (rests || !pty.hasSeenBox(hid))
			var tail, shown []string
			below := -1
			if needBox {
				tail, shown, below = pty.tailShownBelow(lines)
			} else {
				tail = pty.tailText(lines)
			}
			s.noteAgentWaitsOn(winID, reg.WaitsOn(hid, tail))
			screen, screenLooked = screenVerdictOn(tail, hid, reg)
			if needBox && !(screen.ok && screen.state == AgentStateNeedsInput) {
				var box harness.Box
				if !screen.ok {
					box = reg.ReadBoxNoForm(hid, tail, shown, below)
				} else {
					box = reg.ReadBox(hid, tail, shown, below)
				}
				if box.Known {
					pty.noteBoxSeen(hid)
				}
				boxRest = rests && !screen.ok && box.Known && !box.Draft && !box.Cut && s.idle.boxIsRest(winID, pty.typedSeq.Load())
			}
			if rests && screen.ok && screen.state == AgentStateWorking {
				s.idle.noteWorked(winID)
			}
			if boxRest {
				screen = agentVerdict{ok: true, state: AgentStateIdle, message: "Waits at its prompt.", source: AgentSourceScreen}
				s.idle.endGrace(winID)
			}
			if screenLooked && !screen.ok {
				s.releaseAgentBlockerOverride(winID)
				s.releaseScreenIdle(winID)
			}
		} else {
			s.noteAgentWaitsOn(winID, "")
		}
	}

	var signIn time.Duration
	if screenLooked {
		signIn = s.idle.signInWait(winID, screen.ok && screen.state == AgentStateNeedsInput && screen.kind == harness.PromptKindAuth, time.Now())
	}
	if signIn > 0 {
		screen.ok = false
	}

	screenIdle := screen.ok && screen.state == AgentStateIdle
	if title.ok && title.state == AgentStateIdle && screen.ok && screen.state != AgentStateIdle {
		title.ok = false
	}
	if title.ok && title.state == AgentStateWorking && screen.ok && agentStateBlocks(screen.state) {
		title.ok = false
	}
	if screen.ok && screen.state == AgentStateIdle && title.ok && title.state != AgentStateIdle {
		screen.ok = false
	}
	if title.ok && screen.ok && title.state == AgentStateIdle && screen.state == AgentStateIdle {
		screen.ok = false
	}

	wrote := pty.LastOutput()
	matched := false
	idleSeen := false
	for _, v := range []agentVerdict{title, screen} {
		if !v.ok {
			continue
		}
		if v.state == AgentStateIdle {
			idleSeen = true
			if s.applyIdleVerdict(winID, ptyID, reg, v, hid, wrote, screenIdle) {
				matched = true
			}
			continue
		}
		matched = true
		if look.stalled && v.source == AgentSourceScreen && v.state == AgentStateWorking && (hid == "claude-code" || hid == "codex") {
			s.stateMu.RLock()
			owner := s.agentHarnessPIDs[winID]
			claim := s.agentClaims[winID]
			s.stateMu.RUnlock()
			tick := pty.outputTick.Load()
			if tick == 0 {
				tick = wrote
			}
			if owner.exited() || tick <= claim.quietAt {
				matched = false
				continue
			}
			s.confirmWork(winID, hid, tick)
		}
		_, _, _ = s.ApplyAgentReport(winID, AgentReport{
			State:       v.state,
			Message:     v.message,
			Kind:        v.kind,
			Source:      v.source,
			Harness:     hid,
			paneWroteAt: wrote,
		})
	}
	if signIn > 0 {
		s.idle.schedule(winID, signIn, func() { s.scanPaneForAgent(ptyID, reg) })
		return true
	}
	if !idleSeen {
		s.idle.cancel(winID)
	}
	return matched
}

func (s *Session) applyIdleVerdict(winID, ptyID string, reg *harness.Registry, v agentVerdict, hid string, wrote int64, screenIdle bool) bool {
	claim, held := s.agentClaimHeld(winID)
	current, exists := s.windowAgentState(winID)
	if !exists {
		return false
	}
	hookPrompt := held && current == AgentStateNeedsInput && claim.hookEventPrompt()
	if hookPrompt && !(screenIdle && promptBoxEmpty(s.GetPTY(ptyID), hid, reg)) {
		s.idle.cancel(winID)
		return false
	}
	overJob := held && screenIdle && s.programSaysOnlyJob(winID, claim)
	if held && claim.source.Rank() > v.source.Rank() && !overJob && !s.eventClaimWrittenOver(winID, claim, wrote) {
		s.idle.cancel(winID)
		return false
	}
	if current == AgentStateIdle && held && claim.source == v.source {
		s.idle.cancel(winID)
		return true
	}
	gate := current
	if hookPrompt {
		gate = AgentStateWorking
	}
	publish, recheck := s.idle.admit(winID, gate, time.Now())
	if !publish {
		if recheck > 0 {
			s.idle.schedule(winID, recheck, func() { s.scanPaneForAgent(ptyID, reg) })
		}
		return true
	}
	_, _, _ = s.ApplyAgentReport(winID, AgentReport{
		State:       AgentStateIdle,
		Message:     v.message,
		Source:      v.source,
		Harness:     hid,
		paneWroteAt: wrote,
		promptGone:  hookPrompt,
		overJob:     overJob,
	})
	return true
}

func (s *Session) agentClaimHeld(windowID string) (agentClaim, bool) {
	s.stateMu.RLock()
	defer s.stateMu.RUnlock()
	c, ok := s.agentClaims[windowID]
	return c, ok
}
