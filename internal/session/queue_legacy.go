package session

import (
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

const legacyDraft = "The input box still contains text. Check the pane before you send it again."
const legacyUnconfirmed = "The pane did not confirm the queued prompt. Check the input box before you send it again."

type legacyPaste struct {
	w     *WindowState
	pid   int
	entry *queueEntry
}

func (e *queueEntry) legacyStalled() bool {
	return e.state == queueStalled && e.delivery != nil && e.delivery.pos.legacy()
}

func (pos promptPosition) legacy() bool {
	return pos.Protocol && pos.PID > 0 && pos.Ticket == ""
}

func (l *legacyPaste) valid(d *Daemon, sess *Session, p mailProof) bool {
	w := l.w
	if d.ctx.Err() != nil || p.protocol != agentproto.ProtocolCodex || d.paneProtocol(w.ID) != p.protocol {
		return false
	}
	if p.pty.ID != w.PTYID || p.pty.owner() != sess || d.sessionHolding(w.ID) != sess {
		return false
	}
	if !p.pty.BracketedPasteOn() || !protocolBox(p.pty).Known {
		return false
	}
	now, ok := findWindowStatePtr(sess.GetState(), w.ID)
	if !ok || now.PTYID != w.PTYID || now.AgentSessionID != w.AgentSessionID || now.AgentHarness != w.AgentHarness {
		return false
	}
	if now.AgentState != w.AgentState || now.AgentStateAt != w.AgentStateAt || now.CompletionSeq != w.CompletionSeq || !d.agentReady(now, fanReadyStates) {
		return false
	}
	pid, front := d.agentInFront(sess, *now)
	if !front || pid != l.pid {
		return false
	}
	info, running := d.foregroundResolver(sess)(now.PTYID)
	if !running || info.pid != pid || adapterProtocol(info.argv) != agentproto.ProtocolCodex || ticketAdapter(info.argv) {
		return false
	}
	turns, _ := d.protoTurns.read(w.ID)
	if len(turns) > 0 && turns[len(turns)-1].End == "" {
		return false
	}
	if d.queueOriginRefusal(l.entry, sess, now) != "" || d.refuseBlockedAgent(sess, w.ID) != nil {
		return false
	}
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	return l.current(d, sess)
}

func (l *legacyPaste) current(d *Daemon, sess *Session) bool {
	q := &d.queue
	pq := q.panes[l.w.ID]
	e := l.entry
	return pq != nil && pq.sid == sess.ID && pq.delivering && len(pq.entries) > 0 && pq.entries[0] == e && e.state == queueDelivering && !e.disabled && !q.closed && !d.agentsOff.Load() && !d.askTurns.busy(l.w.ID)
}

func (l *legacyPaste) begin(d *Daemon, sess *Session, p mailProof, bracket bool, text string) string {
	if !bracket || !l.valid(d, sess, p) {
		return mailHeldGone
	}
	window, e := l.w.ID, l.entry
	if why, _ := d.agentInput(sess, window, inputQueued); why != "" {
		return why
	}
	pos := promptPosition{Protocol: true, PID: l.pid, Thread: l.w.AgentSessionID}
	if turns, _ := d.protoTurns.read(window); len(turns) > 0 {
		pos.After = turns[len(turns)-1].Key
	}
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if !l.current(d, sess) {
		return mailHeldGone
	}
	if e.delivery == nil {
		at := time.Now()
		e.delivery = newProtocolDelivery(pos)
		e.submissionUnknown = true
		q.sent.pin(sentPrompt{ID: e.id, Window: window, Session: sess.ID})
		q.sent.typingAt(e.id, text, at, pos)
		q.log.add(&logRow{Op: rowTyping, Window: window, Name: e.id, At: at.UnixNano(), Protocol: &pos})
	}
	return ""
}

func (d *Daemon) legacyReceipt(window string) {
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes[window]
	if pq == nil || len(pq.entries) == 0 {
		return
	}
	e := pq.entries[0]
	if a := e.delivery; a != nil && a.pos.legacy() && d.legacyTaken(window, e.id) {
		select {
		case <-a.accepted:
		default:
			close(a.accepted)
		}
	}
}

func (d *Daemon) legacyTaken(window, id string) bool {
	p, ok := d.queue.sent.get(id)
	if !ok || !p.Pinned || !p.Position.legacy() || p.Window != window {
		return false
	}
	turns, _ := d.protoTurns.read(window)
	i := answeringTurn(d.queue.sent.typedFor(window, id), id, turns, true)
	if i < 0 {
		return false
	}
	return p.Position.legacySource(turns[i])
}

func (pos promptPosition) legacySource(t ReadAgentTurn) bool {
	return t.reporterPID == pos.PID && (pos.Thread == "" || pos.Thread == t.Conversation)
}

func (d *Daemon) legacyNotice(sess *Session, w *WindowState, e *queueEntry, open bool) string {
	summary := legacyUnconfirmed
	if d.readDraftGate(sess, w).draft {
		summary = legacyDraft
	}
	d.queue.mu.Lock()
	e.waits = summary
	d.queue.mu.Unlock()
	if open && d.attention != nil {
		a := d.attention
		a.mu.Lock()
		defer a.mu.Unlock()
		name := uncertainLabel(attentionText(windowLabelOf(w), attentionMaxSummary), w.ID)
		a.upsertLocked(AttentionItem{Kind: AttentionNotice, Session: sess.Name(), Window: w.ID, Workspace: w.Workspace, Harness: w.AgentHarness, Name: name, Summary: summary, Queued: e.id})
	}
	return summary
}

func (a *attentionStore) closeLegacy(session, window, id string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(attentionItemKey(&AttentionItem{Kind: AttentionNotice, Session: session, Window: window, Queued: id}), AttentionClosedResolved)
	for i, it := range a.pendingWarnings {
		if it.Session == session && it.Window == window && it.Queued == id {
			a.pendingWarnings = append(a.pendingWarnings[:i], a.pendingWarnings[i+1:]...)
			a.changedLocked()
			break
		}
	}
}
