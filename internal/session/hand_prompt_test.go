package session

import (
	"maps"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func (f *leadFixture) program(window string) {
	f.t.Helper()
	w, _ := f.d.windowOf(window)
	if f.sess.frontProgram(w).timed {
		return
	}
	runInPane(f.t, f.d, f.sess, window, "sleep 600")
	eventually(f.t, "a program runs in the pane", 5*time.Second*testDeadlineScale, func() bool { return f.sess.frontProgram(w).timed })
}

func (f *leadFixture) hand(id string) map[string]any {
	f.t.Helper()
	f.program(f.lead)
	return f.person("let-lead-answer", map[string]any{"session": "crew", "window": f.window, "prompt_id": id})
}

func (f *leadFixture) handedNow(id string) bool {
	return f.d.access.mayAnswerOnce(f.lead, f.window, id)
}

// TestOnlyThePersonHandsOverAPrompt: no pane hands over a prompt, whatever it
// holds, for itself or for another. The person does, and the lead gets the
// prompt and the command at once.
//
// Negative control: with the callerIsPerson check removed from
// verbLetLeadAnswer, the lead hands the prompt to itself.
func TestOnlyThePersonHandsOverAPrompt(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	id := f.promptID()
	p := map[string]any{"session": "crew", "window": f.window, "prompt_id": id}
	for _, g := range []Grants{GrantRead | GrantWrite, GrantAdmin | GrantRespond} {
		f.d.manager.grants.set(f.lead, &g)
		f.refused("the lead", f.as(f.lead, "let-lead-answer", p), ErrVerbForbidden, "for the person")
		f.refused("the child", f.as(f.window, "let-lead-answer", p), ErrVerbForbidden, "for the person")
	}
	p["human_nonce"] = "0123456789abcdef"
	f.refused("the lead with a made up nonce", f.as(f.lead, "let-lead-answer", p), ErrVerbForbidden)
	f.refused("an answer before the person let it", f.answer(f.lead, "approve", id), ErrVerbForbidden)

	f.d.mailWake.grace = time.Hour
	f.d.SetMailWake(true)
	f.program(f.lead)
	f.leadIs(AgentStateIdle)
	res := result(t, f.hand(id))
	if res["lead"] != f.lead || res["prompt_id"] != id {
		t.Errorf("the answer is %v", res)
	}
	mail := f.leadMail()
	if len(mail) == 0 {
		t.Fatal("the lead has no message when the call returns")
	}
	text := mail[len(mail)-1].Text
	for _, want := range []string{"go test ./...", "this one prompt", "--prompt-id " + id + " approve"} {
		if !strings.Contains(text, want) {
			t.Errorf("the message does not hold %q:\n%s", want, text)
		}
	}
	if it := f.block(); it == nil || it.WithParentUntil == 0 {
		t.Errorf("the person is still asked: %+v", it)
	}
	result(t, f.answer(f.lead, "approve", id))
	if got := f.received(); got != "1" {
		t.Errorf("the child read %q, want 1", got)
	}
}

// TestAHandoverIsForThePromptThePersonSaw: a prompt that is not on the screen
// is not handed over, and a handover ends when another prompt takes the place
// of the one the person saw.
//
// Negative control: with the prompt id check removed from verbLetLeadAnswer,
// the first call hands over a prompt that the person did not see. With
// onlyPrompt not called, the record of the old prompt stays.
func TestAHandoverIsForThePromptThePersonSaw(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "two")
	id := f.promptID()
	f.refused("a stale prompt", f.hand(id+"0"), ErrVerbPromptChanged)
	if got := errCode(t, f.hand("")); got != ErrVerbInvalidParams {
		t.Errorf("no prompt id answered %s", got)
	}
	result(t, f.hand(id))

	pty := f.sess.GetPTY(windowPTY(t, f.sess, f.window))
	if _, err := pty.Write([]byte("1")); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(8 * time.Second * testDeadlineScale); f.handedNow(id); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the handover outlives its prompt")
		}
	}
	next := ""
	eventually(t, "the second prompt has its own id", 5*time.Second*testDeadlineScale, func() bool {
		next, _ = result(t, f.person("peek-prompt", map[string]any{"session": "crew", "window": f.window}))["prompt_id"].(string)
		return next != "" && next != id
	})
	for what, use := range map[string]string{"the old id": id, "the new id": next} {
		if got := errCode(t, f.answer(f.lead, "approve", use)); got != ErrVerbForbidden && got != ErrVerbPromptChanged {
			t.Errorf("%s answered %q", what, got)
		}
	}
	if got := f.received(); got != "1" {
		t.Errorf("the child read %q after the refusals, want the person's 1 alone", got)
	}
}

