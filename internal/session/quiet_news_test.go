package session

import (
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func (f *jobFixture) paints(rows ...string) {
	f.t.Helper()
	pty := f.sess.GetPTY(windowPTY(f.t, f.sess, f.window))
	pty.terminalMu.Lock()
	_, _ = pty.terminal.Write([]byte("\x1b[2J\x1b[H" + strings.Join(rows, "\r\n")))
	pty.terminalMu.Unlock()
	f.sess.scanPaneForAgent(pty.ID, f.d.agentMatcher.registry)
}

// TestASignInScreenOfALoadIsNoSignIn: an agent that loads draws its sign-in
// screen for a moment and then its prompt box. Nobody has to sign in. A
// sign-in screen that stays is one.
//
// Negative control: with signInWait always zero, the state is needs_input at
// the first look.
func TestASignInScreenOfALoadIsNoSignIn(t *testing.T) {
	f := newJobFixture(t)
	clock := newStepClock(f.d, f.sess)
	runInPane(t, f.d, f.sess, f.window, "exec sleep 600")
	signIn := []string{"Welcome to Antigravity CLI", "", "Sign in with Google to continue."}
	f.paints(signIn...)
	if got := f.now().AgentState; got == AgentStateNeedsInput {
		t.Fatal("the first look at a sign-in screen asks the person")
	}
	f.screen(false)
	clock.step(signInSettle)
	time.Sleep(500 * time.Millisecond)
	if got := f.now().AgentState; got == AgentStateNeedsInput {
		t.Fatal("the agent is at its prompt, and it reads needs_input")
	}
	began := time.Now()
	f.paints(signIn...)
	clock.step(signInSettle - 3*time.Second)
	time.Sleep(300 * time.Millisecond)
	if asks := f.now().AgentState == AgentStateNeedsInput; asks && clock.since(began) < signInSettle {
		t.Fatal("a sign-in screen asks the person before it stays")
	}
	clock.step(3 * time.Second)
	eventually(t, "a sign-in screen that stays asks the person", signInSettle+5*time.Second*testDeadlineScale, func() bool {
		return f.now().AgentState == AgentStateNeedsInput
	})
	if w := f.now(); agentBlockedBy(w) != harness.PromptKindAuth || clock.since(began) < signInSettle {
		t.Errorf("after %v the agent waits on %q", clock.since(began), agentBlockedBy(w))
	}
}

// TestALeadHearsOnceOfAPromptForThePerson: an agent that starts leaves its
// prompt and comes back to it. The lead cannot answer it, so it hears of it
// once, and only when the prompt stands.
//
// Negative control: with goOn not called, the lead gets a mail after the gap.
func TestALeadHearsOnceOfAPromptForThePerson(t *testing.T) {
	f := newLeadFixture(t, "claude-code", "tool")
	clock := newStepClock(f.d, f.sess)
	report := func(state AgentState, kind string) {
		t.Helper()
		if _, _, err := f.sess.ApplyAgentReport(f.window, AgentReport{State: state, Kind: kind, Message: "Bash: ls", Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		report(AgentStateWorking, "")
		report(AgentStateNeedsInput, "approval")
		time.Sleep(300 * time.Millisecond)
	}
	if got := f.leadMail(); len(got) != 0 {
		t.Fatalf("the lead has %d messages while the prompt comes and goes: %+v", len(got), got)
	}
	clock.step(childUnreadAfter)
	f.mailOf(1)
	report(AgentStateIdle, "")
	time.Sleep(300 * time.Millisecond)
	report(AgentStateNeedsInput, "approval")
	time.Sleep(300 * time.Millisecond)
	clock.step(childUnreadAfter)
	time.Sleep((childLookTries + 2) * childLookEvery)
	if got := f.leadMail(); len(got) != 1 {
		t.Errorf("%d messages for one prompt that only the person answers: %+v", len(got), got)
	}
}

// TestAStartIsNoFinishedTurn: an agent draws a spinner while it loads, and its
// hook reports a rest when the conversation starts. Nothing ended, however
// long the load took. The turn after it is one.
//
// Negative control: with SessionStart not read in applyAgentReport, the load
// is a turn.
func TestAStartIsNoFinishedTurn(t *testing.T) {
	f := newJobFixture(t)
	f.sess.setAgentParent(f.window, &agentParent{ref: *f.parent, link: AgentLink{Root: *f.parent, Depth: 1}})
	news := func() bool {
		_, _, _, ok := f.d.newsLineOf(newsLead{ref: *f.parent}, childNews{session: "crew", window: f.window, at: time.Now().UnixNano(), finished: true})
		return ok
	}
	reports := func(r AgentReport) {
		t.Helper()
		r.Harness = "antigravity"
		if _, _, err := f.sess.ApplyAgentReport(f.window, r); err != nil {
			t.Fatal(err)
		}
	}
	reports(AgentReport{State: AgentStateWorking, Source: AgentSourceOSC})
	backdateTurn(t, f.sess, f.window, time.Minute)
	reports(AgentReport{State: AgentStateIdle, Source: AgentSourceReport, SessionStart: true})
	if got := f.now().CompletionSeq; got != 0 || f.finished() != 0 || news() {
		t.Errorf("the start of the agent is %d turns, %d in the Inbox, news for the lead: %v", got, f.finished(), news())
	}
	reports(AgentReport{State: AgentStateWorking, Source: AgentSourceReport})
	reports(AgentReport{State: AgentStateDone, Source: AgentSourceReport})
	if got := f.now().CompletionSeq; got != 1 || !news() {
		t.Errorf("the turn after the start is %d turns, news for the lead: %v", got, news())
	}
}

func TestNewsWaitsForTheBackgroundJob(t *testing.T) {
	f := newJobFixture(t)
	f.sess.setAgentParent(f.window, &agentParent{ref: *f.parent, link: AgentLink{Root: *f.parent, Depth: 1}})
	news := func() bool {
		_, _, _, ok := f.d.newsLineOf(newsLead{ref: *f.parent}, childNews{session: "crew", window: f.window, at: time.Now().UnixNano(), finished: true})
		return ok
	}
	f.startJob()
	f.is(AgentStateDone, AgentSourceProgram)
	if got := f.now(); got.CompletionSeq != 0 || f.finished() != 0 || news() {
		t.Fatalf("done over a job: %d turns, %d in the Inbox, news %v", got.CompletionSeq, f.finished(), news())
	}
	f.screen(false)
	eventually(t, "the turn ends with the job", 6*time.Second*testDeadlineScale, func() bool { return f.now().CompletionSeq == 1 && news() })
}

// TestALimitIsToldOncePerReset: mail wakes an agent on its usage limit, and it
// stops on the same limit again.
func TestALimitIsToldOncePerReset(t *testing.T) {
	var ends agentEndTable
	var got []bool
	for _, limit := range []string{"2:10am", "2:10am", "7:10am", "7:10am", "", "7:10am"} {
		line := newsLine{window: "w", limit: limit}
		got = append(got, !ends.limitTold("lead", line))
		if !ends.limitTold("lead", line) {
			ends.recordLimit("lead", line.window, line.limit)
		}
	}
	if want := []bool{true, false, true, false, true, true}; !slices.Equal(got, want) {
		t.Errorf("told %v, want %v", got, want)
	}
}

// TestAnAgentThatEndsIsToldOnce: the agent leaves its pane, and tuios learns
// seconds later that it was killed. The lead gets both in one mail.
//
// Negative control: with the wait of goneLeft left at newsGather, the first
// mail goes out before the end is known.
func TestAnAgentThatEndsIsToldOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var told atomic.Int32
		ends := agentEndTable{tell: func(newsLead, uint64) { told.Add(1) }}
		lead := newsLead{ref: PaneRef{Session: "crew", Window: "lead"}}
		ends.add(lead, time.Now(), nil, childNews{window: "w", gone: goneLeft})
		time.Sleep(newsGather + 500*time.Millisecond)
		if n := told.Load(); n != 0 {
			t.Fatal("the lead hears that the agent left before tuios knows why")
		}
		ends.add(lead, time.Now(), []agentEnd{{window: "w", why: "it was killed (signal 9)"}}, childNews{})
		eventually(t, "the mail goes out", agentEndLongest*testDeadlineScale, func() bool { return told.Load() == 1 })
		if b, _ := ends.take(lead.key(), 0); b == nil || len(b.ends) != 1 || len(b.news) != 1 {
			t.Errorf("the one mail does not hold both: %+v", b)
		}
		ends.add(lead, time.Now(), []agentEnd{{window: "v", why: "it was killed (signal 9)"}}, childNews{})
		began := time.Now()
		ends.add(lead, began, nil, childNews{window: "v", gone: goneLeft})
		eventually(t, "the mail about an end that is known goes out", agentEndLongest*testDeadlineScale, func() bool { return told.Load() == 2 })
		if d := time.Since(began); d > agentEndLongest {
			t.Errorf("an end that is known waits %v", d)
		}
	})
}
