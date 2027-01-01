package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

func TestAgentQueueLabel(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.Inbox.echoes.list = []*replyEcho{{n: 1, key: "a", id: "sent", text: "Add a closing line", state: echoQueued}}
	for _, selected := range []uint64{0, 1} {
		m.Inbox.echoes.selected = selected
		for _, w := range []int{32, 37, 80} {
			lines, hits := m.threadEchoLines("a", w, 0)
			last := len(lines) - 1
			label := ansi.Strip(lines[last])
			boxes := ckLineHits(nil, hits[last], 7, 7+w, 7+w, 4)
			if len(boxes) != 3 {
				t.Fatalf("%d: %q, hits %v", w, label, boxes)
			}
			for i, btn := range echoActions {
				box := boxes[i]
				if box.action != "echo:"+btn.action+":1" || !strings.Contains(label[box.x0-7:box.x1-7], btn.label) {
					t.Errorf("%d: %q %v", w, label, box)
				}
			}
		}
	}
}

func TestQueueActionOnce(t *testing.T) {
	for _, host := range []string{"", "alpha"} {
		m, _ := replyOS(t)
		var calls int
		m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
			calls++
			if verb != "steer-agent" || p["queued_id"] != "b" || p["window"] != "w-2" || p["text"] != "second" || p["human_nonce"] != "nonce-1" || p["expect"].(map[string]any)["no_question"] != true {
				t.Fatal(verb, p)
			}
			return nil, &session.VerbCallError{Code: session.ErrVerbNotReady}
		}
		for i, word := range []string{"first", "second", "third"} {
			m.addEcho(host, "here", "w-2", "worker", "codex", word, nil, 0)
			e := m.Inbox.echoes.list[i]
			e.id, e.state = string(rune('a'+i)), echoQueued
		}
		e := m.Inbox.echoes.list[1]
		m.ProcessingRemoteKeys = true
		if cmd, _ := m.echoAction("echo:now:2"); cmd != nil {
			t.Fatal("automated send")
		}
		m.ProcessingRemoteKeys = false
		cmd, _ := m.echoAction("echo:now:2")
		if cmd == nil || !e.busy {
			t.Fatal("missing send")
		}
		if dup, _ := m.echoAction("echo:now:2"); dup != nil {
			t.Fatal("duplicate send")
		}
		stale := echoQueueMsg{gen: m.Inbox.echoes.gen, key: e.key}
		m.applyEchoAction(cmd().(echoActionMsg))
		m.applyEchoQueue(stale)
		if calls != 1 || !e.actionable() || !strings.Contains(lastNote(m), "stays in the queue") {
			t.Fatal(calls, lastNote(m))
		}
		cmd, _ = m.echoAction("echo:now:2")
		if cmd == nil {
			t.Fatal("missing retry")
		}
		m.applyEchoAction(echoActionMsg{n: 2, action: "now"})
		m.applyEchoQueue(stale)
		list := m.Inbox.echoes.list
		if len(list) != 3 || list[0].id != "a" || e.state != echoTyped || list[2].id != "c" || !list[0].actionable() || !list[2].actionable() {
			t.Fatal("changed a different message")
		}
		if again, _ := m.echoAction("echo:now:2"); again != nil {
			t.Fatal("sent a delivered reply")
		}
	}
}

func TestTheCheckWarningEndsWhenTheAgentTakesTheReply(t *testing.T) {
	for _, after := range []string{"", "waiting"} {
		m, _ := replyOS(t)
		m.addEcho("", "here", "w-2", "worker", "codex", "first", nil, 0)
		e := m.Inbox.echoes.list[0]
		e.id, e.state = "a", echoQueued
		push := func(state string) {
			var in []echoQueueEntry
			if state != "" {
				in = []echoQueueEntry{{ID: "a", By: "human", State: state, Preview: "first", Complete: true}}
			}
			m.applyEchoQueue(echoQueueMsg{gen: m.Inbox.echoes.gen, key: e.key, entries: in})
		}
		push("stalled")
		if e.state != echoTyped || e.why == "" {
			t.Fatalf("a stalled reply shows no warning: %+v", e)
		}
		push(after)
		if e.why != "" || (e.state == echoQueued) != (after == "waiting") {
			t.Fatalf("after %q the reply is in state %v and still says %q", after, e.state, e.why)
		}
	}
}