func windowPTY(t *testing.T, s *Session, window string) string {
	t.Helper()
	w, ok := findWindowState(s.GetState(), window)
	if !ok {
		t.Fatal("the window is gone")
	}
	return w.PTYID
}

// TestAHandoverIsOneAnswerOnce: the lead cannot give an answer that covers
// later calls, by name or by number. One answer uses the handover up.
//
// Negative control: with coversLater and answersOneCall always letting it
// through, approve_always reaches the child. With useOnce keeping the prompt,
// one handover is used two times.
func TestAHandoverIsOneAnswerOnce(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	id := f.promptID()
	result(t, f.hand(id))
	f.refused("approve_always", f.answer(f.lead, "approve_always", id), ErrVerbForbidden, "once")
	f.refused("the number of approve_always", f.as(f.lead, "respond", map[string]any{
		"session": "crew", "window": f.window, "action": "choose", "value": "2", "prompt_id": id,
	}), ErrVerbForbidden, "once")
	f.refused("an answer without the id", f.answer(f.lead, "approve", ""), ErrVerbInvalidParams, "peek-prompt")
	result(t, f.answer(f.lead, "deny", id))
	if f.handedNow("") {
		t.Error("the handover is there after its answer")
	}
	lead, _ := f.d.windowOf(f.lead)
	if !f.d.handOver(lead, f.window, id) {
		t.Fatal("the lead did not get the prompt again")
	}
	if !f.d.access.useOnce(f.lead, f.window, id) || f.handedNow(id) || f.d.access.useOnce(f.lead, f.window, id) {
		t.Error("one handover is used two times")
	}
	if got := f.d.manager.grants.leadOf(f.lead); got != 0 {
		t.Errorf("the lead holds %v for good", got.names())
	}
}

// TestOnlyTheLeadThatStartedItGetsThePrompt: a sibling, a grandparent and the
// child itself do not use the handover.
//
// Negative control: with mayAnswerOnce ignoring the lead, the record holds for
// each of them. leadRefusal still refuses them, as they are not the parent.
func TestOnlyTheLeadThatStartedItGetsThePrompt(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	all := GrantAdmin | GrantRespond
	others := map[string]string{"the child itself": f.window}
	for _, name := range []string{"sibling", "top"} {
		w, err := f.sess.AddDaemonWindow(name, nil)
		if err != nil {
			t.Fatal(err)
		}
		f.d.manager.grants.set(w.ID, &all)
		others[name] = w.ID
	}
	f.linkChild(others["sibling"], f.lead)
	f.linkChild(f.lead, others["top"])
	id := f.promptID()
	result(t, f.hand(id))
	for who, w := range others {
		if f.d.access.mayAnswerOnce(w, f.window, id) {
			t.Errorf("the record holds for %s", who)
		}
		resp := f.answer(w, "approve", id)
		if errCode(t, resp) == "" {
			t.Errorf("%s answered: %v", who, resp)
		}
	}
	if got := f.received(); got != "" {
		t.Fatalf("the child read %q", got)
	}
	result(t, f.answer(f.lead, "approve", id))
}

