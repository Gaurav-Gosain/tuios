package session

import (
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/quota"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const (
	queueWaiting    = "waiting"
	queueDelivering = "delivering"
	queueStalled    = "stalled"
	queueAsks       = "asks"
)

const (
	queueByHuman      = "human"
	queueByShell      = "shell"
	queueByLinkPrefix = "link:"
)

const queueRestDefault = time.Second

const queueQuietDefault = 5 * time.Second

const queuePreviewLen = 80

type queueOrigin struct {
	kind    string
	window  string
	session string
	hosted  bool
	outside bool
	peer    string
	keyed   bool
	conn    string
}

type queueEntry struct {
	delivery *protocolDelivery
	id       string
	text     string
	by       string
	from     string
	origin   queueOrigin
	at       int64
	state    string
	parts    []queuePart
	size     int
	typed    []string
	recheck  func() (text string, undo func(), ok bool)
	done     func(status string)
	mailWake bool
	skipped  bool
	unwatch  chan struct{}
	heldAt   time.Time
	told     bool
	taken    bool
	claim    *noticeClaim
	disabled bool
	waits    string
	waitAt   time.Time
	asked    bool
	smallN   int

	asks     string
	question *queueQuestion
	marked   bool
	restored bool
	conv     string
	sender   string
	client   *logClient
	expect   *paneExpect

	typing            bool
	submitted         int64
	submissionUnknown bool
	box               *PTY
	retry             *mailProof
	checkDrop         chan struct{}
}

func (e *queueEntry) mayHaveSubmitted() bool {
	return e.submitted > 0 || e.submissionUnknown
}

func (e *queueEntry) byPerson() bool {
	return !e.mailWake && (e.origin.kind == queueByHuman || e.origin.kind == queueByShell)
}

type paneQueue struct {
	session    string
	sid        string
	entries    []*queueEntry
	delivering bool
	bytes      int
	timer      *time.Timer
	draftSince int64
	draftCount int
	surface    *time.Timer
	watched    *PTY
	ownTries   int
}

type typedStamp struct {
	at      int64
	session string
}

type agentQueues struct {
	mu         sync.Mutex
	panes      map[string]*paneQueue
	seq        uint64
	bytes      int
	typed      map[string]typedStamp
	total      atomic.Int64
	stamped    atomic.Int64
	max        atomic.Int64
	rest       time.Duration
	quiet      time.Duration
	beforeType func(window string)
	beforeWait func(window string)
	beforeSend func(window string)
	closed     bool
	typing     int
	idle       chan struct{}
	sent       sentPrompts
	log        *messageLog
	mailing    map[string]string
	questions  map[string][]*queueQuestion
}

// SetQueueMax applies [agents.queue] max. A queue already longer keeps its
// entries; the next queue-prompt is held to the new bound.
func (d *Daemon) SetQueueMax(n int) {
	d.queue.max.Store(int64(config.QueueConfig{Max: n}.MaxEntries()))
}

func (q *agentQueues) maxEntries() int {
	if n := q.max.Load(); n > 0 {
		return int(n)
	}
	return config.DefaultQueueMax
}

func (q *agentQueues) restFor() time.Duration {
	if q.rest > 0 {
		return q.rest
	}
	return queueRestDefault
}

func (q *agentQueues) quietFor() time.Duration {
	if q.quiet > 0 {
		return q.quiet
	}
	return queueQuietDefault
}

func (q *agentQueues) stampLocked(window, session string, at int64) {
	if q.typed == nil {
		q.typed = make(map[string]typedStamp)
	}
	if _, ok := q.typed[window]; !ok {
		q.stamped.Add(1)
	}
	q.typed[window] = typedStamp{at: at, session: session}
}

func (q *agentQueues) unstampLocked(window string) {
	if _, ok := q.typed[window]; ok {
		delete(q.typed, window)
		q.stamped.Add(-1)
	}
}

const queueUnknown = "tuios cannot confirm that the agent is at rest"

type paneRest struct {
	limited    bool
	unknown    bool
	ready      bool
	stateAt    int64
	outputRest bool
	lastOutput int64
}

func (d *Daemon) queueLimitEnded(sess *Session, w *WindowState) bool {
	pty := sess.GetPTY(w.PTYID)
	if pty == nil || pty.IsExited() || d.paneProtocol(w.ID) != "" {
		return false
	}
	v, _ := screenVerdict(pty, w.AgentHarness, d.agentMatcher.registry)
	if !v.ok || v.state != AgentStateIdle && v.state != AgentStateLimitReached {
		return false
	}
	named, known, said := false, false, ""
	for _, message := range []string{w.AgentMessage, v.message} {
		reset := harness.LimitReset(message)
		if strings.HasPrefix(said, reset) {
			continue
		}
		said = reset
		at := quota.LimitResetAt(reset, time.Unix(0, w.AgentStateAt))
		if time.Now().Before(at) {
			return false
		}
		named, known = true, known || !at.IsZero()
	}
	if named && !known || !named && (v.state != AgentStateIdle || pty.LastOutput() <= w.AgentStateAt) {
		return false
	}
	box := d.readMailBox(sess, w.ID, pty, w.AgentHarness)
	if !box.Known || box.Draft || box.Form || box.Cut || box.Blocked {
		return false
	}
	_, front := d.agentInFront(sess, *w)
	return front
}

