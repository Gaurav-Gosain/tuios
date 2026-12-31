package session

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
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
		d.keepDamagedLog(path)
		LogError("The message log %s was damaged. Some mail or queued prompts can be missing.", path)
	}
	removeCopies(filepath.Dir(path), ".messages.log.", ".tmp")
	if _, mail := d.log.state(); !mail {
		s.bus = newAgentBus()
		s.deliveries = nil
		clear(s.wakes)
		clear(s.mailing)
	}
	logWins := inherited != nil && inherited.MessageLog && good > 0 && !damaged && s.last != rowHandOver
	if inherited == nil || inherited.QueueClients == nil || logWins {
		d.queueDedup.restore(s.clients)
	}
	if damaged && inherited == nil && hadThings(path) {
		d.holds.holdAllThings()
	}
	handOver := encodeLogRow(nil, &logRow{Op: rowHandOver})
	names, unstamped := d.savedSessions()
	older := inherited == nil && (d.olderRan || len(unstamped) > 0)
	switch {
	case inherited == nil:
		if older && good > 0 {
			LogBasic("An older tuios ran after the message log was written, so tuios types nothing from it by itself")
			s.apply(&logRow{Op: rowHandOver})
		}
		if damaged {
			good = 0
			s.doubt()
		} else if older && good > 0 {
			if err := markHandedOver(path, good, handOver); err != nil {
				LogError("TUIOS cannot write to %s: %v", path, err)
				good = 0
			} else {
				good += int64(len(handOver))
			}
		}
		d.takeSaved(s, names)
	case inherited.MessageLog && s.last == rowHandOver && !damaged:
		good -= int64(len(handOver))
	case logWins:
		LogBasic("The image that took over wrote to the message log before it ended, so the log counts and not the manifest")
		d.dropInherited()
		d.takeSaved(s, names)
	default:
		good = 0
	}
	for _, sess := range d.manager.AllSessions() {
		d.openMailbox(sess)
		d.wakeMessages(sess, inherited == nil)
	}
	if inherited == nil {
		d.stash.sweep(d.mailFiles())
	} else {
		d.stash.adoptFiles()
	}
	d.log.open(path, good, d.messageRows)
	d.sweepThings()
	if older && d.log.writtenBy(time.Now().Add(saveReplyWait)) {
		for _, sess := range d.manager.AllSessions() {
			sess.mustSave.Add(1)
		}
		d.saveReportedBy(time.Now().Add(saveReplyWait))
		for _, name := range unstamped {
			stampSleeping(name)
		}
	}
	if damaged && inherited == nil {
		d.attention.noteDamagedMessages()
	}
}

func hadThings(path string) bool {
	data, err := os.ReadFile(path)
	return err != nil || bytes.Contains(data, []byte(`"things":`))
}

func markHandedOver(path string, good int64, row []byte) error {
	if err := os.Truncate(path, good); err != nil {
		return err
	}
	return appendToFile(path, row, false)
}

