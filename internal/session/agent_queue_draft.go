package session

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	uv "github.com/charmbracelet/ultraviolet"

	"tuios.dev/vt"
)

const queueTypingQuiet = 3 * time.Second

const queueDraftSurface = 10 * time.Second

const queueUnknownSurface = 10 * time.Minute

const queueDraftLook = screenSettleDelay

const ownTextTries = 3

// DraftHeldSummary is the short explanation before the Inbox notice appears.
const DraftHeldSummary = "your draft is in the prompt box"

func draftSurfaceFor() time.Duration {
	if d := testknob.Millis("draft_surface_ms"); d > 0 {
		return d
	}
	return queueDraftSurface
}

func (p *PTY) noteHumanKey(data []byte) {
	p.noteHumanKeyAt(data, false)
}

func (s *Session) paneAsks(window string) (asks bool) {
	s.withWindowState(window, func(w WindowState, ok bool) { asks = ok && w.AgentState == AgentStateNeedsInput })
	return asks
}

func submitsDraft(data []byte) bool {
	text := string(data)
	if text == "\x1b[13u" {
		return true
	}
	line, ok := strings.CutSuffix(text, "\r")
	return ok && !strings.HasSuffix(line, "\x1b") && !strings.HasSuffix(line, "\\")
}

func (p *PTY) noteHumanKeyAt(data []byte, asked bool) {
	if len(data) == 0 || isFocusReport(data) || isMouseReport(data) {
		return
	}
	now := time.Now().UnixNano()
	if asked || !submitsDraft(data) {
		p.humanDraftAt.Store(now)
	} else if s := p.home.Load(); s != nil {
		s.talked.Store(p.windowID, true)
	}
	p.stalledHint.Store(nil)
	p.priorDraft.Store(nil)
	p.humanKeyAt.Store(now)
	if f := p.draftWatch.Load(); f != nil {
		(*f)()
	}
}

func isMouseReport(data []byte) bool {
	return len(data) >= 3 && data[0] == 0x1b && data[1] == '[' && (data[2] == '<' || data[2] == 'M')
}

type draftGate struct {
	pty    *PTY
	keyAt  int64
	draft  bool
	known  bool
	own    bool
	mailAt int64
}

func (p *PTY) noteOwnText(keyAt int64) int64 {
	stamp := time.Now().UnixNano()
	p.ownTextAt.Store(stamp)
	p.priorDraft.Store(nil)
	p.ownText.Store(keyAt + 1)
	return stamp
}

func (p mailProof) rememberDraft(text string, x *paneExpect) {
	if p.stamp == 0 || p.harness == "" || p.protocol != "" || !p.pty.ownsText() || p.pty.ownTextAt.Load() != p.stamp {
		return
	}
	if text == "" || len(text) > queuePaneMaxBytes || strings.TrimSpace(text) != text || strings.ContainsAny(text, "\r\n\t\x1b") {
		return
	}
	if x != nil && p.conv == "" {
		p.conv = x.AgentSessionID
	}
	p.prompt, p.guarded = text, true
	p.pty.priorDraft.CompareAndSwap(nil, &p)
}

func (p *PTY) ownsText() bool { return p.ownText.Load() == p.humanKeyAt.Load()+1 }

func (d *Daemon) readDraftGate(sess *Session, target *WindowState) draftGate {
	pty, err := d.resolvePTYForTarget(sess, target.ID)
	if err != nil {
		return draftGate{}
	}
	g := draftGate{pty: pty, keyAt: pty.humanKeyAt.Load()}
	if d.paneProtocol(target.ID) != "" {
		box := protocolBox(pty)
		g.draft, g.known = box.Draft, box.Known
		return g
	}
	reg := d.agentMatcher.registry
	hid := d.boxRuleHarness(sess, target, pty)
	if reg.HasBoxRule(hid) {
		box := d.readMailBox(sess, target.ID, pty, hid)
		g.draft, g.known = box.Draft, box.Known
		g.own = g.draft && pty.ownText.Load() == g.keyAt+1
	}
	return g
}

func (d *Daemon) ownTextInBox(sess *Session, window string) bool {
	target, ok := findWindowStatePtr(sess.GetState(), window)
	return ok && d.readDraftGate(sess, target).own
}

