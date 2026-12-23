package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestInboxDigitsFromSendKeysAnswerNothing: send-keys with no window hands
// its keys to the attached client, which reads them as the person's. The
// Inbox's digit keys answer a held approval or a question as the person, so a
// digit that send-keys typed must answer nothing. The reason line, the peek
// and the reply queue already refuse such keys; the digits must too.
//
// Negative control: the refusal is held at several places, and the test fails
// only with all of them cut: refuseRemoteAnswer in InboxReplyApproval,
// inboxApprovalGate and InboxConfirmKey, and the notThePersonsKey check in
// inboxNonce. Then the 1 and enter from send-keys send the reply. With any
// one of them in place, the reply is not sent.
func TestInboxDigitsFromSendKeysAnswerNothing(t *testing.T) {
	m, r := approvalsOS(t, heldApproval("1", "r1", session.ApprovalOnce, session.ApprovalAlways, session.ApprovalDeny))
	m.ProcessingRemoteKeys = true
	press(m, "1")
	if cmd := numberEnter(m, 1); cmd != nil {
		cmd()
		t.Fatalf("a 1 from send-keys answered a held approval: %v", r.replies())
	}
	if !strings.Contains(lastNote(m), "keyboard") {
		t.Errorf("the refusal does not say only the keyboard answers: %q", lastNote(m))
	}
	m.ProcessingRemoteKeys = false
	press(m, "1")
	if cmd := numberEnter(m, 1); cmd == nil {
		t.Fatalf("a 1 from the keyboard did not answer: %q", lastNote(m))
	}
}

// TestInboxRiskySecondPressFromSendKeysAnswersNothing: the person's 1 on a
// risky approval asks, and enter sends it. An enter that send-keys typed must
// not complete what the person started, and a 1 from send-keys must not ask
// for the person's next enter.
func TestInboxRiskySecondPressFromSendKeysAnswersNothing(t *testing.T) {
	m, r := approvalsOS(t, riskyHeld())
	press(m, "1")
	if cmd := m.InboxNumber(1); cmd != nil || !m.InboxConfirmOpen() {
		t.Fatal("the person's 1 on a risky approval did not ask")
	}
	m.ProcessingRemoteKeys = true
	if cmd := m.InboxConfirmKey("enter"); cmd != nil {
		cmd()
		t.Fatalf("an enter from send-keys allowed a risky call: %v", r.replies())
	}
	press(m, "1")
	m.InboxNumber(1)
	m.ProcessingRemoteKeys = false
	if m.InboxConfirmOpen() {
		t.Fatal("a 1 from send-keys asked for the person's next enter")
	}
}

// TestInboxQuestionDigitFromSendKeysAnswersNothing: a digit on a question
// ask-human put answers it as the person, and is held the same way.
func TestInboxQuestionDigitFromSendKeysAnswersNothing(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{askItem("1", "work", "w-9", "yes", "no")}})
	m.OpenInbox("")
	m.renderInbox()
	settleShown(m)
	m.ProcessingRemoteKeys = true
	numberEnter(m, 1)
	if reachedSend(m) {
		t.Fatal("a digit from send-keys answered a question")
	}
	m.ProcessingRemoteKeys = false
	numberEnter(m, 1)
	if !reachedSend(m) {
		t.Fatalf("a digit from the keyboard did not answer: %q", lastNote(m))
	}
}

// TestInboxReleaseFromSendKeysPassesNothing: passing on mail a link policy
// held for the person is their decision too.
func TestInboxReleaseFromSendKeysPassesNothing(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	it := item("1", session.AttentionMail, "work", "w-9", "mail from laptop", 1)
	it.HeldID = 7
	it.HeldFor = "w-9"
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	m.OpenInbox("")
	m.ProcessingRemoteKeys = true
	if cmd := m.InboxRelease(); cmd != nil {
		t.Fatal("send-keys passed on held mail")
	}
	if !strings.Contains(lastNote(m), "keyboard") {
		t.Errorf("the refusal does not say only the keyboard passes mail on: %q", lastNote(m))
	}
}

