package app

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func TestCockpitNextPromptChoices(t *testing.T) {
	for _, order := range []string{
		"listing first", "listing first with gap", "response first", "render before fetch",
		"new sequence", "late old read", "late retry", "old screen",
		"partial", "empty", "options only", "partial menu",
	} {
		t.Run(order, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { checkNextPrompt(t, order) })
		})
	}
}

func checkNextPrompt(t *testing.T, order string) {
	m := crewMapOS(t, 120, 36, crewStar(4))
	m.crewShow(false)
	m.Windows[1].CustomName, m.Windows[1].AgentHarness = "colors", "antigravity"
	if order == "render before fetch" {
		m.Windows = m.Windows[1:2]
	}
	now := time.Now().UnixNano()
	first := item("old", session.AttentionApproval, "s", "agent-1", "Approval", now)
	first.Name = "colors"
	next := first
	next.ID, next.Seq, next.Since = "next", first.Seq+1, now+1
	switch order {
	case "render before fetch":
		next.Summary = "approval: Create file ~/sample.txt +1"
	case "new sequence", "late old read", "late retry":
		next.ID = first.ID
	}
	other := item("other", session.AttentionApproval, "s", "agent-2", "Other", now-1)
	old := claudePeek("edit")
	old.Session, old.Window, old.Harness, old.Detail = first.Session, first.Window, "antigravity", []string{"Pending edit"}
	create := old
	create.PromptID, create.Detail = "create", []string{"Create file"}
	create.Actions = []string{"approve", "deny"}
	f := &fakeDaemon{peeks: []session.PromptPeek{old}}
	f.respond = func(params map[string]any) (json.RawMessage, error) {
		if params["prompt_id"] != old.PromptID {
			t.Fatalf("answered %v", params)
		}
		return json.Marshal(session.PromptResponse{PromptID: old.PromptID, Sent: "1", SettledBy: "prompt"})
	}
	m.SetInboxVerbCaller(f.call, func() string { return "nonce" })
	list := func(items ...session.AttentionItem) tea.Cmd {
		return m.handleInboxWatch(inboxWatchMsg{msg: InboxSnapshotMsg{Items: append([]session.AttentionItem{other}, items...)}})
	}
	check := func(ready bool) {
		t.Helper()
		frame := crewFrame(m)
		if strings.Contains(frame, "Allow in this chat") || strings.Contains(frame, "Pending edit") {
			t.Fatalf("the old choices returned\n%s", frame)
		}
		if !ready {
			return
		}
		pk := m.inboxPanePrompt(next)
		if m.Inbox.SelectedID != next.ID || pk == nil || pk.PromptID != create.PromptID ||
			!strings.Contains(frame, "Create file") || !strings.Contains(frame, "Allow once") {
			t.Fatalf("selected %q, missing choices for %q\n%s", m.Inbox.SelectedID, next.ID, frame)
		}
	}
	read := func(cmd tea.Cmd) InboxQuestionPeekMsg {
		t.Helper()
		if cmd == nil {
			t.Fatalf("no prompt read for %q\n%s", m.Inbox.SelectedID, crewFrame(m))
		}
		msg := cmd().(InboxQuestionPeekMsg)
		if got := f.calls[len(f.calls)-1].params["window"]; got != first.Window {
			t.Fatalf("read %v instead of %s\n%s", got, first.Window, crewFrame(m))
		}
		return msg
	}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{other, first}})
	m.OpenInboxOn(first.ID)
	m.CockpitSync()
	m.applyInboxQuestionPeek(read(m.InboxQuestionFetch()))
	if !strings.Contains(crewFrame(m), "Allow in this chat") {
		t.Fatal("missing choices for the first prompt")
	}
	settleShown(m)
	cmd, ok := m.CockpitAnswerLetter("a")
	if !ok || cmd == nil {
		t.Fatal("could not answer the first prompt")
	}
	reply := cmd().(InboxRespondedMsg)
	var fetch, retry tea.Cmd
	var late InboxQuestionPeekMsg
	switch order {
	case "listing first", "listing first with gap":
		if order == "listing first with gap" {
			list()
			m.renderInbox()
		}
		list(next)
		m.renderInbox()
		fetch = m.applyInboxResponded(reply)
	default:
		if order == "late retry" {
			f.peeks = []session.PromptPeek{{}}
		}
		late = read(m.applyInboxResponded(reply))
		if order != "late old read" {
			retry = m.applyInboxQuestionPeek(late)
		}
		if order == "render before fetch" {
			m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{next}})
			m.renderInbox()
			fetch = m.InboxQuestionFetch()
		} else {
			fetch = list(next)
		}
	}
	check(false)
	if order == "late old read" {
		m.applyInboxQuestionPeek(late)
		check(false)
	}
	f.peeks = []session.PromptPeek{create}
	switch order {
	case "old screen":
		f.peeks = []session.PromptPeek{old, create}
	case "empty", "late retry":
		f.peeks = []session.PromptPeek{{}, create}
	case "partial", "options only", "partial menu":
		drawing := create
		drawing.Partial = order != "options only"
		if order != "partial menu" {
			drawing.Actions, drawing.Detail = nil, nil
		}
		f.peeks = []session.PromptPeek{drawing, create}
	}
	if len(f.peeks) > 1 {
		again := m.applyInboxQuestionPeek(read(fetch))
		check(false)
		if again == nil {
			t.Fatal("did not schedule another read")
		}
		if order == "late retry" {
			if retry == nil || m.applyInboxQuestionRetry(retry().(inboxQuestionRetryMsg)) != nil {
				t.Fatal("a retry for the old sequence must expire")
			}
		}
		fetch = m.applyInboxQuestionRetry(again().(inboxQuestionRetryMsg))
	}
	if m.applyInboxQuestionPeek(read(fetch)) != nil {
		t.Fatal("scheduled another read for a complete prompt")
	}
	check(true)
	if order == "late old read" {
		m.applyInboxQuestionPeek(late)
		check(true)
	}
}

func TestInboxReadAfterReselect(t *testing.T) {
	f := &fakeDaemon{peeks: []session.PromptPeek{claudePeek("old"), claudePeek("new")}}
	m := peekOS(t, f)
	first, _ := m.inboxSelected()
	fetch := m.InboxQuestionFetch()
	if fetch == nil {
		t.Fatal("no initial read")
	}
	late := fetch().(InboxQuestionPeekMsg)
	other := item("other", first.Kind, first.Session, "w-3", "Other", first.Since+1)
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{first, other}})
	m.OpenInboxOn(other.ID)
	if m.InboxQuestionFetch() == nil {
		t.Fatal("no read for the other pane")
	}
	m.OpenInboxOn(first.ID)
	current := m.InboxQuestionFetch()
	if current == nil {
		t.Fatal("did not read the selected prompt")
	}
	m.applyInboxQuestionPeek(late)
	if pk := m.inboxPanePrompt(first); pk != nil {
		t.Fatalf("accepted an old read for %q", pk.PromptID)
	}
	m.applyInboxQuestionPeek(current().(InboxQuestionPeekMsg))
	if pk := m.inboxPanePrompt(first); pk == nil || pk.PromptID != "new" {
		t.Fatal("missing new prompt")
	}
}