func (d *Daemon) sendOwnText(sess *Session, target *WindowState, pq *paneQueue, e *queueEntry, retry *mailProof) {
	q, window := &d.queue, target.ID
	var gate *promptGate
	if e.box == nil {
		gate = d.newPromptGate(sess, window)
	}
	ctx := withSubmitGuard(d.ctx, func() *verbError {
		now, ok := findWindowStatePtr(sess.GetState(), window)
		if !ok || now.AgentStateAt != target.AgentStateAt || now.AgentSessionID != target.AgentSessionID {
			return inputHeld(mailHeldGone)
		}
		if e.conv != "" && e.conv != now.AgentSessionID || d.queueOriginRefusal(e, sess, now) != "" {
			return inputHeld(mailHeldGone)
		}
		if verr := d.expectRefusal(sess, window, e.expect); verr != nil {
			return verr
		}
		if !d.sameDraft(sess, window, *retry, retry.prompt) {
			return inputHeld(mailHeldDraft)
		}
		if gate != nil {
			d.refreshPromptGate(sess, gate, *retry)
		} else {
			d.markPrompt(sess, window, e.id, retry.prompt)
		}
		q.mu.Lock()
		defer q.mu.Unlock()
		if q.closed || d.agentsOff.Load() || d.askTurns.busy(window) {
			return inputHeld(mailHeldGone)
		}
		if q.panes[window] != pq || pq.sid != sess.ID || len(pq.entries) == 0 || pq.entries[0] != e || e.state != queueWaiting {
			return inputHeld(mailHeldGone)
		}
		if gate == nil {
			e.state = queueDelivering
		}
		retry.afterEnter = retry.pty.typedSeq.Load() + 1
		return nil
	})
	at, err := submitPastes(ctx, retry.pty, nil, d.inputProfileFor(sess, window))
	taken := false
	if err == nil && gate != nil {
		sess.talked.Store(window, false)
		gate.markSubmitted(at)
		taken, _ = d.waitPromptTaken(sess, retry.pty, gate, d.promptStall())
	}
	sess.withWindowState(window, func(now WindowState, ok bool) {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.typedLocked(e)
		pq.delivering = false
		if q.panes[window] != pq {
			return
		}
		if err == nil && (gate == nil || taken) {
			q.stampLocked(window, sess.Name(), at.UnixNano())
		}
		if len(pq.entries) == 0 {
			q.unholdLocked(pq)
			delete(q.panes, window)
			return
		}
		wait := q.restFor()
		if pq.entries[0] == e {
			switch {
			case gate == nil:
				e.state = queueStalled
				if ok && now.AgentStateAt != target.AgentStateAt {
					e.state = queueWaiting
				}
			case err == nil && !taken && pq.ownTries < ownTextTries:
				e.retry = retry
				wait = q.quietFor()
			}
		}
		if pq.entries[0].state == queueWaiting {
			q.armLocked(d, window, pq, wait)
		}
	})
	d.publishQueued(window)
}

func (q *agentQueues) ownTextLocked(d *Daemon, sess *Session, target *WindowState, pq *paneQueue, g *draftGate) (then func()) {
	e := pq.entries[0]
	if g.own && !e.mailWake && e.state == queueWaiting {
		if e.box == nil && e.submitted == 0 && !e.restored {
			if draft := g.pty.priorDraft.Swap(nil); draft != nil {
				e.retry, pq.ownTries = draft, 0
			}
			if e.retry == nil || e.retry.pty != g.pty || pq.ownTries >= ownTextTries {
				return nil
			}
			if wait := 2*q.quietFor() - time.Since(time.Unix(0, e.retry.stamp)); wait > 0 {
				q.armLocked(d, target.ID, pq, wait)
				return func() {}
			}
			pq.ownTries++
		} else if e.box != g.pty || e.submitted == 0 || e.retry == nil || e.retry.pty != g.pty {
			return nil
		}
		retry := e.retry
		e.retry = nil
		e.typing, pq.delivering = true, true
		q.typing++
		return func() { d.sendOwnText(sess, target, pq, e, retry) }
	}
	if !g.draft && g.known && e.box == nil {
		e.retry = nil
	}
	if e.box == nil || g.draft {
		return nil
	}
	if !g.known {
		q.armLocked(d, target.ID, pq, q.quietFor())
		return func() {}
	}
	if e.taken = e.submitted > 0; e.taken {
		q.sent.took(e.id)
	} else if !e.submissionUnknown {
		q.sent.dropped(e.id, "its text left the prompt box")
	}
	gone := q.removeLocked(target.ID, pq, func(x *queueEntry) bool { return x == e })
	if len(pq.entries) > 0 && pq.entries[0].state == queueWaiting {
		q.armLocked(d, target.ID, pq, q.restFor())
	}
	return func() {
		endQueued(gone)
		d.publishQueued(target.ID)
	}
}

