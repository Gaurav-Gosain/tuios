package session

import (
	"slices"
	"strings"
	"time"
)

func (d *Daemon) waitingReplyLocked(sess *Session, window, id, text string) (*paneQueue, int, *verbError) {
	q := &d.queue
	pq := q.panes[window]
	if !q.closed && !d.agentsOff.Load() && pq != nil && pq.sid == sess.ID && !pq.delivering {
		for i, e := range pq.entries {
			if e.id != id {
				continue
			}
			if e.state != queueWaiting || e.disabled || e.mailWake || e.box != nil || e.mayHaveSubmitted() || e.delivery != nil || e.marked || e.client != nil {
				break
			}
			if e.by != queueByHuman && !(e.origin.kind == "link" && strings.HasPrefix(e.from, "the person on ")) {
				break
			}
			if e.parts != nil || e.text != text {
				break
			}
			return pq, i, nil
		}
	}
	return nil, 0, conditionFailed("id", "The queue changed. Nothing is sent or deleted.", "Check the queue.")
}

func (d *Daemon) editReply(sess *Session, target *WindowState, p queuePromptParams) (queuedResult, *verbError) {
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	pq, i, ve := d.waitingReplyLocked(sess, target.ID, p.ReplaceID, p.Original)
	if ve != nil {
		return queuedResult{}, ve
	}
	old := pq.entries[i]
	delta := len(p.Text) - old.size
	if pq.bytes+delta > queuePaneMaxBytes || q.bytes+delta > queueDaemonMaxBytes {
		return queuedResult{}, queueBytesError(sess, target)
	}
	next := *old
	next.text, next.size = p.Text, len(p.Text)
	pq.entries[i] = &next
	pq.bytes += delta
	q.bytes += delta
	rec := next.handoffRecord()
	q.log.add(&logRow{Op: rowEdit, Session: pq.sid, Window: target.ID, Entry: &rec})
	return queuedResult{ID: next.id, Position: i + 1, Queued: len(pq.entries)}, nil
}

type queuedTurn struct {
	pane                *paneQueue
	entry               *queueEntry
	marked, wrote, sent bool
}

func (d *Daemon) claimTurnReply(sess *Session, w WindowState, id, text string) (*queuedTurn, *verbError) {
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	pq, i, ve := d.waitingReplyLocked(sess, w.ID, id, text)
	if ve != nil {
		return nil, ve
	}
	e := pq.entries[i]
	if e.conv != "" && w.AgentSessionID != "" && e.conv != w.AgentSessionID || e.expect != nil && e.expect.Harness != "" && e.expect.Harness != w.AgentHarness {
		return nil, expectFailed("harness", "The agent changed. Check the pane.")
	}
	pq.delivering, e.typing, e.state = true, true, queueDelivering
	q.typing++
	if on, _ := q.log.state(); on {
		q.markLocked(w.ID, e)
	}
	return &queuedTurn{pane: pq, entry: e, marked: e.marked}, nil
}

func (d *Daemon) finishTurnReply(window string, turn *queuedTurn) {
	q := &d.queue
	pq, e := turn.pane, turn.entry
	q.mu.Lock()
	q.typedLocked(e)
	pq.delivering = false
	if q.panes[window] != pq || !slices.Contains(pq.entries, e) {
		q.mu.Unlock()
		return
	}
	switch {
	case turn.sent:
		q.sent.took(e.id)
		q.stampLocked(window, pq.session, time.Now().UnixNano())
		q.removeLocked(window, pq, func(x *queueEntry) bool { return x == e })
	case turn.wrote:
		e.state, e.asks, e.submissionUnknown = queueAsks, asksTyped, true
		q.unmarkLocked(window, e)
	default:
		e.state = queueWaiting
		q.unmarkLocked(window, e)
	}
	if len(pq.entries) > 0 && pq.entries[0].state == queueWaiting {
		q.armLocked(d, window, pq, q.restFor())
	}
	q.mu.Unlock()
	d.publishQueued(window)
	if turn.wrote && !turn.sent {
		d.askQueued(window)
	}
}