func (d *Daemon) readPaneRest(sess *Session, target *WindowState) paneRest {
	r := paneRest{ready: d.agentReady(target, fanReadyStates), stateAt: target.AgentStateAt}
	if r.ready && target.AgentHarness == "codex" {
		if pty := sess.GetPTY(target.PTYID); pty != nil && pty.stoppingTurn.Load() {
			return paneRest{}
		}
	}
	r.unknown = !r.ready && target.AgentState == AgentStateUnknown
	if usageLimited(*target) {
		r.ready = d.queueLimitEnded(sess, target)
		r.limited = !r.ready
	}
	if r.ready && d.outputShowsTaking(sess, target) {
		r.outputRest = true
		if pty, err := d.resolvePTYForTarget(sess, target.ID); err == nil {
			r.lastOutput = pty.LastOutput()
		}
	}
	return r
}

func (q *agentQueues) restLocked(r paneRest, stamp int64, now time.Time) (ready bool, wait time.Duration, look bool) {
	if r.unknown || r.limited {
		return false, q.quietFor(), true
	}
	if !r.ready {
		return false, 0, false
	}
	if stamp == 0 || r.stateAt > stamp {
		rested := now.Sub(time.Unix(0, r.stateAt))
		if rested >= q.restFor() {
			return true, 0, true
		}
		return false, q.restFor() - rested, true
	}
	if !r.outputRest {
		return false, 0, false
	}
	if r.lastOutput <= stamp {
		return false, q.quietFor(), true
	}
	silent := now.Sub(time.Unix(0, r.lastOutput))
	if silent >= q.quietFor() {
		return true, 0, true
	}
	return false, q.quietFor() - silent, true
}

type queuedResult struct {
	ID         string
	Position   int
	Queued     int
	Parts      int
	Delivering bool
}

func queueFullError(sess *Session, target *WindowState, limit int) *verbError {
	return verbErrCmdVerb(ErrVerbQueueFull, "the queue for window "+shortWindowID(target.ID)+" holds "+strconv.Itoa(limit)+" messages, as many as [agents.queue] max allows", "tuios queue ls "+paneArgs(sess, target.ID), "list-queued", "Nothing was queued. Wait for the agent to take what is queued, drop an entry with tuios queue rm, or raise max under [agents.queue] in config.toml.")
}

func queueBytesError(sess *Session, target *WindowState) *verbError {
	return verbErrCmdVerb(ErrVerbQueueFull, "the queue for window "+shortWindowID(target.ID)+" holds as many bytes as it may: "+units.Bytes(int64(queuePaneMaxBytes))+" a pane and "+units.Bytes(int64(queueDaemonMaxBytes))+" in all", "tuios queue ls "+paneArgs(sess, target.ID), "list-queued", "Nothing was queued. Wait for the agents to take what is queued, or drop an entry with tuios queue rm.")
}

func (d *Daemon) queuePrompt(sess *Session, target *WindowState, e *queueEntry) (queuedResult, *verbError) {
	q := &d.queue
	limit := q.maxEntries()
	rest := d.readPaneRest(sess, target)
	now := time.Now()
	if !e.mailWake {
		e.conv, e.sender = target.AgentSessionID, d.senderLabel(e.origin)
		sess.saveSoonWith(target.ID)
	}
	q.mu.Lock()
	if q.panes == nil {
		q.panes = make(map[string]*paneQueue)
	}
	pq := q.panes[target.ID]
	if pq == nil {
		pq = &paneQueue{}
		q.panes[target.ID] = pq
	}
	pq.session, pq.sid = sess.Name(), sess.ID
	if e.size == 0 {
		e.size = len(e.text)
	}
	if pq.bytes+e.size > queuePaneMaxBytes || q.bytes+e.size > queueDaemonMaxBytes {
		if len(pq.entries) == 0 {
			delete(q.panes, target.ID)
		}
		q.mu.Unlock()
		return queuedResult{}, queueBytesError(sess, target)
	}
	if len(pq.entries) >= limit {
		if len(pq.entries) == 0 {
			delete(q.panes, target.ID)
		}
		q.mu.Unlock()
		return queuedResult{}, queueFullError(sess, target, limit)
	}
	e.id = d.promptIDLocked()
	if !e.mailWake {
		q.sent.add(sentPrompt{ID: e.id, Window: target.ID, Session: sess.ID})
	}
	e.at = now.UnixNano()
	e.state = queueWaiting
	pq.entries = append(pq.entries, e)
	pq.checkDropped()
	pq.bytes += e.size
	q.bytes += e.size
	q.total.Add(1)
	if len(pq.entries) == 1 && rest.unknown {
		e.waitsFor(queueUnknown)
	}
	res := queuedResult{ID: e.id, Position: len(pq.entries), Queued: len(pq.entries), Parts: len(e.parts)}
	stamp := q.typed[target.ID].at
	if res.Position == 1 && !pq.delivering && rest.ready && (stamp == 0 || rest.stateAt > stamp) {
		res.Delivering = true
	}
	if !e.mailWake {
		rec := e.handoffRecord()
		if e.client != nil {
			e.client.Prompt, e.client.Position, e.client.At = e.id, res.Position, e.at
			e.client.Delivering, e.client.Parts = res.Delivering, res.Parts
		}
		q.log.add(&logRow{Op: rowQueue, Session: pq.sid, Window: target.ID, Entry: &rec, Client: e.client})
	}
	if !pq.delivering && pq.entries[0].state == queueWaiting {
		if _, wait, look := q.restLocked(rest, stamp, now); look {
			q.armLocked(d, target.ID, pq, wait)
		}
	}
	q.mu.Unlock()
	LogBasic("Queued %s for window %s (by %s, %d queued)", e.id, shortWindowID(target.ID), e.by, res.Queued)
	d.publishQueued(target.ID)
	return res, nil
}