func TestQueuePreviewCannotSend(t *testing.T) {
	m, _ := replyOS(t)
	m.applyEchoQueue(echoQueueMsg{restore: true, entries: []echoQueueEntry{{ID: "one", By: "human", State: "waiting", Preview: "start..."}}})
	for _, a := range []string{"now", "edit"} {
		if cmd, _ := m.echoAction("echo:" + a + ":1"); cmd != nil || m.InboxReplyOpen() {
			t.Fatal("used an incomplete preview")
		}
	}
}

func TestUnsupportedTurnReply(t *testing.T) {
	for _, host := range []string{"", "alpha"} {
		m, _ := replyOS(t)
		m.OpenInbox("")
		if !m.openInboxReply("here", "w-2", "worker", "", false) {
			t.Fatal("reply did not open")
		}
		ed := m.Inbox.reply.editor
		ed.host, ed.harness = host, "codex"
		m.InboxReplyType("go on")
		calls := 0
		m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
			calls++
			if p["text"] != "go on" || p["expect"].(map[string]any)["no_question"] != true {
				t.Fatal(p)
			}
			if calls == 1 && verb == "steer-agent" {
				return nil, &session.VerbCallError{Code: session.ErrVerbNotReady, Hint: &session.VerbHint{Verb: "queue-prompt"}}
			}
			if calls != 2 || verb != "queue-prompt" || host != "" && p["host"] != host {
				t.Fatal(verb, p)
			}
			return json.RawMessage(`{"id":"waiting","queued":1,"position":1}`), nil
		}
		msg := m.InboxReplySendNow()().(InboxRepliedMsg)
		m.applyInboxReplied(msg)
		m.echoReplied(msg)
		if calls != 2 || msg.Now || msg.Err != nil || !strings.Contains(lastNote(m), "message is queued") || m.Inbox.echoes.list[0].id != "waiting" {
			t.Fatal(msg, lastNote(m))
		}
	}
}

func TestQueueEditChanged(t *testing.T) {
	m, _ := replyOS(t)
	m.OpenInbox("")
	if !m.openInboxReply("here", "w-2", "worker", "", false) {
		t.Fatal("reply did not open")
	}
	ed := m.Inbox.reply.editor
	ed.edit, ed.editOriginal = "same", "old"
	m.Inbox.echoes.list = []*replyEcho{{id: "same", n: 1, session: "here", window: "w-2", state: echoQueued, text: "new"}}
	if m.saveEchoEdit(ed, "replacement") != nil || !m.InboxReplyOpen() {
		t.Fatal("overwrote another edit")
	}
}

func TestTurnReplyTimeout(t *testing.T) {
	m, _ := replyOS(t)
	m.OpenInbox("")
	if !m.openInboxReply("here", "w-2", "worker", "", false) {
		t.Fatal("reply did not open")
	}
	m.InboxReplyType("go on")
	calls := 0
	m.Inbox.call = func(verb string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		calls++
		return nil, &session.VerbCallError{Code: session.ErrVerbTimeout}
	}
	msg := m.InboxReplySendNow()().(InboxRepliedMsg)
	m.echoReplied(msg)
	m.applyInboxReplied(msg)
	if retry, _ := m.echoAction("echo:retry:1"); retry != nil || calls != 1 || m.takeInboxDraft("here", "w-2") == nil || !strings.Contains(lastNote(m), "Check the pane") {
		t.Fatal(calls, lastNote(m))
	}
}