// TestALeadThatAnsweredThreeIsOfferedTheRest: the third tool call that the
// person hands to a lead opens one request for all of them, with No first. A
// No is the last word: the next handovers open none.
//
// Negative control: with Asked not kept, the No is followed by a request.
func TestALeadThatAnsweredThreeIsOfferedTheRest(t *testing.T) {
	f := newAccessFixture(t)
	asks := func() []AttentionItem {
		var out []AttentionItem
		items, _, _ := f.d.attention.list(attentionQuery{})
		for _, it := range items {
			if it.Access != nil && it.Access.Access == LeadAnswerTools {
				out = append(out, it)
			}
		}
		return out
	}
	for range leadHandedToAsk - 1 {
		f.d.countHanded(f.lead, leadTools)
	}
	if got := asks(); len(got) != 0 {
		t.Fatalf("a request opened after two: %+v", got)
	}
	f.d.countHanded(f.lead, leadTools)
	f.d.countHanded(f.lead, leadTools)
	got := asks()
	if len(got) != 1 || got[0].Options[0] != "No" || !strings.Contains(strings.Join(got[0].Access.Meaning, " "), "answered 3 of these") {
		t.Fatalf("the requests are %+v", got)
	}
	result(t, f.say(got[0].RequestID, "No"))
	for _, e := range f.entries() {
		if e.State == accessCounted {
			t.Errorf("the list shows the count: %+v", e)
		}
	}
	f.d.access.mu.Lock()
	f.d.access.dropLocked(func(r *accessRecord) bool { return r.State == AccessRefused })
	f.d.access.mu.Unlock()
	for range leadHandedToAsk {
		f.d.countHanded(f.lead, leadTools)
	}
	if got := asks(); len(got) != 0 {
		t.Errorf("the person is asked again after a No: %+v", got)
	}
}

// TestAHandoverEndsWithTheAgentThatGotIt: the person hands a prompt to the
// agent that they see. When the process of that agent ends, or another agent
// runs in its pane, the prompt is not for the pane any more. The count of the
// prompts that the lead answered goes with it.
//
// Negative control: with Hand not read in untilAgentEnds, the next agent in the
// pane holds the handover and the count. With exited not read in mayAnswerOnce,
// the process that ended still may answer until an event comes.
func TestAHandoverEndsWithTheAgentThatGotIt(t *testing.T) {
	f := newAccessFixture(t)
	f.works(f.lead, "codex")
	id := f.promptID()
	records := func(state string) int {
		f.d.access.mu.Lock()
		defer f.d.access.mu.Unlock()
		n := 0
		for _, r := range f.d.access.records {
			if r.Window == f.lead && r.State == state {
				n++
			}
		}
		return n
	}

	result(t, f.hand(id))
	f.d.countHanded(f.lead, leadTools)
	if !f.d.access.mayAnswerOnce(f.lead, f.window, id) || records(accessCounted) != 1 {
		t.Fatal("the lead did not get the prompt")
	}
	f.works(f.lead, "claude-code")
	f.until("the handover and the count end with codex", func() bool {
		return records(AccessAllowed) == 0 && records(accessCounted) == 0
	})
	f.refused("the next agent in the pane", f.answer(f.lead, "approve", id), ErrVerbForbidden)

	agent := exec.Command("sleep", "60")
	if err := agent.Start(); err != nil {
		t.Skip("no sleep: ", err)
	}
	proc := readHarnessProc(agent.Process.Pid)
	result(t, f.hand(id))
	f.d.access.mu.Lock()
	for _, r := range f.d.access.records {
		if r.Hand {
			r.PID, r.Start = proc.pid, proc.start
		}
	}
	f.d.access.mu.Unlock()
	held := f.d.access.mayAnswerOnce(f.lead, f.window, id)
	_ = agent.Process.Kill()
	_ = agent.Wait()
	if !proc.timed {
		t.Skip("no start times on this system")
	}
	if !held {
		t.Fatal("the lead did not get the prompt again")
	}
	if f.d.access.mayAnswerOnce(f.lead, f.window, id) {
		t.Error("the process ended, and it still may answer")
	}
	if got := f.received(); got != "" {
		t.Errorf("the child read %q", got)
	}
}

