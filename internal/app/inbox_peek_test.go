package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/charmbracelet/x/ansi"
)

type fakeDaemon struct {
	peeks   []session.PromptPeek
	respond func(params map[string]any) (json.RawMessage, error)
	calls   []fakeCall
}

type fakeCall struct {
	verb   string
	params map[string]any
}

func (f *fakeDaemon) call(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	f.calls = append(f.calls, fakeCall{verb, params})
	switch verb {
	case "peek-prompt":
		pk := f.peeks[0]
		if len(f.peeks) > 1 {
			f.peeks = f.peeks[1:]
		}
		return json.Marshal(pk)
	case "respond":
		return f.respond(params)
	}
	return nil, &session.VerbCallError{Code: session.ErrVerbUnknownVerb, Message: verb}
}

func (f *fakeDaemon) count(verb string) int {
	n := 0
	for _, c := range f.calls {
		if c.verb == verb {
			n++
		}
	}
	return n
}

func claudePeek(id string) session.PromptPeek {
	return session.PromptPeek{
		Session: "here", Window: "w-2", Harness: "claude-code", State: "needs_input",
		StateAt: time.Now().Add(-2 * time.Minute).UnixNano(), Blocked: true, Found: true, Answerable: true,
		Kind: harness.PromptKindApproval, PromptID: id,
		Lines:   []string{" Bash command", "   rm -rf build", " Do you want to proceed?", " > 1. Yes", "   2. Yes, and don't ask again", "   3. No (esc)"},
		Options: []harness.Option{{N: 1, Label: "Yes"}, {N: 2, Label: "Yes, and don't ask again"}, {N: 3, Label: "No (esc)"}},
		Actions: []string{"approve", "approve_always", "deny", "choose"},
	}
}

func peekOS(t *testing.T, f *fakeDaemon) *OS {
	t.Helper()
	m := inboxOS(t, zeroSettle())
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{
		item("7", session.AttentionApproval, "here", "w-2", "Bash: rm -rf build", time.Now().Add(-2*time.Minute).UnixNano()),
	}})
	m.OpenInbox("")
	m.SetInboxVerbCaller(f.call, func() string { return "nonce-1" })
	return m
}

func run(t *testing.T, m *OS, cmd tea.Cmd) {
	t.Helper()
	for cmd != nil {
		switch msg := cmd().(type) {
		case InboxPeekMsg:
			m.applyInboxPeek(msg)
			m.renderInbox()
			cmd = nil
		case InboxRespondedMsg:
			cmd = m.applyInboxResponded(msg)
		default:
			t.Fatalf("unexpected message %T", msg)
		}
	}
}

// TestInboxPeekApproveSendsTheNonceAndPromptID: a approves with the prompt_id
// the peek read and this client's attach nonce, and a landed answer closes the
// peek and says where the pane went.
func TestInboxPeekApproveSendsTheNonceAndPromptID(t *testing.T) {
	f := &fakeDaemon{peeks: []session.PromptPeek{claudePeek("p1")}}
	f.respond = func(map[string]any) (json.RawMessage, error) {
		return json.Marshal(session.PromptResponse{Sent: "1", SettledBy: "state", State: "working"})
	}
	m := peekOS(t, f)
	run(t, m, m.InboxPeek())
	run(t, m, m.InboxAnswer(harness.ActionApprove, ""))
	if f.count("respond") != 1 {
		t.Fatalf("respond was called %d times", f.count("respond"))
	}
	p := f.calls[len(f.calls)-1].params
	if p["action"] != "approve" || p["prompt_id"] != "p1" || p["human_nonce"] != "nonce-1" || p["window"] != "w-2" {
		t.Errorf("respond params %v", p)
	}
	if m.InboxPeeking() {
		t.Error("the peek stayed open after the answer landed")
	}
	if n := len(m.Notifications); n == 0 || !strings.Contains(m.Notifications[n-1].Message, "working") {
		t.Errorf("no toast says where the pane went: %+v", m.Notifications)
	}
}

