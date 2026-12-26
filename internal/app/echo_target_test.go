package app

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestExpectEchoRetry(t *testing.T) {
	for _, kind := range []string{"send now", "queue"} {
		t.Run(kind, func(t *testing.T) {
			m, _ := replyOS(t)
			var calls []string
			m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
				x, _ := p["expect"].(map[string]any)
				if x["harness"] != "codex" {
					t.Errorf("%s lost the original agent: %v", verb, x)
				}
				calls = append(calls, verb)
				return nil, &session.VerbCallError{Code: session.ErrVerbConditionFailed, Message: "another agent is in the pane now", Hint: &session.VerbHint{Param: "expect.harness"}}
			}
			m.OpenInbox("")
			if !m.openInboxReply("here", "w-2", "worker", "", false) {
				t.Fatal("reply did not open")
			}
			m.Inbox.reply.editor.harness = "codex"
			m.InboxReplyType("still for codex")
			m.Windows[1].AgentHarness = "claude-code"
			send := m.InboxReplySend
			if kind == "send now" {
				send = m.InboxReplySendNow
			}
			msg := send()().(InboxRepliedMsg)
			m.echoReplied(msg)
			m.applyInboxReplied(msg)
			e := m.Inbox.echoes.list[0]
			if e.state != echoFailed {
				t.Fatalf("echo state %v", e.state)
			}
			retry, ok := m.echoAction("echo:retry:" + strconv.FormatUint(e.n, 10))
			if !ok || retry == nil {
				t.Fatal("the failed reply offered no retry")
			}
			retry()
			if len(calls) != 2 || calls[1] != "queue-prompt" {
				t.Fatalf("calls: %v", calls)
			}
		})
	}
}