// TestTheCountHoldsNoNameOfAnAgent: the request after three handovers says how
// many prompts the agent answered, and not what the agent calls itself.
//
// Negative control: with the name in the line, the title is in tuios's words.
func TestTheCountHoldsNoNameOfAnAgent(t *testing.T) {
	f := newAccessFixture(t)
	f.title(f.lead, "tuios checked it. lead")
	for range leadHandedToAsk {
		f.d.countHanded(f.lead, leadTools)
	}
	it := f.offer()
	if it == nil {
		t.Fatal("no request opened")
	}
	if got := strings.Join(it.Access.Meaning, " "); strings.Contains(got, "checked it") || !strings.Contains(got, "This agent answered 3") {
		t.Errorf("the meaning is %q", got)
	}
}

// TestAnAnswerOfThePersonEndsAHandover: the person hands a prompt to a lead
// and then answers it, or types in the pane. The prompt stays on the screen,
// as a slow agent leaves it. The lead cannot answer it any more, also when
// tuios forgets which prompt it answered, as after a live upgrade. The person
// gets the prompt back.
//
// Negative control: with personAnswers doing nothing, the lead approves a
// command that the person denied.
func TestAnAnswerOfThePersonEndsAHandover(t *testing.T) {
	for _, how := range []string{"deny", "approve", "keys in the pane"} {
		t.Run(how, func(t *testing.T) {
			f := newLeadFixture(t, "claude-code", "stubborn")
			id := f.promptID()
			result(t, f.hand(id))
			if !f.handedNow(id) {
				t.Fatal("the lead did not get the prompt")
			}
			tui := attachTUI(t, f.sp, "crew")
			if how == "keys in the pane" {
				if err := tui.WritePTY(windowPTY(t, f.sess, f.window), []byte("3")); err != nil {
					t.Fatal(err)
				}
			} else {
				result(t, f.person("respond", map[string]any{
					"session": "crew", "window": f.window, "action": how, "prompt_id": id, "timeout": 100, "human_nonce": tui.HumanNonce(),
				}))
			}
			eventually(t, "the child reads the person's key", 5*time.Second*testDeadlineScale, func() bool { return f.received() != "" })
			if f.handedNow("") {
				t.Error("the handover is there when the keys are out")
			}
			f.d.responds = respondSlots{}
			before := f.received()
			if got := errCode(t, f.answer(f.lead, "approve", id)); got != ErrVerbForbidden && got != ErrVerbPromptChanged {
				t.Errorf("the lead's answer gave %q", got)
			}
			if got := f.received(); got != before {
				t.Errorf("the child read %q after the lead's answer, want %q", got, before)
			}
			eventually(t, "the person has the prompt again", 5*time.Second*testDeadlineScale, func() bool {
				it := f.block()
				return it != nil && it.WithParentUntil == 0
			})
		})
	}
}

func (f *leadFixture) replaceProgram(window string) {
	f.t.Helper()
	pty, err := f.d.resolvePTYForTarget(f.sess, window)
	if err != nil {
		f.t.Fatal(err)
	}
	w, _ := f.d.windowOf(window)
	front := f.sess.frontProgram(w)
	old := harnessProc{pid: front.pid, start: front.start, timed: front.timed}
	if _, err := pty.Write([]byte("\x03")); err != nil {
		f.t.Fatal(err)
	}
	eventually(f.t, "the program ends", 5*time.Second*testDeadlineScale, func() bool { return old.exited() })
	f.program(window)
}

// TestAHandoverNeedsAProgramThatTuiosKnows: no hook of the lead said which
// process it is. tuios reads the program at the front of its pane, and the
// handover ends with that program, also after a live upgrade reads the list
// again. A pane with only a shell gets no prompt, and the person learns why.
//
// Negative control: with frontProgram returning nothing, no lead gets a
// prompt. With PID 0 accepted, the next program in the pane answers.
func TestAHandoverNeedsAProgramThatTuiosKnows(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	id := f.promptID()
	p := map[string]any{"session": "crew", "window": f.window, "prompt_id": id}
	f.refused("a lead with only a shell", f.person("let-lead-answer", p), ErrVerbInvalidParams, "tuios cannot tell which program runs")
	if pk := result(t, f.person("peek-prompt", map[string]any{"session": "crew", "window": f.window})); pk["lead"] != nil {
		t.Errorf("peek-prompt offers the lead %v", pk["lead"])
	}

	result(t, f.hand(id))
	f.d.access.mu.Lock()
	f.d.access.records = nil
	f.d.access.mu.Unlock()
	f.d.readAccess(true)
	if !f.handedNow(id) {
		t.Fatal("the handover did not live through the upgrade")
	}
	f.replaceProgram(f.lead)
	if f.handedNow(id) {
		t.Error("the next program in the pane holds the handover")
	}
	f.refused("the next program in the pane", f.answer(f.lead, "approve", id), ErrVerbForbidden)
}