func (pq *paneQueue) checkDropped() {
	if len(pq.entries) > 0 && pq.entries[0].checkDrop != nil {
		select {
		case pq.entries[0].checkDrop <- struct{}{}:
		default:
		}
	}
}

func (q *agentQueues) armLocked(d *Daemon, window string, pq *paneQueue, wait time.Duration) {
	if pq.timer != nil {
		pq.timer.Reset(wait)
		return
	}
	pq.timer = time.AfterFunc(wait, func() { d.deliverQueued(window) })
}

func (q *agentQueues) removeLocked(window string, pq *paneQueue, drop func(*queueEntry) bool) []*queueEntry {
	var gone []*queueEntry
	kept := pq.entries[:0]
	for _, e := range pq.entries {
		if drop(e) {
			gone = append(gone, e)
			continue
		}
		kept = append(kept, e)
	}
	clear(pq.entries[len(kept):])
	pq.entries = kept
	for _, e := range gone {
		if e.delivery != nil {
			q.sent.update(e.id, func(p *sentPrompt) { p.Pinned = false })
		}
		pq.bytes -= e.size
		q.bytes -= e.size
		if e.marked || !e.mailWake {
			q.log.add(&logRow{Op: rowEnd, Window: window, Name: e.id, Mail: e.mailWake})
		}
		if e.unwatch != nil {
			close(e.unwatch)
			e.unwatch = nil
		}
	}
	q.total.Add(-int64(len(gone)))
	if len(pq.entries) == 0 && !pq.delivering {
		if pq.timer != nil {
			pq.timer.Stop()
		}
		q.unholdLocked(pq)
		if q.panes[window] == pq {
			delete(q.panes, window)
		}
	}
	return gone
}

func (q *agentQueues) count(window string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	if pq := q.panes[window]; pq != nil {
		return len(pq.entries)
	}
	return 0
}

var errQueueUnchanged = errors.New("queue count unchanged")

func (d *Daemon) publishQueued(windows ...string) {
	for _, window := range windows {
		sess := d.sessionHolding(window)
		if sess == nil {
			continue
		}
		_ = sess.mutateState(func(st *SessionState) error {
			idx, err := findWindowStateIndex(st.Windows, window)
			if err != nil {
				return err
			}
			n := d.queue.count(window)
			held := d.queue.draftHeld(window)
			if st.Windows[idx].AgentQueued == n && st.Windows[idx].AgentDraftHeld == held {
				return errQueueUnchanged
			}
			st.Windows[idx].AgentQueued = n
			st.Windows[idx].AgentDraftHeld = held
			return nil
		})
		d.syncSmallNotice(sess, window)
		if !d.queue.draftHeld(window) {
			d.attention.closeSummary(AttentionNotice, deliveryNoticeKey(sess.Name(), window), isDraftSummary)
		}
		if !d.queue.askedAbout(window) {
			d.attention.closeQueueHeld(sess.Name(), window)
		}
		d.askQueued(window)
	}
}

func (d *Daemon) sessionHolding(window string) *Session {
	if window == "" {
		return nil
	}
	for _, sess := range d.manager.AllSessions() {
		if _, ok := findWindowStatePtr(sess.GetState(), window); ok {
			return sess
		}
	}
	return nil
}

