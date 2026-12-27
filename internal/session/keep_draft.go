package session

import (
	"encoding/json"
	"strings"
	"time"
)

type draftOffer struct {
	pid                  int
	ptyID, conv, harness string
	keyAt                int64
	seq                  uint64
}

func (d *Daemon) draftOffer(sess *Session, w *WindowState) draftOffer {
	if w.AgentHarness != "claude-code" && w.AgentHarness != "codex" {
		return draftOffer{}
	}
	why, p := d.agentInput(sess, w.ID, inputSubmit)
	if why != mailHeldDraft || p.protocol != "" || p.pty.ownsText() || !p.pty.BracketedPasteOn() {
		return draftOffer{}
	}
	pid, ok := d.agentInFront(sess, *w)
	if !ok || pid <= 0 {
		return draftOffer{}
	}
	box := d.inspectPromptBox(sess, w.ID, p, true)
	if !box.Known || !box.Draft || box.Cut || box.Form || box.Blocked {
		return draftOffer{}
	}
	if p.harness == "codex" && (!box.single || box.line == "" || strings.ContainsAny(box.line, "[]") || box.line == "Ask Codex to do anything" || box.line == "Ask a follow-up question") {
		return draftOffer{}
	}
	return draftOffer{pid: pid, ptyID: w.PTYID, conv: p.conv, harness: p.harness, keyAt: p.keyAt, seq: p.pty.typedSeq.Load()}
}

func draftChanged() *verbError {
	return newVerbError(ErrVerbAgentBlocked, "The prompt box changed. Check the pane.")
}

func (d *Daemon) verbKeepDraft(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID    string `json:"id"`
		Nonce string `json:"human_nonce"`
	}
	if err := decodeParams(params, &p); err != nil {
		return nil, err
	}
	holder, ok := d.humanNonceHolder(p.Nonce, "", cs)
	if !ok || holder.presence || cs != nil && (cs.viaLink || cs.paneOnly) {
		return nil, newVerbError(ErrVerbNotHuman, "Only an attached client can keep the text. Open the Inbox in that session.")
	}
	a := d.attention
	a.mu.Lock()
	var it AttentionItem
	if cur := a.items[p.ID]; cur != nil {
		it = *cur
	}
	a.mu.Unlock()
	if !it.DraftNotice() || !it.CanKeepDraft || it.offer.pid == 0 {
		return nil, attentionNoItem(p.ID)
	}
	sess := d.sessionHolding(it.Window)
	if sess == nil || sess.Name() != it.Session {
		return nil, draftChanged()
	}
	pty := sess.GetPTY(it.offer.ptyID)
	if pty == nil || !pty.keepingDraft.CompareAndSwap(false, true) {
		return nil, draftChanged()
	}
	keep, restore := "\x13", "\x13"
	if it.Harness == "codex" {
		keep, restore = "\x01\x0b", "\x19"
	}
	kept := &keptDraft{Window: it.Window, Harness: it.Harness, Conv: it.offer.conv, Key: restore, PID: it.offer.pid, KeyAt: it.offer.keyAt}
	_, release := pty.holdForDelivery()
	defer release()
	n, err := pty.writeNow([]byte(keep), func() *verbError {
		h, ok := d.humanNonceHolder(p.Nonce, sess.ID, cs)
		if !ok || h.presence {
			return nonceScopeError("keep-draft")
		}
		w, ok := findWindowStatePtr(sess.GetState(), it.Window)
		if !ok || d.agentsOff.Load() || d.askTurns.busy(it.Window) || d.draftOffer(sess, w) != it.offer {
			return draftChanged()
		}
		q := &d.queue
		q.mu.Lock()
		defer q.mu.Unlock()
		pq := q.panes[it.Window]
		if q.closed || pq == nil || pq.watched != pty || pq.draftSince == 0 || pq.draftSince > it.Since || pq.delivering || len(pq.entries) == 0 || pq.entries[0].state != queueWaiting {
			return draftChanged()
		}
		return nil
	}, func() { pty.keptDraft.Store(kept) })
	if err != nil || n != len(keep) {
		pty.keptDraft.Store(nil)
		pty.keepingDraft.Store(false)
		if v, ok := err.(*verbError); ok {
			return nil, v
		}
		return nil, draftChanged()
	}
	d.nudgeQueued(it.Window)
	go d.restoreKeptDraft(sess, pty, kept, false)
	return map[string]any{"id": it.ID}, nil
}

