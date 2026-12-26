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

func (d *Daemon) controlTurn(cs *connState, verb string, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		Text    string `json:"text"`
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
	} else if p.Text != "" {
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
	w, since, ok := currentAgentTurn(sess, pty.windowID)
	if !ok || w.AgentState != AgentStateWorking || w.AgentHarness == "" {
		return nil, newVerbError(ErrVerbNotReady, "The pane has no running turn. Check the agent state.")
	}
	if verb == "stop-turn" {
		if !pty.stoppingTurn.CompareAndSwap(false, true) {
			return nil, inputHeld("another stop request is pending")
		}
		defer pty.stoppingTurn.Store(false)
	}
	protocol := d.paneProtocol(w.ID)
	pid, front := d.agentInFront(sess, w)
	if !front {
		return nil, inputHeld(mailHeldGone)
	}
	if protocol != "" && protocol != agentproto.ProtocolCodex && p.Text != "" {
		return nil, newVerbError(ErrVerbNotReady, "This agent cannot take a message during a turn. Use the queue.")
	}
	turnKey := ""
	if protocol != "" {
		turnKey = d.protoTurns.controlKey(w.ID, pid, verb)
		if turnKey == "" {
			return nil, newVerbError(ErrVerbNotReady, "The pane did not report support for this request. Start a new protocol pane.")
		}
	}
	proof := mailProof{pty: pty, harness: w.AgentHarness, keyAt: pty.humanKeyAt.Load(), protocol: protocol}
	check := func(submit bool) *verbError {
		if ve := d.recheckTyping(cs, verb, sess, w.ID); ve != nil {
			return ve
		}
		if ve := d.recheckBlocked(cs, verb, sess, w.ID, false); ve != nil {
			return ve
		}
		now, activeSince, found := currentAgentTurn(sess, w.ID)
		if !found || now.PTYID != pty.ID || sess.GetPTY(pty.ID) != pty || pty.IsExited() ||
			now.AgentState != AgentStateWorking || activeSince != since || now.CompletionSeq != w.CompletionSeq || since == 0 && now.AgentStateAt != w.AgentStateAt ||
			now.AgentHarness != w.AgentHarness || now.AgentSessionID != w.AgentSessionID || d.paneProtocol(w.ID) != protocol {
			return inputHeld("the turn changed")
		}
		if id, ok := d.agentInFront(sess, now); !ok || id != pid {
			return inputHeld(mailHeldGone)
		}
		if pty.humanKeyAt.Load() != proof.keyAt || proof.keyAt > 0 && time.Since(time.Unix(0, proof.keyAt)) < queueTypingQuiet {
			return inputHeld(mailHeldTyping)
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
		switch {
		case box.Form:
			return inputHeld(mailHeldScreen)
		case box.Draft && (!submit || box.changed(proof)):
			return inputHeld(mailHeldDraft)
		case box.Cut || !box.Known && (p.Text != "" || pty.humanDraftAt.Load() > 0):
			return inputHeld(mailHeldBox)
		}
		return nil
	}
	if protocol == "" && p.Text != "" {
		ctx := withPasteGuard(context.Background(), func(bracketed bool) *verbError {
			if !bracketed {
				return inputHeld("the agent cannot take a paste")
			}
			return check(false)
		})
		ctx = withSubmitGuard(ctx, func() *verbError { return check(true) })
		_, err = submitPrompt(ctx, pty, p.Text, d.agentMatcher.registry.InputProfile(w.AgentHarness))
	} else {
		pty.deliveryHold.wait()
		data := agentproto.TurnInput(turnKey, p.Text)
		if protocol == "" {
			data = turnStopKeys(pty, w.AgentHarness)
			if len(data) == 0 {
				return nil, inputHeld("the pane shows no instruction to stop the turn")
			}
		}
		_, err = pty.writeNow(data, func() *verbError {
			if protocol == "" && string(data) != string(turnStopKeys(pty, w.AgentHarness)) {
				return inputHeld("the interrupt key changed")
			}
			return check(false)
		}, func() { d.noteTyped(pty, data) })
	}
	if err != nil {
		return nil, ptyWriteError(err)
	}
	out := map[string]any{"type": "ok", "window_id": w.ID, "action": verb}
	if verb == "stop-turn" {
		if ve := d.waitForTurnEnd(sess, pty, w, since, turnKey, pid); ve != nil {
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

func (d *Daemon) waitForTurnEnd(sess *Session, pty *PTY, w WindowState, since int64, key string, pid int) *verbError {
	deadline := time.NewTimer(stopTurnTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(40 * time.Millisecond)
	defer tick.Stop()
	for {
		if key != "" {
			turns, _ := d.protoTurns.read(w.ID)
			for _, t := range turns {
				if t.Key == key && t.reporterPID == pid && t.End != "" {
					return nil
				}
			}
		}
		now, started, ok := currentAgentTurn(sess, w.ID)
		if !ok || now.PTYID != pty.ID || now.AgentHarness != w.AgentHarness || now.AgentSessionID != w.AgentSessionID || pty.IsExited() {
			return newVerbError(ErrVerbNotReady, "The pane changed before the turn ended. Check the pane.")
		}
		if key == "" && (now.AgentState == AgentStateIdle || now.AgentState == AgentStateDone || now.CompletionSeq > w.CompletionSeq ||
			now.AgentState == AgentStateWorking && since > 0 && started > since) {
			return nil
		}
		if now.AgentState == AgentStateNeedsInput {
			return inputHeld(mailHeldPrompt)
		}
		select {
		case <-deadline.C:
			return newVerbError(ErrVerbTimeout, "The agent did not confirm the end of the turn in 4 seconds. Check the pane before you try again.")
		case <-d.ctx.Done():
			return newVerbError(ErrVerbNotReady, "The daemon stopped. Check the pane.")
		case <-tick.C:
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

func turnStopKeys(pty *PTY, harness string) []byte {
	lines, _, _ := pty.tailShownBelow(2)
	for _, line := range lines {
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "press ctrl+c twice to interrupt", "ctrl+c twice to interrupt":
			return []byte{3, 3}
		case "press esc to interrupt", "esc to interrupt":
			return []byte{27}
		}
	}
	switch harness {
	case "codex", "claude-code", "pi", "opencode":
		return []byte{27}
	}
	return nil
}