func (d *Daemon) noteQueueEvent(sessionName string, ev SessionEvent) {
	q := &d.queue
	if q.total.Load() == 0 && q.stamped.Load() == 0 {
		return
	}
	switch ev.Type {
	case EventWindowClosed:
		touched, gone, notices := q.dropWindow(ev.Window)
		d.attention.openQueueFailures(sessionName, ev, notices)
		endQueued(gone)
		if len(touched) > 0 {
			go d.publishQueued(touched...)
		}
	case EventAgentState:
		var gone []*queueEntry
		var notices []AttentionItem
		defer func() {
			d.attention.openQueueFailures(sessionName, ev, notices)
			endQueued(gone)
		}()
		q.mu.Lock()
		defer q.mu.Unlock()
		if ev.State == AgentStateNone.Name() {
			q.unstampLocked(ev.Window)
		}
		pq := q.panes[ev.Window]
		if pq == nil {
			return
		}
		pq.session = sessionName
		if len(pq.entries) > 0 && !fanReadyStates[ev.State] {
			changed := false
			if !pq.entries[0].legacyStalled() {
				changed = pq.entries[0].waitsFor("")
			}
			if q.unholdLocked(pq) || changed {
				go d.publishQueued(ev.Window)
			}
		}
		switch ev.State {
		case AgentStateNone.Name():
			gone, notices = q.dropTargetLocked(ev.Window, pq, "the agent left the pane")
			if len(gone) > 0 {
				LogBasic("Dropped %d queued for window %s: the agent left the pane", len(gone), shortWindowID(ev.Window))
				go d.publishQueued(ev.Window)
			}
			return
		case AgentStateWorking.Name():
			if !pq.delivering && len(pq.entries) > 0 && pq.entries[0].state == queueStalled {
				if pq.entries[0].delivery != nil {
					break
				}
				if e := pq.entries[0]; e.box != nil && e.box.ownsText() {
					e.state = queueWaiting
					break
				}
				gone = q.removeLocked(ev.Window, pq, func(e *queueEntry) bool { return e.state == queueStalled && e.delivery == nil })
				for _, e := range gone {
					if e.taken = e.submitted > 0; e.taken {
						q.sent.took(e.id)
					}
				}
				go d.publishQueued(ev.Window)
			}
		}
		if len(pq.entries) > 0 && !pq.delivering && pq.entries[0].state == queueWaiting {
			q.armLocked(d, ev.Window, pq, q.restFor())
		}
	}
}

func (q *agentQueues) dropTargetLocked(window string, pq *paneQueue, why string) (gone []*queueEntry, notices []AttentionItem) {
	pq.delivering = false
	gone = q.removeLocked(window, pq, func(*queueEntry) bool { return true })
	for _, e := range gone {
		if e.mailWake || e.mayHaveSubmitted() {
			continue
		}
		q.sent.dropped(e.id, why)
		what := "Your message"
		if e.by != queueByHuman {
			what = "The message from " + queuedFrom(e)
		}
		summary := what + " did not reach the agent because " + why + "."
		notices = append(notices, AttentionItem{Kind: AttentionNotice, Window: window, Queued: e.id, Summary: attentionText(summary, attentionMaxSummary)})
	}
	return gone, notices
}

func (a *attentionStore) openQueueFailures(sessionName string, ev SessionEvent, notices []AttentionItem) {
	if a == nil || len(notices) == 0 {
		return
	}
	if ev.Type == EventWindowClosed && len(notices) > 1 {
		summary := strconv.Itoa(len(notices)) + " queued messages did not reach the agent because the pane closed."
		notices = []AttentionItem{{Kind: AttentionNotice, Window: ev.Window, Queued: notices[0].Queued, Summary: summary}}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, it := range notices {
		it.Session, it.Workspace, it.Harness = sessionName, ev.hookWorkspace, ev.hookHarness
		it.Name = attentionText(ev.hookTitle, attentionMaxSummary)
		a.upsertLocked(it)
	}
}

func endQueued(gone []*queueEntry) {
	for _, e := range gone {
		switch {
		case e.done == nil:
		case e.taken:
			go e.done(PromptSent)
		default:
			e.done(queueRefused)
		}
	}
}

func (q *agentQueues) dropWindow(window string) (touched []string, dropped []*queueEntry, notices []AttentionItem) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.unstampLocked(window)
	if pq := q.panes[window]; pq != nil {
		_, notices = q.dropTargetLocked(window, pq, "the pane closed")
		touched = append(touched, window)
	}
	for id, pq := range q.panes {
		gone := q.removeLocked(id, pq, func(e *queueEntry) bool { return e.origin.kind == "pane" && e.origin.window == window })
		if len(gone) > 0 {
			LogBasic("Dropped %d queued for window %s: window %s that queued them closed", len(gone), shortWindowID(id), shortWindowID(window))
			touched = append(touched, id)
			dropped = append(dropped, gone...)
		}
	}
	return touched, dropped, notices
}

