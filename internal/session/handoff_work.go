package session

import "time"

type workOwner struct {
	PID   int    `json:"pid,omitempty"`
	Start uint64 `json:"start,omitempty"`
	Dev   uint64 `json:"dev,omitempty"`
	Ino   uint64 `json:"ino,omitempty"`
}

func ownerRecord(h harnessProc) workOwner {
	return workOwner{PID: h.pid, Start: h.start, Dev: h.exe.Dev, Ino: h.exe.Ino}
}

func (o workOwner) process() harnessProc {
	h := harnessProc{pid: o.PID, start: o.Start, timed: o.PID > 1 && o.Start != 0}
	h.exe.Dev, h.exe.Ino = o.Dev, o.Ino
	return h
}

type heldTurn struct {
	Owner   workOwner `json:"owner,omitzero"`
	Harness string    `json:"harness,omitempty"`
	Session string    `json:"session,omitempty"`
	Turn    uint64    `json:"turn,omitempty"`
	StateAt int64     `json:"state_at,omitempty"`
}

func (s *Session) holdTurn(w WindowState, c conversationFile) *heldTurn {
	s.transcripts.mu.Lock()
	defer s.transcripts.mu.Unlock()
	j := s.transcripts.joins[w.ID]
	if j == nil || j.reader.Path() != c.path || j.harness != c.harness || j.format != c.format || !j.owner.timed {
		return nil
	}
	return &heldTurn{
		Owner: ownerRecord(j.owner), Harness: w.AgentHarness, Session: w.AgentSessionID,
		Turn: w.CompletionSeq, StateAt: w.AgentStateAt,
	}
}

func (h *heldTurn) current(d *Daemon, s *Session, w WindowState) bool {
	if h == nil || h.Turn != w.CompletionSeq || h.Session != w.AgentSessionID || h.Harness != w.AgentHarness {
		return false
	}
	if h.StateAt != w.AgentStateAt {
		since := s.agentClaimFor(w.ID).finishSince
		if since == 0 || h.StateAt < since || h.StateAt > w.AgentStateAt {
			return false
		}
	}
	owner := h.Owner.process()
	if !owner.timed || owner.exited() {
		return false
	}
	info, ok := d.foregroundResolver(s)(w.PTYID)
	if !ok {
		return false
	}
	if det, known := d.agentMatcher.identifyDetail(info); known {
		return det.harness == h.Harness && (owner.pid == info.pid || owner.pid == det.proc.pid)
	}
	return owner.pid == info.pid && !(info.atShell() && plainShell(info))
}

type handoffRunningTool struct {
	Owner  workOwner     `json:"owner,omitzero"`
	Target string        `json:"target,omitempty"`
	Start  int64         `json:"start,omitempty"`
	Usual  time.Duration `json:"usual,omitempty"`
}

func (d *Daemon) sessionWithWork(s *Session) handoffSession {
	rec := s.handoffRecord()
	for _, w := range rec.State.Windows {
		a := rec.Agents[w.ID]
		if a.Working == nil {
			continue
		}
		cmd := d.runningTool(s, w)
		if cmd == nil || !cmd.owner.timed || len(cmd.target) > activityTextMax {
			continue
		}
		a.Working.Command = &handoffRunningTool{
			Owner: ownerRecord(cmd.owner), Target: cmd.target,
			Start: handoffWallTime(cmd.start, time.Now()), Usual: d.usualTime(s, w.ID, cmd),
		}
	}
	return rec
}

func (c *handoffRunningTool) restore(turn, now int64) *commandWork {
	if c == nil || c.Start <= 0 || c.Start < turn || c.Start > now || c.Target == "" || len(c.Target) > activityTextMax {
		return nil
	}
	h := c.Owner.process()
	if !h.timed || h.exited() {
		return nil
	}
	return &commandWork{target: c.Target, start: c.Start, owner: h, usual: c.Usual, restored: true}
}