func (p *PTY) noteBoxSeen(hid string) {
	if hid == "" || p.hasSeenBox(hid) {
		return
	}
	p.boxSeen.Store(&hid)
}

func (p *PTY) hasSeenBox(hid string) bool {
	cur := p.boxSeen.Load()
	return cur != nil && *cur == hid
}

func (p *PTY) tailShown(lines int) (tail, shown []string) {
	tail, shown, _ = p.tailShownBelow(lines)
	return tail, shown
}

func (p *PTY) tailShownBelow(lines int) (tail, shown []string, below int) {
	return p.tailShownAt(lines, nil)
}

func (p *PTY) tailShownAt(lines int, positions []int) (tail, shown []string, below int) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	if p.terminal == nil || lines <= 0 {
		return nil, nil, 0
	}
	t := p.terminal
	w, h := t.Width(), t.Height()
	if w <= 0 || h <= 0 {
		return nil, nil, 0
	}
	m := min(lines, h)
	var plainStack, shownStack [64]int
	plainEnds, shownEnds := plainStack[:0], shownStack[:0]
	if m > len(plainStack) {
		plainEnds = make([]int, 0, m)
		shownEnds = make([]int, 0, m)
	}
	plain := make([]byte, 0, m*w)
	var faintless []byte
	plainLast, shownLast := w, w
	hasFaint := false
	ci, hasCellInto := t.(interface{ CellInto(int, int, *uv.Cell) bool })
	var cellBuf uv.Cell
	for y := h - 1; y >= 0 && len(plainEnds) < lines; y-- {
		ps := len(plain)
		fs := len(faintless)
		rows := min(lines-len(plainEnds), y+1)
		if cap(plain)-ps < plainLast {
			plain = regrowBytes(plain, rows*plainLast)
		}
		if hasFaint && cap(faintless)-fs < shownLast {
			faintless = regrowBytes(faintless, rows*shownLast)
		}
		for x := range w {
			var c *uv.Cell
			if hasCellInto {
				if !ci.CellInto(x, y, &cellBuf) {
					continue
				}
				c = &cellBuf
			} else {
				c = t.CellAt(x, y)
				if c == nil {
					continue
				}
			}
			text := vt.CellText(c.Content)
			plain = append(plain, text...)
			if c.Style.Attrs&uv.AttrFaint != 0 {
				if !hasFaint {
					hasFaint = true
					faintless = make([]byte, len(plain)-len(text), max(cap(plain), len(plain)+rows*w))
					copy(faintless, plain[:len(plain)-len(text)])
					shownEnds = append(shownEnds[:0], plainEnds...)
					fs = ps
				}
				for range max(c.Width, 1) {
					faintless = append(faintless, ' ')
				}
			} else if hasFaint {
				faintless = append(faintless, text...)
			}
		}
		plainLast = max(plainLast, len(plain)-ps)
		pe := trimBlanks(plain, ps)
		plain = plain[:pe]
		if pe == ps {
			if hasFaint {
				faintless = faintless[:fs]
			}
			continue
		}
		if len(plainEnds) == 0 {
			below = h - 1 - y
		}
		if positions != nil {
			positions[len(plainEnds)] = y
		}
		plainEnds = append(plainEnds, pe)
		if hasFaint {
			shownLast = max(shownLast, len(faintless)-fs)
			se := trimBlanks(faintless, fs)
			faintless = faintless[:se]
			shownEnds = append(shownEnds, se)
		}
	}
	k := len(plainEnds)
	if k == 0 {
		return nil, nil, 0
	}
	if positions != nil {
		slices.Reverse(positions[:k])
	}
	tail = make([]string, k)
	ps := unsafe.String(unsafe.SliceData(plain), len(plain))
	pprev := 0
	for i := range k {
		tail[k-1-i] = ps[pprev:plainEnds[i]]
		pprev = plainEnds[i]
	}
	if !hasFaint {
		return tail, tail, below
	}
	shown = make([]string, k)
	fs := unsafe.String(unsafe.SliceData(faintless), len(faintless))
	sprev := 0
	for i := range k {
		shown[k-1-i] = fs[sprev:shownEnds[i]]
		sprev = shownEnds[i]
	}
	return tail, shown, below
}