func (d *Daemon) forgetQueuedSession(name string, closing *Session) {
	q := &d.queue
	if q.total.Load() == 0 && q.stamped.Load() == 0 {
		return
	}
	var touched []string
	var dropped []*queueEntry
	windows := make(map[string]bool)
	if closing != nil {
		windows = closing.liveWindowIDs()
	} else {
		for _, sess := range d.manager.AllSessions() {
			for id := range sess.liveWindowIDs() {
				windows[id] = true
			}
		}
	}
	dropSender := func(e *queueEntry) bool {
		o := e.origin
		if o.kind != "pane" {
			return false
		}
		if closing != nil {
			return windows[o.window]
		}
		return o.session == name && !windows[o.window]
	}
	q.mu.Lock()
	for id, st := range q.typed {
		if st.session == name {
			q.unstampLocked(id)
		}
	}
	for id, pq := range q.panes {
		if pq.session == name {
			pq.delivering = false
			q.removeLocked(id, pq, func(*queueEntry) bool { return true })
			continue
		}
		if gone := q.removeLocked(id, pq, dropSender); len(gone) > 0 {
			touched = append(touched, id)
			dropped = append(dropped, gone...)
		}
	}
	q.mu.Unlock()
	endQueued(dropped)
	if len(touched) > 0 {
		go d.publishQueued(touched...)
	}
}

func (d *Daemon) rescanQueueTarget(sess *Session, w *WindowState) {
	if w.AgentHarness != "claude-code" || d.paneProtocol(w.ID) != "" {
		return
	}
	pty := sess.GetPTY(w.PTYID)
	if pty == nil || pty.IsExited() {
		return
	}
	box := d.readMailBox(sess, w.ID, pty, w.AgentHarness)
	if !box.Known || box.Form || box.Draft || box.Cut {
		return
	}
	reg := d.agentMatcher.registry
	if v, _ := screenVerdict(pty, w.AgentHarness, reg); !v.ok || v.state != AgentStateIdle {
		return
	}
	if _, front := d.agentInFront(sess, *w); front {
		sess.scanPaneForAgent(w.PTYID, reg)
	}
}

