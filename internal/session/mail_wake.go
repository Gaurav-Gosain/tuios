package session

import (
	"cmp"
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

const wakeCancelled = "wake-cancelled"

type mailWakeSender struct {
	id       uint64
	origin   queueOrigin
	finished string
}

type mailWakeTimer struct {
	urgent []uint64
	*time.Timer
	grace time.Duration
	gap   time.Duration
}

type mailWakePane struct {
	scans   int
	sid     string
	senders []mailWakeSender
	timer   *mailWakeTimer
	entry   *queueEntry
	answers []mailWakeSender
	covered []mailWakeSender
}

const mailWakeMaxSenders = 16

type mailWaker struct {
	detached map[*queueEntry]string
	on       atomic.Bool
	mu       sync.Mutex
	panes    map[string]*mailWakePane
	count    atomic.Int64
	recent   map[string]time.Time
	grace    time.Duration
	gap      time.Duration
}

// SetMailWake applies [agents.mail] wake. Turning it off drops what waits.
func (d *Daemon) SetMailWake(on bool) {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	w.on.Store(on)
	if on {
		return
	}
	for id, p := range w.panes {
		if p.timer != nil {
			p.timer.Stop()
		}
		if p.entry != nil {
			d.disableWakeLocked(id, p.entry)
		}
		delete(w.panes, id)
	}
	w.count.Store(0)
	d.attention.releaseParentHolds()
}

func (d *Daemon) disableWakeLocked(window string, e *queueEntry) {
	w := &d.mailWake
	delete(w.detached, e)
	q := &d.queue
	q.mu.Lock()
	e.disabled = true
	submitted := e.submitted != 0
	if e.typing || e.state == queueDelivering {
		q.mu.Unlock()
		if !submitted && e.claim != nil {
			if w.detached == nil {
				w.detached = make(map[*queueEntry]string)
			}
			w.detached[e] = window
		}
		if submitted {
			d.agents.finishNotice(window, e.claim, true)
			e.claim = nil
		}
		return
	}
	removed := false
	if pq := q.panes[window]; pq != nil {
		removed = len(q.removeLocked(window, pq, func(x *queueEntry) bool { return x == e })) != 0
		if removed {
			e.state = wakeCancelled
			if e.box != nil {
				e.box.ownText.CompareAndSwap(e.box.humanKeyAt.Load()+1, 0)
			}
			if len(pq.entries) > 0 && !pq.delivering && pq.entries[0].state == queueWaiting {
				q.armLocked(d, window, pq, q.restFor())
			}
		}
	}
	q.mu.Unlock()
	d.agents.finishNotice(window, e.claim, submitted)
	e.claim = nil
	if removed {
		go d.publishQueued(window)
	}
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
	w.scheduleLocked(d, window, p, w.graceFor(), nil)
}

func (w *mailWaker) scheduleLocked(d *Daemon, window string, p *mailWakePane, wait time.Duration, urgent []uint64) {
	if p.timer != nil {
		p.timer.Stop()
	}
	timer := &mailWakeTimer{grace: w.graceFor(), gap: w.gapFor()}
	if len(urgent) != 0 {
		timer.urgent = urgent
		timer.grace = 0
		timer.gap = min(childWaitGap, timer.gap)
	}
	if last, ok := w.recent[window]; ok {
		wait = max(wait, timer.gap-time.Since(last))
	}
	timer.Timer = time.AfterFunc(wait, func() { d.mailWakeLook(window, timer) })
	p.timer = timer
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
	if !w.on.Load() {
		return
	}
	for pane, at := range w.recent {
		if time.Since(at) > w.gapFor() {
			delete(w.recent, pane)
		}
	}
	p := w.paneLocked(window, sid)
	p.senders = addWakeSender(p.senders, mailWakeSender{id: id, origin: origin, finished: finished})
	w.armLocked(d, window, p)
}

const childWaitGap = 5 * time.Second

func (d *Daemon) hurryMailWake(window string, id uint64) {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	p := w.panes[window]
	if p == nil || p.timer == nil {
		return
	}
	ids := append(p.timer.urgent, id)
	w.scheduleLocked(d, window, p, 0, ids[max(0, len(ids)-mailWakeMaxSenders):])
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
		if p := w.panes[ev.Window]; p != nil && p.scans == 0 {
			w.armLocked(d, ev.Window, p)
		}
		w.mu.Unlock()
	}
}

