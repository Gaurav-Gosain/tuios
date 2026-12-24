package session

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	asksTyped  = "typed"
	asksSender = "sender"
	asksChat   = "chat"
)

const messagesDamaged = "The file with the saved mail and queued prompts was damaged. Some can be missing. tuios asks you before it types the others."

func (d *Daemon) loadMessages(inherited *handoffDaemon) {
	path := messageLogPath()
	s := newSavedMessages()
	good, damaged, err := readMessageLog(path, s.apply)
	if err != nil {
		LogError("TUIOS cannot read all of %s: %v", path, err)
	}
	if damaged {
		keepDamagedLog(path)
		LogError("The message log %s was damaged. Some mail or queued prompts can be missing.", path)
	}
	if _, mail := d.log.state(); !mail {
		s.bus = newAgentBus()
		clear(s.wakes)
		clear(s.mailing)
	}
	d.queueDedup.restore(s.clients)
	if inherited == nil {
		if older := s.handed || d.olderSavedLast(); damaged || older {
			good = 0
			s.doubt()
			if older && len(s.bus.boxes)+len(s.panes)+len(s.holds) > 0 {
				LogBasic("An older tuios ran after the message log was written, so tuios types nothing from it by itself")
				clear(s.holds)
			}
		}
		d.takeSaved(s)
	} else {
		good = 0
	}
	for _, sess := range d.manager.AllSessions() {
		d.wakeMessages(sess, inherited == nil)
	}
	if inherited == nil {
		d.stash.sweep(d.mailFiles())
	}
	d.log.open(path, good, d.messageRows)
	if damaged && inherited == nil {
		d.attention.noteDamagedMessages()
	}
}

func (s *savedMessages) doubt() {
	for _, p := range s.panes {
		for i := range p.Entries {
			p.Entries[i].Asks = asksTyped
		}
	}
	for _, mb := range s.bus.boxes {
		for _, m := range mb.msgs {
			if waitsToBeRead(m) && m.To != AgentInboxHuman && s.mailing[m.To] == "" {
				s.mailing[m.To] = "doubt-" + m.To
			}
		}
	}
}

func (d *Daemon) olderSavedLast() bool {
	if !d.disableAutoRestore {
		return d.olderRan
	}
	names, _ := ListResurrectableSessions()
	for _, name := range names {
		if state, err := LoadResurrectionState(name); err == nil && !state.MessageLog {
			return true
		}
	}
	return false
}

func (d *Daemon) takeSaved(s *savedMessages) {
	for _, h := range s.holds {
		d.restoreHolds([]handoffHold{h})
	}
	d.checkRestoredHolds()
	d.agents.mu.Lock()
	d.agents.nextID = max(d.agents.nextID, s.bus.nextID)
	for name, mb := range s.bus.boxes {
		if d.manager.GetSession(name) != nil || d.sessionAsleep(name) {
			d.agents.boxes[name] = mb
		}
	}
	d.agents.noticed = s.bus.noticed
	d.agents.mu.Unlock()
	for window, p := range s.panes {
		if d.sessionHolding(window) == nil && !d.sessionAsleep(p.Session) {
			LogBasic("Dropped %d queued for window %s: the pane did not come back", len(p.Entries), shortWindowID(window))
			continue
		}
		for i := range p.Entries {
			p.Entries[i].Restored = true
		}
		d.queue.mu.Lock()
		d.queue.restorePaneLocked(p)
		d.queue.mu.Unlock()
	}
	for window := range s.mailing {
		if !d.disableAutoRestore && d.sessionHolding(window) == nil {
			delete(s.mailing, window)
		}
	}
	d.queue.mu.Lock()
	d.queue.mailing = s.mailing
	d.queue.mu.Unlock()
	for _, w := range s.wakes {
		d.restoreMailWakes([]handoffWake{*w})
	}
}