func (d *Daemon) deliverQueued(window string) {
	if d.ctx.Err() != nil {
		return
	}
	q := &d.queue
	sess := d.sessionHolding(window)
	if sess == nil {
		return
	}
	target, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok {
		return
	}
	rest := d.readPaneRest(sess, target)
	if rest.unknown {
		d.rescanQueueTarget(sess, target)
		target, ok = findWindowStatePtr(sess.GetState(), window)
		if !ok {
			return
		}
		rest = d.readPaneRest(sess, target)
	}
	var gate draftGate
	var seen *queueEntry
	var asks, unready string
	if rest.ready {
		gate = d.readDraftGate(sess, target)
		if gate.draft {
			sum, _ := d.agents.unannounced(sess.ID, window)
			gate.mailAt = sum.firstNewAt
		}
		seen, asks, unready = d.lookAtHead(sess, target)
	}

	q.mu.Lock()
	pq := q.panes[window]
	if q.closed || d.agentsOff.Load() || pq == nil || pq.delivering || len(pq.entries) == 0 || pq.entries[0].state != queueWaiting {
		q.mu.Unlock()
		return
	}
	head := pq.entries[0]
	if rest.unknown {
		if head.waitsFor(queueUnknown) {
			go d.publishQueued(window)
		}
	} else if head.waits == queueUnknown {
		head.waitsFor("")
	}
	if d.askTurns.busy(window) {
		q.unmarkLocked(window, pq.entries[0])
		q.armLocked(d, window, pq, q.restFor())
		q.mu.Unlock()
		return
	}
	if ready, wait, look := q.restLocked(rest, q.typed[window].at, time.Now()); !ready {
		q.unmarkLocked(window, pq.entries[0])
		if look {
			q.armLocked(d, window, pq, wait)
		}
		q.mu.Unlock()
		return
	}
	e := pq.entries[0]
	if e != seen {
		q.armLocked(d, window, pq, q.restFor())
		q.mu.Unlock()
		return
	}
	if asks != "" {
		e.state, e.asks = queueAsks, asks
		if asks != asksChat || e.box == nil {
			e.retry = nil
		}
		q.unmarkLocked(window, e)
		q.unholdLocked(pq)
		q.mu.Unlock()
		d.publishQueued(window)
		return
	}
	if then := q.ownTextLocked(d, sess, target, pq, &gate); then != nil {
		q.mu.Unlock()
		then()
		return
	}
	held, changed := q.holdLocked(d, window, pq, gate, time.Now())
	if held {
		q.unmarkLocked(window, pq.entries[0])
		tell := gate.draft && d.mailHeldLocked(pq.entries[0])
		q.mu.Unlock()
		if changed {
			d.publishQueued(window)
		}
		if tell {
			d.tellMailHeld(sess, target, mailHeldDraft)
		}
		return
	}
	if changed {
		go d.publishQueued(window)
	}
	if on, mail := q.log.state(); unready == "" && !e.marked && on && (mail || !e.mailWake) {
		q.markLocked(window, e)
		pq.delivering = true
		q.mu.Unlock()
		d.markTyping(window, pq, e)
		return
	}
	e.state = queueDelivering
	pq.delivering = true
	e.typing = true
	q.typing++
	hook := q.beforeType
	q.mu.Unlock()

	if hook != nil {
		hook(window)
	}
	status, note, at, prompt := PromptNotSent, unready, int64(0), (*promptGate)(nil)
	if d.skipRating(sess, target, e) {
		note = mailHeldScreen
	} else if unready == "" {
		status, note, at, prompt = d.typeQueued(sess, target, e)
	}
	if at == 0 {
		at = time.Now().UnixNano()
	}
	kept := status == PromptStalled && (e.submitted == 0 || d.ownTextInBox(sess, window))

	q.mu.Lock()
	q.typedLocked(e)
	if e.disabled && status == PromptNotSent {
		status = queueRefused
	}
	pq.delivering = false
	live := q.panes[window] == pq
	var stalled, tell, ask, notify bool
	var unwatch chan struct{}
	switch status {
	case PromptSent:
		q.sent.took(e.id)
		if live {
			q.stampLocked(window, sess.Name(), at)
		}
		q.removeLocked(window, pq, func(x *queueEntry) bool { return x == e })
		LogBasic("Typed queued %s into window %s", e.id, shortWindowID(window))
	case PromptStalled:
		if live {
			q.stampLocked(window, sess.Name(), at)
		}
		e.state = queueStalled
		q.sent.stalled(e.id)
		if live {
			unwatch = make(chan struct{})
			e.unwatch = unwatch
			terminal := !kept && prompt != nil && prompt.codex != nil && e.submitted > 0 && e.delivery == nil
			staged := e.delivery != nil && e.delivery.pos.Staged && e.delivery.prior != ""
			if (terminal || staged) && !e.mailWake && len(e.parts) == 0 && !e.restored {
				e.checkDrop = make(chan struct{}, 1)
				if len(pq.entries) > 1 {
					pq.checkDropped()
				}
			}
		}
		stalled = live && !e.mailWake
		notify = stalled && !e.told
		e.told = e.told || notify
		tell = live && e.mailWake
		if kept && e.delivery == nil {
			e.box = gate.pty
			if prompt != nil {
				e.retry = prompt.retry
			}
		}
		LogBasic("Queued %s was typed into window %s and not taken: %s", e.id, shortWindowID(window), note)
	case queueRefused:
		q.sent.dropped(e.id, note)
		q.removeLocked(window, pq, func(x *queueEntry) bool { return x == e })
		LogBasic("Dropped queued %s for window %s: %s", e.id, shortWindowID(window), note)
		if len(pq.entries) > 0 && pq.entries[0].state == queueWaiting {
			q.armLocked(d, window, pq, 0)
		}
	default:
		q.sent.untyped(e.id)
		if e.state == queueDelivering {
			q.unmarkLocked(window, e)
			e.state = queueWaiting
			tell = mailUnproven(note) && d.mailHeldLocked(e)
			wait := q.quietFor()
			if paneTooSmall(note) || paneTooSmall(e.waits) {
				wait = min(wait, 2*time.Second)
			} else if e.told {
				wait = max(wait, mailHeldLook)
			}
			q.armLocked(d, window, pq, wait)
			if e.waitsFor(note) {
				LogBasic("Queued %s waits in window %s: %s", e.id, shortWindowID(window), note)
			}
			ask = live && e.askNow()
		}
	}
	if len(pq.entries) == 0 {
		if pq.timer != nil {
			pq.timer.Stop()
		}
		if q.panes[window] == pq {
			delete(q.panes, window)
		}
	} else if status == PromptSent && pq.entries[0].state == queueWaiting {
		q.armLocked(d, window, pq, q.restFor())
	}
	q.mu.Unlock()

	if stalled {
		if notify {
			d.tellQueueStalled(sess, target, e)
		}
		var summary string
		if e.delivery != nil && e.delivery.pos.legacy() {
			summary = d.legacyNotice(sess, target, e, true)
		} else {
			summary = d.attention.openQueueStalled(sess.Name(), target)
		}
		go d.watchStalledQueue(sess, window, e, unwatch, prompt, summary)
	}
	if tell {
		d.tellMailHeld(sess, target, note)
	}
	if ask {
		d.attention.openQueueHeld(sess.Name(), target, note)
	}
	if e.done != nil && (status == PromptSent || status == queueRefused || status == PromptStalled) {
		e.done(status)
	}
	d.publishQueued(window)
}

const queueRefused = "refused"

func (d *Daemon) senderLabel(o queueOrigin) string {
	if o.kind != "pane" || o.hosted {
		return ""
	}
	sess := d.sessionHolding(o.window)
	if sess == nil {
		return ""
	}
	w, ok := findWindowStatePtr(sess.GetState(), o.window)
	if !ok {
		return ""
	}
	return windowLabelOf(w)
}