func trimBlanks(buf []byte, start int) int {
	i := len(buf)
	for i > start && (buf[i-1] == ' ' || buf[i-1] == '\t') {
		i--
	}
	return i
}

func regrowBytes(buf []byte, extra int) []byte {
	nb := make([]byte, len(buf), len(buf)+extra)
	copy(nb, buf)
	return nb
}

func (q *agentQueues) holdLocked(d *Daemon, window string, pq *paneQueue, g draftGate, now time.Time) (held, changed bool) {
	typing := time.Duration(0)
	if g.keyAt > 0 {
		if since := now.Sub(time.Unix(0, g.keyAt)); since < queueTypingQuiet {
			typing = queueTypingQuiet - since
		}
	}
	if typing == 0 && !g.draft {
		return false, q.unholdLocked(pq)
	}
	if g.draft && pq.draftSince == 0 {
		pq.draftSince = now.UnixNano()
		since := pq.draftSince
		pq.surface = time.AfterFunc(draftSurfaceIn(pq.entries[0], g, now), func() { d.refreshDraft(window, since) })
		changed = true
		pq.entries[0].waitsFor(mailHeldDraft)
		LogBasic("Queued %s waits in window %s: %s", pq.entries[0].id, shortWindowID(window), mailHeldDraft)
	} else if !g.draft && pq.draftSince != 0 {
		q.endDraftLocked(pq)
		changed = true
	}
	if pq.watched != g.pty && g.pty != nil {
		if pq.watched != nil {
			pq.watched.draftWatch.Store(nil)
		}
		f := func() { d.nudgeQueued(window) }
		g.pty.draftWatch.Store(&f)
		pq.watched = g.pty
	}
	if typing > 0 {
		q.armLocked(d, window, pq, typing)
	} else if e := pq.entries[0]; e.mailWake && !e.told {
		q.armLocked(d, window, pq, d.mailWake.gapFor())
	} else if pq.timer != nil {
		pq.timer.Stop()
	}
	return true, changed
}

func draftSurfaceIn(e *queueEntry, g draftGate, now time.Time) time.Duration {
	wait := draftSurfaceFor()
	if !e.mailWake || g.mailAt == 0 {
		return wait
	}
	waited := now.Sub(time.Unix(0, max(g.mailAt, g.keyAt)))
	return min(wait, max(0, wait-waited))
}

func (q *agentQueues) unholdLocked(pq *paneQueue) bool {
	if pq.watched != nil {
		pq.watched.draftWatch.Store(nil)
		pq.watched = nil
	}
	if pq.draftSince == 0 {
		return false
	}
	q.endDraftLocked(pq)
	return true
}

func (q *agentQueues) endDraftLocked(pq *paneQueue) {
	pq.draftSince = 0
	pq.draftCount = 0
	if pq.surface != nil {
		pq.surface.Stop()
		pq.surface = nil
	}
}

func (e *queueEntry) waitsFor(why string) (changed bool) {
	if paneTooSmall(why) != paneTooSmall(e.waits) {
		e.waitAt, e.asked, e.smallN = time.Time{}, false, 0
	}
	switch {
	case why == mailHeldDraft || why != mailHeldScreen && !mailUnproven(why):
		e.waitAt, e.asked = time.Time{}, false
	case e.waitAt.IsZero():
		e.waitAt = time.Now()
	}
	changed = e.waits != why
	e.waits = why
	return changed
}

