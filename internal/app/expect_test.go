package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestActsOnWhatThePersonSaw: a reply goes with the agent that the person saw.
// When another agent is in the pane, the draft comes back and the notice says
// why. A daemon without expect cannot send a correction.
func TestActsOnWhatThePersonSaw(t *testing.T) {
	for name, c := range map[string]struct {
		refuse error
		calls  int
		notice string
	}{
		"same agent":     {calls: 1},
		"another agent":  {&session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: "another agent is in the pane now", Hint: &session.VerbHint{Param: "expect.harness"}}, 1, "The agent in the pane of worker changed."},
		"a shell":        {&session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: "the pane shows a shell prompt", Hint: &session.VerbHint{Param: "expect.harness"}}, 1, "The pane of worker shows a shell prompt."},
		"a question":     {&session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: "the agent asks a question now", Hint: &session.VerbHint{Param: "expect.no_question"}}, 1, "worker asks a question now."},
		"an old machine": {&session.VerbCallError{Code: session.ErrVerbInvalidParams, Message: "verb steer-agent has no parameter expect"}, 1, "Update tuios."},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := replyOS(t)
			var seen []map[string]any
			m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				sent := map[string]any{"verb": verb}
				for k, v := range p {
					sent[k] = v
				}
				seen = append(seen, sent)
				if _, has := p["expect"]; has && c.refuse != nil {
					return nil, c.refuse
				}
				return json.RawMessage("{}"), nil
			}
			m.OpenInbox("")
			if !m.openInboxReply("here", "w-2", "worker", "", false) {
				t.Fatal("reply did not open")
			}
			m.Inbox.reply.editor.harness = "codex"
			m.InboxReplyType("go on")
			msg := m.InboxReplySendNow()().(InboxRepliedMsg)
			m.applyInboxReplied(msg)
			if len(seen) != c.calls {
				t.Fatalf("%d calls, want %d: %v", len(seen), c.calls, seen)
			}
			expect, _ := seen[0]["expect"].(map[string]any)
			if expect["harness"] != "codex" || expect["no_question"] != true {
				t.Fatalf("the reply says it saw %v", expect)
			}
			draft := m.takeInboxDraft("here", "w-2")
			if c.notice == "" {
				if draft != nil || msg.Err != nil {
					t.Fatalf("the reply did not go: %v", msg.Err)
				}
				return
			}
			if draft == nil || draft.Text() != "go on" {
				t.Fatal("the draft is lost")
			}
			last := m.Notifications[len(m.Notifications)-1].Message
			if !strings.Contains(last, c.notice) {
				t.Fatalf("the notice says %q", last)
			}
		})
	}
}

func TestExpectRestNotice(t *testing.T) {
	for message, word := range map[string]string{
		"the state of the agent is unknown":             "unknown",
		"the agent reported an error":                   "error",
		"the agent reached a limit":                     "limit",
		"the agent asks a question now":                 "question",
		"the agent works now":                           "busy",
		"tuios cannot identify the program in the pane": "cannot",
	} {
		got := paneChanged("worker", &session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: message, Hint: &session.VerbHint{Param: "expect.at_rest"}})
		if !strings.Contains(got, word) {
			t.Errorf("%q: got %q, want %q", message, got, word)
		}
	}
}

func TestExpectInboxAfterClose(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	failure := item("1", session.AttentionNotice, "here", "closed-pane", "The message from worker did not reach the agent because the pane closed.", 1)
	failure.Queued = "q1"
	held := item("2", session.AttentionNotice, "here", failure.Window, session.DraftHeldSummary, 2)
	m.applyInboxEvents(opened(failure, held))
	m.applyInboxEvents(InboxEventsMsg{Events: []InboxEvent{{Action: session.AttentionClosed, Item: &held}}})
	m.OpenInbox("")
	got, ok := m.inboxSelected()
	if !ok || got.Queued != failure.Queued || got.Summary != failure.Summary {
		t.Fatalf("the Inbox lost the failure after the pane closed: %+v", got)
	}
}