func (d *Daemon) queuedSubmission(sess *Session, window string, e *queueEntry) func() {
	return func() {
		sess.talked.Store(window, e.byPerson())
		d.queue.submitted(e)
		if !e.mailWake && e.origin.kind == "pane" && e.origin.window != "" && e.origin.window != window {
			sess.crew.add("prompt", e.origin.window, window, e.text)
		}
	}
}

func (d *Daemon) typeQueued(sess *Session, target *WindowState, e *queueEntry) (string, string, int64, *promptGate) {
	if why := d.queueOriginRefusal(e, sess, target); why != "" {
		return queueRefused, why, 0, nil
	}
	if verr := d.refuseBlockedAgent(sess, target.ID); verr != nil {
		return PromptNotSent, verr.Message, 0, nil
	}
	submitted := d.queuedSubmission(sess, target.ID, e)
	if e.recheck != nil {
		text, undo, ok := e.recheck()
		if !ok {
			return queueRefused, "nothing is left for it to say", 0, nil
		}
		d.mailWake.mu.Lock()
		claim := e.claim
		d.mailWake.mu.Unlock()
		if claim == nil {
			return queueRefused, "the mail claim ended", 0, nil
		}
		status, note, at, gate := d.typePromptGuarded(sess, target.ID, []string{text}, submitted, inputMail, claim, nil, "", nil)
		if status == PromptNotSent {
			undo()
		}
		return status, note, at, gate
	}
	protocol := d.paneProtocol(target.ID)
	if e.delivery != nil {
		return PromptStalled, legacyUnconfirmed, 0, nil
	}
	if !e.mailWake && e.repeatWarning() {
		p, ok := d.queue.sent.get(e.id)
		if p.Position.Ticket != "" || p.Position.legacy() && protocol != agentproto.ProtocolCodex || protocol == agentproto.ProtocolCodex && (!ok || !p.Position.Protocol) {
			return PromptNotSent, legacyUnconfirmed, 0, nil
		}
	}
	source := e
	if !e.mailWake && protocol == agentproto.ProtocolCodex && len(e.parts) != 0 {
		source = &queueEntry{text: e.text, parts: e.parts, typed: e.typed}
	}
	pastes, err := d.composeQueued(sess, target, source)
	if err != nil {
		d.attention.openQueueFailed(sess.Name(), target, err.Error())
		return queueRefused, "a pasted block could not be saved: " + err.Error(), 0, nil
	}
	if source != e {
		d.queue.mu.Lock()
		e.typed = source.typed
		d.queue.mu.Unlock()
	}
	if d.paneProtocol(target.ID) != protocol {
		return PromptNotSent, mailHeldGone, 0, nil
	}
	if !e.mailWake && protocol == agentproto.ProtocolCodex {
		return d.typeProtocolQueued(sess, target, e, pastes, submitted)
	}
	return d.typePromptGuarded(sess, target.ID, pastes, submitted, inputQueued, nil, e.expect, e.id, nil)
}

func (d *Daemon) queueOriginRefusal(e *queueEntry, sess *Session, target *WindowState) string {
	o := &e.origin
	switch o.kind {
	case queueByHuman, queueByShell:
		return ""
	case "link":
		policy := d.linkPolicyOf(o.peer, o.keyed)
		if !policy.Allows(config.LinkAllowWrite) {
			from := "a machine that gave no name"
			if o.peer != "" {
				from = o.peer
			}
			return "the link from " + from + " may no longer write here"
		}
		if hasFileParts(e.parts) && !policy.Allows(config.LinkAllowFiles) {
			return "the link from " + firstNonEmpty(o.peer, "a machine that gave no name") + " may no longer put files here"
		}
		return ""
	case "pane":
		if o.hosted {
			if !d.manager.grants.defaults().Has(GrantAdmin) {
				return "the pane that queued it runs here for another machine, and the default grants no longer reach any session"
			}
			return ""
		}
		if o.outside {
			if !d.manager.grants.defaults().Has(GrantAdmin) {
				return "the process outside every pane that queued it holds the default grants, and they no longer reach any session"
			}
			return ""
		}
		session := d.sessionOfWindow(o.window)
		if session == "" {
			return "window " + shortWindowID(o.window) + " that queued it is gone"
		}
		g, explicit := d.manager.grants.effective(o.window)
		pa := &paneAuth{window: o.window, session: session, grants: g, explicit: explicit}
		if g.Has(GrantAdmin) {
			return ""
		}
		if e.mailWake && (g.Has(GrantMail) || d.isLeadOf(target.ID, o.window)) {
			return d.mailWakeRefusal(pa, sess, target)
		}
		if why := d.paneWriteReach(pa, sess.Name()); why != "" {
			return "window " + shortWindowID(o.window) + " that queued it holds " + g.String() + " now: " + why
		}
		if why := d.typingRefusal(pa, target, true); why != "" {
			return "window " + shortWindowID(o.window) + " that queued it holds " + g.String() + " now: " + why
		}
		return ""
	}
	return "the entry names no origin"
}

