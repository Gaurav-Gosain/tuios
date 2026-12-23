package session

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func (s *Session) confirmWork(id, hid string, at int64) {
	_ = s.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, id)
		if err != nil {
			return err
		}
		w := &st.Windows[i]
		claim, ok := s.agentClaims[id]
		if !ok || w.AgentState != AgentStateWorking || w.AgentHarness != hid || at <= s.lastHeardLocked(w) {
			return errNoStallChange
		}
		now := time.Now()
		claim.quietAt = at
		claim.workAt = now.Add(quietTime(at).Sub(now)).UnixNano()
		s.setAgentClaim(id, claim)
		if w.AgentReason == "" {
			return errNoStallChange
		}
		w.AgentReason = ""
		return nil
	})
}

func (d *Daemon) scanQuietPane(s *Session, ptyID string, cutoff int64) bool {
	id, hid := s.agentHarnessOf(ptyID)
	reg := d.agentMatcher.registry
	s.stateMu.RLock()
	owner := s.agentHarnessPIDs[id]
	turn := s.agentClaims[id].turnAt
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
		if at := d.workEvidence(s, w, owner, turn, cutoff); at > cutoff {
			if reg != nil {
				if _, blocked := screenBlocked(s.GetPTY(ptyID), hid, reg); blocked {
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
	entries, _, _ := d.activity.read(s.ID, w.ID)
	for _, last := range slices.Backward(entries) {
		if last.Kind == ActivityState || last.Kind == ActivitySaid {
			continue
		}
		if last.Kind == ActivityTool && last.recorded >= turn && last.recorded != 0 {
			if last.Tool == "Poll" && owner.timed {
				return quietTick(time.Now())
			}
			if slices.Contains(shellTools, last.Tool) && last.Target != "" {
				if owner.timed && runningCommand(s.GetPTY(w.PTYID), owner, last.Target) {
					return quietTick(time.Now())
				}
			}
		}
		break
	}
	c, ok := s.joinedConversation(w.ID)
	if !ok || !isCurrent(w, c) || !d.frontWrote(s, w)(c) {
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
	info, ok := foregroundProcess(pty.ShellPID())
	if !ok || info.pid != owner.pid && !selfOrAncestor(info.pid, owner.pid) {
		return false
	}
	if info.group == nil && info.pid == owner.pid {
		info.group = foregroundGroup(info.pid, agentGroupWalkLimit, agentGroupWalkDepth)
	}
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
