package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

type farMachine struct {
	allow  []string
	status string
	calls  []fakeCall
}

func (f *farMachine) call(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	f.calls = append(f.calls, fakeCall{verb, params})
	switch verb {
	case "hello":
		return json.Marshal(map[string]any{"link_allow": f.allow, "link_table": "[hosts.laptop]", "link_name": "laptop"})
	case "request-access":
		return json.Marshal(map[string]any{"status": f.status, "question_id": "once"})
	case "answer-ask":
		return json.Marshal(map[string]any{"answer": params["answer"], "applied": true})
	case "remove-access":
		return json.Marshal(map[string]any{})
	}
	return nil, &session.VerbCallError{Code: session.ErrVerbUnknownVerb, Message: verb}
}

func (f *farMachine) sent(verb string) []fakeCall {
	return slices.DeleteFunc(slices.Clone(f.calls), func(c fakeCall) bool { return c.verb != verb })
}

func thereOS(t *testing.T, f *farMachine, items ...session.AttentionItem) *OS {
	t.Helper()
	for i := range items {
		items[i].Host = "alpha"
	}
	m := inboxOS(t, zeroSettle())
	m.SetInboxVerbCaller(f.call, func() string { return "nonce-1" })
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: items})
	m.OpenInbox("")
	settleThere(t, m, m.InboxRightsFetch())
	_, _, _ = m.renderInbox()
	settleShown(m)
	return m
}

func settleThere(t *testing.T, m *OS, cmd tea.Cmd) {
	t.Helper()
	for cmd != nil {
		switch msg := cmd().(type) {
		case inboxThereMsg:
			cmd = msg(m)
		case InboxAskAnsweredMsg:
			m.applyInboxAskAnswered(msg)
			cmd = nil
		default:
			t.Fatalf("unexpected message %T", msg)
		}
	}
}

func inboxText(m *OS) string {
	out, _, _ := m.renderInbox()
	return strings.Join(strings.Fields(ansi.Strip(out)), " ")
}

// TestAnAnswerWaitsForTheYes: the first answer to an agent on another machine
// is kept until the person says Yes there. Then it goes by itself, and it goes
// nowhere when the question changed, when ten minutes passed, or after a No.
//
// Negative control: with keepAnswer always false, the first press sends
// answer-ask to a machine that refuses it.
func TestAnAnswerWaitsForTheYes(t *testing.T) {
	press := func(t *testing.T) (*farMachine, *OS) {
		t.Helper()
		f := &farMachine{allow: []string{"list"}, status: session.AccessOpen}
		m := thereOS(t, f, askItem("1", "work", "w-9", "Publish now", "Wait"))
		if text := inboxText(m); !strings.Contains(text, "The first time, alpha asks you") || m.inboxCounts("").Blocked != 1 {
			t.Fatalf("a question that waits for the first Yes shows:\n%s", text)
		}
		settleThere(t, m, m.InboxNumber(1))
		if text := inboxText(m); len(f.sent("answer-ask"))+len(f.sent("request-access")) != 0 || !strings.Contains(text, "Your answer: Publish now") {
			t.Fatalf("after the press the calls are %v and the card shows:\n%s", f.calls, text)
		}
		return f, m
	}
	said := func(m *OS, f *farMachine) {
		f.allow = append(f.allow, config.LinkAllowRespond)
		m.staleRights()
		settleThere(t, m, m.InboxRightsFetch())
	}
	t.Run("yes", func(t *testing.T) {
		f, m := press(t)
		settleThere(t, m, m.InboxConfirmKey("enter"))
		asks := f.sent("request-access")
		if len(asks) != 1 || asks[0].params["access"] != config.LinkAllowRespond || len(f.sent("answer-ask")) != 0 {
			t.Fatalf("enter sent %v", f.calls)
		}
		if text := inboxText(m); !strings.Contains(text, "Your answer waits: Publish now.") {
			t.Errorf("the card does not say that the answer waits:\n%s", text)
		}
		said(m, f)
		got := f.sent("answer-ask")
		if len(got) != 1 || got[0].params["answer"] != "Publish now" || lastNote(m) != "alpha got your answer: Publish now" {
			t.Fatalf("after Yes the answers are %v and the toast is %q", got, lastNote(m))
		}
		said(m, f)
		if n := len(f.sent("answer-ask")); n != 1 {
			t.Errorf("the answer went %d times", n)
		}
	})
	t.Run("another key", func(t *testing.T) {
		f, m := press(t)
		settleThere(t, m, m.InboxConfirmKey("esc"))
		said(m, f)
		if n := len(f.sent("answer-ask")) + len(f.sent("request-access")); n != 0 {
			t.Errorf("esc sent %v", f.calls)
		}
	})
	t.Run("the question changed", func(t *testing.T) {
		f, m := press(t)
		settleThere(t, m, m.InboxConfirmKey("enter"))
		m.Inbox.Items[0].Summary = "Delete the site?"
		said(m, f)
		if len(f.sent("answer-ask")) != 0 {
			t.Error("the answer went to another question")
		}
	})
	t.Run("ten minutes", func(t *testing.T) {
		f, m := press(t)
		settleThere(t, m, m.InboxConfirmKey("enter"))
		m.Inbox.approvals.kept.at = time.Now().Add(-inboxKeepFor - time.Second)
		said(m, f)
		if len(f.sent("answer-ask")) != 0 {
			t.Error("an answer that is too old was sent")
		}
	})
	t.Run("no", func(t *testing.T) {
		f, m := press(t)
		f.status = session.AccessRefused
		settleThere(t, m, m.InboxConfirmKey("enter"))
		text := inboxText(m)
		if !strings.Contains(text, "You said No on alpha") || m.inboxCounts("").Blocked != 0 {
			t.Errorf("after No the card shows:\n%s", text)
		}
		settleThere(t, m, m.InboxNumber(1))
		if m.InboxConfirmOpen() || m.InboxDismiss() != nil || len(f.sent("answer-ask")) != 0 {
			t.Error("a question that this machine may not answer still takes a key")
		}
	})
}

