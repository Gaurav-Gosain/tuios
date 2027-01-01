package app

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func replyEnterQueues(state string) bool { return state == "working" }

// InboxReplySendNow sends a reply during a turn. It queues the text only
// when the agent explicitly reports that it cannot take the message.
func (m *OS) InboxReplySendNow() tea.Cmd {
	ed := m.Inbox.reply.editor
	if ed == nil {
		return nil
	}
	if ed.edit != "" {
		ed.comp.SetInfo("Press Enter to save the change. Press Esc to cancel.")
		return nil
	}
	if len(ed.targets) > 0 {
		return m.InboxReplySend()
	}
	if ed.comp.Empty() {
		ed.comp.SetInfo("The reply is empty. Type a message to send it.")
		return nil
	}
	if ed.comp.Automated() || m.ProcessingRemoteKeys {
		return m.InboxReplySend()
	}
	if n, _ := ed.comp.Images(); n > 0 {
		ed.comp.SetNotice("Send now takes no images. Press enter to queue the reply.")
		return nil
	}
	if e, ok := m.cockpitAgent(); ok && e.Host == ed.host && e.SessionID == ed.session && e.WindowID == ed.window && (e.State == "needs_input" || e.DraftHeld) {
		ed.comp.SetNotice(heldReply(e))
		return nil
	}
	if state, seq, _, ok := m.railPane(ed.session, ed.window); ed.host == "" && ok {
		if drawn, _ := m.railAgentState(ed.window, state, seq); drawn == "needs_input" {
			ed.comp.SetNotice(ed.who + " is waiting on a prompt. Answer it first (" + m.inboxKeyOr(config.ActionInboxPeek, "space") + " to peek).")
			return nil
		}
	}
	parts, ok := ed.comp.SubmitParts()
	if !ok {
		return nil
	}
	text := composer.JoinParts(trimReplyParts(parts))
	if len(text) > inboxReplyMax {
		ed.comp.SetNotice("The message is larger than 16 KB. Make it shorter to send.")
		return nil
	}
	if strings.ContainsAny(text, "\r\n\t") {
		ed.comp.SetNotice("Send now takes one line. Press Enter to queue the message.")
		return nil
	}
	nonce := m.inboxNonce()
	if nonce == "" {
		ed.comp.SetNotice(m.noNonceText())
		return nil
	}
	m.Inbox.reply.editor = nil
	m.Inbox.ck.img = nil
	if ed.closeAfter {
		m.CloseInbox()
	}
	st := &m.Inbox.reply
	if st.sending == nil {
		st.sending = make(map[uint64]*composer.Model)
	}
	st.sendSeq++
	st.sending[st.sendSeq] = ed.comp
	m.addEcho(ed.host, ed.session, ed.window, ed.who, ed.harness, text, nil, st.sendSeq)
	call := m.callerOn(ed.host)
	queue := m.queueCaller(ed.host)
	params := turnParams(ed.session, ed.window, ed.harness, text, nonce)
	msg := InboxRepliedMsg{Session: ed.session, Window: ed.window, Who: ed.who, Text: text, Send: st.sendSeq, Now: true}
	return func() tea.Msg {
		_, msg.Err = call("steer-agent", params, inboxReplyTimeout)
		if v, ok := errors.AsType[*session.VerbCallError](msg.Err); ok && v.Code == session.ErrVerbNotReady && v.Hint != nil && v.Hint.Verb == "queue-prompt" {
			params := turnParams(ed.session, ed.window, ed.harness, text, nonce)
			if ed.host != "" {
				params["host"] = ed.host
			}
			msg.Now, msg.Waited = false, true
			return msg.queueResult(queue("queue-prompt", params, inboxReplyTimeout))
		}
		return msg
	}
}

func turnParams(sess, window, harness, text, nonce string) map[string]any {
	expect := sawAgent(harness)
	expect["no_question"] = true
	return map[string]any{"session": sess, "window": window, "text": text, "expect": expect, "human_nonce": nonce}
}

func heldReply(e sidebarAgentEntry) string {
	if e.State == "needs_input" {
		return "The agent asks a question. Answer it first."
	}
	return "The pane contains a draft. Clear it first."
}
