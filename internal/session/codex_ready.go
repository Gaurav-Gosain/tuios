package session

import (
	"strings"
	"time"
)

func codexCancelling(rows []string) bool {
	for i := len(rows) - 1; i >= 0; i-- {
		if strings.HasPrefix(rows[i], "›") || strings.HasPrefix(rows[i], "»") {
			rows = rows[:i]
			break
		}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		line := strings.TrimSpace(rows[i])
		if line == "" {
			continue
		}
		line = strings.ToLower(strings.TrimLeft(line, "•◦⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏ "))
		return strings.HasPrefix(line, "cancelling") || strings.HasPrefix(line, "canceling") || strings.HasPrefix(line, "interrupting")
	}
	return false
}

func (d *Daemon) codexReady(sess *Session, w WindowState, pty *PTY, pid int) bool {
	if w.AgentHarness != "codex" || w.PTYID != pty.ID || sess.GetPTY(pty.ID) != pty || pty.IsExited() || d.paneProtocol(w.ID) != "" || w.AgentState != AgentStateIdle && w.AgentState != AgentStateDone {
		return false
	}
	reg := d.agentMatcher.registry
	tail, shown, below := pty.tailShownBelow(reg.ScreenLines("codex"))
	v, _ := screenVerdictOn(tail, "codex", reg)
	if !v.ok || v.state != AgentStateIdle || codexCancelling(tail) {
		return false
	}
	box := reg.ReadMailBox("codex", tail, shown, below, d.activity.prompts(sess.ID, w.ID)...)
	if !box.Known || box.Blocked || box.Form || box.Draft || box.Cut {
		return false
	}
	id, front := d.agentInFront(sess, w)
	return front && id == pid
}

func (d *Daemon) waitCodexReady(sess *Session, pty *PTY, w WindowState, pid int, key string) *verbError {
	sub := d.events.subscribe(eventFilter{session: sess.Name(), sess: sess, types: map[string]bool{EventAgentState: true, EventWindowClosed: true, EventSessionClosed: true}}, defaultEventQueue)
	defer d.events.unsubscribe(sub)
	deadline := time.NewTimer(stopTurnTimeout)
	defer deadline.Stop()
	for {
		changed := pty.watchVT()
		now, _, ok := currentAgentTurn(sess, w.ID)
		if !ok || now.PTYID != pty.ID || now.AgentHarness != w.AgentHarness || now.AgentSessionID != w.AgentSessionID || pty.IsExited() || (d.paneProtocol(w.ID) == "") != (key == "") {
			return inputHeld(mailHeldGone)
		}
		if now.AgentState == AgentStateNeedsInput {
			return inputHeld(mailHeldPrompt)
		}
		var ready bool
		var recorded <-chan struct{}
		if key == "" {
			ready = d.codexReady(sess, now, pty, pid)
		} else {
			var replaced bool
			ready, replaced, recorded = d.protoTurns.watchEnd(w.ID, key, pid)
			if replaced {
				return nil
			}
			box := protocolBox(pty)
			ready = ready && box.Known && !box.Draft && !box.Form && (now.AgentState == AgentStateIdle || now.AgentState == AgentStateDone)
			if ready {
				id, front := d.agentInFront(sess, now)
				if !front || id != pid {
					return inputHeld(mailHeldGone)
				}
			}
		}
		if ready {
			select {
			case <-changed:
				continue
			default:
				return nil
			}
		}
		select {
		case <-deadline.C:
			return newVerbError(ErrVerbTimeout, "The agent did not show an empty prompt. Check the pane before you send text.")
		case <-d.ctx.Done():
			return newVerbError(ErrVerbNotReady, "The daemon stopped. Check the pane.")
		case <-changed:
		case <-recorded:
		case <-sub.ch:
		}
	}
}
