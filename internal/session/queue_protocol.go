package session

import (
	"io"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func writeQueueFrame(p *PTY, data []byte, check func() *verbError) (int, error) {
	n, err := p.writeNow(data, check, nil)
	if n != len(data) && err == nil {
		err = io.ErrShortWrite
	}
	return n, err
}

type protocolDelivery struct {
	pos            promptPosition
	ready, checked chan string
	accepted       chan struct{}
	prior          string
	pending        bool
	changed        <-chan struct{}
	seq            uint64
}

func newProtocolDelivery(pos promptPosition) *protocolDelivery {
	return &protocolDelivery{pos: pos, ready: make(chan string, 1), checked: make(chan string, 1), accepted: make(chan struct{})}
}

func (q *agentQueues) protocolReceipt(window string, r *agentproto.TurnRecord, pid int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes[window]
	if pq == nil || len(pq.entries) == 0 {
		return
	}
	e := pq.entries[0]
	a := e.delivery
	if a == nil || pid <= 0 || a.pos.PID != pid || a.pos.Ticket != r.Key || r.Conversation == "" || len(r.Conversation) > 128 || a.pos.Thread != "" && a.pos.Thread != r.Conversation {
		return
	}
	switch r.QueueDraft {
	case "queue":
		select {
		case a.ready <- r.Conversation:
		default:
		}
	case "check":
		select {
		case a.checked <- r.Conversation:
		default:
		}
	case "":
		if a.pos.Staged || a.pos.Thread == "" || !e.mayHaveSubmitted() {
			return
		}
		select {
		case <-a.accepted:
		default:
			close(a.accepted)
		}
	}
}

func (d *Daemon) understandsQueue(sess *Session, w *WindowState, pid int) bool {
	info, running := d.foregroundResolver(sess)(w.PTYID)
	return running && info.pid == pid && ticketAdapter(info.argv)
}

func ticketAdapter(argv []string) bool {
	return len(argv) > 4 && argv[1] == "agent-proto" && argv[2] == "--protocol" && argv[3] == agentproto.ProtocolCodex && argv[4] == "--"+agentproto.QueueTicketsFlag
}

func (d *Daemon) typeProtocolQueued(sess *Session, w *WindowState, e *queueEntry, pastes []string, submitted func()) (string, string, int64, *promptGate) {
	why, p := d.agentInput(sess, w.ID, inputSubmit)
	if why != "" {
		return PromptNotSent, why, 0, nil
	}
	pid, front := d.agentInFront(sess, *w)
	if !front || pid <= 0 || p.protocol != agentproto.ProtocolCodex || p.pty.ID != w.PTYID || e.conv != "" && e.conv != w.AgentSessionID {
		return PromptNotSent, mailHeldGone, 0, nil
	}
	tickets := d.understandsQueue(sess, w, pid)
	if e.delivery != nil && !tickets {
		return PromptNotSent, mailHeldGone, 0, nil
	}
	if e.repeatWarning() {
		p, _ := d.queue.sent.get(e.id)
		if tickets || p.Position.PID != 0 && p.Position.PID != pid {
			return PromptNotSent, legacyUnconfirmed, 0, nil
		}
	}
	if !tickets {
		old := &legacyPaste{w: w, pid: pid, entry: e}
		return d.typePromptGuarded(sess, w.ID, pastes, submitted, inputSubmit, nil, e.expect, e.id, old)
	}
	text, _ := invisible.StripHidden(strings.Join(pastes, ""))
	text = promptBody(text)
	ticket, body := agentproto.QueueInput(text)
	if ticket == "" {
		return queueRefused, "The prompt does not fit in the protocol pane. Check the text.", 0, nil
	}
	a := newProtocolDelivery(promptPosition{Protocol: true, Staged: true, Ticket: ticket, PID: pid, Thread: w.AgentSessionID})
	q := &d.queue
	seq := p.pty.typedSeq.Load()
	if prev := e.delivery; prev != nil {
		if !prev.pos.Staged || prev.pos.PID != pid || prev.seq != seq || prev.pos.Thread != w.AgentSessionID {
			return PromptNotSent, mailHeldGone, 0, nil
		}
	} else if len(e.parts) == 0 {
		if turns, _ := d.protoTurns.read(w.ID); len(turns) != 0 {
			last := turns[len(turns)-1]
			if last.reporterPID == pid && last.Conversation == w.AgentSessionID {
				a.prior = last.Key
				a.pending = last.End == ""
				a.seq = seq + 1
				a.changed = p.pty.watchVT()
			}
		}
	}
	_, release := p.pty.holdForDelivery()
	defer release()
	at := time.Now()
	guard := func(stage, submit bool) *verbError {
		if d.ctx.Err() != nil || p.pty.owner() != sess || p.pty.typedSeq.Load() != seq || !p.pty.BracketedPasteOn() || d.sessionHolding(w.ID) != sess {
			return inputHeld(mailHeldGone)
		}
		now, ok := findWindowStatePtr(sess.GetState(), w.ID)
		if !ok || now.PTYID != w.PTYID || now.AgentState != w.AgentState || now.AgentStateAt != w.AgentStateAt || now.CompletionSeq != w.CompletionSeq || now.AgentSessionID != w.AgentSessionID || now.AgentHarness != w.AgentHarness {
			return inputHeld(mailHeldGone)
		}
		if id, ok := d.agentInFront(sess, *now); !ok || id != pid || !d.understandsQueue(sess, now, pid) {
			return inputHeld(mailHeldGone)
		}
		if why := d.queueOriginRefusal(e, sess, now); why != "" {
			return inputHeld(why)
		}
		if verr := d.expectRefusal(sess, w.ID, e.expect); verr != nil {
			return verr
		}
		if verr := d.refuseBlockedAgent(sess, w.ID); verr != nil {
			return verr
		}
		if why, _ := d.agentInput(sess, w.ID, inputQueued); why != "" {
			return inputHeld(why)
		}
		if why := d.beforePaste(sess, w.ID, inputSubmit, p); why != "" {
			return inputHeld(why)
		}
		if why := d.mailProofLost(sess, w.ID, p); why != "" {
			return inputHeld(why)
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		pq := q.panes[w.ID]
		if pq == nil || pq.sid != sess.ID || !pq.delivering || len(pq.entries) == 0 || pq.entries[0] != e || e.state != queueDelivering || e.disabled || q.closed || d.agentsOff.Load() || d.askTurns.busy(w.ID) {
			return inputHeld(mailHeldGone)
		}
		select {
		case <-a.accepted:
			return inputHeld(mailHeldGone)
		default:
		}
		if stage {
			if e.delivery != nil {
				q.sent.update(e.id, func(p *sentPrompt) { p.Stalled = false })
			}
			e.delivery = a
			q.sent.pin(sentPrompt{ID: e.id, Window: w.ID, Session: sess.ID})
			q.sent.typingAt(e.id, text, at, a.pos)
		}
		if submit && a.pos.Staged {
			e.submissionUnknown = true
			a.pos.Staged = false
			q.sent.update(e.id, func(p *sentPrompt) { p.Position = a.pos })
		} else if !stage {
			return nil
		}
		pos := a.pos
		q.log.add(&logRow{Op: rowTyping, Window: w.ID, Name: e.id, At: at.UnixNano(), Protocol: &pos})
		return nil
	}
	stalled := func() (string, string, int64, *promptGate) {
		return PromptStalled, "The protocol pane did not confirm this prompt. Check the pane.", at.UnixNano(), nil
	}
	n, err := writeQueueFrame(p.pty, body, func() *verbError { return guard(true, false) })
	if e.delivery != a {
		return PromptNotSent, mailHeldGone, 0, nil
	}
	if err != nil || n != len(body) {
		return stalled()
	}
	seq++
	timer := time.NewTimer(d.promptStall())
	defer timer.Stop()
	select {
	case thread := <-a.ready:
		q.mu.Lock()
		a.pos.Thread = thread
		q.sent.update(e.id, func(p *sentPrompt) { p.Position = a.pos })
		q.mu.Unlock()
	case <-timer.C:
		return stalled()
	case <-d.ctx.Done():
		return stalled()
	}
	commit := agentproto.QueueSubmit(ticket, false)
	check := agentproto.QueueSubmit(ticket, true)
	write := func(data []byte, submit bool) (int, error) {
		n, err := writeQueueFrame(p.pty, data, func() *verbError { return guard(false, submit) })
		if n > 0 {
			seq++
		}
		return n, err
	}
	n, err = write(commit, true)
	if n > 0 {
		submitted()
	}
	if n != 0 && (n != len(commit) || err != nil) {
		return stalled()
	}
	if n == 0 && err != nil {
		if _, held := err.(*verbError); held {
			return stalled()
		}
	}
	timer.Reset(d.promptStall())
	probe := time.NewTimer(min(d.promptStall()/2, 350*time.Millisecond))
	defer probe.Stop()
	var checked <-chan string
	for {
		select {
		case <-a.accepted:
			return PromptSent, "", at.UnixNano(), nil
		case <-probe.C:
			if m, err := write(check, false); err == nil && m == len(check) {
				checked = a.checked
			}
		case thread := <-checked:
			checked = nil
			if thread != a.pos.Thread {
				return stalled()
			}
			m, err := write(commit, true)
			if m > 0 && n == 0 {
				submitted()
			}
			if err != nil || m != len(commit) {
				return stalled()
			}
		case <-timer.C:
			return stalled()
		case <-d.ctx.Done():
			return stalled()
		}
	}
}

func (d *Daemon) waitProtocolReceipt(window, id string, a *protocolDelivery, stop <-chan struct{}) bool {
	if a.pos.legacy() && d.legacyTaken(window, id) {
		return true
	}
	if a.pos.Staged {
		return false
	}
	turns, _ := d.protoTurns.read(window)
	for _, t := range turns {
		if a.pos.matches(t) {
			return true
		}
	}
	select {
	case <-stop:
		return false
	case <-d.ctx.Done():
		return false
	case <-a.accepted:
		return true
	}
}

func (d *Daemon) resumeProtocolQueue(sess *Session, w *WindowState) {
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[w.ID]
	if pq == nil || len(pq.entries) == 0 {
		q.mu.Unlock()
		return
	}
	e := pq.entries[0]
	if e.state != queueStalled || e.delivery == nil || e.unwatch != nil {
		q.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	e.unwatch = stop
	q.mu.Unlock()
	var summary string
	if e.delivery.pos.legacy() {
		p, _ := q.sent.get(e.id)
		summary = d.legacyNotice(sess, w, e, !p.Stalled)
		q.sent.stalled(e.id)
	} else {
		summary = d.attention.openQueueStalled(sess.Name(), w)
	}
	go d.watchStalledQueue(sess, w.ID, e, stop, nil, summary)
}

func (d *Daemon) recoverCodexStage(sess *Session, window string, e *queueEntry, stop <-chan struct{}) {
	a := e.delivery
	pty, err := d.resolvePTYForTarget(sess, window)
	if err != nil {
		return
	}
	changed, pending := a.changed, a.pending
	for {
		ended, _, recorded := d.protoTurns.watchEnd(window, a.prior, a.pos.PID)
		if !ended || !pending {
			select {
			case <-stop:
				return
			case <-d.ctx.Done():
				return
			case <-recorded:
			case <-changed:
			case <-e.checkDrop:
			case <-a.ready:
			}
		}
		pending = false
		changed = pty.watchVT()
		w, _, ok := currentAgentTurn(sess, window)
		if !ok || w.PTYID != pty.ID || w.AgentSessionID != a.pos.Thread || pty.typedSeq.Load() != a.seq || d.paneProtocol(window) != agentproto.ProtocolCodex {
			return
		}
		turns, _ := d.protoTurns.read(window)
		if len(turns) == 0 {
			return
		}
		last := turns[len(turns)-1]
		if last.Key != a.prior || last.reporterPID != a.pos.PID || last.Conversation != a.pos.Thread {
			return
		}
		if last.End == "" {
			continue
		}
		if a.pending && last.End != transcriptview.EndStopped {
			return
		}
		box := protocolBox(pty)
		if !box.Known || box.Draft || box.Form || (w.AgentState != AgentStateIdle && w.AgentState != AgentStateDone) || pty.stoppingTurn.Load() {
			continue
		}
		d.retypeCodex(sess, &w, e, nil)
		return
	}
}