func (e *queueEntry) askNow() bool {
	if paneTooSmall(e.waits) || e.asked || e.waitAt.IsZero() || time.Since(e.waitAt) < queueUnknownSurface {
		return false
	}
	e.asked = true
	return true
}

func (q *agentQueues) askedAbout(window string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes[window]
	return pq != nil && len(pq.entries) > 0 && pq.entries[0].asked && pq.entries[0].state != queueStalled
}

func (q *agentQueues) draftHeld(window string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes[window]
	return pq != nil && pq.draftSince != 0
}

func (d *Daemon) nudgeQueued(window string) {
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	pq := q.panes[window]
	if pq == nil || pq.watched == nil || pq.delivering {
		return
	}
	q.armLocked(d, window, pq, queueDraftLook)
}

func (d *Daemon) surfaceDraft(window string) {
	d.refreshDraft(window, 0)
}

const draftPrefix = "Text in the prompt box holds "

func DraftSummary(n int) string {
	if n == 1 {
		return draftPrefix + "1 message back."
	}
	return draftPrefix + strconv.Itoa(n) + " messages back."
}

func isDraftSummary(s string) bool { return s == DraftHeldSummary || strings.HasPrefix(s, draftPrefix) }

func (it AttentionItem) DraftNotice() bool {
	return it.Kind == AttentionNotice && isDraftSummary(it.Summary)
}

const smallPanePrefix = "The pane is too small to deliver "

func SmallPaneSummary(n int) string {
	if n == 1 {
		return smallPanePrefix + "1 message."
	}
	return smallPanePrefix + strconv.Itoa(n) + " messages."
}

func isSmallSummary(s string) bool { return strings.HasPrefix(s, smallPanePrefix) }

func (it AttentionItem) DeliveryNotice() bool {
	return it.Kind == AttentionNotice && (isDraftSummary(it.Summary) || isSmallSummary(it.Summary))
}

func paneTooSmall(why string) bool { return why == mailHeldSmall || why == mailHeldCut }

func (pq *paneQueue) smallWait() *queueEntry {
	if pq != nil && pq.draftSince == 0 && len(pq.entries) > 0 {
		e := pq.entries[0]
		if paneTooSmall(e.waits) && (e.state == queueWaiting || e.state == queueDelivering) {
			return e
		}
	}
	return nil
}

func (pq *paneQueue) pendingCount(mail int) int {
	n := 0
	for _, e := range pq.entries {
		if e.mailWake {
			n += mail
			mail = 0
		} else {
			n++
		}
	}
	return n
}

func (d *Daemon) syncSmallNotice(sess *Session, window string) {
	q := &d.queue
	q.mu.Lock()
	e := q.panes[window].smallWait()
	q.mu.Unlock()
	if e == nil {
		d.attention.closeSummary(AttentionNotice, deliveryNoticeKey(sess.Name(), window), isSmallSummary)
		return
	}
	target, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok {
		return
	}
	sum, _ := d.agents.unannounced(sess.ID, window)
	q.mu.Lock()
	pq := q.panes[window]
	if pq.smallWait() != e || time.Since(e.waitAt) < draftSurfaceFor() {
		q.mu.Unlock()
		return
	}
	n := pq.pendingCount(sum.pending)
	changed := e.smallN != n
	e.smallN = n
	q.mu.Unlock()
	if n > 0 {
		d.attention.syncDeliveryNotice(sess.Name(), target, n, SmallPaneSummary(n), draftOffer{}, changed)
		q.mu.Lock()
		active := q.panes[window].smallWait() != nil
		q.mu.Unlock()
		if active {
			return
		}
	}
	d.attention.closeSummary(AttentionNotice, deliveryNoticeKey(sess.Name(), window), isSmallSummary)
}