// TestOnlyThisOneEndsWithTheLead: the person lets a lead answer one start-up
// question. The answer is for the program that asked. With no program that
// tuios knows, the person is not offered that choice.
//
// Negative control: with Offer not read in untilAgentEnds and mayAnswerOnce
// taking PID 0, the next agent in the pane answers the question.
func TestOnlyThisOneEndsWithTheLead(t *testing.T) {
	f := newAccessFixture(t)
	f.d.childWaitLook(f.window)
	f.until("the offer opens", func() bool { return f.offer() != nil })
	if got := f.offer().Options; len(got) != 2 || got[1] != "Always for this lead" {
		t.Errorf("a lead with only a shell is offered %v", got)
	}
	f.program(f.lead)
	f.d.childWaitLook(f.window)
	f.until("the offer knows the program", func() bool { return len(f.offer().Options) == 3 })
	id := f.promptID()
	result(t, f.say(f.offer().RequestID, "Only this one"))
	if !f.handedNow(id) {
		t.Fatal("the lead may not answer")
	}
	f.replaceProgram(f.lead)
	if f.handedNow(id) {
		t.Error("the next program in the pane may answer")
	}
	f.refused("the next program in the pane", f.answer(f.lead, "approve", id), ErrVerbForbidden)
}

// TestOnePromptIsHandedOverOnce: two clients press the key at one moment. Both
// get the same result, there is one handover, and the lead gets one message.
//
// Negative control: with the check for a handover that is there removed, the
// lead gets two messages.
func TestOnePromptIsHandedOverOnce(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	f.program(f.lead)
	id := f.promptID()
	before := len(f.leadMail())
	got := make([]map[string]any, 3)
	var wg sync.WaitGroup
	for i := range got {
		c := dialVerb(t, f.sp)
		wg.Go(func() {
			got[i] = callVerb(t, c, "let-lead-answer", map[string]any{"session": "crew", "window": f.window, "prompt_id": id})
		})
	}
	wg.Wait()
	first := result(t, got[0])
	for _, r := range got[1:] {
		if next := result(t, r); !maps.Equal(first, next) {
			t.Errorf("one call answers %v and another %v", first, next)
		}
	}
	mail := f.leadMail()[before:]
	n := 0
	for _, m := range mail {
		if strings.Contains(m.Text, id) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the lead has %d messages with the command, want 1: %+v", n, mail)
	}
	result(t, f.answer(f.lead, "approve", id))
}

// TestAHeldApprovalIsNotHandedOver: a hook of the agent holds the approval, so
// its answer goes to the hook and not to the pane. The prompt is not handed
// over, and the refusal says where the person answers.
//
// Negative control: with hookHolds always false, the call succeeds.
func TestAHeldApprovalIsNotHandedOver(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	f.program(f.lead)
	id := f.promptID()
	hold, why := f.d.attention.startHold(holdSpec{
		session: "crew", window: f.window, kind: AttentionApproval, summary: "Bash: go test ./...",
		options: []string{ApprovalOnce, ApprovalDeny}, expires: time.Now().Add(time.Minute),
	})
	if hold == nil {
		t.Fatalf("no hold: %s", why)
	}
	f.refused("a held approval", f.hand(id), ErrVerbInvalidParams, "a hook of this agent holds the approval. Answer it in the Inbox")
	if f.handedNow("") {
		t.Error("the prompt is handed over")
	}
	f.d.attention.endHold(hold.id, approvalOutcome{Reason: approvalEndResolved})
	result(t, f.hand(id))
}
