package session

import (
	"strings"
	"testing"
	"time"
)

type jobFixture struct {
	t      *testing.T
	d      *Daemon
	sp     string
	sess   *Session
	lead   string
	window string
	parent *PaneRef
}

func newJobFixture(t *testing.T) *jobFixture {
	t.Helper()
	d, sp := startTestDaemon(t)
	d.mailWake.grace = time.Hour
	f := &jobFixture{t: t, d: d, sp: sp}
	f.sess, f.lead, f.window = twoWindowSession(t, d, "crew")
	f.parent = &PaneRef{Session: "crew", Window: f.lead}
	attributeHarness(t, f.sess, f.window, "antigravity")
	return f
}

func (f *jobFixture) is(state AgentState, source AgentSource) {
	f.t.Helper()
	if _, _, err := f.sess.ApplyAgentReport(f.window, AgentReport{State: state, Source: source, Harness: "antigravity", overJob: state == AgentStateIdle}); err != nil {
		f.t.Fatal(err)
	}
	if got := f.now().AgentState; got != state {
		f.t.Fatalf("the agent is %q, want %q", got.Name(), state.Name())
	}
}

func (f *jobFixture) screen(job bool) {
	f.t.Helper()
	line := strings.Repeat("─", 60)
	rows, foot := []string{line, ">", line}, "? for shortcuts        auto · Gemini Neon · high"
	if job {
		rows, foot = append(rows, "  ● [03:27:09] sleep 10 running", line), foot+" · 1 task(s) · /tasks"
	}
	pty := f.sess.GetPTY(windowPTY(f.t, f.sess, f.window))
	pty.terminalMu.Lock()
	_, _ = pty.terminal.Write([]byte("\x1b[2J\x1b[H" + strings.Join(append(rows, foot), "\r\n")))
	pty.terminalMu.Unlock()
	f.sess.scanPaneForAgent(pty.ID, f.d.agentMatcher.registry)
}

func (f *jobFixture) now() WindowState {
	w, _ := findWindowState(f.sess.GetState(), f.window)
	return w
}

func (f *jobFixture) finished() int {
	items, _, _ := f.d.attention.list(attentionQuery{})
	n := 0
	for _, it := range items {
		if it.Window == f.window && it.Kind == AttentionFinished {
			n += it.Count
		}
	}
	return n
}

func (f *jobFixture) startJob() {
	f.t.Helper()
	runInPane(f.t, f.d, f.sess, f.window, "exec sleep 600")
	f.is(AgentStateWorking, AgentSourceProgram)
	eventually(f.t, "the screen says that the agent waits on its job", 5*time.Second*testDeadlineScale, func() bool {
		f.screen(true)
		return f.now().AgentWaitsOn == "1 background task"
	})
	f.is(AgentStateIdle, AgentSourceScreen)
}

func (f *jobFixture) wait(params map[string]any) map[string]any {
	p := map[string]any{"condition": "agent-state", "until": "idle,done", "timeout": 300}
	for k, v := range params {
		p[k] = v
	}
	return callVerb(f.t, dialVerb(f.t, f.sp), "wait-for", p)
}

// TestWaitForSeesAJobAsWork: an agent rests while its own job runs. wait-for
// does not say that it is idle, for one pane, a session, every session and a
// selector. The timeout says what the agent waits on. When the job ends, a
// wait that runs ends.
//
// Negative control: with agentReached not reading ShownWaitsOn, each wait
// matches at once.
func TestWaitForSeesAJobAsWork(t *testing.T) {
	f := newJobFixture(t)
	f.startJob()
	for what, p := range map[string]map[string]any{
		"one pane":      {"session": "crew", "window": f.window},
		"a session":     {"session": "crew"},
		"every session": {"any_session": true},
		"a selector":    {"select": "session:crew", "every": true},
	} {
		resp := f.wait(p)
		e, _ := resp["error"].(map[string]any)
		if msg, _ := e["message"].(string); e["code"] != ErrVerbTimeout || !strings.Contains(msg, "waits on 1 background task") {
			t.Errorf("%s: the wait answered %v", what, resp)
		}
	}
	got := make(chan map[string]any, 1)
	c := dialVerb(t, f.sp)
	go func() {
		got <- callVerb(t, c, "wait-for", map[string]any{
			"condition": "agent-state", "session": "crew", "window": f.window, "until": "idle", "timeout": 30000,
		})
	}()
	time.Sleep(100 * time.Millisecond)
	f.screen(false)
	if res := result(t, <-got); res["state"] != "idle" {
		t.Errorf("the wait ended with %v", res)
	}
}