func (s *savedMessages) doubt() {
	for _, p := range s.panes {
		for i := range p.Entries {
			p.Entries[i].doubtSubmission()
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

func (d *Daemon) savedSessions() (names map[string]string, unstamped []string) {
	names = map[string]string{}
	for _, sess := range d.manager.AllSessions() {
		names[sess.ID] = sess.Name()
	}
	list, _ := ListResurrectableSessions()
	for _, name := range list {
		if d.manager.GetSession(name) != nil {
			continue
		}
		if state, err := LoadResurrectionState(name); err == nil {
			if state.SessionID != "" {
				names[state.SessionID] = name
			}
			if !state.MessageLog {
				unstamped = append(unstamped, name)
			}
		}
	}
	return names, unstamped
}

func stampSleeping(name string) {
	path, err := getResurrectionPath(name)
	if err != nil {
		return
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	const stamp = `"message_log": true`
	stamped := bytes.Replace(data, []byte(`"message_log": false`), []byte(stamp), 1)
	if bytes.Equal(stamped, data) {
		stamped = bytes.Replace(data, []byte("{"), []byte("{\n  "+stamp+","), 1)
	}
	if err := atomicfile.WritePrivate(path, stamped, false); err != nil {
		LogError("Failed to save %s: %v", path, err)
		return
	}
	_ = os.Chtimes(path, info.ModTime(), info.ModTime())
}

func (d *Daemon) dropInherited() {
	if _, mail := d.log.state(); mail {
		d.agents.mu.Lock()
		clear(d.agents.boxes)
		d.agents.mu.Unlock()
	}
	d.holds.mu.Lock()
	for name, e := range d.holds.holds {
		if e.timer != nil {
			e.timer.Stop()
		}
		delete(d.holds.holds, name)
	}
	d.holds.things.list = nil
	d.holds.mu.Unlock()
	q := &d.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	for window, pq := range q.panes {
		q.removeLocked(window, pq, func(*queueEntry) bool { return true })
	}
}

func removeCopies(dir, prefix, suffix string) {
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if n := f.Name(); f.Type().IsRegular() && strings.HasPrefix(n, prefix) && strings.HasSuffix(n, suffix) {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
}

func (d *Daemon) takeSaved(s *savedMessages, names map[string]string) {
	for _, h := range s.holds {
		d.restoreHolds([]handoffHold{h})
	}
	d.checkRestoredHolds()
	d.agents.mu.Lock()
	d.agents.nextID = max(d.agents.nextID, s.bus.nextID)
	for sid, mb := range s.bus.boxes {
		name := names[sid]
		if name == "" {
			for _, m := range mb.msgs {
				if rec, ok := deliveryRecordOf(m); ok {
					s.deliveries = appendDeliveryRecord(s.deliveries, rec)
				}
			}
			continue
		}
		mb.name = name
		for _, m := range mb.msgs {
			m.Session = name
		}
		d.agents.boxes[sid] = mb
	}
	d.agents.deliveries.rebuildFromBoxes(d.agents.boxes, s.deliveries, false)
	d.agents.noticed = map[string]noticeMark{}
	for window, n := range s.bus.noticed {
		if names[n.sid] != "" {
			d.agents.noticed[window] = n
		}
	}
	d.agents.mu.Unlock()
	for window, p := range s.panes {
		p.Session = names[p.SID]
		if d.sessionHolding(window) == nil && p.Session == "" {
			LogBasic("Dropped %d queued for window %s: the pane did not come back", len(p.Entries), shortWindowID(window))
			continue
		}
		for i := range p.Entries {
			p.Entries[i].Restored = true
		}
		d.queue.mu.Lock()
		for i := range p.Entries {
			d.queue.seq = max(d.queue.seq, promptNumber(p.Entries[i].ID))
			entry := &p.Entries[i]
			if prompt, ok := s.protocol[entry.ID]; ok && prompt.Window == window && entry.Asks == asksTyped {
				prompt.Session = p.SID
				d.queue.sent.forget(entry.ID)
				d.queue.sent.add(prompt)
				entry.Asks, entry.Stalled = "", true
			}
		}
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

func (d *Daemon) openMailbox(sess *Session) {
	d.agents.openBox(sess.ID, sess.Name(), func(sid string) bool { return d.manager.GetSessionByID(sid) != nil })
}

func (b *agentBus) openBox(sid, name string, live func(sid string) bool) {
	if sid == "" {
		LogError("Session %q has no id, so it gets no mailbox", name)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for old, mb := range b.boxes {
		if mb.name == name && old != sid && !live(old) {
			b.dropBoxLocked(old)
		}
	}
	if mb := b.boxes[sid]; mb != nil {
		mb.name = name
		return
	}
	b.boxes[sid] = newMailbox(sid, name)
}

func (b *agentBus) dropBoxLocked(sid string) {
	if mb := b.boxes[sid]; mb != nil {
		if archived := collectDeliveryRecords(mb.msgs); len(archived) > 0 {
			b.log.add(&logRow{Op: rowDelivered, Deliveries: archived})
		}
		delete(b.boxes, sid)
		b.log.add(&logRow{Op: rowForget, Session: sid})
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

func (d *Daemon) keepDamagedLog(path string) {
	if _, mail := d.log.state(); !mail {
		return
	}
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
	d.reopenMail(sess)
	for _, w := range sess.GetState().Windows {
		if d.queue.mailMayBeTyped(w.ID) {
			if newest, unread := d.agents.passNotice(sess.ID, w.ID); unread {
				d.askAboutMail(sess, w, newest)
			} else {
				d.queue.mailAnswered(w.ID)
			}
		}
		if restored {
			d.askForLostSenders(sess, w.ID)
			d.resumeProtocolQueue(sess, &w)
			d.publishQueued(w.ID)
		}
	}
}

func (d *Daemon) reopenMail(sess *Session) {
	seen := map[uint64]int{}
	for _, m := range d.agents.unreadFor(sess.ID, AgentInboxHuman) {
		d.attention.noteMail(m)
		if m.SeenAt != 0 {
			seen[m.ThreadID]++
		}
	}
	for thread, n := range seen {
		d.attention.noteMailSeen(sess.Name(), thread, n)
	}
}

func (b *agentBus) passNotice(sid, window string) (newest uint64, unread bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	sum := b.unreadSummaryLocked(sid, window)
	if sum.unread == 0 {
		return 0, false
	}
	b.noteLocked(window, noticeMark{id: sum.newest, sid: sid})
	return sum.newest, true
}

func (b *agentBus) noteLocked(window string, m noticeMark) {
	if b.noticed == nil {
		b.noticed = map[string]noticeMark{}
	}
	if b.boxes[m.sid] != nil && m.id != b.noticed[window].id {
		b.log.add(&logRow{Op: rowNotice, Session: m.sid, Window: window, N: m.id})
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
	pq.session, pq.sid = sess.Name(), sess.ID
	entries := slices.Clone(pq.entries)
	q.mu.Unlock()
	for _, e := range entries {
		if _, known := q.sent.get(e.id); !known {
			q.sent.add(sentPrompt{ID: e.id, Window: window, Session: sess.ID})
		}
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
			if e.marked && e.state == queueWaiting {
				r.doubtSubmission()
			}
			if r.Asks == "" && (e.state != queueWaiting || e.box != nil || e.mayHaveSubmitted()) {
				r.Asks = asksTyped
			}
			row := &logRow{Op: rowQueue, Session: pq.sid, Window: window, Entry: &r}
			if e.delivery != nil {
				if p, ok := q.sent.get(e.id); ok {
					row.Protocol, row.At = &p.Position, p.At
				}
			}
			rows = append(rows, row)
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
	if !e.mailWake && (e.asks != "" || e.marked && e.mayHaveSubmitted()) {
		e.marked = false
		r := &handoffQueueEntry{Asks: cmp.Or(e.asks, asksTyped)}
		r.saveSubmission(e)
		q.log.add(&logRow{Op: rowTyping, Window: window, Name: e.id, Entry: r})
		return
	}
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
			if target, ok := findWindowStatePtr(sess.GetState(), window); ok {
				d.attention.openQueueHeld(sess.Name(), target, mailHeldDisk)
			}
		}
	}
	if live && saved {
		d.deliverQueued(window)
	}
}

func (d *Daemon) lookAtHead(sess *Session, target *WindowState) (e *queueEntry, asks, held string) {
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[target.ID]
	if pq == nil || len(pq.entries) == 0 || pq.entries[0].state != queueWaiting || pq.delivering {
		q.mu.Unlock()
		return nil, "", ""
	}
	e = pq.entries[0]
	check, restored, marked, use := queueEntry{origin: e.origin, parts: e.parts}, e.restored, e.marked, inputQueued
	conv, expect := e.conv, e.expect
	if e.mailWake {
		use = inputMail
	}
	q.mu.Unlock()
	changed := d.expectRefusal(sess, target.ID, expect)
	switch {
	case changed != nil:
		return e, asksChat, ""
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

type queueQuestion struct {
	entries []*queueEntry
	item    string
}

const queueQuestionMax = 2000

func asksWords(asks string) string {
	switch asks {
	case asksSender:
		return "the sender is gone or has no right to type here now"
	case asksChat:
		return "it was for an earlier conversation"
	}
	return "it may be typed already"
}

func shownPrompt(e *queueEntry) (text string, whole bool) {
	text, whole = e.text, true
	if len(e.parts) > 0 {
		var images bool
		text, images = partsText(e.parts)
		whole = !images
	}
	if len(e.typed) > 0 {
		text, whole = e.text, false
	}
	quoted := strconv.Quote(text)
	shown := quoted
	if attentionMaySecret(quoted) {
		shown = attentionSecret().ReplaceAllString(quoted, "${1}[redacted]")
	}
	if len(shown) > queueQuestionMax {
		return cutUTF8(shown, queueQuestionMax/2) + "… (" + strconv.Itoa(len(text)) + " bytes in all)", false
	}
	return shown, whole && shown == quoted
}

func (e *queueEntry) repeatWarning() bool {
	return e.asks == asksTyped || e.mayHaveSubmitted()
}

func (g *queueQuestion) text(now time.Time) (question string, options []string) {
	first, n := g.entries[0], len(g.entries)
	what, it := "a message", "it"
	if n > 1 {
		what, it = strconv.Itoa(n)+" messages", "them"
	}
	again := "Type " + it
	switch first.asks {
	case asksSender:
		question = "The pane that sent " + what + " is gone or may not type here"
	case asksChat:
		question = "The conversation changed while " + what + " waited"
	default:
		question = "Maybe typed already: " + what
	}
	if first.repeatWarning() {
		if first.asks != asksTyped {
			question += ". tuios may have typed " + it + " already"
		}
		question += ". Look at the pane before you type " + it + " again"
		again += " again"
	}
	question += ". From " + queuedFrom(first)
	whole := true
	for _, e := range g.entries {
		at, layout := time.Unix(0, e.at), "15:04"
		if now.Sub(at) > 12*time.Hour {
			layout = "Jan 2 15:04"
		}
		text, all := shownPrompt(e)
		whole = whole && all
		question += ", " + at.Format(layout) + ": " + text
	}
	options = []string{again, "Drop " + it}
	if !whole {
		question += ". This is not the whole text. Read it with: tuios queue ls --json"
		if first.asks == asksSender {
			options = options[1:]
		}
	}
	return question, options
}

func queuedFrom(e *queueEntry) string {
	switch {
	case e.by == queueByHuman:
		return "you"
	case e.by == queueByShell:
		return "a shell"
	case strings.HasPrefix(e.by, queueByLinkPrefix):
		return shownAccessName(strings.TrimPrefix(e.by, queueByLinkPrefix))
	}
	return cmp.Or(shownAccessName(e.sender), "pane") + " (" + shownAccessName(shortWindowID(e.by)) + ")"
}

func (q *agentQueues) nextQuestion(window string) (g *queueQuestion, stale []string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var entries []*queueEntry
	if pq := q.panes[window]; pq != nil {
		entries = pq.entries
	}
	var kept []*queueQuestion
	for _, old := range q.questions[window] {
		valid := len(old.entries) > 0
		for _, e := range old.entries {
			if e.state != queueAsks || !slices.Contains(entries, e) {
				valid = false
				break
			}
		}
		if valid {
			kept = append(kept, old)
			continue
		}
		stale = append(stale, old.item)
		old.release()
	}
	size := 0
	for _, e := range entries {
		if e.state != queueAsks || e.question != nil {
			continue
		}
		text, _ := shownPrompt(e)
		if g == nil {
			g = &queueQuestion{}
			kept = append(kept, g)
		} else if o := g.entries[0]; o.asks != e.asks || o.by != e.by || o.repeatWarning() != e.repeatWarning() || size+len(text) > queueQuestionMax {
			continue
		}
		size += len(text)
		e.question = g
		g.entries = append(g.entries, e)
	}
	if q.questions == nil {
		q.questions = map[string][]*queueQuestion{}
	}
	if q.questions[window] = kept; len(kept) == 0 {
		delete(q.questions, window)
	}
	return g, stale
}

func (g *queueQuestion) release() {
	for _, e := range g.entries {
		if e.question == g {
			e.question = nil
		}
	}
	g.entries = nil
}

func (d *Daemon) askQueued(window string) {
	if d.sessionHolding(window) == nil {
		return
	}
	for {
		g, stale := d.queue.nextQuestion(window)
		for _, item := range stale {
			d.attention.closeItem(item)
		}
		if g == nil || !d.openQuestion(window, g) {
			return
		}
	}
}

func (d *Daemon) openQuestion(window string, g *queueQuestion) bool {
	it := AttentionItem{Window: window}
	if sess := d.sessionHolding(window); sess != nil {
		if w, ok := findWindowState(sess.GetState(), window); ok {
			it.Session, it.Workspace, it.Harness = sess.Name(), w.Workspace, w.AgentHarness
			it.Name = attentionText(windowLabelOf(&w), attentionMaxSummary)
		}
	}
	q := &d.queue
	q.mu.Lock()
	if len(g.entries) == 0 {
		q.mu.Unlock()
		return true
	}
	it.Summary, it.Options = g.text(time.Now())
	it.Queued = g.entries[0].id
	why := asksWords(g.entries[0].asks)
	q.mu.Unlock()
	hold, err := d.attention.openAskEnding(it, false, func(_ string, out askOutcome) {
		if out.Reason == AskAnswered || out.Reason == AttentionClosedDismissed {
			d.queuedAnswered(window, g, strings.HasPrefix(out.Answer, "Type "))
		}
	})
	if err != nil {
		LogError("The Inbox is full, so it does not ask about the messages queued for window %s. Use tuios queue ls", shortWindowID(window))
		q.mu.Lock()
		g.release()
		q.mu.Unlock()
		return false
	}
	LogBasic("Queued %s in window %s waits for the person: %s", it.Queued, shortWindowID(window), why)
	q.mu.Lock()
	g.item = hold.itemID
	late := len(g.entries) == 0
	q.mu.Unlock()
	if late {
		d.attention.closeItem(hold.itemID)
	}
	return true
}

func (d *Daemon) queuedAnswered(window string, g *queueQuestion, again bool) {
	var conv string
	if again {
		if sess := d.sessionHoldingWindow(window); sess != nil {
			sess.withWindowState(window, func(w WindowState, _ bool) { conv = w.AgentSessionID })
		}
	}
	q := &d.queue
	q.mu.Lock()
	pq := q.panes[window]
	if pq == nil {
		q.mu.Unlock()
		return
	}
	asked := func(e *queueEntry) bool { return e.state == queueAsks && e.question == g }
	var gone []*queueEntry
	if again {
		for _, e := range pq.entries {
			if !asked(e) {
				continue
			}
			switch e.asks {
			case asksSender:
				e.origin = queueOrigin{kind: queueByHuman}
			case asksChat:
				e.conv = conv
				if e.retry != nil {
					e.retry.conv = conv
				}
			}
			e.state, e.asks, e.restored, e.marked, e.expect = queueWaiting, "", false, true, nil
			q.unmarkLocked(window, e)
			q.sent.update(e.id, func(p *sentPrompt) { p.Stalled, p.At = false, 0 })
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

func (d *Daemon) askAboutMail(sess *Session, w WindowState, newest uint64) {
	const again = "Type it again"
	window := w.ID
	hold, err := d.attention.openAskEnding(AttentionItem{
		Session: sess.Name(), Window: window, Workspace: w.Workspace, Harness: w.AgentHarness,
		Name:    attentionText(windowLabelOf(&w), attentionMaxSummary),
		Summary: "Maybe typed already: the mail of this agent. Look at the pane. The mail stays unread.",
		Options: []string{again, "Leave it"}, Queued: "mail",
	}, false, func(request string, out askOutcome) {
		d.mailAsks.take(window, func(mq *mailQuestion) bool { return mq.request == request })
		if out.Reason == AskAnswered || out.Reason == AttentionClosedDismissed {
			d.queue.mailAnswered(window)
		}
		if out.Reason != AskAnswered || out.Answer != again {
			return
		}
		if holder := d.sessionHoldingWindow(window); holder != nil {
			d.agents.mu.Lock()
			d.agents.noteLocked(window, noticeMark{sid: holder.ID})
			d.agents.mu.Unlock()
		}
		d.mailWake.mu.Lock()
		defer d.mailWake.mu.Unlock()
		if p := d.mailWake.panes[window]; p != nil {
			d.mailWake.armLocked(d, window, p)
		}
	})
	if err != nil {
		LogError("The Inbox is full, so it does not ask about the mail for window %s", shortWindowID(window))
		return
	}
	d.mailAsks.put(window, &mailQuestion{item: hold.itemID, request: hold.id, sid: sess.ID, newest: newest, state: w.AgentState.Name()})
	d.noteMailQuestionRead(window)
}
