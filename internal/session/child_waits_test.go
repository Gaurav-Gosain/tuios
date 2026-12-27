package session

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func (f *leadFixture) leadMail() []AgentMessage {
	return f.d.agents.unreadFor(sidOf(f.d, "crew"), f.lead)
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
	clock := newStepClock(f.d, f.sess)
	f.d.childWaitLook(f.window)
	clock.step(childUnreadAfter)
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
	clock := newStepClock(f.d, f.sess)
	f.d.attention.mu.Lock()
	f.d.attention.parentHold = 1500 * time.Millisecond * testDeadlineScale
	f.d.attention.mu.Unlock()
	f.d.SetMailWake(true)
	f.program(f.lead)
	f.leadIs(AgentStateIdle)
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
	clock.step(childUnreadAfter)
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
	clock := newStepClock(f.d, f.sess)
	f.d.childWaitLook(f.window)
	clock.step(childUnreadAfter)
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

// TestALeadHearsThatAPromptIsNotWhole: a lead that may answer tool calls gets
// no command for a prompt that tuios cannot see all of. The person is asked at
// once, and cannot hand the prompt over. Neither can a refusal tell the lead
// to ask for more access.
//
// Negative control: with partial not read in childPromptOf, the mail holds the
// command and the person's item is held. With Whole not read in promptLeadOf,
// the prompt is handed over.
func TestALeadHearsThatAPromptIsNotWhole(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "cut")
	clock := newStepClock(f.d, f.sess)
	f.let("tools")
	f.d.childWaitLook(f.window)
	clock.step(childUnreadAfter)
	text := f.mailOf(1)[0].Text
	if !strings.Contains(text, "tuios cannot see all of this prompt, so only the person can answer it. They open the pane") || strings.Contains(text, "tuios respond") {
		t.Errorf("the message is:\n%s", text)
	}
	if it := f.block(); it == nil || it.WithParentUntil != 0 || it.LeadOffer != "" {
		t.Errorf("the person's item is %+v", it)
	}
	id := f.promptID()
	if got := errCode(t, f.hand(id)); got != ErrVerbInvalidParams {
		t.Errorf("the handover answered %q", got)
	}
	pk := result(t, f.person("peek-prompt", map[string]any{"session": "crew", "window": f.window}))
	if pk["lead"] != nil {
		t.Errorf("peek-prompt offers the lead %v", pk["lead"])
	}
	child, _ := f.d.windowOf(f.window)
	if way := f.d.childRefusalWay(f.lead, child); way != askThePerson {
		t.Errorf("a refusal says %q", way)
	}
}

// TestAMailSaysWhenItHoldsTheEndOfAPrompt: a message holds 40 lines. The lead
// learns that there are more, and how to read them.
func TestAMailSaysWhenItHoldsTheEndOfAPrompt(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	w, _ := f.d.windowOf(f.window)
	for n, want := range map[int]bool{childLinesInMail: false, childLinesInMail + 1: true} {
		got := f.d.childWaitWords(f.sess, *w, childPrompt{may: true, id: "1", lines: strings.Split(strings.Repeat("x\n", n-1)+"x", "\n")})
		if strings.Contains(got, "These are the last 40 lines of the prompt. Before you answer, read all of it with tuios peek-prompt ") != want {
			t.Errorf("%d lines: %s", n, got[:120])
		}
	}
}