func (d *Daemon) refreshDraft(window string, since int64) {
	if d.ctx.Err() != nil {
		return
	}
	sess := d.sessionHolding(window)
	if sess == nil {
		return
	}
	target, ok := findWindowStatePtr(sess.GetState(), window)
	if !ok {
		return
	}
	sum, _ := d.agents.unannounced(sess.ID, window)
	gate := d.readDraftGate(sess, target)
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[window]
	if pq == nil || pq.draftSince == 0 || since != 0 && since != pq.draftSince {
		q.mu.Unlock()
		return
	}
	since = pq.draftSince
	if !gate.draft || !d.agentReady(target, fanReadyStates) {
		q.unholdLocked(pq)
		q.armLocked(d, window, pq, queueDraftLook)
		q.mu.Unlock()
		d.publishQueued(window)
		return
	}
	n := pq.pendingCount(sum.pending)
	if pq.surface != nil {
		pq.surface.Stop()
	}
	pq.surface = time.AfterFunc(2*time.Second, func() { d.refreshDraft(window, since) })
	changed := n != pq.draftCount
	pq.draftCount = n
	q.mu.Unlock()
	if n == 0 {
		d.attention.closeSummary(AttentionNotice, deliveryNoticeKey(sess.Name(), window), isDraftSummary)
		return
	}
	d.attention.syncDeliveryNotice(sess.Name(), target, n, DraftSummary(n), d.draftOffer(sess, target), changed)
	if !q.draftHeld(window) {
		d.attention.closeSummary(AttentionNotice, deliveryNoticeKey(sess.Name(), window), isDraftSummary)
	}
}

func (a *attentionStore) deferDeliveryLocked(it *AttentionItem) {
	if !it.DeliveryNotice() || it.Host != "" {
		return
	}
	if a.retryDelivery == nil {
		a.retryDelivery = make(map[string]string)
	}
	a.retryDelivery[attentionItemKey(it)] = it.Summary
}

func (a *attentionStore) openDeliveryNotice(name string, w *WindowState, n int, summary string, offer draftOffer) {
	a.syncDeliveryNotice(name, w, n, summary, offer, true)
}

func (a *attentionStore) syncDeliveryNotice(name string, w *WindowState, n int, summary string, offer draftOffer, changed bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key := deliveryNoticeKey(name, w.ID)
	if !changed {
		if cur := a.items[a.byKey[key]]; cur != nil {
			if cur.DraftNotice() && cur.Summary == summary {
				next := *cur
				next.CanKeepDraft, next.offer = offer.pid > 0, offer
				a.upsertLocked(next)
			}
			return
		}
		if a.retryDelivery[key] != summary || a.fullLocked() || a.snoozedKey[key] != "" {
			return
		}
	}
	a.upsertLocked(AttentionItem{
		Kind: AttentionNotice, Session: name, Window: w.ID,
		Workspace: w.Workspace, Harness: w.AgentHarness,
		Name:    attentionText(windowLabelOf(w), attentionMaxSummary),
		Summary: summary, Count: n, CanKeepDraft: offer.pid > 0, offer: offer,
	})
}

func (a *attentionStore) openNotice(sessionName string, w *WindowState, summary string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	name := attentionText(windowLabelOf(w), attentionMaxSummary)
	if summary == uncertainPrompt {
		name = uncertainLabel(name, w.ID)
	}
	a.upsertLocked(AttentionItem{
		Kind:      AttentionNotice,
		Session:   sessionName,
		Window:    w.ID,
		Workspace: w.Workspace,
		Harness:   w.AgentHarness,
		Name:      name,
		Summary:   attentionText(summary, attentionMaxSummary),
	})
}

const queueHeldPrefix = "A queued message waits because "

func queueHeldSummary(why string) string {
	next := "Look at the pane."
	switch why {
	case mailHeldBox:
		next = "Close the menu in the pane."
	case mailHeldScreen:
		next = "Answer or close it in the pane."
	case mailHeldDisk:
		next = "Make sure that the disk has free space."
	}
	return queueHeldPrefix + why + ". " + next
}

func (a *attentionStore) openQueueHeld(sessionName string, w *WindowState, why string) {
	a.openNotice(sessionName, w, queueHeldSummary(why))
}

func (a *attentionStore) closeQueueHeld(sessionName, window string) {
	a.closeSummary(AttentionNotice, deliveryNoticeKey(sessionName, window), func(s string) bool { return strings.HasPrefix(s, queueHeldPrefix) })
}