func (d *Daemon) mailWakeLook(window string, fired *mailWakeTimer) {
	w := &d.mailWake
	sess := d.sessionHolding(window)
	w.mu.Lock()
	p := w.panes[window]
	if p == nil || p.timer != fired {
		w.mu.Unlock()
		return
	}
	p.timer = nil
	if !w.on.Load() || d.agentsOff.Load() || d.ctx.Err() != nil {
		w.mu.Unlock()
		return
	}
	if sess == nil {
		if p.entry == nil && !d.sessionAsleep(d.agents.nameOf(p.sid)) {
			w.dropLocked(window)
		}
		w.mu.Unlock()
		return
	}
	sum, notice := d.agents.unreadNotice(sess.ID, window)
	mark := sum.mark
	if len(fired.urgent) > 0 && !slices.ContainsFunc(fired.urgent, func(id uint64) bool {
		return id > mark && !d.agents.messageRead(sess.ID, id)
	}) {
		fired.urgent = nil
		fired.gap = w.gapFor()
		fired.grace = w.graceFor()
	}
	if last, ok := w.recent[window]; ok && time.Since(last) < fired.gap {
		w.scheduleLocked(d, window, p, 0, fired.urgent)
		w.mu.Unlock()
		return
	}
	if sum.newest <= mark {
		if p.entry == nil {
			switch {
			case sum.newest <= notice.id:
				w.dropLocked(window)
			case notice.claim != nil:
				w.armLocked(d, window, p)
			default:
				w.scheduleLocked(d, window, p, time.Until(notice.leaseUntil), nil)
			}
		}
		w.mu.Unlock()
		return
	}
	if p.entry == nil && fired.grace > 0 {
		if wait := fired.grace - time.Since(time.Unix(0, sum.firstNewAt)); wait > 0 {
			w.scheduleLocked(d, window, p, wait, nil)
			w.mu.Unlock()
			return
		}
	}
	senders := slices.Clone(p.senders)
	queued := p.entry
	w.mu.Unlock()
	target, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok {
		return
	}
	if target.AgentState == AgentStateUnknown && !d.agentReady(target, fanReadyStates) && d.paneProtocol(window) == "" {
		if _, front := d.agentInFront(sess, *target); front {
			w.mu.Lock()
			p.scans++
			w.mu.Unlock()
			sess.scanPaneForAgent(target.PTYID, d.agentMatcher.registry)
			w.mu.Lock()
			p.scans--
			w.mu.Unlock()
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
	if queued != nil {
		w.mu.Lock()
		if w.panes[window] == p && p.entry == queued {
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
		w.mu.Lock()
		if !w.on.Load() || w.panes[window] != p || p.entry != e {
			w.mu.Unlock()
			return "", nil, false
		}
		now, claim := d.agents.claimNotice(sess.ID, window, mark)
		if claim == nil {
			w.mu.Unlock()
			return "", nil, false
		}
		e.claim = claim
		w.mu.Unlock()
		var text string
		text, whole = d.typedMail(sess, window, now, tally())
		return text, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			if e.claim == claim {
				d.agents.finishNotice(window, claim, false)
				e.claim = nil
			}
		}, true
	}
	e.done = func(status string) {
		if status == PromptStalled {
			w.mu.Lock()
			if w.panes[window] != p || p.entry != e {
				d.disableWakeLocked(window, e)
			}
			w.mu.Unlock()
			return
		}
		if d.finishWake(window, e, status) && status == PromptSent {
			d.markMailTyped(window, whole)
		}
	}
	w.mu.Lock()
	if w.panes[window] != p || p.entry != nil || p.timer != nil {
		w.mu.Unlock()
		return
	}
	p.entry = e
	p.answers = answers
	p.covered = senders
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
			p.release()
			if verr.Code == ErrVerbQueueFull {
				w.armLocked(d, window, p)
			}
		}
		w.mu.Unlock()
		LogBasic("Mail for window %s wakes nothing: %s", shortWindowID(window), verr.Message)
	}
}

func (d *Daemon) finishWake(window string, e *queueEntry, status string) bool {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.detached, e)
	sent := status == PromptSent
	if !sent && e.claim != nil {
		d.queue.mu.Lock()
		sent = e.submitted != 0
		d.queue.mu.Unlock()
	}
	d.agents.finishNotice(window, e.claim, sent)
	e.claim = nil
	p := w.panes[window]
	if p == nil || p.entry != e {
		return false
	}
	if !sent && status != wakeCancelled {
		p.release()
		w.armLocked(d, window, p)
		return false
	}
	if sent {
		if w.recent == nil {
			w.recent = map[string]time.Time{}
		}
		w.recent[window] = time.Now()
	}
	p.entry, p.answers, p.covered = nil, nil, nil
	if len(p.senders) > 0 {
		w.armLocked(d, window, p)
	} else if p.timer == nil {
		w.dropLocked(window)
	}
	return sent
}

func (p *mailWakePane) release() {
	p.senders = mergeWakeSenders(p.covered, p.senders)
	p.entry, p.answers, p.covered = nil, nil, nil
}

func addWakeSender(senders []mailWakeSender, s mailWakeSender) []mailWakeSender {
	i, found := slices.BinarySearchFunc(senders, s.id, func(a mailWakeSender, id uint64) int { return cmp.Compare(a.id, id) })
	if found {
		return senders
	}
	senders = sortx.Insert(senders, i, s)
	if len(senders) > mailWakeMaxSenders {
		senders = append(senders[:0], senders[1:]...)
	}
	return senders
}

func mergeWakeSenders(old, more []mailWakeSender) []mailWakeSender {
	out := slices.Clone(old)
	for _, s := range more {
		out = addWakeSender(out, s)
	}
	return out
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

func (d *Daemon) wakeStillCurrent(sid, window string, claim *noticeClaim) bool {
	w := &d.mailWake
	w.mu.Lock()
	defer w.mu.Unlock()
	p := w.panes[window]
	return w.on.Load() && p != nil && p.entry != nil && p.entry.claim == claim && d.agents.stillUnread(sid, window, claim)
}