func (d *Daemon) sessionAsleep(name string) bool {
	if d.manager.GetSession(name) != nil {
		return false
	}
	path, err := getResurrectionPath(name)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

func (b *agentBus) forgetAsleep(session string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.boxes[session] != nil {
		delete(b.boxes, session)
		b.log.add(&logRow{Op: rowForget, Session: session})
	}
}

func (d *Daemon) mailFiles() map[string]bool {
	out := map[string]bool{}
	if _, mail := d.log.state(); !mail {
		return out
	}
	b := d.agents
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, mb := range b.boxes {
		for _, m := range mb.msgs {
			for _, a := range m.Attachments {
				out[filepath.Clean(a.Path)] = true
			}
		}
	}
	return out
}

func keepDamagedLog(path string) {
	dir := ResurrectionArchiveDir()
	if os.MkdirAll(dir, 0o700) == nil {
		_ = os.Link(path, filepath.Join(dir, "messages.log."+strconv.FormatInt(time.Now().UnixNano(), 10)+".bak"))
	}
}

func (a *attentionStore) noteDamagedMessages() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upsertLocked(AttentionItem{Kind: AttentionErrored, Name: "Saved messages", Summary: messagesDamaged})
}

func (d *Daemon) wakeMessages(sess *Session, restored bool) {
	name := sess.Name()
	d.reopenMail(name)
	for _, w := range sess.GetState().Windows {
		if d.queue.mailMayBeTyped(w.ID) {
			if d.agents.passNotice(name, w.ID) {
				d.askAboutMail(sess, w)
			} else {
				d.queue.mailAnswered(w.ID)
			}
		}
		if restored {
			d.askForLostSenders(sess, w.ID)
			d.askQueued(w.ID)
			d.publishQueued(w.ID)
		}
	}
}

func (d *Daemon) reopenMail(session string) {
	seen := map[uint64]int{}
	for _, m := range d.agents.unreadFor(session, AgentInboxHuman) {
		d.attention.noteMail(m)
		if m.SeenAt != 0 {
			seen[m.ThreadID]++
		}
	}
	for thread, n := range seen {
		d.attention.noteMailSeen(session, thread, n)
	}
}

func (b *agentBus) passNotice(session, window string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	sum := b.unreadSummaryLocked(session, window)
	if sum.unread == 0 {
		return false
	}
	b.noteLocked(window, noticeMark{id: sum.newest, session: session})
	return true
}

func (b *agentBus) noteLocked(window string, m noticeMark) {
	if b.noticed == nil {
		b.noticed = map[string]noticeMark{}
	}
	if m.id != b.noticed[window].id {
		b.log.add(&logRow{Op: rowNotice, Session: m.session, Window: window, N: m.id})
	}
	b.noticed[window] = m
}

func (d *Daemon) askForLostSenders(sess *Session, window string) {
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[window]
	if pq == nil {
		q.mu.Unlock()
		return
	}
	pq.session = sess.Name()
	entries := slices.Clone(pq.entries)
	q.mu.Unlock()
	for _, e := range entries {
		q.sent.add(sentPrompt{ID: e.id, Window: window, Session: sess.ID})
		o := e.origin
		if d.disableAutoRestore || o.kind != "pane" || o.hosted || o.outside || d.sessionOfWindow(o.window) != "" {
			continue
		}
		q.mu.Lock()
		if e.state == queueWaiting {
			e.state, e.asks = queueAsks, asksSender
		}
		q.mu.Unlock()
	}
}

func (q *agentQueues) savedRows(mail bool) (rows []*logRow) {
	q.mu.Lock()
	defer q.mu.Unlock()
	mark := func(window, id string) {
		if mail {
			rows = append(rows, &logRow{Op: rowTyping, Mail: true, Window: window, Name: id})
		}
	}
	for window, id := range q.mailing {
		mark(window, id)
	}
	for window, pq := range q.panes {
		for _, e := range pq.entries {
			if e.mailWake {
				if e.marked {
					mark(window, e.id)
				}
				continue
			}
			r := e.handoffRecord()
			r.Stalled = false
			if r.Asks == "" && (e.marked || e.state != queueWaiting) {
				r.Asks = asksTyped
			}
			rows = append(rows, &logRow{Op: rowQueue, Session: pq.session, Window: window, Entry: &r})
		}
	}
	return rows
}

func (q *agentQueues) mailMayBeTyped(window string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.mailing[window] != ""
}

func (q *agentQueues) mailAnswered(window string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if id := q.mailing[window]; id != "" {
		delete(q.mailing, window)
		q.log.add(&logRow{Op: rowEnd, Window: window, Name: id, Mail: true})
	}
}

func (q *agentQueues) markLocked(window string, e *queueEntry) {
	e.marked = true
	q.log.add(&logRow{Op: rowTyping, Window: window, Name: e.id, Mail: e.mailWake})
}