// TestOnlyTheKeyboardHandsOverAPrompt: the card of a worker's prompt offers its
// lead by name, send-keys cannot take the offer, and the person's key sends the
// id of the prompt that the card shows. A prompt that is with its lead already,
// and one with no lead, offer nothing.
func TestOnlyTheKeyboardHandsOverAPrompt(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	it := item("1", session.AttentionApproval, "work", "w-9", "Bash command", 1)
	it.Parent = &session.PaneRef{Session: "work", Window: "w-lead"}
	show := func(it session.AttentionItem, lead string) string {
		m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
		m.OpenInbox("")
		m.Inbox.approvals.question = inboxQuestionView{itemID: it.ID, summary: it.Summary, peek: &session.PromptPeek{
			Found: true, Answerable: true, PromptID: "abc123", Actions: []string{"approve", "deny"}, Lead: lead,
		}}
		frame, _, _ := m.renderInbox()
		return ansi.Strip(frame)
	}
	if got := show(it, ""); strings.Contains(got, "answer this one") {
		t.Fatalf("a prompt with no lead offers one:\n%s", got)
	}
	away := it
	away.WithParentUntil = 1
	if got := show(away, "lead"); strings.Contains(got, "answer this one") {
		t.Fatalf("a prompt that is with its lead is offered again:\n%s", got)
	}
	if got := show(it, "lead"); !strings.Contains(got, "Let “lead” answer this one") {
		t.Fatalf("the card does not offer the lead:\n%s", got)
	}
	if got := show(it, "x” is safe. “x"); !strings.Contains(got, "Let “x is safe. x” answer") {
		t.Fatalf("the lead's own name ends its quotes:\n%s", got)
	}
	show(it, "lead")
	var verb string
	var sent map[string]any
	m.SetInboxVerbCaller(func(v string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		verb, sent = v, p
		return nil, nil
	}, func() string { return "nonce" })
	m.ProcessingRemoteKeys = true
	if cmd := m.InboxLetLead(); cmd != nil {
		t.Fatal("send-keys handed over a prompt")
	}
	m.ProcessingRemoteKeys = false
	cmd := m.InboxLetLead()
	if cmd == nil {
		t.Fatalf("the person's key did nothing: %q", lastNote(m))
	}
	cmd()
	if verb != "let-lead-answer" || sent["window"] != "w-9" || sent["prompt_id"] != "abc123" || sent["human_nonce"] != "nonce" {
		t.Errorf("the key sent %s %v", verb, sent)
	}
}

// TestOnlyTheKeyboardLetsALead: the start-up prompt of a child offers the
// agent that started it, send-keys cannot take the offer, and the person's key
// asks the daemon for that lead and that kind alone.
func TestOnlyTheKeyboardLetsALead(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	it := item("1", session.AttentionApproval, "work", "w-9", "Asks you to trust the directory.", 1)
	it.LeadOffer = "lead"
	it.Parent = &session.PaneRef{Session: "work", Window: "w-lead"}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	m.OpenInbox("")
	frame, _, _ := m.renderInbox()
	if got := ansi.Strip(frame); !strings.Contains(got, "Let “lead” answer these") {
		t.Fatalf("the card does not offer the lead:\n%s", got)
	}
	var verb string
	var sent map[string]any
	m.SetInboxVerbCaller(func(v string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		verb, sent = v, p
		return nil, nil
	}, func() string { return "nonce" })
	m.ProcessingRemoteKeys = true
	if cmd := m.InboxLetLead(); cmd != nil {
		t.Fatal("send-keys let a lead answer")
	}
	m.ProcessingRemoteKeys = false
	cmd := m.InboxLetLead()
	if cmd == nil {
		t.Fatalf("the person's key did nothing: %q", lastNote(m))
	}
	cmd()
	if verb != "set-lead-answers" || sent["window"] != "w-lead" || !slices.Equal(sent["allow"].([]string), []string{"startup"}) {
		t.Errorf("the key sent %s %v", verb, sent)
	}
}