// TestInboxPeekRereadsAChangedPrompt: an answer refused with prompt_changed
// pressed nothing, so the peek says so and shows the prompt as it is now.
func TestInboxPeekRereadsAChangedPrompt(t *testing.T) {
	f := &fakeDaemon{peeks: []session.PromptPeek{claudePeek("p1"), claudePeek("p2")}}
	f.respond = func(map[string]any) (json.RawMessage, error) {
		return nil, &session.VerbCallError{Code: session.ErrVerbPromptChanged, Message: "nothing was pressed"}
	}
	m := peekOS(t, f)
	run(t, m, m.InboxPeek())
	run(t, m, m.InboxAnswer(harness.ActionDeny, ""))
	if !m.InboxPeeking() {
		t.Fatal("a refused answer closed the peek")
	}
	if f.count("peek-prompt") != 2 || m.Inbox.Peek.Peek.PromptID != "p2" {
		t.Errorf("the peek did not read the prompt again: %d reads, id %s", f.count("peek-prompt"), m.Inbox.Peek.Peek.PromptID)
	}
	out, _, _ := m.renderInbox()
	if !strings.Contains(ansi.Strip(out), "nothing was pressed") {
		t.Errorf("the peek does not say the answer pressed nothing:\n%s", ansi.Strip(out))
	}
}

// TestTheCardReadsTheNextPrompt: the item of a second command with the same
// summary has a new seq. The card keeps the first text until the new one is
// there, and then it shows the new one.
func TestTheCardReadsTheNextPrompt(t *testing.T) {
	next := claudePeek("p2")
	next.Lines = []string{" Bash command", "   go vet ./...", " Do you want to proceed?"}
	f := &fakeDaemon{peeks: []session.PromptPeek{claudePeek("p1"), next}}
	m := peekOS(t, f)
	it, _ := m.inboxSelected()
	fetch := func() {
		t.Helper()
		cmd := m.InboxQuestionFetch()
		if cmd == nil {
			t.Fatal("the card did not read the prompt")
		}
		if pk := m.inboxPanePrompt(it); f.count("peek-prompt") > 0 && (pk == nil || pk.PromptID != "p1") {
			t.Fatalf("the card is empty while it reads: %v", pk)
		}
		m.applyInboxQuestionPeek(cmd().(InboxQuestionPeekMsg))
	}
	fetch()
	if m.InboxQuestionFetch() != nil {
		t.Fatal("the card reads an unchanged prompt again")
	}
	it.Seq++
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	fetch()
	if pk := m.inboxPanePrompt(it); pk == nil || pk.PromptID != "p2" {
		t.Fatalf("the card shows %v", pk)
	}
}

// TestTheCardReadsThePromptWhenTheRowsSettle: the cursor comes back to an
// approval when the hold of the rows ends, with no event of the daemon. The
// card reads the prompt then.
func TestTheCardReadsThePromptWhenTheRowsSettle(t *testing.T) {
	f := &fakeDaemon{peeks: []session.PromptPeek{claudePeek("p1")}}
	m := peekOS(t, f)
	it, _ := m.inboxSelected()
	m.Inbox.Selected, m.Inbox.SelectedID = -1, ""
	if m.InboxQuestionFetch() != nil {
		t.Fatal("the card reads a prompt with no item under the cursor")
	}
	_, cmd := m.Update(ckHoldMsg{})
	if cmd == nil {
		t.Fatal("the card did not read the prompt when the rows settled")
	}
	if batch, ok := cmd().(tea.BatchMsg); ok {
		for _, c := range batch {
			if c != nil {
				c()
			}
		}
	}
	if got, ok := m.inboxSelected(); !ok || got.ID != it.ID || f.count("peek-prompt") != 1 {
		t.Fatalf("selected %q, %d reads", got.ID, f.count("peek-prompt"))
	}
	if _, cmd := m.Update(ckHoldMsg{}); cmd != nil {
		t.Fatal("the card reads an unchanged prompt again")
	}
}

// TestInboxPeekRefusesKeysFromSendKeys: a key that send-keys pushed into the
// client never answers with the person's nonce, and a text draft such a key
// touched is never sent.
//
// Negative control: without the ProcessingRemoteKeys check in InboxAnswer,
// respond is called and the first assertion fails.
func TestInboxPeekRefusesKeysFromSendKeys(t *testing.T) {
	f := &fakeDaemon{peeks: []session.PromptPeek{claudePeek("p1")}}
	f.respond = func(map[string]any) (json.RawMessage, error) {
		return json.Marshal(session.PromptResponse{Sent: "1", SettledBy: "state", State: "working"})
	}
	m := peekOS(t, f)
	run(t, m, m.InboxPeek())
	m.ProcessingRemoteKeys = true
	run(t, m, m.InboxAnswer(harness.ActionApprove, ""))
	if f.count("respond") != 0 {
		t.Fatal("ASSERTION: a key from send-keys answered the prompt")
	}
	if !strings.Contains(m.Inbox.Peek.Err, "send-keys") {
		t.Errorf("the refusal does not say why: %q", m.Inbox.Peek.Err)
	}

	text := claudePeek("p3")
	text.Actions = []string{"text"}
	f.peeks = []session.PromptPeek{text}
	m.ProcessingRemoteKeys = false
	run(t, m, m.InboxPeekRefresh())
	m.InboxPeekStartText()
	m.ProcessingRemoteKeys = true
	m.InboxPeekType("yes")
	m.ProcessingRemoteKeys = false
	run(t, m, m.InboxPeekSendText())
	if f.count("respond") != 0 {
		t.Fatal("ASSERTION: a draft send-keys typed was sent")
	}
}