// keptDraft is a draft that the agent holds while the messages are delivered.
// A live upgrade hands it to the new daemon.
type keptDraft struct {
	Window, Harness, Conv, Key string
	PID                        int
	KeyAt                      int64
}

// keptDraftSummary tells the person where the text is when tuios cannot put it
// back. Claude Code puts its own kept draft back, so this is for Codex.
const keptDraftSummary = "Your text is in the Codex cut buffer. Press Ctrl+Y in the empty prompt box."

const keptDraftNotice = "kept-draft"

func keptDraftKey(session, window string) string {
	return attentionItemKey(&AttentionItem{Kind: AttentionNotice, Session: session, Window: window, Queued: keptDraftNotice})
}

// openKeptDraft has its own key, so the next turn and the next draft notice
// leave it open. It closes when the person dismisses it or the pane closes.
func (a *attentionStore) openKeptDraft(name string, w *WindowState) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upsertLocked(AttentionItem{
		Kind: AttentionNotice, Session: name, Window: w.ID, Queued: keptDraftNotice,
		Workspace: w.Workspace, Harness: w.AgentHarness, noPush: true,
		Name:    attentionText(windowLabelOf(w), attentionMaxSummary),
		Summary: keptDraftSummary,
	})
}

func (d *Daemon) restoreKeptDraft(sess *Session, pty *PTY, kept *keptDraft, upgraded bool) {
	defer pty.keepingDraft.Store(false)
	window := kept.Window
	giveUp := func() {
		pty.keptDraft.Store(nil)
		if kept.Harness != "codex" || pty.IsExited() {
			return
		}
		if w, ok := findWindowStatePtr(sess.GetState(), window); ok && w.PTYID == pty.ID && w.AgentHarness == kept.Harness {
			d.attention.openKeptDraft(sess.Name(), w)
		}
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
		}
		w, ok := findWindowStatePtr(sess.GetState(), window)
		if !ok || pty.IsExited() || pty.humanKeyAt.Load() != kept.KeyAt || w.PTYID != pty.ID || w.AgentSessionID != kept.Conv || w.AgentHarness != kept.Harness || d.agentsOff.Load() {
			giveUp()
			return
		}
		if d.queue.count(window) > 0 || d.askTurns.busy(window) {
			continue
		}
		if upgraded && d.mailWake.on.Load() {
			// The new daemon queues the mail again after a pause.
			if sum, _ := d.agents.unannounced(sess.ID, window); sum.pending > 0 {
				continue
			}
		}
		rest := d.readPaneRest(sess, w)
		q := &d.queue
		q.mu.Lock()
		ready, _, _ := q.restLocked(rest, q.typed[window].at, time.Now())
		q.mu.Unlock()
		if !ready {
			continue
		}
		over := false
		_, release := pty.holdForDelivery()
		n, _ := pty.writeNow([]byte(kept.Key), func() *verbError {
			current, ok := findWindowStatePtr(sess.GetState(), window)
			if !ok || current.AgentStateAt != w.AgentStateAt || d.queue.count(window) > 0 || d.askTurns.busy(window) {
				return draftChanged()
			}
			pid, front := d.agentInFront(sess, *current)
			if !front || pid != kept.PID {
				return draftChanged()
			}
			why, p := d.agentInput(sess, window, inputSubmit)
			// Claude Code puts the draft back by itself after a prompt.
			over = why == mailHeldDraft && kept.Harness == "claude-code"
			if why != "" || p.protocol != "" || p.pty != pty || p.keyAt != kept.KeyAt || p.conv != kept.Conv || p.harness != kept.Harness {
				return draftChanged()
			}
			box := d.readMailBox(sess, window, pty, kept.Harness)
			if !box.Known || box.Cut || box.Draft || box.Form || box.Blocked {
				return draftChanged()
			}
			return nil
		}, func() {
			pty.keptDraft.Store(nil)
			pty.ownText.Store(0)
			pty.priorDraft.Store(nil)
		})
		release()
		if n > 0 || over {
			pty.keptDraft.Store(nil)
			return
		}
	}
}

// resumeKeptDrafts continues what the daemon before a live upgrade started.
func (d *Daemon) resumeKeptDrafts() {
	for _, sess := range d.manager.AllSessions() {
		for _, pty := range sess.allPTYs() {
			if kept := pty.keptDraft.Load(); kept != nil && pty.keepingDraft.CompareAndSwap(false, true) {
				go d.restoreKeptDraft(sess, pty, kept, true)
			}
		}
	}
}
