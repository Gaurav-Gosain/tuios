package session

import (
	"cmp"
	"errors"
	"maps"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const queueTypingWait = 5 * time.Second

var errLegacyQueue = errors.New("this version cannot track a pending prompt in an older Codex pane. Check the pane or use a newer version")

func needsLegacyQueue(sent []sentPrompt) bool {
	for _, p := range sent {
		if p.Pinned && p.Position.legacy() {
			return true
		}
	}
	return false
}

var errQueueWarnings = errors.New("this version cannot keep a Codex warning. Check the conversation and dismiss the warning, or use a newer version")

var errQueueReceipts = errors.New("this version cannot preserve queued Codex prompts or their receipts. Use a version that supports Codex queue receipts")

func (p *sentPrompt) needsReceipt() bool {
	return p.Pinned || p.Expired || p.Position.Ticket != ""
}

func (d *Daemon) needsQueueReceipts() bool {
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	for window, pq := range q.panes {
		if d.paneProtocol(window) == agentproto.ProtocolCodex {
			for _, e := range pq.entries {
				if !e.mailWake {
					return true
				}
			}
		}
	}
	q.sent.mu.Lock()
	defer q.sent.mu.Unlock()
	for _, p := range q.sent.list {
		if p.needsReceipt() {
			return true
		}
	}
	return false
}

func (d *handoffDaemon) needsQueueReceipts() bool {
	for i := range d.Queue.Sent {
		if d.Queue.Sent[i].needsReceipt() {
			return true
		}
	}
	for _, pane := range d.Queue.Panes {
		if d.ProtocolPanes[pane.Window] == agentproto.ProtocolCodex {
			return true
		}
	}
	return false
}

func (d *handoffDaemon) prepareLegacyQueue() map[string]string {
	h := &d.Queue
	if h.Receipts {
		return nil
	}
	notices := make(map[string]string)
	for _, stamp := range h.Typed {
		if d.ProtocolPanes[stamp.Window] == agentproto.ProtocolCodex {
			notices[stamp.Window] = uncertainPrompt
		}
	}
	tickets := make(map[string]bool)
	for i := range h.Sent {
		p := &h.Sent[i]
		if p.Position.Ticket != "" {
			tickets[p.ID] = true
			if p.Pinned {
				delete(notices, p.Window)
			}
		}
		if n := promptNumber(p.ID); p.Pinned && n != 0 && n <= h.Seq && h.Seq-n >= sentPromptsKept {
			p.Expired = true
			p.Words, p.First = "", ""
			notices[p.Window] = "The previous version may have discarded some prompt IDs. Check the Codex conversation before you send a prompt again."
		}
	}
	for _, pane := range h.Panes {
		if d.ProtocolPanes[pane.Window] != agentproto.ProtocolCodex {
			continue
		}
		for i := range pane.Entries {
			e := &pane.Entries[i]
			if e.Stalled && e.Asks == "" && !tickets[e.ID] {
				e.Asks = asksTyped
				delete(notices, pane.Window)
			}
		}
	}
	return notices
}

type handoffQueue struct {
	Receipts bool                `json:"receipts,omitempty"`
	Seq      uint64              `json:"seq,omitempty"`
	Panes    []handoffQueuePane  `json:"panes,omitempty"`
	Typed    []handoffQueueTyped `json:"typed,omitempty"`
	Sent     []sentPrompt        `json:"sent,omitempty"`

	Mailing map[string]string `json:"mailing,omitempty"`
}

type handoffQueuePane struct {
	Window  string              `json:"window"`
	Session string              `json:"session"`
	SID     string              `json:"sid,omitempty"`
	Entries []handoffQueueEntry `json:"entries"`
}

type handoffQueueEntry struct {
	ID      string             `json:"id"`
	Text    []byte             `json:"text,omitempty"`
	By      string             `json:"by,omitempty"`
	From    string             `json:"from,omitempty"`
	Origin  handoffQueueOrigin `json:"origin"`
	At      int64              `json:"at"`
	Stalled bool               `json:"stalled,omitempty"`
	Parts   []handoffQueuePart `json:"parts,omitempty"`
	Size    int                `json:"size,omitempty"`
	Typed   [][]byte           `json:"typed,omitempty"`

	Asks     string `json:"asks,omitempty"`
	Restored bool   `json:"restored,omitempty"`
	Conv     string `json:"conv,omitempty"`
	Sender   string `json:"sender,omitempty"`

	Expect            *paneExpect `json:"expect,omitempty"`
	Submitted         *int64      `json:"submitted,omitempty"`
	SubmissionUnknown bool        `json:"submission_unknown,omitempty"`
}

type handoffQueuePart struct {
	Kind string `json:"kind"`
	Text []byte `json:"text,omitempty"`
	N    int    `json:"n,omitempty"`
	Data []byte `json:"data,omitempty"`
}

type handoffQueueOrigin struct {
	Kind    string `json:"kind"`
	Window  string `json:"window,omitempty"`
	Session string `json:"session,omitempty"`
	Hosted  bool   `json:"hosted,omitempty"`
	Outside bool   `json:"outside,omitempty"`
	Peer    string `json:"peer,omitempty"`
	Keyed   bool   `json:"keyed,omitempty"`
	Conn    string `json:"conn,omitempty"`
}

type handoffQueueTyped struct {
	Window  string `json:"window"`
	Session string `json:"session"`
	At      int64  `json:"at"`
}

func (q *agentQueues) shut(wait time.Duration) {
	q.mu.Lock()
	q.closed = true
	if q.typing == 0 {
		q.mu.Unlock()
		return
	}
	idle := make(chan struct{})
	q.idle = idle
	q.mu.Unlock()
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-idle:
	case <-t.C:
		LogError("Live upgrade: a queued message was still being typed after %s", wait)
	}
}