// TestATurnEndsOnceWhenItsJobEnds: the rest beside a job is no finished turn.
// The end of the job is one, also when the agent reports done after it. An
// agent that goes on when the job ends finishes at the end of that work.
//
// Negative control: with jobEnded always false, the turn never ends. With no
// settle time, the agent that goes on finishes twice.
func TestATurnEndsOnceWhenItsJobEnds(t *testing.T) {
	seq := func(f *jobFixture, want uint64, what string) {
		f.t.Helper()
		eventually(f.t, what, 6*time.Second*testDeadlineScale, func() bool { return f.now().CompletionSeq == want })
	}
	t.Run("the job ends", func(t *testing.T) {
		f := newJobFixture(t)
		f.startJob()
		if got := f.now().CompletionSeq; got != 0 || f.finished() != 0 {
			t.Fatalf("the rest beside the job counts as %d turns", got)
		}
		f.screen(false)
		seq(f, 1, "the turn ends")
		eventually(t, "the Inbox says so", 5*time.Second*testDeadlineScale, func() bool { return f.finished() == 1 })
		f.is(AgentStateDone, AgentSourceProgram)
		if got := f.now().CompletionSeq; got != 1 || f.finished() != 1 {
			t.Errorf("the report of done makes it %d turns and %d in the Inbox", got, f.finished())
		}
	})
	t.Run("the agent reports done first", func(t *testing.T) {
		f := newJobFixture(t)
		f.startJob()
		f.is(AgentStateDone, AgentSourceProgram)
		f.screen(false)
		seq(f, 1, "the turn ends")
		time.Sleep(jobEndSettle)
		if got := f.now().CompletionSeq; got != 1 {
			t.Errorf("the turn ended %d times", got)
		}
	})
	t.Run("the agent goes on", func(t *testing.T) {
		f := newJobFixture(t)
		f.startJob()
		f.screen(false)
		time.Sleep(200 * time.Millisecond)
		f.is(AgentStateWorking, AgentSourceProgram)
		f.screen(false)
		time.Sleep(jobEndSettle + 300*time.Millisecond)
		if got := f.now().CompletionSeq; got != 0 {
			t.Fatalf("the agent works, and %d turns ended", got)
		}
		f.is(AgentStateDone, AgentSourceProgram)
		seq(f, 1, "the turn ends")
	})
}

// TestADelegatedTaskIsNotDoneBesideItsJob: the parent gets the answer when the
// job of the child has ended, and gets it once.
//
// Negative control: with delegateLook not reading ShownWaitsOn, the task is
// done while the job runs.
func TestADelegatedTaskIsNotDoneBesideItsJob(t *testing.T) {
	f := newJobFixture(t)
	started := time.Now().Add(-time.Second).UnixMilli()
	if err := f.sess.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, f.window)
		if err != nil {
			return err
		}
		st.Windows[i].Delegation = &Delegation{Role: "general", State: delegateWorking, Parent: f.parent, StartedAt: started}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.d.delegates.add(f.window, &delegatePending{parent: f.parent, baseline: 0})
	f.startJob()
	f.d.delegateLook(f.window, false)
	if got := f.now().Delegation.State; got != delegateWorking {
		t.Fatalf("the task is %q while the job runs", got)
	}
	f.screen(false)
	eventually(t, "the task is done", 6*time.Second*testDeadlineScale, func() bool { return f.now().Delegation.State == delegateDone })
	if mail := f.d.agents.unreadFor(sidOf(f.d, "crew"), f.lead); len(mail) != 1 {
		t.Errorf("the parent has %d messages, want 1: %+v", len(mail), mail)
	}
}