func (d *Daemon) tellQueueStalled(sess *Session, w *WindowState, e *queueEntry) {
	d.queue.mu.Lock()
	o := e.origin
	reason := "The agent did not confirm delivery."
	if e.delivery == nil && !e.submissionUnknown {
		if e.submitted > 0 {
			reason = "The agent did not confirm delivery after Enter."
		} else {
			reason = "The prompt changed before tuios could send Enter."
		}
	}
	d.queue.mu.Unlock()
	if o.kind == "link" || o.hosted || o.outside {
		return
	}
	sender := firstNonEmpty(o.window, e.from)
	if sender == "" || sender == w.ID {
		return
	}
	d.mailParent(PaneRef{Window: sender}, "", nil, WindowState{ID: taskByDaemon}, "Queued message stalled",
		"Message "+e.id+" stalled in pane "+w.ID+". "+reason+" Check the pane before you send it again.\n\ntuios capture-pane "+paneArgs(sess, w.ID), "", "")
}

func queueStalledSummary(w *WindowState) string {
	name := windowLabelOf(w)
	if name == "" {
		name = "the agent"
	}
	return "tuios cannot confirm that " + name + " received the queued message. Check the pane before you send it again."
}

func (a *attentionStore) openQueueStalled(sessionName string, w *WindowState) string {
	if a == nil {
		return ""
	}
	summary := attentionText(queueStalledSummary(w), attentionMaxSummary)
	a.openNotice(sessionName, w, summary)
	return summary
}

const (
	queueLateTake = 10 * time.Minute
	queueLatePoll = time.Second
)

func (d *Daemon) watchStalledQueue(sess *Session, window string, e *queueEntry, unwatch <-chan struct{}, gate *promptGate, summary string) {
	if e.delivery != nil {
		if e.delivery.pos.Staged && e.delivery.prior != "" && e.checkDrop != nil {
			d.recoverCodexStage(sess, window, e, unwatch)
		}
		if !d.waitProtocolReceipt(window, e.id, e.delivery, unwatch) {
			return
		}
		gate = &promptGate{taken: "protocol"}
	} else if gate == nil {
		return
	} else if e.checkDrop != nil && gate.pty != nil {
		if !d.watchCodexDrop(sess, window, e, unwatch, gate) {
			return
		}
	} else if gate.pty == nil {
		gate.late = true
		if !gate.check(sess, nil) {
			return
		}
	} else {
		gate.late = true
		taken, gone, stopped := d.watchPromptGate(sess, gate.pty, gate, queueLateTake, queueLatePoll, unwatch)
		if stopped {
			LogBasic("Stopped watching window %s for its stalled queued %s: it left the queue", shortWindowID(window), e.id)
			return
		}
		if !taken || gone || e.box != nil && gate.taken != "screen" {
			return
		}
	}
	q := &d.queue
	q.mu.Lock()
	settled := false
	if pq := q.panes[window]; pq != nil && !pq.delivering && len(pq.entries) > 0 && pq.entries[0] == e && e.state == queueStalled {
		if e.submitted > 0 || e.delivery != nil {
			q.sent.took(e.id)
		}
		q.removeLocked(window, pq, func(x *queueEntry) bool { return x == e })
		settled = true
		if len(pq.entries) > 0 && pq.entries[0].state == queueWaiting {
			q.armLocked(d, window, pq, q.restFor())
		}
	}
	q.mu.Unlock()
	if !settled {
		return
	}
	LogBasic("Window %s took its stalled queued %s late, by %s", shortWindowID(window), e.id, gate.taken)
	if e.done != nil && (e.submitted > 0 || e.delivery != nil) {
		e.done(PromptSent)
	} else if e.done != nil {
		e.done(queueRefused)
	}
	if e.delivery != nil && e.delivery.pos.legacy() {
		d.attention.closeLegacy(sess.Name(), window, e.id)
	} else {
		d.attention.closeNotice(sess.Name(), window, summary)
	}
	d.publishQueued(window)
}

func queuePreview(text string) string {
	line, _, cut := strings.Cut(strings.TrimSpace(text), "\n")
	line = strings.TrimSpace(line)
	var b strings.Builder
	n := 0
	for _, r := range line {
		if r < 0x20 || (r >= 0x7f && r < 0xa0) || r == utf8.RuneError {
			continue
		}
		if n == queuePreviewLen {
			cut = true
			break
		}
		b.WriteRune(r)
		n++
	}
	if cut {
		return b.String() + "..."
	}
	return b.String()
}

func (d *Daemon) renameQueuedSession(old, newName string) {
	q := &d.queue
	if old == newName || (q.total.Load() == 0 && q.stamped.Load() == 0) {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for id, st := range q.typed {
		if st.session == old {
			st.session = newName
			q.typed[id] = st
		}
	}
	for _, pq := range q.panes {
		if pq.session == old {
			pq.session = newName
		}
		for _, e := range pq.entries {
			if e.origin.session == old {
				e.origin.session = newName
			}
		}
	}
}