func (q *agentQueues) open(d *Daemon) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed, q.idle = false, nil
	q.armAllLocked(d)
}

func (q *agentQueues) armAllLocked(d *Daemon) {
	for window, pq := range q.panes {
		if !pq.delivering && len(pq.entries) > 0 && pq.entries[0].state == queueWaiting {
			q.armLocked(d, window, pq, q.restFor())
		}
	}
}

func (q *agentQueues) typedLocked(e *queueEntry) {
	if !e.typing {
		return
	}
	e.typing = false
	q.typing--
	if q.typing == 0 && q.idle != nil {
		close(q.idle)
		q.idle = nil
	}
}

func (q *agentQueues) submitted(e *queueEntry) {
	q.mu.Lock()
	defer q.mu.Unlock()
	e.submitted = time.Now().UnixNano()
	e.submissionUnknown = false
	q.typedLocked(e)
}

func (q *agentQueues) handoffState() handoffQueue {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := handoffQueue{Receipts: true, Seq: q.seq, Sent: q.sent.handoff(), Mailing: maps.Clone(q.mailing)}
	stamps := make(map[string]typedStamp, len(q.typed))
	for window, st := range q.typed {
		stamps[window] = st
	}
	for window, pq := range q.panes {
		rec := handoffQueuePane{Window: window, Session: pq.session, SID: pq.sid}
		for _, e := range pq.entries {
			if e.delivery == nil && e.submitted > 0 && e.state == queueDelivering {
				stamps[window] = typedStamp{at: e.submitted, session: pq.session}
				continue
			}
			if e.mailWake {
				continue
			}
			entry := e.handoffRecord()
			if e.state == queueWaiting {
				switch {
				case e.box != nil || e.mayHaveSubmitted():
					entry.Asks = asksTyped
				case entry.Expect != nil:
					entry.Asks = asksChat
				}
			}
			rec.Entries = append(rec.Entries, entry)
		}
		if len(rec.Entries) > 0 {
			out.Panes = append(out.Panes, rec)
		}
	}
	for window, st := range stamps {
		out.Typed = append(out.Typed, handoffQueueTyped{Window: window, Session: st.session, At: st.at})
	}
	sortx.SortFunc(out.Panes, func(a, b handoffQueuePane) int { return cmp.Compare(a.Window, b.Window) })
	sortx.SortFunc(out.Typed, func(a, b handoffQueueTyped) int { return cmp.Compare(a.Window, b.Window) })
	return out
}