// TestTheLeadHearsFirstOnlyWhenItCanHear: the prompt of a child waits for the
// lead when the lead rests, and for one minute at most when the lead works. The
// person is asked at once when the lead is on a prompt of its own, when the
// typing of mail is off, and when the program of the pane has ended. A prompt
// that is held comes to the person when the lead gets into such a state.
//
// Negative control: with leadHold always the long hold, each case but the
// first fails. With releaseChildrenOfLocked not called for the state and for
// the exit of the lead, the cases that change a held prompt fail.
func TestTheLeadHearsFirstOnlyWhenItCanHear(t *testing.T) {
	setup := func(t *testing.T, state AgentState) *leadFixture {
		f := newLeadFixture(t, "claude-code", "tool")
		f.d.mailWake.grace = time.Hour
		f.d.SetMailWake(true)
		f.program(f.lead)
		f.leadIs(state)
		f.d.attention.mu.Lock()
		defer f.d.attention.mu.Unlock()
		for _, it := range f.d.attention.items {
			if it.Window == f.window {
				it.Parent = &PaneRef{Session: "crew", Window: f.lead}
			}
		}
		return f
	}
	held := func(f *leadFixture) time.Duration {
		it := f.block()
		if it == nil {
			f.t.Fatal("the prompt has no item")
		}
		if it.WithParentUntil == 0 {
			return 0
		}
		return time.Until(time.Unix(0, it.WithParentUntil))
	}
	route := func(f *leadFixture) string {
		f.t.Helper()
		before := len(f.leadMail())
		f.let("tools")
		f.d.childWaitLook(f.window)
		m := f.mailOf(before + 1)
		return m[len(m)-1].Text
	}
	exit := func(f *leadFixture) {
		f.t.Helper()
		pty, err := f.d.resolvePTYForTarget(f.sess, f.lead)
		if err != nil {
			f.t.Fatal(err)
		}
		if _, err := pty.Write([]byte("\x03exit\r")); err != nil {
			f.t.Fatal(err)
		}
		eventually(f.t, "the lead's pane ends", 5*time.Second*testDeadlineScale, func() bool {
			_, ok := f.d.windowOf(f.lead)
			return !ok || pty.IsExited()
		})
	}
	comesBack := func(f *leadFixture, what string) {
		f.t.Helper()
		eventually(f.t, "the person gets the prompt when "+what, 5*time.Second*testDeadlineScale, func() bool { return held(f) == 0 })
	}

	t.Run("at rest", func(t *testing.T) {
		f := setup(t, AgentStateIdle)
		route(f)
		if got := held(f); got <= leadBusyHold {
			t.Errorf("the prompt is held for %v", got)
		}
		f.leadIs(AgentStateNeedsInput)
		comesBack(f, "the lead stops on a prompt")
	})
	t.Run("at work", func(t *testing.T) {
		f := setup(t, AgentStateWorking)
		route(f)
		if got := held(f); got <= 0 || got > leadBusyHold {
			t.Errorf("the prompt is held for %v, want at most %v", got, leadBusyHold)
		}
		f.d.SetMailWake(false)
		comesBack(f, "the typing of mail goes off")
	})
	t.Run("on a prompt", func(t *testing.T) {
		f := setup(t, AgentStateNeedsInput)
		route(f)
		if got := held(f); got != 0 {
			t.Errorf("the prompt is held for %v", got)
		}
	})
	t.Run("mail is not typed", func(t *testing.T) {
		f := setup(t, AgentStateIdle)
		f.d.SetMailWake(false)
		route(f)
		if got := held(f); got != 0 {
			t.Errorf("the prompt is held for %v", got)
		}
	})
	t.Run("the lead ends", func(t *testing.T) {
		f := setup(t, AgentStateIdle)
		route(f)
		if held(f) == 0 {
			t.Fatal("the prompt is not held")
		}
		exit(f)
		comesBack(f, "the lead ends")
	})
}

// TestAMailAboutAPromptNamesAPrompt: an agent that starts reads needs_input for
// a moment, and there is no question on its screen. The lead gets no mail for
// that. When the agent stays there, the lead hears that tuios cannot read the
// question. A delegated agent is the same.
//
// Negative control: with promptUnsettled always false, the lead gets a mail
// for the short wait.
func TestAMailAboutAPromptNamesAPrompt(t *testing.T) {
	for _, delegated := range []bool{false, true} {
		t.Run("delegated "+strconv.FormatBool(delegated), func(t *testing.T) {
			f := newJobFixture(t)
			clock := newStepClock(f.d, f.sess)
			f.d.attention.parentFirst.Store(true)
			runInPane(t, f.d, f.sess, f.window, "exec sleep 600")
			f.sess.setAgentParent(f.window, &agentParent{ref: *f.parent, link: AgentLink{Root: *f.parent, Depth: 1}})
			if delegated {
				if err := f.sess.mutateState(func(st *SessionState) error {
					i, err := findWindowStateIndex(st.Windows, f.window)
					if err != nil {
						return err
					}
					st.Windows[i].Delegation = &Delegation{Role: "general", State: delegateWorking, Parent: f.parent, StartedAt: time.Now().UnixMilli()}
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				f.d.delegates.add(f.window, &delegatePending{parent: f.parent})
			}
			asks := func() {
				if _, _, err := f.sess.ApplyAgentReport(f.window, AgentReport{State: AgentStateNeedsInput, Kind: "question", Source: AgentSourceReport, Harness: "antigravity"}); err != nil {
					t.Fatal(err)
				}
			}
			mail := func() []AgentMessage { return f.d.agents.unreadFor(sidOf(f.d, "crew"), f.lead) }
			asks()
			time.Sleep(trustPromptTries*trustPromptEvery + (childLookTries+2)*childLookEvery)
			f.is(AgentStateWorking, AgentSourceReport)
			clock.step(childUnreadAfter)
			time.Sleep(2 * childLookEvery)
			if got := mail(); len(got) != 0 {
				t.Fatalf("the lead has a mail for a prompt that nobody saw: %+v", got)
			}
			asks()
			time.Sleep(2 * childLookEvery)
			if got := mail(); len(got) != 0 {
				t.Fatalf("the lead has a mail before the agent stays there: %+v", got)
			}
			clock.step(childUnreadAfter)
			eventually(t, "the lead hears that the agent waits", childUnreadAfter+5*time.Second*testDeadlineScale, func() bool { return len(mail()) == 1 })
			if got := mail()[0].Text; !strings.Contains(got, unreadQuestion) || strings.Contains(got, "tuios respond") {
				t.Errorf("the mail is:\n%s", got)
			}
		})
	}
}