// TestAnAccessThatWasTakenBackShowsAtOnce: the client asks again what it may do
// when a new question comes and when the line about its access goes, so the
// card is right before a press.
//
// Negative control: without staleRights for a closed line, the card still
// takes an answer that the machine refuses.
func TestAnAccessThatWasTakenBackShowsAtOnce(t *testing.T) {
	f := &farMachine{allow: []string{"list", config.LinkAllowRespond}}
	m := thereOS(t, f, askItem("1", "work", "w-9", "yes", "no"))
	if m.inboxRight(&m.Inbox.Items[0]) != rightHeld {
		t.Fatal("a machine that may answer reads as one that may not")
	}
	f.allow = []string{"list"}
	line := item("2", session.AttentionFinished, "", "", "laptop may answer agents here since 15:04.", 1)
	line.Host, line.Given = "alpha", &session.AccessGiven{ID: "x", Machine: "laptop"}
	m.applyInboxEvents(InboxEventsMsg{Events: []InboxEvent{{Action: session.AttentionClosed, Item: &line}}})
	settleThere(t, m, m.InboxRightsFetch())
	if m.inboxRight(&m.Inbox.Items[0]) != rightAsks {
		t.Error("after Undo there, the card still takes an answer")
	}
	f.allow = append(f.allow, config.LinkAllowRespond)
	next := askItem("3", "work", "w-9", "yes", "no")
	next.Host = "alpha"
	m.applyInboxEvents(opened(next))
	settleThere(t, m, m.InboxRightsFetch())
	if m.inboxRight(&next) != rightHeld {
		t.Error("a new question shows an old answer about the access")
	}
}

// TestOnlyTheKeyboardKeepsAnAnswer: a key that send-keys typed starts no
// question on the other machine.
func TestOnlyTheKeyboardKeepsAnAnswer(t *testing.T) {
	f := &farMachine{allow: []string{"list"}, status: session.AccessOpen}
	m := thereOS(t, f, askItem("1", "work", "w-9", "yes", "no"))
	m.ProcessingRemoteKeys = true
	settleThere(t, m, numberEnter(m, 1))
	if m.Inbox.approvals.kept != nil || len(f.sent("request-access")) != 0 {
		t.Errorf("a typed key kept an answer, or sent %v", f.calls)
	}
}

