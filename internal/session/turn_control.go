package session

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
)

func (d *Daemon) verbStopTurn(cs *connState, params json.RawMessage) (any, *verbError) {
	return d.controlTurn(cs, "stop-turn", params)
}

func (d *Daemon) verbSteerAgent(cs *connState, params json.RawMessage) (any, *verbError) {
	return d.controlTurn(cs, "steer-agent", params)
}

func unsupportedTurnReply() *verbError {
	return verbErrVerb(ErrVerbNotReady, "This agent cannot take a message during a turn. Use the queue.", "queue-prompt", "The agent received no input.")
}

func (d *Daemon) controlTurn(cs *connState, verb string, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session    string      `json:"session"`
		Window     string      `json:"window"`
		Text       string      `json:"text"`
		QueuedID   string      `json:"queued_id"`
		HumanNonce string      `json:"human_nonce"`
		Expect     *paneExpect `json:"expect"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Window == "" {
		return nil, invalidParam("window", "Specify the pane.")
	}
	if verb == "steer-agent" {
		if strings.TrimSpace(p.Text) == "" || len(p.Text) > 16384 || strings.IndexFunc(p.Text, unicode.IsControl) >= 0 {
			return nil, invalidParam("text", "Send one line of text with up to 16384 bytes. Remove control characters.")
		}
	} else if p.Text != "" || p.QueuedID != "" || p.HumanNonce != "" || p.Expect != nil {
		return nil, invalidParam("text", "Omit the text when you stop a turn.")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	pty, err := d.resolvePTYForTarget(sess, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	if p.QueuedID != "" || p.HumanNonce != "" {
		if _, human := d.humanNonceFor(p.HumanNonce, sess.ID, cs); !human {
			return nil, newVerbError(ErrVerbNotHuman, "Only the attached person can send this reply. Check the connection.")
		}
	}
	if ve := d.expectRefusal(sess, pty.windowID, p.Expect); ve != nil {
		return nil, ve
	}
	w, since, ok := currentAgentTurn(sess, pty.windowID)
	resume := ok && p.QueuedID == "" && p.Expect == nil && verb == "steer-agent" && usageLimited(w)
	if resume && !d.queueLimitEnded(sess, &w) {
		return nil, newVerbError(ErrVerbNotReady, "The usage limit or the prompt still blocks input. Check the pane.")
	}
	if !ok || !resume && w.AgentState != AgentStateWorking || w.AgentHarness == "" {
		return nil, newVerbError(ErrVerbNotReady, "The pane has no running turn. Check the agent state.")
	}
	if verb == "stop-turn" {
		if !pty.stoppingTurn.CompareAndSwap(false, true) {
			return nil, inputHeld("another stop request is pending")
		}
		defer func() {
			pty.stoppingTurn.Store(false)
			if w.AgentHarness == "codex" {
				q := &d.queue
				q.mu.Lock()
				if pq := q.panes[w.ID]; pq != nil {
					pq.checkDropped()
					go d.deliverQueued(w.ID)
				}
				q.mu.Unlock()
			}
		}()
	}
	protocol := d.paneProtocol(w.ID)
	pid, front := d.agentInFront(sess, w)
	if !front {
		return nil, inputHeld(mailHeldGone)
	}
	if protocol != "" && protocol != agentproto.ProtocolCodex && p.Text != "" {
		return nil, unsupportedTurnReply()
	}
	turnKey := ""
	if protocol != "" {
		turnKey = d.protoTurns.controlKey(w.ID, pid, verb)
		if turnKey == "" {
			if p.Text != "" {
				return nil, unsupportedTurnReply()
			}
			return nil, newVerbError(ErrVerbNotReady, "The pane did not report support for this request. Start a new protocol pane.")
		}
	}
	var turn *queuedTurn
	if p.QueuedID != "" {
		turn, verr = d.claimTurnReply(sess, w, p.QueuedID, p.Text)
		if verr != nil {
			return nil, verr
		}
		defer d.finishTurnReply(w.ID, turn)
		if why := d.queueOriginRefusal(turn.entry, sess, &w); why != "" {
			return nil, inputHeld(why)
		}
		if turn.entry.expect != nil {
			if _, ve := d.expectNow(sess, w.ID, turn.entry.expect); ve != nil {
				return nil, ve
			}
		}
		if turn.marked && !d.log.syncedBy(time.Now().Add(slowDiskWait)) {
			return nil, inputHeld(mailHeldDisk)
		}
	}
	proof := mailProof{pty: pty, harness: w.AgentHarness, keyAt: pty.humanKeyAt.Load(), protocol: protocol}
	check := func(submit bool) *verbError {
		if p.Expect != nil {
			if _, ve := d.expectNow(sess, w.ID, p.Expect); ve != nil {
				return ve
			}
		}
		if turn != nil {
			q := &d.queue
			q.mu.Lock()
			live := !q.closed && q.panes[w.ID] == turn.pane && slices.Contains(turn.pane.entries, turn.entry) && !turn.entry.disabled && !d.agentsOff.Load()
			q.mu.Unlock()
			if !live {
				return inputHeld("the queue changed")
			}
		}
		if ve := d.recheckTyping(cs, verb, sess, w.ID); ve != nil {
			return ve
		}
		if ve := d.recheckBlocked(cs, verb, sess, w.ID, false); ve != nil {
			return ve
		}
		now, activeSince, found := currentAgentTurn(sess, w.ID)
		if !found || now.PTYID != pty.ID || sess.GetPTY(pty.ID) != pty || pty.IsExited() ||
			now.AgentState != w.AgentState || activeSince != since || now.CompletionSeq != w.CompletionSeq || (resume || since == 0) && now.AgentStateAt != w.AgentStateAt ||
			now.AgentHarness != w.AgentHarness || now.AgentSessionID != w.AgentSessionID || d.paneProtocol(w.ID) != protocol {
			return inputHeld("the turn changed")
		}
		if resume && (now.AgentStateAt != w.AgentStateAt || now.AgentMessage != w.AgentMessage || !submit && !d.queueLimitEnded(sess, &now)) {
			return inputHeld("the usage limit or prompt changed")
		}
		if id, ok := d.agentInFront(sess, now); !ok || id != pid {
			return inputHeld(mailHeldGone)
		}
		if pty.humanKeyAt.Load() != proof.keyAt || proof.keyAt > 0 && time.Since(time.Unix(0, proof.keyAt)) < queueTypingQuiet {
			return inputHeld(mailHeldTyping)
		}
		if resume && (protocol != "" || d.queue.count(w.ID) != 0 || !submit && !d.queueLimitEnded(sess, &now)) {
			return inputHeld("the queue or the usage limit still blocks input")
		}
		if protocol != "" {
			if d.protoTurns.controlKey(w.ID, pid, verb) != turnKey {
				return inputHeld("the turn changed")
			}
			box := protocolBox(pty)
			if box.Form {
				return inputHeld(mailHeldScreen)
			}
			if box.Draft {
				return inputHeld(mailHeldDraft)
			}
			return nil
		}
		v, blocked := screenBlocked(pty, w.AgentHarness, d.agentMatcher.registry)
		if blocked {
			return inputHeld(mailHeldScreen)
		}
		if verb == "stop-turn" && (!v.ok || v.state != AgentStateWorking) {
			return inputHeld("the screen does not show a running turn")
		}
		if submit {
			proof.prompt = p.Text
		}
		box := d.inspectPromptBox(sess, w.ID, proof, submit)
		if submit {
			return inputHeld(proof.boxHolds(box))
		}
		switch {
		case box.Form:
			return inputHeld(mailHeldScreen)
		case box.Draft:
			return inputHeld(mailHeldDraft)
		case box.Cut || !box.Known && (p.Text != "" || pty.humanDraftAt.Load() > 0):
			return inputHeld(mailHeldBox)
		}
		return nil
	}
	var stop terminalStop
	if protocol == "" && p.Text != "" {
		ctx := withPasteGuard(context.Background(), func(bracketed bool) *verbError {
			if !bracketed {
				return unsupportedTurnReply()
			}
			ve := check(false)
			if ve == nil && turn != nil {
				turn.wrote = true
			}
			return ve
		})
		ctx = withSubmitGuard(ctx, func() *verbError { return check(true) })
		_, err = submitPromptStamped(ctx, pty, p.Text, d.agentMatcher.registry.InputProfile(w.AgentHarness), promptSubmitQuiet, d.pasteWait())
	} else if protocol == "" {
		var ve *verbError
		stop, ve = d.interruptTerminal(pty, w, func() *verbError { return check(false) })
		if ve != nil {
			return nil, ve
		}
	} else {
		pty.deliveryHold.wait()
		data := agentproto.TurnInput(turnKey, p.Text)
		_, err = pty.writeNow(data, func() *verbError { return check(false) }, func() {
			if turn != nil {
				turn.wrote = true
			}
			d.noteTyped(pty, data)
		})
	}
	if err != nil {
		return nil, ptyWriteError(err)
	}
	if turn != nil {
		turn.sent = true
	}
	out := map[string]any{"type": "ok", "window_id": w.ID, "action": verb}
	if verb == "stop-turn" {
		if ve := d.waitForTurnEnd(sess, pty, w, since, turnKey, pid, stop); ve != nil {
			return nil, ve
		}
		out["status"] = "stopped"
	}
	return out, nil
}

func currentAgentTurn(sess *Session, window string) (WindowState, int64, bool) {
	sess.stateMu.RLock()
	defer sess.stateMu.RUnlock()
	w, ok := findWindowState(sess.state, window)
	return w, sess.agentTurns[window].since, ok
}

const stopTurnTimeout = 4 * time.Second

func (d *Daemon) waitForTurnEnd(sess *Session, pty *PTY, w WindowState, since int64, key string, pid int, stop terminalStop) *verbError {
	if key != "" || w.AgentHarness == "codex" {
		return d.waitCodexReady(sess, pty, w, pid, key)
	}
	deadline := time.NewTimer(stopTurnTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	var followErr *verbError
	for {
		select {
		case <-deadline.C:
			return newVerbError(ErrVerbTimeout, "The agent did not confirm the end of the turn in 4 seconds. Check the pane before you try again.")
		case <-d.ctx.Done():
			return newVerbError(ErrVerbNotReady, "The daemon stopped. Check the pane.")
		case <-tick.C:
		}
		now, started, ok := currentAgentTurn(sess, w.ID)
		if !ok || now.PTYID != pty.ID || now.AgentHarness != w.AgentHarness || now.AgentSessionID != w.AgentSessionID || pty.IsExited() {
			return newVerbError(ErrVerbNotReady, "The pane changed before the turn ended. Check the pane.")
		}
		if now.AgentState == AgentStateIdle || now.AgentState == AgentStateDone || now.CompletionSeq > w.CompletionSeq ||
			now.AgentState == AgentStateWorking && since > 0 && started > since {
			return nil
		}
		if now.AgentState == AgentStateNeedsInput {
			return inputHeld(mailHeldPrompt)
		}
		if now.AgentStateAt == w.AgentStateAt && d.claudeStopped(sess, pty, now, stop) {
			if id, front := d.agentInFront(sess, now); !front || id != pid {
				return inputHeld(mailHeldGone)
			}
			if _, applied, _ := sess.ApplyAgentReport(w.ID, AgentReport{State: AgentStateIdle, Source: AgentSourceScreen, Harness: w.AgentHarness, interruptedAt: w.AgentStateAt}); applied {
				return nil
			}
		}
		if stop.confirmed != nil && stop.confirmed() {
			if id, front := d.agentInFront(sess, now); front && id == pid {
				return nil
			}
			return inputHeld(mailHeldGone)
		}
		if followErr != nil {
			return followErr
		}
		if stop.follow != nil {
			followErr = stop.follow()
		}
	}
}

func (p *protocolTurns) controlKey(window string, pid int, verb string) string {
	turns, _ := p.read(window)
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.End != "" {
			continue
		}
		if pid > 0 && t.reporterPID == pid && slices.Contains(t.controls, verb) {
			return t.Key
		}
		break
	}
	return ""
}
