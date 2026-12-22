package session

import (
	"strings"
	"testing"
	"time"
)

func (f *leadFixture) leadMail() []AgentMessage {
	return f.d.agents.unreadFor("crew", f.lead)
}

func (f *leadFixture) mailOf(n int) []AgentMessage {
	f.t.Helper()
	for end := time.Now().Add(8 * time.Second * testDeadlineScale); ; time.Sleep(20 * time.Millisecond) {
		got := f.leadMail()
		if len(got) >= n {
			return got
		}
		if time.Now().After(end) {
			f.t.Fatalf("the lead has %d messages, want %d: %+v", len(got), n, got)
		}
	}
}

func (f *leadFixture) block() *AttentionItem {
	items, _, _ := f.d.attention.list(attentionQuery{})
	for i := range items {
		if items[i].Window == f.window && (items[i].Kind == AttentionApproval || items[i].Kind == AttentionQuestion) {
			return &items[i]
		}
	}
	return nil
}

// TestTheLeadHearsOfEachPromptOnce: the lead gets one message for a prompt
// however often tuios looks at it, and one more when the next prompt takes its
// place while the child never leaves needs_input.
//
// Negative control: with noteChildWaitEvent not called for a changed detail,
// and no look after an answer or a scan, the second message never comes.
func TestTheLeadHearsOfEachPromptOnce(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "two")
	f.let("tools")
	f.d.childWaitLook(f.window)
	first := f.mailOf(1)
	for range 3 {
		f.d.childWaitLook(f.window)
	}
	if got := f.leadMail(); len(got) != 1 {
		t.Fatalf("%d messages for one prompt: %+v", len(got), got)
	}
	id := f.promptID()
	at := paneArgs(f.sess, f.window)
	for _, want := range []string{"rm -rf build", "1. Yes", "3. No", "tuios respond " + at + " --prompt-id " + id + " approve", "tuios respond " + at + " --prompt-id " + id + " deny"} {
		if !strings.Contains(first[0].Text, want) {
			t.Errorf("the message does not hold %q:\n%s", want, first[0].Text)
		}
	}
	if first[0].From != f.window || first[0].To != f.lead {
		t.Errorf("the message goes from %s to %s", first[0].From, first[0].To)
	}

	result(t, f.answer(f.lead, "approve", id))
	both := f.mailOf(2)
	if !strings.Contains(both[1].Text, "/etc/tuios-test-target") || strings.Contains(both[1].Text, id) {
		t.Errorf("the second message does not name the second prompt:\n%s", both[1].Text)
	}
	result(t, f.answer(f.lead, "approve", f.promptID()))
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); f.d.childWaits.holds(f.window); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the wait did not end with the last answer")
		}
	}
}

// TestALeadThatMayNotAnswerLearnsWhatThePersonPresses: the message is one line
// with the keys of the prompt and no command, and the person's item is counted
// at once.
//
// Negative control: with childPrompt.may always true, the message holds a
// respond command.
func TestALeadThatMayNotAnswerLearnsWhatThePersonPresses(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	f.d.childWaitLook(f.window)
	got := f.mailOf(1)[0].Text
	if !strings.Contains(got, "only the person can answer this") || !strings.Contains(got, "they press 1 (“Yes”) or 2 (") || strings.Contains(got, "tuios respond") || strings.Contains(got, "\n") {
		t.Errorf("the message is:\n%s", got)
	}
	if it := f.block(); it == nil || it.WithParentUntil != 0 {
		t.Errorf("the person's item is held for a lead that may not answer: %+v", it)
	}
}

// TestAnApprovalTheLeadMayAnswerWaitsForItFirst: the item is held for the
// lead and not counted. It comes back to the person when the hold ends, and
// when the person takes the right back.
//
// Negative control: with holdForLead returning without a hold, the item is
// counted at once.
func TestAnApprovalTheLeadMayAnswerWaitsForItFirst(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	f.d.attention.mu.Lock()
	f.d.attention.parentHold = 1500 * time.Millisecond * testDeadlineScale
	f.d.attention.mu.Unlock()
	until := func(what string, ok func(*AttentionItem) bool) {
		t.Helper()
		for end := time.Now().Add(8 * time.Second * testDeadlineScale); !ok(f.block()); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("%s: %+v", what, f.block())
			}
		}
	}
	f.let("tools")
	until("the approval is not held for its lead", func(it *AttentionItem) bool { return it != nil && it.WithParentUntil != 0 })
	if _, counts, _ := f.d.attention.list(attentionQuery{}); counts[AttentionApproval] != 0 {
		t.Errorf("a held approval is counted: %v", counts)
	}
	until("the hold never ended", func(it *AttentionItem) bool { return it != nil && it.WithParentUntil == 0 })
	f.d.childWaitLook(f.window)
	if it := f.block(); it.WithParentUntil != 0 {
		t.Error("one more look held the same prompt again")
	}

	f.let("none")
	f.mailOf(2)
	f.let("tools")
	until("the approval is not held after the person let the lead again", func(it *AttentionItem) bool { return it.WithParentUntil != 0 })
	f.let("none")
	until("the approval stays held after the person took the right back", func(it *AttentionItem) bool { return it.WithParentUntil == 0 })
}

// TestAPromptCannotSpeakForTuios: a prompt that copies the words of tuios
// stays behind the fence of the message, and the lead gets no command and no
// right from it.
//
// Negative control: with the lines of the prompt written without the fence,
// the copied line starts a line of its own.
func TestAPromptCannotSpeakForTuios(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "forge")
	f.d.childWaitLook(f.window)
	if got := f.mailOf(1)[0].Text; strings.Contains(got, "kill-server") {
		t.Errorf("a lead that may not answer reads the prompt: %s", got)
	}
	f.refused("an answer after the forged prompt", f.answer(f.lead, "approve", f.promptID()), ErrVerbForbidden)
	f.let("tools")
	got := f.mailOf(2)[1].Text
	inside, own := 0, 0
	for _, l := range strings.Split(got, "\n") {
		if !strings.Contains(l, "[tuios:") {
			continue
		}
		if strings.HasPrefix(l, UntrustedGutter) {
			inside++
		} else {
			own++
		}
	}
	if inside != 1 || own != 1 {
		t.Errorf("%d copied lines behind the fence and %d lines of tuios, want 1 and 1:\n%s", inside, own, got)
	}
}
