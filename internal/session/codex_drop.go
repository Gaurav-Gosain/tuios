package session

import "os"

type codexSubmission struct {
	pid     int
	conv    string
	keyAt   int64
	seq     uint64
	file    os.FileInfo
	changed <-chan struct{}
}

func (d *Daemon) watchCodexDrop(sess *Session, window string, e *queueEntry, stop <-chan struct{}, g *promptGate) bool {
	g.late = true
	c, pty := g.codex, g.pty
	changed := c.changed
	for {
		select {
		case <-d.ctx.Done():
			return false
		case <-stop:
			return false
		case <-e.checkDrop:
		case <-changed:
		}
		changed = pty.watchVT()
		if g.check(sess, pty.LastOutput) {
			return true
		}
		w, _, ok := currentAgentTurn(sess, window)
		if !ok || w.PTYID != pty.ID || w.AgentSessionID != c.conv || pty.typedSeq.Load() != c.seq || pty.humanKeyAt.Load() != c.keyAt {
			return false
		}
		if !d.codexReady(sess, w, pty, c.pid) {
			continue
		}
		f, ok := sess.joinedConversation(window)
		p, known := d.queue.sent.get(e.id)
		if known && p.Took {
			g.taken = "conversation"
			return true
		}
		if !ok || !known || p.Expired || p.Dropped != "" || !p.Stalled || f.path != p.Position.Path || !isCurrent(&w, f) {
			return false
		}
		info, err := os.Lstat(f.path)
		if err != nil || !os.SameFile(info, c.file) || info.Size() < p.Position.Offset {
			return false
		}
		turns, _, err := f.read(func(ts []ReadAgentTurn) bool {
			return len(ts) > 0 && len(ts[0].asks) > 0 && ts[0].asks[0].Offset < p.Position.Offset
		})
		if err != nil || len(turns) == 0 {
			return false
		}
		if i := answeringTurn(d.queue.sent.typedInto(window), e.id, turns, false); i >= 0 {
			g.taken = "conversation"
			return true
		} else if i == ambiguousTurn {
			return false
		}
		last := turns[len(turns)-1]
		if last.End == "" || last.Unsure || len(last.asks) == 0 || last.asks[len(last.asks)-1].Offset >= p.Position.Offset {
			return false
		}
		verify := func() bool {
			now, _, ok := currentAgentTurn(sess, window)
			current, joined := sess.joinedConversation(window)
			if !ok || !joined || current.path != f.path || now.AgentSessionID != c.conv || pty.humanKeyAt.Load() != c.keyAt || pty.typedSeq.Load() != c.seq || !d.codexReady(sess, now, pty, c.pid) {
				return false
			}
			if d.queueOriginRefusal(e, sess, &now) != "" || d.refuseBlockedAgent(sess, window) != nil || d.agentsOff.Load() || d.askTurns.busy(window) {
				return false
			}
			record, ok := d.queue.sent.get(e.id)
			fi, err := os.Lstat(f.path)
			return ok && !record.Expired && !record.Took && record.Dropped == "" && err == nil && os.SameFile(info, fi) && info.Size() == fi.Size() && info.ModTime().Equal(fi.ModTime())
		}
		if d.retypeCodex(sess, &w, e, verify) {
			g.taken = "Codex"
			return true
		}
		return false
	}
}

func (d *Daemon) retypeCodex(sess *Session, w *WindowState, e *queueEntry, verify func() bool) bool {
	q, window := &d.queue, w.ID
	q.mu.Lock()
	pq := q.panes[window]
	if q.closed || pq == nil || pq.sid != sess.ID || pq.delivering || len(pq.entries) == 0 || pq.entries[0] != e ||
		e.state != queueStalled || e.disabled || d.agentsOff.Load() || d.askTurns.busy(window) ||
		verify == nil && (e.mayHaveSubmitted() || e.delivery == nil || !e.delivery.pos.Staged) {
		q.mu.Unlock()
		return false
	}
	e.state, pq.delivering, e.typing = queueDelivering, true, true
	q.typing++
	q.mu.Unlock()

	submitted := func() { q.submitted(e) }
	var status string
	var at int64
	if verify == nil {
		status, _, at, _ = d.typeProtocolQueued(sess, w, e, []string{e.text}, d.queuedSubmission(sess, window, e))
	} else {
		status, _, at, _ = d.typeCheckedPrompt(sess, window, []string{e.text}, submitted, inputQueued, nil, e.expect, e.id, nil, verify)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.typedLocked(e)
	pq.delivering = false
	e.state = queueStalled
	if q.panes[window] == pq && at > 0 {
		q.stampLocked(window, sess.Name(), at)
	}
	if status != PromptSent {
		q.sent.stalled(e.id)
	}
	return status == PromptSent
}
