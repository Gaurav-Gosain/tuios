package session

import (
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type commandWork struct {
	restored bool
	usual    time.Duration
	target   string
	start    int64
	seq      uint64
	owner    harnessProc
}

func (c *commandWork) description(now time.Time) string {
	return "runs " + attentionText(printableLine(c.target), activityTextMax) + " for " + newsDuration(max(0, time.Duration(quietTick(now)-c.start)))
}

func (s *Session) confirmWork(id, hid string, at int64) {
	s.confirmActivity(id, hid, at, nil)
}

func (s *Session) confirmActivity(id, hid string, at int64, command *commandWork) {
	s.stateMu.Lock()
	claim, ok := s.agentClaims[id]
	i, err := findWindowStateIndex(s.state.Windows, id)
	if !ok || err != nil || at <= claim.quietAt {
		s.stateMu.Unlock()
		return
	}
	w := &s.state.Windows[i]
	if w.AgentState != AgentStateWorking || w.AgentHarness != hid || command != nil && command.start < claim.turnAt {
		s.stateMu.Unlock()
		return
	}
	now := time.Now()
	claim.quietAt = at
	claim.command = command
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

func (a *activityStore) latestWork(sessionID, window string) (entry AgentActivityEntry, seenWork bool) {
	if a == nil {
		return AgentActivityEntry{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.rings[activityKey{sessionID, window}]
	if r == nil || r.workSeq == 0 {
		return AgentActivityEntry{}, false
	}
	age := r.seq - r.workSeq
	if age >= uint64(len(r.entries)) {
		return AgentActivityEntry{}, true
	}
	return r.entries[(r.start+len(r.entries)-1-int(age))%len(r.entries)], true
}

func (a *activityStore) usualCommandTime(session, window, target string) time.Duration {
	if a == nil {
		return 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r := a.rings[activityKey{session, window}]
	if r == nil {
		return 0
	}
	var samples []time.Duration
	var end int64
	for i := len(r.entries) - 1; i >= 0 && len(samples) < 7; i-- {
		e := &r.entries[(r.start+i)%len(r.entries)]
		switch e.Kind {
		case ActivityPrompt, ActivityTurnEnd, ActivityToolFailed:
			end = 0
		case ActivityToolDone:
			if e.Target == target && slices.Contains(shellTools, e.Tool) && e.OK != nil && *e.OK {
				end = e.recorded
			}
		case ActivityTool:
			if e.Target == target && slices.Contains(shellTools, e.Tool) {
				if e.recorded > 0 && end > e.recorded {
					samples = append(samples, time.Duration(end-e.recorded))
				}
				end = 0
			}
		}
	}
	if len(samples) == 0 {
		return 0
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	mid := len(samples) / 2
	if len(samples)%2 == 0 {
		return samples[mid-1] + (samples[mid]-samples[mid-1])/2
	}
	return samples[mid]
}

func (d *Daemon) usualTime(s *Session, window string, cmd *commandWork) time.Duration {
	if cmd.usual > 0 {
		return cmd.usual
	}
	return d.activity.usualCommandTime(s.ID, window, cmd.target)
}

func (d *Daemon) commandLimit(s *Session, window string, cmd *commandWork) time.Duration {
	after := time.Duration(d.silent.ns.Load())
	if after <= 0 {
		return 0
	}
	usual := d.usualTime(s, window, cmd)
	return 3 * max(after, usual)
}

func liveShellTool(s *Session, w WindowState, e AgentActivityEntry, owner harnessProc, turn int64) *commandWork {
	if e.Kind != ActivityTool || e.recorded == 0 || e.recorded < turn || e.Target == "" || !slices.Contains(shellTools, e.Tool) {
		return nil
	}
	if k := w.AgentFlags; !owner.timed && !owner.gone && k != nil && k.PID > 1 && k.Start != 0 && k.Harness == w.AgentHarness && (owner.pid <= 1 || owner.pid == k.PID) {
		owner = harnessProc{pid: k.PID, start: k.Start, timed: true}
	}
	if !owner.timed || owner.exited() || !runningCommand(s.GetPTY(w.PTYID), owner, e.Target) {
		return nil
	}
	return &commandWork{target: e.Target, start: e.recorded, seq: e.Seq, owner: owner}
}

func (c *commandWork) live(s *Session, w WindowState, owner harnessProc) *commandWork {
	if c.restored && owner.pid > 1 && owner.pid != c.owner.pid {
		return nil
	}
	if owner.exited() || c.owner.exited() || !runningCommand(s.GetPTY(w.PTYID), c.owner, c.target) {
		return nil
	}
	return c
}

func (d *Daemon) runningTool(s *Session, w WindowState) *commandWork {
	if w.AgentState != AgentStateWorking || w.ShownWaitsOn() != "" {
		return nil
	}
	s.stateMu.RLock()
	owner, claim := s.agentHarnessPIDs[w.ID], s.agentClaims[w.ID]
	s.stateMu.RUnlock()
	last, seenWork := d.activity.latestWork(s.ID, w.ID)
	if c := claim.command; c != nil && c.seq == last.Seq && c.start >= claim.turnAt && (!c.restored || !seenWork) {
		return c.live(s, w, owner)
	}
	return liveShellTool(s, w, last, owner, claim.turnAt)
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
	var w WindowState
	s.withWindowState(id, func(cur WindowState, _ bool) { w = cur })
	if w.AgentState == AgentStateWorking {
		if at, cmd := d.workEvidence(s, w, owner, claim, cutoff); at > cutoff {
			if p := s.GetPTY(ptyID); reg != nil && p != nil && (claim.workAt == 0 || p.outputTick.Load() >= claim.quietAt) {
				if _, blocked := screenBlocked(p, hid, reg); blocked {
					return s.scanStalledPane(ptyID, reg)
				}
			}
			if cmd != nil {
				if limit := d.commandLimit(s, id, cmd); limit > 0 && time.Duration(at-cmd.start) >= limit {
					if progress, _ := d.transcriptWork(s, w, owner, claim.turnAt, cutoff, nil); progress > cutoff {
						s.confirmActivity(id, hid, progress, cmd)
					}
					return true
				}
			}
			s.confirmActivity(id, hid, at, cmd)
			return true
		}
	}
	return s.scanStalledPane(ptyID, reg)
}

func (d *Daemon) workEvidence(s *Session, w WindowState, owner harnessProc, claim agentClaim, cutoff int64) (int64, *commandWork) {
	turn := claim.turnAt
	lastTool, seenWork := d.activity.latestWork(s.ID, w.ID)
	if c := claim.command; c != nil && c.restored && !seenWork && c.start >= turn {
		if w.ShownWaitsOn() == "" && c.live(s, w, owner) != nil {
			return quietTick(d.evidenceNow()), c
		}
	}
	if cmd := liveShellTool(s, w, lastTool, owner, turn); cmd != nil {
		return quietTick(d.evidenceNow()), cmd
	}
	if w.AgentHarness != "claude-code" && w.AgentHarness != "codex" {
		return 0, nil
	}
	if owner.timed && lastTool.Kind == ActivityTool && lastTool.recorded >= turn && lastTool.recorded != 0 && lastTool.Tool == "Poll" {
		return quietTick(d.evidenceNow()), nil
	}
	return d.transcriptWork(s, w, owner, turn, cutoff, &lastTool)
}

func (d *Daemon) transcriptWork(s *Session, w WindowState, owner harnessProc, turn, cutoff int64, lastTool *AgentActivityEntry) (int64, *commandWork) {
	c, ok := s.joinedConversation(w.ID)
	if !ok || !isCurrent(&w, c) || !d.frontWrote(s, &w)(c) {
		return 0, nil
	}
	page, err := transcriptview.Read(c.path, transcriptview.Options{Format: c.format, Limit: openCallTail})
	if err != nil || len(page.Entries) == 0 {
		return 0, nil
	}
	last := openCall(page.Entries)
	now := d.evidenceNow()
	age := now.Sub(time.UnixMilli(last.At))
	at := quietTick(now.Add(-age))
	if at < turn || age < 0 {
		return 0, nil
	}
	if lastTool != nil && last.Kind == transcriptview.KindToolCall && last.Status == transcriptview.StatusRunning {
		if at <= cutoff && (last.Tool == "Poll" || slices.Contains(shellTools, last.Tool)) {
			if !owner.timed {
				owner = s.transcriptReporter(w.ID)
			}
			if last.Tool == "Poll" && owner.timed && !owner.exited() {
				return quietTick(now), nil
			}
			if owner.timed && !owner.exited() && runningCommand(s.GetPTY(w.PTYID), owner, last.Target) {
				return quietTick(now), &commandWork{target: last.Target, start: at, seq: lastTool.Seq, owner: owner}
			}
		}
		return at, nil
	}
	if last.Role == transcriptview.RoleAssistant && last.Stage == transcriptview.StageProgress {
		return at, nil
	}
	return 0, nil
}

const openCallTail = 16

func openCall(entries []transcriptview.Entry) transcriptview.Entry {
	for _, e := range slices.Backward(entries) {
		if e.Kind == transcriptview.KindToolCall && e.Status == transcriptview.StatusRunning {
			return e
		}
		if e.Kind != transcriptview.KindToolCall && e.Kind != transcriptview.KindToolResult {
			break
		}
	}
	return entries[len(entries)-1]
}

func runningCommand(pty *PTY, owner harnessProc, command string) bool {
	if pty == nil || pty.IsExited() {
		return false
	}
	pid, ok := freshForegroundPGID(pty.ShellPID())
	if !ok || pid <= 1 {
		return false
	}
	if pid != owner.pid && !selfOrAncestor(pid, owner.pid) {
		if !selfOrAncestor(owner.pid, pid) {
			return false
		}
		if _, alive := procinfo.RunningStart(pid); alive && matchesShellCommand(readProcessInfo(pid).argv, command) {
			return true
		}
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
		if matchesShellCommand(child.argv, command) {
			return true
		}
	}
	return false
}

func matchesShellCommand(argv []string, command string) bool {
	if command == "" || len(argv) == 0 {
		return false
	}
	if strings.Join(argv, " ") == command {
		return true
	}
	return len(argv) >= 3 && loginShells[agentBaseName(argv[0])] && (argv[1] == "-c" || argv[1] == "-lc") && argv[2] == command
}