func (o queueOrigin) handoffRecord() handoffQueueOrigin {
	return handoffQueueOrigin{Kind: o.kind, Window: o.window, Session: o.session, Hosted: o.hosted, Outside: o.outside, Peer: o.peer, Keyed: o.keyed, Conn: o.conn}
}

func (h handoffQueueOrigin) origin() queueOrigin {
	return queueOrigin{kind: h.Kind, window: h.Window, session: h.Session, hosted: h.Hosted, outside: h.Outside, peer: h.Peer, keyed: h.Keyed, conn: h.Conn}
}

func (e *queueEntry) handoffRecord() handoffQueueEntry {
	rec := handoffQueueEntry{
		ID: e.id, Text: []byte(e.text), By: e.by, From: e.from, At: e.at, Size: e.size,
		Stalled: e.state != queueWaiting, Asks: e.asks, Restored: e.restored, Conv: e.conv, Sender: e.sender, Expect: e.expect,
		Origin: e.origin.handoffRecord(),
	}
	rec.saveSubmission(e)
	for _, p := range e.parts {
		rec.Parts = append(rec.Parts, handoffQueuePart{Kind: p.Kind, Text: []byte(p.Text), N: p.N, Data: p.Data})
	}
	for _, s := range e.typed {
		rec.Typed = append(rec.Typed, []byte(s))
	}
	return rec
}

func (r *handoffQueueEntry) saveSubmission(e *queueEntry) {
	if e.submissionUnknown || e.state == queueDelivering && e.submitted == 0 && e.delivery == nil {
		r.SubmissionUnknown = true
		return
	}
	r.Submitted = new(e.submitted)
}

func (q *agentQueues) restore(in handoffQueue) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.seq, q.mailing = in.Seq, in.Mailing
	for _, p := range in.Sent {
		if p.Expired {
			q.sent.add(p)
		}
	}
	for _, p := range in.Sent {
		if !p.Expired {
			q.sent.add(p)
		}
	}
	for _, st := range in.Typed {
		q.stampLocked(st.Window, st.Session, st.At)
	}
	for i := range in.Panes {
		pane := &in.Panes[i]
		q.prepareHandoffEntries(pane)
		q.restorePaneLocked(pane)
	}
}

func (q *agentQueues) prepareHandoffEntries(p *handoffQueuePane) {
	for i := range p.Entries {
		e := &p.Entries[i]
		if e.Stalled {
			if !e.SubmissionUnknown && e.Submitted == nil && (e.Asks == asksChat || e.Asks == asksSender) && !q.mayHaveTyped(e) {
				e.Submitted = new(int64)
			}
			continue
		}
		if e.Expect != nil && e.Asks == asksChat {
			e.Asks = ""
		}
		if e.Asks == "" && (e.SubmissionUnknown || i == 0 && q.mayHaveTyped(e)) {
			e.Asks = asksTyped
		}
	}
}

func (q *agentQueues) mayHaveTyped(e *handoffQueueEntry) bool {
	if e.Submitted != nil {
		return *e.Submitted > 0
	}
	sent, found := q.sent.get(e.ID)
	return !found || sent.Stalled || sent.Took || sent.At != 0
}

