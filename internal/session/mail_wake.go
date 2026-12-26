package session

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

const mailWakeGrace = 5 * time.Second

const mailWakeGap = 30 * time.Second

const mailWakeBy = "tuios mail"

type mailWakeSender struct {
	id       uint64
	origin   queueOrigin
	finished string
}

type mailWakePane struct {
	sid     string
	senders []mailWakeSender
	timer   *time.Timer
	entry   *queueEntry
	answers []mailWakeSender
	covered []mailWakeSender
	was     uint64
}

const mailWakeMaxSenders = 16

type mailWaker struct {
	on     atomic.Bool
	mu     sync.Mutex
	panes  map[string]*mailWakePane
	count  atomic.Int64
	recent map[string]time.Time
	grace  time.Duration
	gap    time.Duration
}

// SetMailWake applies [agents.mail] wake. Turning it off drops what waits.
func (d *Daemon) SetMailWake(on bool) {
	w := &d.mailWake
	w.on.Store(on)
	if on {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, p := range w.panes {
		if p.timer != nil {
			p.timer.Stop()
		}
		delete(w.panes, id)
	}
	w.count.Store(0)
	d.attention.releaseParentHolds()
}

func (w *mailWaker) graceFor() time.Duration {
	if w.grace > 0 {
		return w.grace
	}
	return mailWakeGrace
}

func (w *mailWaker) gapFor() time.Duration {
	if w.gap > 0 {
		return w.gap
	}
	return mailWakeGap
}

func (w *mailWaker) paneLocked(window, sid string) *mailWakePane {
	if w.panes == nil {
		w.panes = map[string]*mailWakePane{}
	}
	p := w.panes[window]
	if p == nil {
		p = &mailWakePane{}
		w.panes[window] = p
		w.count.Add(1)
	}
	p.sid = sid
	return p
}

func (w *mailWaker) dropLocked(window string) {
	p := w.panes[window]
	if p == nil {
		return
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	delete(w.panes, window)
	w.count.Add(-1)
}

func (w *mailWaker) armLocked(d *Daemon, window string, p *mailWakePane) {
	if p.timer != nil {
		return
	}
	wait := w.graceFor()
	if last, ok := w.recent[window]; ok {
		wait = max(wait, w.gapFor()-time.Since(last))
	}
	p.timer = time.AfterFunc(wait, func() { d.mailWakeLook(window) })
}

func (d *Daemon) noteMailSent(sid, window string, id uint64, origin queueOrigin) {
	d.noteMailSentAs(sid, window, id, origin, "")
}

func (d *Daemon) noteMailSentAs(sid, window string, id uint64, origin queueOrigin, finished string) {
	w := &d.mailWake
	if !w.on.Load() || window == "" || window == AgentInboxHuman {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for pane, at := range w.recent {
		if time.Since(at) > w.gapFor() {
			delete(w.recent, pane)
		}
	}
	p := w.paneLocked(window, sid)
	p.senders = append(p.senders, mailWakeSender{id: id, origin: origin, finished: finished})
	if n := len(p.senders); n > mailWakeMaxSenders {
		p.senders = append(p.senders[:0], p.senders[n-mailWakeMaxSenders:]...)
	}
	w.armLocked(d, window, p)
}

const childWaitGap = 5 * time.Second

func (d *Daemon) hurryMailWake(window string) {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	p := w.panes[window]
	if p == nil || p.timer == nil {
		return
	}
	wait := time.Duration(0)
	if last, ok := w.recent[window]; ok {
		wait = max(min(childWaitGap, w.gapFor())-time.Since(last), 0)
	}
	p.timer.Reset(wait)
}

func (d *Daemon) noteMailWakeEvent(ev SessionEvent) {
	w := &d.mailWake
	if w.count.Load() == 0 {
		return
	}
	switch ev.Type {
	case EventWindowClosed:
		w.mu.Lock()
		w.dropLocked(ev.Window)
		w.mu.Unlock()
	case EventAgentState:
		if ev.Reason == AgentReasonSilent || ev.State != AgentStateIdle.Name() && ev.State != AgentStateDone.Name() && ev.State != AgentStateUnknown.Name() {
			return
		}
		w.mu.Lock()
		if p := w.panes[ev.Window]; p != nil {
			w.armLocked(d, ev.Window, p)
		}
		w.mu.Unlock()
	}
}

func (d *Daemon) mailWakeLook(window string) {
	w := &d.mailWake
	w.mu.Lock()
	p := w.panes[window]
	if p == nil {
		w.mu.Unlock()
		return
	}
	p.timer = nil
	senders := append([]mailWakeSender(nil), p.senders...)
	queued := p.entry
	w.mu.Unlock()

	if !w.on.Load() || d.agentsOff.Load() || d.ctx.Err() != nil {
		return
	}
	sess := d.sessionHolding(window)
	if sess == nil {
		w.mu.Lock()
		if !d.sessionAsleep(d.agents.nameOf(p.sid)) {
			w.dropLocked(window)
		}
		w.mu.Unlock()
		return
	}
	sum, mark := d.agents.unannounced(sess.ID, window)
	if sum.unread == 0 || sum.newest <= mark {
		w.mu.Lock()
		if w.panes[window] == p && p.timer == nil && (p.entry == nil || !d.queue.holds(window, p.entry)) {
			w.dropLocked(window)
		}
		w.mu.Unlock()
		return
	}
	target, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok {
		return
	}
	if target.AgentState == AgentStateUnknown && !d.agentReady(target, fanReadyStates) && d.paneProtocol(window) == "" {
		if _, front := d.agentInFront(sess, *target); front && sess.scanPaneForAgent(target.PTYID, d.agentMatcher.registry) {
			target, ok = findWindowStatePtr(sess.GetState(), window)
			if !ok {
				return
			}
		}
	}
	var answers []mailWakeSender
	for _, s := range senders {
		if s.finished != "" && s.id > mark {
			answers = append(answers, s)
		}
	}
	if queued != nil && d.queue.holds(window, queued) {
		w.mu.Lock()
		if w.panes[window] == p {
			for _, a := range answers {
				found := false
				for _, x := range p.answers {
					if x.id == a.id {
						found = true
						break
					}
				}
				if !found {
					p.answers = append(p.answers, a)
				}
			}
		}
		w.mu.Unlock()
		return
	}
	if !d.agentReady(target, fanReadyStates) {
		return
	}
	tally := func() string {
		w.mu.Lock()
		got := answers
		if w.panes[window] == p && p.entry != nil {
			got = slices.Clone(p.answers)
		}
		w.mu.Unlock()
		return d.childTally(sess.ID, got)
	}
	e := &queueEntry{
		text:     mailWakeText(sum, sess.Name(), window, tally()),
		by:       mailWakeBy,
		mailWake: true,
	}
	picked := false
	for i := len(senders) - 1; i >= 0; i-- {
		if senders[i].id <= mark {
			break
		}
		e.origin = senders[i].origin
		if d.queueOriginRefusal(e, sess, target) == "" {
			picked = true
			break
		}
	}
	if !picked {
		LogBasic("Mail for window %s wakes nothing: no sender of it may type into the pane", shortWindowID(window))
		return
	}
	var whole []uint64
	e.recheck = func() (string, func(), bool) {
		now, _ := d.agents.unannounced(sess.ID, window)
		if now.unread == 0 || !d.agents.claimNotice(sess.ID, window, now.newest, mark) {
			return "", nil, false
		}
		w.mu.Lock()
		before := e.claimed
		e.claimed = now.newest
		w.mu.Unlock()
		var text string
		text, whole = d.typedMail(sess, window, now, tally())
		return text, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			d.agents.unclaimNotice(window, now.newest, mark)
			e.claimed = before
		}, true
	}
	e.done = func(status string) {
		switch status {
		case PromptSent:
			d.markMailTyped(window, whole)
			d.mailWakeTyped(window, e)
		case queueRefused:
			d.mailWakeDropped(window, e)
		}
	}
	w.mu.Lock()
	if w.panes[window] != p {
		w.mu.Unlock()
		return
	}
	was, covered := mark, slices.Clone(senders)
	if p.entry != nil {
		was, covered = min(p.was, mark), mergeWakeSenders(p.covered, senders)
		e.claimed = max(e.claimed, p.entry.claimed)
	}
	p.entry = e
	p.answers = answers
	p.covered = covered
	p.was = was
	p.senders = sortx.DeleteFunc(p.senders, func(s mailWakeSender) bool {
		for _, x := range senders {
			if x.id == s.id {
				return true
			}
		}
		return false
	})
	w.mu.Unlock()
	if _, verr := d.queuePrompt(sess, target, e); verr != nil {
		w.mu.Lock()
		if w.panes[window] == p && p.entry == e {
			d.releaseWakeLocked(window, p)
		}
		w.mu.Unlock()
		LogBasic("Mail for window %s wakes nothing: %s", shortWindowID(window), verr.Message)
	}
}

func (d *Daemon) mailWakeTyped(window string, e *queueEntry) {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.recent == nil {
		w.recent = map[string]time.Time{}
	}
	w.recent[window] = time.Now()
	p := w.panes[window]
	if p == nil || p.entry != e {
		return
	}
	p.entry, p.answers, p.covered = nil, nil, nil
	if len(p.senders) > 0 {
		w.armLocked(d, window, p)
	} else if p.timer == nil {
		w.dropLocked(window)
	}
}

func (d *Daemon) mailWakeDropped(window string, e *queueEntry) {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	p := w.panes[window]
	if p == nil || p.entry != e {
		return
	}
	d.releaseWakeLocked(window, p)
	w.armLocked(d, window, p)
}

func (d *Daemon) releaseWakeLocked(window string, p *mailWakePane) {
	if p.entry.claimed > 0 {
		d.agents.unclaimNotice(window, p.entry.claimed, p.was)
	}
	p.senders = mergeWakeSenders(p.covered, p.senders)
	p.entry, p.answers, p.covered = nil, nil, nil
}

func mergeWakeSenders(old, more []mailWakeSender) []mailWakeSender {
	out := slices.Clone(old)
	for _, s := range more {
		found := false
		for _, x := range out {
			if x.id == s.id {
				found = true
				break
			}
		}
		if !found {
			out = append(out, s)
		}
	}
	return out[max(0, len(out)-mailWakeMaxSenders):]
}

func (q *agentQueues) holds(window string, e *queueEntry) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if e.id == "" {
		return true
	}
	pq := q.panes[window]
	if pq == nil {
		return false
	}
	for _, x := range pq.entries {
		if x == e {
			return x.state == queueWaiting || x.state == queueDelivering
		}
	}
	return false
}

func (d *Daemon) mailOriginOf(cs *connState, verifiedHuman bool) (queueOrigin, bool) {
	if cs != nil {
		if cs.paneOnly {
			return queueOrigin{}, false
		}
		if sc := cs.scope.Load(); sc != nil {
			if sc.readOnly {
				return queueOrigin{}, false
			}
			if sc.window == "" {
				return queueOrigin{}, false
			}
			return queueOrigin{kind: "pane", window: sc.window, session: d.sessionNameByID(sc.sessionID)}, true
		}
	}
	switch {
	case cs != nil && cs.viaLink:
		cs.mu.Lock()
		peer, keyed := cs.linkPeer, cs.linkPinned
		cs.mu.Unlock()
		return queueOrigin{kind: "link", peer: peer, keyed: keyed, conn: cs.clientID}, true
	case verifiedHuman:
		return queueOrigin{kind: queueByHuman}, true
	}
	if pa := d.paneAuthority(cs); pa != nil {
		if pa.hosted {
			return queueOrigin{}, false
		}
		return queueOrigin{kind: "pane", window: pa.window, session: pa.session, outside: pa.outsideWithAdmin()}, true
	}
	return queueOrigin{kind: queueByShell}, true
}

func mailWakeText(s mailSummary, session, window, tally string) string {
	if s.unread == 0 {
		return ""
	}
	if tally != "" {
		tally += " "
	}
	if s.unread == 1 {
		return "You have 1 unread tuios message. " + tally + "Read it with: " + mailReadCommand(session, window)
	}
	return "You have " + strconv.Itoa(s.unread) + " unread tuios messages. " + tally + "Read them with: " + mailReadCommand(session, window)
}

var childTallyOrder = []string{delegateDone, delegateErrored, delegateClosed}

func (d *Daemon) childTally(sid string, answers []mailWakeSender) string {
	if len(answers) == 0 {
		return ""
	}
	n := map[string]int{}
	for _, a := range answers {
		if !d.agents.messageRead(sid, a.id) {
			n[a.finished]++
		}
	}
	var parts []string
	for _, state := range childTallyOrder {
		if n[state] > 0 {
			parts = append(parts, strconv.Itoa(n[state])+" "+state)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "Child agents finished: " + strings.Join(parts, ", ") + "."
}