func (q *agentQueues) unmarkLocked(window string, e *queueEntry) {
	if !e.marked {
		return
	}
	e.marked = false
	op := rowUntyped
	if e.mailWake {
		op = rowEnd
	}
	q.log.add(&logRow{Op: op, Window: window, Name: e.id, Mail: e.mailWake})
}

func (d *Daemon) markTyping(window string, pq *paneQueue, e *queueEntry) {
	saved := d.log.syncedBy(time.Now().Add(slowDiskWait))
	q := &d.queue
	q.mu.Lock()
	pq.delivering = false
	live := q.panes[window] == pq
	ask := false
	switch {
	case !live:
	case len(pq.entries) == 0:
		if pq.timer != nil {
			pq.timer.Stop()
		}
		delete(q.panes, window)
	case !slices.Contains(pq.entries, e):
		q.armLocked(d, window, pq, q.restFor())
	case !saved:
		q.unmarkLocked(window, e)
		if !q.closed {
			q.armLocked(d, window, pq, q.quietFor())
		}
		if e.waitsFor(mailHeldDisk) {
			LogBasic("Queued %s waits in window %s: %s", e.id, shortWindowID(window), mailHeldDisk)
		}
		ask = e.askNow()
	}
	q.mu.Unlock()
	if ask {
		if sess := d.sessionHolding(window); sess != nil {
			if target, ok := findWindowState(sess.GetState(), window); ok {
				d.attention.openQueueHeld(sess.Name(), target, mailHeldDisk)
			}
		}
	}
	if live && saved {
		d.deliverQueued(window)
	}
}

func (d *Daemon) lookAtHead(sess *Session, target WindowState) (e *queueEntry, asks, held string) {
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[target.ID]
	if pq == nil || len(pq.entries) == 0 || pq.entries[0].state != queueWaiting || pq.delivering {
		q.mu.Unlock()
		return nil, "", ""
	}
	e = pq.entries[0]
	check, restored, marked, use := queueEntry{origin: e.origin, parts: e.parts}, e.restored, e.marked, inputQueued
	conv := e.conv
	if e.mailWake {
		use = inputMail
	}
	q.mu.Unlock()
	switch {
	case !restored:
	case d.queueOriginRefusal(&check, sess, target) != "":
		return e, asksSender, ""
	case conv != "" && target.AgentSessionID != "" && conv != target.AgentSessionID:
		return e, asksChat, ""
	}
	if on, _ := q.log.state(); on && !marked {
		held, _ = d.agentInput(sess, target.ID, use)
	}
	return e, "", held
}

func (q *agentQueues) wokenLocked(pq *paneQueue, asks string) []*queueEntry {
	var out []*queueEntry
	for _, e := range pq.entries {
		if e.state == queueAsks && e.asks == asks {
			out = append(out, e)
		}
	}
	return out
}

func asksWords(asks string) string {
	switch asks {
	case asksSender:
		return "the sender is gone or has no right to type here now"
	case asksChat:
		return "it was for an earlier conversation"
	}
	return "it may be typed already"
}

func queuedAskText(asks, from, preview string, n int) (question string, options []string) {
	what, first, it := "A message", "From ", "it"
	if n > 1 {
		what, first, it = strconv.Itoa(n)+" messages", "The first is from ", "them"
	}
	again := "Type " + it
	switch asks {
	case asksSender:
		question = what + " from a pane that is gone or may not type here"
	case asksChat:
		question = what + " for an earlier conversation"
	default:
		question, again = "Maybe typed already: "+strings.ToLower(what)+". Look at the pane", again+" again"
	}
	return attentionText(question+". "+first+from+": "+preview, attentionMaxSummary), []string{again, "Drop " + it}
}

func (d *Daemon) queuedFrom(e *queueEntry, now time.Time) string {
	who := e.by
	switch {
	case e.by == queueByHuman:
		who = "you"
	case e.by == queueByShell:
		who = "a shell"
	case strings.HasPrefix(e.by, queueByLinkPrefix):
		who = strings.TrimPrefix(e.by, queueByLinkPrefix)
	case e.origin.window != "":
		who = cmp.Or(attentionText(e.sender, 24), shortWindowID(e.origin.window))
	}
	at := time.Unix(0, e.at)
	layout := "15:04"
	if now.Sub(at) > 12*time.Hour {
		layout = "Jan 2 15:04"
	}
	return who + ", " + at.Format(layout)
}