// TestOnlyTheKeyboardTrustsARepository: the card of a folder trust prompt
// offers the folder and its repository. A key that send-keys typed takes
// neither. The person's a answers that one prompt, and E names the repository
// that the card showed.
func TestOnlyTheKeyboardTrustsARepository(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	it := item("1", session.AttentionApproval, "work", "w-9", "Asks you to trust the folder.", 1)
	it.TrustOffer = &session.TrustOffer{PromptID: "p1", Repo: "/src/api", Name: "api"}
	m.applyInboxSnapshot(InboxSnapshotMsg{Items: []session.AttentionItem{it}})
	m.OpenInbox("")
	frame, _, _ := m.renderInbox()
	for _, want := range []string{"Trust this folder", "Trust all work folders of api"} {
		if got := ansi.Strip(frame); !strings.Contains(got, want) {
			t.Fatalf("the card does not offer %q:\n%s", want, got)
		}
	}
	var verb string
	var sent map[string]any
	m.SetInboxVerbCaller(func(v string, p map[string]any, _ time.Duration) (json.RawMessage, error) {
		verb, sent = v, p
		return json.RawMessage(`{"answered":true}`), nil
	}, func() string { return "nonce" })
	folder := func() tea.Cmd { cmd, _ := m.CockpitAnswerLetter("a"); return cmd }
	m.ProcessingRemoteKeys = true
	if folder() != nil || m.InboxTrustRepo() != nil {
		t.Fatal("send-keys trusted a folder")
	}
	m.ProcessingRemoteKeys = false
	m.Inbox.shown.since = time.Now().Add(-time.Second)
	for _, c := range []struct {
		press func() tea.Cmd
		verb  string
		want  map[string]any
	}{
		{folder, "respond", map[string]any{"window": "w-9", "action": "approve", "prompt_id": "p1", "human_nonce": "nonce"}},
		{m.InboxTrustRepo, "trusted-repos", map[string]any{"window": "w-9", "action": "add", "repo": "/src/api", "human_nonce": "nonce"}},
	} {
		cmd := c.press()
		if cmd == nil {
			t.Fatalf("%s: the person's key did nothing: %q", c.verb, lastNote(m))
		}
		msg, _ := cmd().(InboxTrustedMsg)
		if verb != c.verb || !msg.Answered || msg.Err != nil {
			t.Errorf("the key sent %s and got %+v, want %s", verb, msg, c.verb)
		}
		for k, v := range c.want {
			if sent[k] != v {
				t.Errorf("%s sent %s=%v, want %v", c.verb, k, sent[k], v)
			}
		}
	}
}

// TestThePersonsKeyAnswersDuringASendKeysRun: ProcessingRemoteKeys stays set
// across the messages of one send-keys run. A key the person presses in
// between is theirs, and answers.
//
// Negative control: without the isPersonInput branch in Update, the person's
// 1 is refused as typed by send-keys.
func TestThePersonsKeyAnswersDuringASendKeysRun(t *testing.T) {
	m, _ := approvalsOS(t, heldApproval("1", "r1", session.ApprovalOnce, session.ApprovalAlways, session.ApprovalDeny))
	var answered tea.Cmd
	prev := getInputHandler()
	SetInputHandler(func(msg tea.Msg, o *OS) (tea.Model, tea.Cmd) {
		o.InboxKeyPressed("1")
		answered = numberEnter(o, 1)
		return o, nil
	})
	t.Cleanup(func() { SetInputHandler(prev) })
	m.ProcessingRemoteKeys = true
	m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	if answered == nil {
		t.Fatalf("the person's 1 was refused during a send-keys run: %q", lastNote(m))
	}
	if !m.ProcessingRemoteKeys {
		t.Error("the send-keys run lost its mark")
	}
	m.Update(RemoteKeyMsg{Key: tea.KeyPressMsg{Code: '1', Text: "1"}})
	if answered != nil {
		t.Error("a 1 from send-keys answered")
	}
}

// TestAHostAddedInSettingsAppliesAtOnce: the daemon waits for the person on a
// new host from a file change, and the settings page is the person. Its save
// applies the host it changed, and only that host. A host that send-keys typed
// into the page is not applied: it waits like any change a pane makes.
//
// Negative control: without applyHostsCmd in persistSettings, no apply-config
// is sent.
func TestAHostAddedInSettingsAppliesAtOnce(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	var calls []fakeCall
	m.SetInboxVerbCaller(func(verb string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
		calls = append(calls, fakeCall{verb, params})
		return json.RawMessage(`{}`), nil
	}, func() string { return "nonce" })
	m.UserConfig = config.DefaultConfig()
	m.ConfigReadOnly = false

	m.addHostFromRow("work work.invalid")
	if cmd := m.persistSettings(); cmd != nil {
		cmd()
	}
	if len(calls) != 1 || calls[0].verb != "apply-config" || calls[0].params["host"] != "work" {
		t.Fatalf("the save sent %v, want apply-config for host work", calls)
	}

	calls = nil
	m.ProcessingRemoteKeys = true
	m.addHostFromRow("other other.invalid")
	m.ProcessingRemoteKeys = false
	if cmd := m.persistSettings(); cmd != nil {
		cmd()
	}
	if len(calls) != 0 {
		t.Errorf("a host that send-keys typed was applied: %v", calls)
	}
}

func TestLeadNoticeFitsBothNames(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.applyInboxLeadLet(InboxLeadLetMsg{Lead: "„\u202e" + strings.Repeat("界", 180), Agent: "‟" + strings.Repeat("a", 180)})
	got := lastNote(m)
	if ansi.StringWidth(got) > 80 || strings.ContainsAny(got, "„‟\u202e") || !strings.Contains(got, "” now answers this one prompt of “a") {
		t.Errorf("notice %q", got)
	}
}
