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
	}, nil)
	if err != nil || n != len(keep) {
		pty.keepingDraft.Store(false)
		if v, ok := err.(*verbError); ok {
			return nil, v
		}
		return nil, draftChanged()
	}
	d.nudgeQueued(it.Window)
	go d.restoreKeptDraft(sess, pty, it, restore)
	return map[string]any{"id": it.ID}, nil
}

func (d *Daemon) restoreKeptDraft(sess *Session, pty *PTY, it AttentionItem, key string) {
	defer pty.keepingDraft.Store(false)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
		}
		w, ok := findWindowStatePtr(sess.GetState(), it.Window)
		if !ok || pty.IsExited() || pty.humanKeyAt.Load() != it.offer.keyAt || w.PTYID != it.offer.ptyID || w.AgentSessionID != it.offer.conv || w.AgentHarness != it.Harness || d.agentsOff.Load() {
			return
		}
		if d.queue.count(it.Window) > 0 || d.askTurns.busy(it.Window) {
			continue
		}
		rest := d.readPaneRest(sess, w)
		q := &d.queue
		q.mu.Lock()
		ready, _, _ := q.restLocked(rest, q.typed[it.Window].at, time.Now())
		q.mu.Unlock()
		if !ready {
			continue
		}
		_, release := pty.holdForDelivery()
		_, _ = pty.writeNow([]byte(key), func() *verbError {
			current, ok := findWindowStatePtr(sess.GetState(), it.Window)
			if !ok || current.AgentStateAt != w.AgentStateAt || d.queue.count(it.Window) > 0 || d.askTurns.busy(it.Window) {
				return draftChanged()
			}
			pid, front := d.agentInFront(sess, *current)
			if !front || pid != it.offer.pid {
				return draftChanged()
			}
			why, p := d.agentInput(sess, it.Window, inputSubmit)
			if why != "" || p.protocol != "" || p.pty != pty || p.keyAt != it.offer.keyAt || p.conv != it.offer.conv || p.harness != it.Harness {
				return draftChanged()
			}
			box := d.readMailBox(sess, it.Window, pty, it.Harness)
			if !box.Known || box.Cut || box.Draft || box.Form || box.Blocked {
				return draftChanged()
			}
			return nil
		}, func() {
			pty.ownText.Store(0)
			pty.priorDraft.Store(nil)
		})
		release()
		return
	}
}