// TestInboxPeekOnlyOffersWhatThePromptTakes: an answer the peek does not list,
// or an option that is not on the screen, never reaches the daemon.
func TestInboxPeekOnlyOffersWhatThePromptTakes(t *testing.T) {
	pk := claudePeek("p1")
	pk.Actions = []string{"deny", "choose"}
	f := &fakeDaemon{peeks: []session.PromptPeek{pk}}
	m := peekOS(t, f)
	run(t, m, m.InboxPeek())
	run(t, m, m.InboxAnswer(harness.ActionApprove, ""))
	run(t, m, m.InboxAnswer(harness.ActionChoose, "7"))
	m.InboxPeekStartText()
	if f.count("respond") != 0 || m.InboxPeekComposing() {
		t.Fatalf("an answer the prompt does not take went through (%d calls, composing %v)", f.count("respond"), m.InboxPeekComposing())
	}
	if !strings.Contains(m.Inbox.Peek.Err, "deny, choose") {
		t.Errorf("the refusal does not list what the prompt takes: %q", m.Inbox.Peek.Err)
	}
}

// TestInboxPeekDropsAStaleReply: a reply to a peek since closed does not land
// on the next one.
func TestInboxPeekDropsAStaleReply(t *testing.T) {
	f := &fakeDaemon{peeks: []session.PromptPeek{claudePeek("old"), claudePeek("new")}}
	m := peekOS(t, f)
	stale := m.InboxPeek()().(InboxPeekMsg)
	m.InboxPeekBack()
	run(t, m, m.InboxPeek())
	m.applyInboxPeek(stale)
	if id := m.Inbox.Peek.Peek.PromptID; id != "new" {
		t.Errorf("the peek shows prompt %s, want new", id)
	}
}

func TestAntigravityPromptStillVisible(t *testing.T) {
	pk := claudePeek("p1")
	pk.Harness = "antigravity"
	f := &fakeDaemon{peeks: []session.PromptPeek{pk}}
	f.respond = func(map[string]any) (json.RawMessage, error) {
		return json.Marshal(session.PromptResponse{Sent: "1", SettledBy: "timeout"})
	}
	m := peekOS(t, f)
	run(t, m, m.InboxPeek())
	run(t, m, m.InboxAnswer(harness.ActionApprove, ""))
	if p := m.Inbox.Peek; p == nil || !strings.Contains(p.Err, "Open the pane to answer") || len(p.Peek.Actions) != 0 {
		t.Fatalf("stuck prompt: %+v", p)
	}
}

func TestInboxUnanswerablePromptOpensPane(t *testing.T) {
	pk := claudePeek("p1")
	pk.Actions = nil
	pk.Answerable = false
	m := peekOS(t, &fakeDaemon{peeks: []session.PromptPeek{pk}})
	run(t, m, m.InboxPeek())
	panel, _, _ := m.renderInboxPeek(m.Inbox.Peek, time.Now(), 64, m.Height)
	if !strings.Contains(ansi.Strip(panel), "Open the pane to answer") || len(m.inboxPeekHints(&pk)) != 0 {
		t.Fatalf("unanswerable prompt: %s", panel)
	}
	m.InboxPeekGo()
	if m.ShowInbox || m.Inbox.Peek != nil {
		t.Fatal("the pane did not open")
	}
}

func TestInboxDialogChoices(t *testing.T) {
	pk := claudePeek("test")
	pk.Options = []harness.Option{{N: 1, Label: "Yes"}, {N: 4, Label: "No"}}
	m := peekOS(t, &fakeDaemon{})
	if hints := m.inboxPeekHints(&pk); len(hints) == 0 || hints[0].Key != "1,4" {
		t.Fatalf("hints include hidden settings: %v", hints)
	}
	pk.Harness = "codex"
	pk.Actions = []string{harness.ActionSkip}
	if !directMenu(&pk) {
		t.Fatal("the skip key would send deny")
	}
}