func (d *Daemon) askQueued(window string) {
	sess := d.sessionHolding(window)
	if sess == nil {
		return
	}
	target, ok := findWindowState(sess.GetState(), window)
	if !ok {
		return
	}
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[window]
	if pq == nil || pq.delivering || len(pq.entries) == 0 || pq.entries[0].state != queueAsks || pq.entries[0].unwatch != nil {
		q.mu.Unlock()
		return
	}
	head := pq.entries[0]
	about := q.wokenLocked(pq, head.asks)
	unwatch := make(chan struct{})
	head.unwatch = unwatch
	question, options := queuedAskText(head.asks, d.queuedFrom(head, time.Now()), queuePreview(head.text), len(about))
	q.mu.Unlock()
	hold, err := d.attention.openAskEnding(AttentionItem{
		Session: sess.Name(), Window: window, Workspace: target.Workspace, Harness: target.AgentHarness,
		Name: attentionText(windowLabelOf(target), attentionMaxSummary), Summary: question, Options: options, Queued: head.id,
	}, false, func(_ string, out askOutcome) {
		if out.Reason == AskAnswered || out.Reason == AttentionClosedDismissed {
			d.queuedAnswered(window, about, out.Reason == AskAnswered && out.Answer == options[0])
		}
	})
	if err != nil {
		LogError("The Inbox is full, so it does not ask about the messages queued for window %s. Use tuios queue ls", shortWindowID(window))
		return
	}
	LogBasic("Queued %s in window %s waits for the person: %s", head.id, shortWindowID(window), asksWords(head.asks))
	go func() {
		select {
		case <-unwatch:
			d.attention.closeItem(hold.itemID)
			d.askQueued(window)
		case <-d.ctx.Done():
		}
	}()
}

func (d *Daemon) queuedAnswered(window string, about []*queueEntry, again bool) {
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[window]
	if pq == nil {
		q.mu.Unlock()
		return
	}
	asked := func(e *queueEntry) bool { return e.state == queueAsks && slices.Contains(about, e) }
	var gone []*queueEntry
	if again {
		for _, e := range pq.entries {
			if !asked(e) {
				continue
			}
			if e.asks == asksSender {
				e.origin = queueOrigin{kind: queueByHuman}
			}
			e.state, e.asks, e.restored, e.marked = queueWaiting, "", false, true
			q.unmarkLocked(window, e)
			q.sent.update(e.id, func(p *sentPrompt) { p.Stalled, p.At = false, 0 })
			if e.unwatch != nil {
				close(e.unwatch)
				e.unwatch = nil
			}
		}
	} else {
		gone = q.removeLocked(window, pq, asked)
		for _, e := range gone {
			q.sent.dropped(e.id, "the person dropped it")
		}
	}
	if len(pq.entries) > 0 && !pq.delivering && pq.entries[0].state == queueWaiting {
		q.armLocked(d, window, pq, q.restFor())
	}
	q.mu.Unlock()
	endQueued(gone)
	d.publishQueued(window)
}

func (a *attentionStore) closeItem(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeLocked(id, AttentionClosedResolved)
}

func (d *Daemon) askAboutMail(sess *Session, w WindowState) {
	const again = "Type it again"
	window := w.ID
	_, err := d.attention.openAskEnding(AttentionItem{
		Session: sess.Name(), Window: window, Workspace: w.Workspace, Harness: w.AgentHarness,
		Name:    attentionText(windowLabelOf(w), attentionMaxSummary),
		Summary: "Maybe typed already: the mail of this agent. Look at the pane. The mail stays unread.",
		Options: []string{again, "Leave it"}, Queued: "mail",
	}, false, func(_ string, out askOutcome) {
		if out.Reason == AskAnswered || out.Reason == AttentionClosedDismissed {
			d.queue.mailAnswered(window)
		}
		if out.Reason != AskAnswered || out.Answer != again {
			return
		}
		d.agents.mu.Lock()
		d.agents.noteLocked(window, noticeMark{session: d.sessionOfWindow(window)})
		d.agents.mu.Unlock()
		d.mailWake.mu.Lock()
		defer d.mailWake.mu.Unlock()
		if p := d.mailWake.panes[window]; p != nil {
			d.mailWake.armLocked(d, window, p)
		}
	})
	if err != nil {
		LogError("The Inbox is full, so it does not ask about the mail for window %s", shortWindowID(window))
	}
}