func (q *agentQueues) restorePaneLocked(rec *handoffQueuePane) {
	pq := &paneQueue{session: rec.Session, sid: rec.SID}
	for i := range rec.Entries {
		r := &rec.Entries[i]
		e := &queueEntry{
			id: r.ID, text: string(r.Text), by: r.By, from: r.From, at: r.At, size: r.Size, state: queueWaiting,
			origin: r.Origin.origin(),
			asks:   r.Asks, restored: r.Restored, conv: r.Conv, sender: r.Sender, expect: r.Expect,
		}
		switch {
		case r.SubmissionUnknown:
			e.submissionUnknown = true
		case r.Submitted != nil:
			e.submitted = *r.Submitted
		default:
			e.submissionUnknown = r.Stalled || r.Asks != ""
		}
		switch {
		case r.Asks != "":
			e.state = queueAsks
		case r.Stalled:
			e.state = queueStalled
			if p, ok := q.sent.get(e.id); ok && (p.Position.Ticket != "" || p.Position.legacy()) {
				e.delivery = newProtocolDelivery(p.Position)
				if e.submitted == 0 {
					e.submissionUnknown = true
				}
				if !p.Position.legacy() {
					q.sent.stalled(e.id)
				}
			}
		}
		for _, p := range r.Parts {
			e.parts = append(e.parts, queuePart{Kind: p.Kind, Text: string(p.Text), N: p.N, Data: p.Data})
		}
		for _, s := range r.Typed {
			e.typed = append(e.typed, string(s))
		}
		if e.delivery != nil && e.delivery.pos.legacy() {
			q.restoreLegacyQuestion(rec.Window, e)
		}
		pq.entries = append(pq.entries, e)
		pq.bytes += e.size
		q.bytes += e.size
		q.total.Add(1)
	}
	if len(pq.entries) == 0 {
		return
	}
	if q.panes == nil {
		q.panes = make(map[string]*paneQueue)
	}
	q.panes[rec.Window] = pq
}

func (q *agentQueues) restoreLegacyQuestion(window string, e *queueEntry) {
	p, ok := q.sent.get(e.id)
	if !ok || !p.Pinned || !p.Expired || p.Window != window || p.At == 0 || p.First != "" {
		return
	}
	text := e.text
	if len(e.parts) != 0 {
		if len(e.typed) == 0 {
			return
		}
		text = strings.Join(e.typed, "")
	}
	q.sent.typingAt(e.id, text, time.Unix(0, p.At), p.Position)
}

func (d *Daemon) resumeQueues() {
	type stalledEntry struct {
		window  string
		e       *queueEntry
		unwatch chan struct{}
		at      int64
	}
	q := &d.queue
	var gone, windows, protocol []string
	var stalled []stalledEntry
	q.mu.Lock()
	of := map[string]string{}
	for window, pq := range q.panes {
		windows = append(windows, window)
		of[window] = pq.session
	}
	q.mu.Unlock()
	for _, window := range windows {
		if d.sessionHolding(window) == nil && !d.sessionAsleep(of[window]) {
			gone = append(gone, window)
		}
	}
	for _, window := range gone {
		_, dropped, notices := q.dropWindow(window)
		d.attention.openQueueFailures(of[window], SessionEvent{Type: EventWindowClosed, Window: window}, notices)
		endQueued(dropped)
	}
	q.mu.Lock()
	for window, pq := range q.panes {
		if len(pq.entries) > 0 && pq.entries[0].state == queueStalled && pq.entries[0].unwatch == nil {
			if pq.entries[0].delivery != nil {
				protocol = append(protocol, window)
				continue
			}
			s := stalledEntry{window: window, e: pq.entries[0], unwatch: make(chan struct{}), at: q.typed[window].at}
			s.e.unwatch = s.unwatch
			stalled = append(stalled, s)
		}
	}
	q.armAllLocked(d)
	q.mu.Unlock()
	for _, s := range stalled {
		sess := d.sessionHolding(s.window)
		if sess == nil {
			continue
		}
		target, ok := findWindowStatePtr(sess.GetState(), s.window)
		if !ok {
			continue
		}
		gate := d.newPromptGate(sess, s.window)
		gate.submittedAt = s.at
		if pty, err := d.resolvePTYForTarget(sess, s.window); err == nil && d.ownTextInBox(sess, s.window) {
			q.mu.Lock()
			s.e.box = pty
			q.mu.Unlock()
		}
		summary := ""
		if !s.e.mailWake {
			summary = d.attention.openQueueStalled(sess.Name(), target)
		}
		go d.watchStalledQueue(sess, s.window, s.e, s.unwatch, gate, summary)
	}
	for _, window := range protocol {
		if sess := d.sessionHolding(window); sess != nil {
			if w, ok := findWindowStatePtr(sess.GetState(), window); ok {
				d.resumeProtocolQueue(sess, w)
			}
		}
	}
	d.publishQueued(windows...)
}
