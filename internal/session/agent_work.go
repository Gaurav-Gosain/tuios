package session

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func (s *Session) confirmWork(id, hid string, at int64) {
	s.stateMu.Lock()
	claim, ok := s.agentClaims[id]
	i, err := findWindowStateIndex(s.state.Windows, id)
	if !ok || err != nil || at <= claim.quietAt {
		s.stateMu.Unlock()
		return
	}
	w := &s.state.Windows[i]
	if w.AgentState != AgentStateWorking || w.AgentHarness != hid {
		s.stateMu.Unlock()
		return
	}
	now := time.Now()
	claim.quietAt = at
	claim.workAt = now.Add(quietTime(at).Sub(now)).UnixNano()
	s.setAgentClaim(id, claim)
	silent := w.AgentReason == AgentReasonSilent
	s.stateMu.Unlock()
	if !silent {
		return
	}
	_ = s.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, id)
		if err != nil || s.agentClaims[id].quietAt != at || st.Windows[i].AgentReason != AgentReasonSilent {
			return errNoStallChange
		}
		st.Windows[i].AgentReason = ""
		return nil
	})
}

func (a *activityStore) prompts(sessionID, window string) []string {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.rings[activityKey{sessionID, window}]
	if r == nil {
		return nil
	}
	var out []string
	for i := range r.entries {
		if e := &r.entries[i]; e.Kind == ActivityPrompt && e.Text != "" {
			out = append(out, e.Text)
		}
	}
	return out
}

func (a *activityStore) latestWork(sessionID, window string) AgentActivityEntry {
	if a == nil {
		return AgentActivityEntry{}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.rings[activityKey{sessionID, window}]
	if r != nil {
		for i := len(r.entries) - 1; i >= 0; i-- {
			e := r.entries[(r.start+i)%len(r.entries)]
			if e.Kind != ActivityState && e.Kind != ActivitySaid {
				return e
			}
		}
	}
	return AgentActivityEntry{}
}

func (d *Daemon) scanQuietPane(s *Session, ptyID string, cutoff int64) bool {
	id, hid := s.agentHarnessOf(ptyID)
	reg := d.agentMatcher.registry
	s.stateMu.RLock()
	owner := s.agentHarnessPIDs[id]
	claim := s.agentClaims[id]
	s.stateMu.RUnlock()
	if owner.exited() {
		return false
	}
	if hid != "claude-code" && hid != "codex" {
		return s.scanStalledPane(ptyID, reg)
	}
	var w WindowState
	s.withWindowState(id, func(cur WindowState, _ bool) { w = cur })
	if w.AgentState == AgentStateWorking {
		if at := d.workEvidence(s, w, owner, claim.turnAt, cutoff); at > cutoff {
			if p := s.GetPTY(ptyID); reg != nil && p != nil && (claim.workAt == 0 || p.outputTick.Load() >= claim.quietAt) {
				if _, blocked := screenBlocked(p, hid, reg); blocked {
					return s.scanStalledPane(ptyID, reg)
				}
			}
			s.confirmWork(id, hid, at)
			return true
		}
	}
	return s.scanStalledPane(ptyID, reg)
}

func (d *Daemon) workEvidence(s *Session, w WindowState, owner harnessProc, turn, cutoff int64) int64 {
	lastTool := d.activity.latestWork(s.ID, w.ID)
	if owner.timed && lastTool.Kind == ActivityTool && lastTool.recorded >= turn && lastTool.recorded != 0 {
		if lastTool.Tool == "Poll" || slices.Contains(shellTools, lastTool.Tool) && lastTool.Target != "" && runningCommand(s.GetPTY(w.PTYID), owner, lastTool.Target) {
			return quietTick(time.Now())
		}
	}
	c, ok := s.joinedConversation(w.ID)
	if !ok || !isCurrent(&w, c) || !d.frontWrote(s, &w)(c) {
		return 0
	}
	page, err := transcriptview.Read(c.path, transcriptview.Options{Format: c.format, Limit: 1})
	if err != nil || len(page.Entries) == 0 {
		return 0
	}
	last := page.Entries[len(page.Entries)-1]
	now := time.Now()
	age := now.Sub(time.UnixMilli(last.At))
	at := quietTick(now.Add(-age))
	if at < turn || age < 0 {
		return 0
	}
	if last.Kind == transcriptview.KindToolCall && last.Status == transcriptview.StatusRunning {
		if at <= cutoff && slices.Contains(shellTools, last.Tool) {
			if !owner.timed {
				owner = s.transcriptReporter(w.ID)
			}
			if owner.timed && !owner.exited() && runningCommand(s.GetPTY(w.PTYID), owner, last.Target) {
				return quietTick(time.Now())
			}
		}
		return at
	}
	if last.Role == transcriptview.RoleAssistant && last.Stage == transcriptview.StageProgress {
		return at
	}
	return 0
}

func runningCommand(pty *PTY, owner harnessProc, command string) bool {
	if pty == nil || pty.IsExited() {
		return false
	}
	pid, ok := freshForegroundPGID(pty.ShellPID())
	if !ok || pid <= 1 || pid != owner.pid && !selfOrAncestor(pid, owner.pid) {
		return false
	}
	info := foregroundInfo{pid: pid, group: foregroundGroup(pid, agentGroupWalkLimit, agentGroupWalkDepth)}
	return commandInGroup(info, command, owner.pid)
}

func commandInGroup(info foregroundInfo, command string, owner int) bool {
	if info.group == nil || command == "" {
		return false
	}
	for child := range info.group {
		if _, ok := procinfo.RunningStart(child.pid); !ok || owner != info.pid && !selfOrAncestor(owner, child.pid) {
			continue
		}
		if strings.Join(child.argv, " ") == command {
			return true
		}
		if len(child.argv) >= 3 && loginShells[agentBaseName(child.argv[0])] &&
			(child.argv[1] == "-c" || child.argv[1] == "-lc") && child.argv[2] == command {
			return true
		}
	}
	return false
}