// TestTheQuestionDoesNotOpenInAPane: a client that runs in a pane does not
// start the question of another machine over ssh. A client outside every pane
// does.
//
// Negative control: without clientInPane in thereHost, both open it.
func TestTheQuestionDoesNotOpenInAPane(t *testing.T) {
	f := &farMachine{allow: []string{"list"}, status: session.AccessOpen}
	m := thereOS(t, f, askItem("1", "work", "w-9", "yes", "no"))
	m.DaemonClient = &session.TUIClient{}
	m.UserConfig = &config.UserConfig{Hosts: map[string]config.HostConfig{"alpha": {Addr: "me@alpha"}, "beta": {Addr: "me@beta", Transport: federation.TransportTRP}}}
	it := m.Inbox.Items[0]
	t.Setenv(envvars.PaneID, "")
	t.Setenv(envvars.WindowID, "")
	if !m.opensThere(&it) || m.openYes(&it, "once") == nil {
		t.Error("a client outside every pane does not open the question")
	}
	if m.openYes(&it, "") != nil {
		t.Error("the question opens with no id")
	}
	far := it
	far.Host = "beta"
	if m.opensThere(&far) {
		t.Error("the question opens on a machine with no ssh")
	}
	for _, name := range []string{envvars.PaneID, envvars.WindowID} {
		t.Setenv(envvars.PaneID, "")
		t.Setenv(envvars.WindowID, "")
		t.Setenv(name, "7f3c")
		if m.opensThere(&it) || m.openYes(&it, "once") != nil {
			t.Errorf("a client with %s set opens the question", name)
		}
	}
}

// TestAQuestionForAnotherMachineIsApart: what only a tuios on another machine
// can answer is not counted with what needs the person here, and the machine's
// own request for access does not show at all.
//
// Negative control: without inboxThere in inboxCounts, the count is 1.
func TestAQuestionForAnotherMachineIsApart(t *testing.T) {
	ask := func(id, machine string) session.AttentionItem {
		it := askItem(id, "", "", "No", "Yes")
		it.Access = &session.AccessAsk{Kind: session.AccessMachine, Access: config.LinkAllowRespond, Machine: machine}
		return it
	}
	f := &farMachine{allow: []string{"list"}}
	m := thereOS(t, f, ask("1", "desk"), ask("2", "laptop"))
	if n := m.inboxCounts("").Blocked; n != 0 {
		t.Errorf("%d items count as needing the person here", n)
	}
	if n, where := m.thereItems(); n != 1 || where != "alpha" {
		t.Errorf("%d items wait on %q, want 1 on alpha", n, where)
	}
	if text := inboxText(m); !strings.Contains(text, "Answer on alpha") || !strings.Contains(text, "Only a tuios on alpha can answer this.") {
		t.Errorf("the agents view shows:\n%s", text)
	}
}

// TestUndoTakesBackWhatTheLineNames: 1 on the line that says which machine may
// answer removes that access, and send-keys cannot.
func TestUndoTakesBackWhatTheLineNames(t *testing.T) {
	f := &farMachine{}
	line := item("1", session.AttentionFinished, "", "", "laptop may answer agents here since 15:04.", time.Now().UnixNano())
	line.Given = &session.AccessGiven{ID: "machine:respond:laptop", Machine: "laptop", Access: config.LinkAllowRespond}
	m := inboxOS(t, zeroSettle())
	m.SetInboxVerbCaller(f.call, func() string { return "nonce-1" })
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{line}})
	m.OpenInbox("")
	text := inboxText(m)
	if !strings.Contains(text, "Undo") {
		t.Errorf("the line has no Undo:\n%s", text)
	}
	if !strings.Contains(text, "Access you gave") || strings.Contains(text, "Ready for review") {
		t.Errorf("the line is not in a group of its own:\n%s", text)
	}
	for _, region := range []ckRegion{ckRegionList, ckRegionFocus} {
		m.Inbox.ck.region = region
		var words []string
		for _, h := range m.cockpitHints(time.Now()) {
			words = append(words, h.Label)
		}
		if !slices.Contains(words, "undo") || !slices.Contains(words, "dismiss") || slices.Contains(words, "open pane") || slices.Contains(words, "reply") {
			t.Errorf("the keys of the line in %s are %q", ckRegionNames[region], words)
		}
	}
	m.InboxActivate()
	m.InboxReply()
	if !m.ShowInbox || m.InboxReplyOpen() {
		t.Error("enter or r on the line closes the view or opens a reply")
	}
	m.ProcessingRemoteKeys = true
	settleThere(t, m, m.InboxNumber(1))
	if len(f.calls) != 0 {
		t.Fatalf("a typed key sent %v", f.calls)
	}
	m.ProcessingRemoteKeys = false
	settleThere(t, m, m.InboxNumber(1))
	got := f.sent("remove-access")
	if len(got) != 1 || got[0].params["id"] != line.Given.ID || got[0].params["human_nonce"] != "nonce-1" {
		t.Errorf("Undo sent %v", f.calls)
	}
}
