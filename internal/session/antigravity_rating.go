package session

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func (d *Daemon) skipRating(sess *Session, w *WindowState, e *queueEntry) bool {
	if w.AgentHarness != "antigravity" || d.paneProtocol(w.ID) != "" {
		return false
	}
	pty := sess.GetPTY(w.PTYID)
	if pty == nil {
		return false
	}
	if visible, _ := harness.AntigravityRating(pty.tailText(10)); !visible {
		return false
	}
	if e.skipped {
		return true
	}
	key := pty.humanKeyAt.Load()
	pid, front := d.agentInFront(sess, *w)
	if !front {
		return true
	}
	pty.deliveryHold.wait()
	data := []byte("0")
	_, err := pty.writeNow(data, func() *verbError {
		now, _, ok := currentAgentTurn(sess, w.ID)
		if !ok || now.PTYID != pty.ID || now.AgentStateAt != w.AgentStateAt || now.AgentSessionID != w.AgentSessionID ||
			now.AgentHarness != w.AgentHarness || !fanReadyStates[now.AgentState.Name()] || d.paneProtocol(w.ID) != "" ||
			pty.IsExited() || pty.humanKeyAt.Load() != key || key != 0 && time.Since(time.Unix(0, key)) < queueTypingQuiet ||
			d.queueOriginRefusal(e, sess, &now) != "" || d.expectRefusal(sess, w.ID, e.expect) != nil {
			return inputHeld(mailHeldGone)
		}
		if id, ok := d.agentInFront(sess, now); !ok || pid != id {
			return inputHeld(mailHeldGone)
		}
		_, height := pty.Size()
		rows, shown, below := pty.tailShownBelow(height)
		reg := d.agentMatcher.registry
		_, skip := harness.AntigravityRating(rows)
		box := reg.ReadMailBox(w.AgentHarness, rows, shown, below)
		v, _ := screenVerdictOn(rows, w.AgentHarness, reg)
		if !skip || !v.ok || v.state != AgentStateIdle || !box.Known || box.Cut || box.Form || box.Blocked || box.Draft {
			return inputHeld(mailHeldScreen)
		}
		q := &d.queue
		q.mu.Lock()
		defer q.mu.Unlock()
		pq := q.panes[w.ID]
		if q.closed || e.disabled || d.agentsOff.Load() || pq == nil || len(pq.entries) == 0 || pq.entries[0] != e || e.state != queueDelivering || d.askTurns.busy(w.ID) {
			return inputHeld(mailHeldGone)
		}
		return nil
	}, func() { d.noteTyped(pty, data) })
	e.skipped = err == nil
	return true
}
