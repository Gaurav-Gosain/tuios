package session

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func setAgentStateVerb(t *testing.T, c *verbConn, params string) map[string]any {
	t.Helper()
	return result(t, c.call(t, `{"id":1,"verb":"set-agent-state","params":`+params+`}`))
}

func TestSetAgentStateStoresKindOnlyWhileBlocked(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"needs_input","kind":"approval","message":"approve Bash"}`)
	got := result(t, c.call(t, `{"id":2,"verb":"get-agent-state","params":{"session":"work","window":"Window"}}`))
	if got["blocked_by"] != "approval" {
		t.Fatalf("blocked_by = %v, want approval", got["blocked_by"])
	}
	if k := sess.GetState().Windows[0].AgentKind; k != "approval" {
		t.Fatalf("WindowState.AgentKind = %q, want approval", k)
	}

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working"}`)
	if k := sess.GetState().Windows[0].AgentKind; k != "" {
		t.Fatalf("a working report left kind %q behind", k)
	}
}

func TestSetAgentStateIfState(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"done"}`)
	res := setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working","if_state":"needs_input"}`)
	if res["applied"] != false || res["reason"] != "if_state" || res["state"] != "done" {
		t.Fatalf("a report whose if_state did not hold: %v", res)
	}

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"needs_input"}`)
	res = setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working","if_state":"needs_input, unknown"}`)
	if res["applied"] != true || res["state"] != "working" {
		t.Fatalf("a report whose if_state held: %v", res)
	}

	resp := c.call(t, `{"id":1,"verb":"set-agent-state","params":{"session":"work","window":"Window","state":"working","if_state":"blocked"}}`)
	if errCode(t, resp) != ErrVerbInvalidParams {
		t.Fatalf("an unknown if_state state: %v", resp)
	}
}

// TestSetAgentStateRefusesANestedSession is the nested-run case: a claude -p a
// tool call started in the pane runs the same hooks, and its Stop must not mark
// the pane done while the outer turn is still going.
func TestSetAgentStateRefusesANestedSession(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working","harness":"claude-code","agent_session_id":"outer"}`)
	res := setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"done","harness":"claude-code","agent_session_id":"nested"}`)
	if res["applied"] != false || res["reason"] != "foreign_session" {
		t.Fatalf("a nested session's Stop: %v", res)
	}
	if id := sess.GetState().Windows[0].AgentSessionID; id != "outer" {
		t.Fatalf("session id = %q after a refused report, want outer", id)
	}

	res = setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"done","harness":"claude-code","agent_session_id":"outer"}`)
	if res["applied"] != true {
		t.Fatalf("the pane's own Stop: %v", res)
	}

	res = setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"idle","harness":"claude-code","agent_session_id":"next"}`)
	if res["applied"] != true {
		t.Fatalf("a new session at rest: %v", res)
	}
	if id := sess.GetState().Windows[0].AgentSessionID; id != "next" {
		t.Fatalf("session id = %q, want next", id)
	}

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working","harness":"claude-code","agent_session_id":"next"}`)
	res = setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"done"}`)
	if res["applied"] != true {
		t.Fatalf("a plain report: %v", res)
	}
}

// TestSetAgentStateNewSessionInTheSameHarnessTakesOver is the interrupted
// turn: Claude Code fires no Stop when the user presses Esc, so the pane stays
// working, and a /clear or /resume then starts a new session id in the same
// process. That report must take the pane over. A nested run is a different
// process and is still refused.
func TestSetAgentStateNewSessionInTheSameHarnessTakesOver(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working","harness":"claude-code","agent_session_id":"A","harness_pid":4100}`)

	res := setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"done","harness":"claude-code","agent_session_id":"N","harness_pid":4200}`)
	if res["applied"] != false || res["reason"] != "foreign_session" {
		t.Fatalf("a nested run's Stop: %v", res)
	}
	res = setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"done","harness":"claude-code","agent_session_id":"N"}`)
	if res["applied"] != false || res["reason"] != "foreign_session" {
		t.Fatalf("a report with no harness pid: %v", res)
	}

	res = setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"idle","harness":"claude-code","agent_session_id":"B","harness_pid":4100}`)
	if res["applied"] != true || res["state"] != "idle" {
		t.Fatalf("a new session from the same harness process: %v", res)
	}
	if id := sess.GetState().Windows[0].AgentSessionID; id != "B" {
		t.Fatalf("session id = %q, want B", id)
	}
	res = setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working","harness":"claude-code","agent_session_id":"B","harness_pid":4100}`)
	if res["applied"] != true {
		t.Fatalf("B's next turn: %v", res)
	}
}

// TestListVerbsNamesTheHookFields checks list-verbs lists every hook field of
// set-agent-state. tuios agent-hook reads that list to decide what a daemon
// supports, because a daemon ignores a param it does not know rather than
// refusing it, so a field missing here is a field the hook never sends.
func TestListVerbsNamesTheHookFields(t *testing.T) {
	_, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	res := result(t, c.call(t, `{"id":1,"verb":"list-verbs","params":{"verb":"set-agent-state"}}`))
	verbs, _ := res["verbs"].([]any)
	if len(verbs) != 1 {
		t.Fatalf("list-verbs: %v", res)
	}
	have := map[string]bool{}
	for _, p := range verbs[0].(map[string]any)["params"].([]any) {
		have[p.(map[string]any)["name"].(string)] = true
	}
	for _, name := range []string{"kind", "agent_session_id", "transcript_path", "if_state", "harness_pid"} {
		if !have[name] {
			t.Errorf("set-agent-state does not list %s", name)
		}
	}
}

func TestSetAgentStateRefusesAForeignHarnessMidTurn(t *testing.T) {
	d, sp := startTestDaemon(t)
	makeSessionWithWindow(t, d, "work")
	c := dialVerb(t, sp)

	setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"working","harness":"codex"}`)
	res := setAgentStateVerb(t, c, `{"session":"work","window":"Window","state":"done","harness":"claude-code","agent_session_id":"x"}`)
	if res["applied"] != false || res["reason"] != "foreign_harness" {
		t.Fatalf("a claude run nested in codex: %v", res)
	}
}

func TestMatchPaneByProcess(t *testing.T) {
	panes := []paneShell{{"a", "w1", 100}, {"b", "w2", 200}, {"c", "w3", 1}}
	cases := []struct {
		name string
		sid  int
		pids []int
		want string
		by   string
	}{
		{"terminal session", 200, []int{5, 100}, "w2", "tty"},
		{"ancestor after setsid", 999, []int{998, 100, 1}, "w1", "pid"},
		{"init is nobody's pane", 0, []int{1}, "", ""},
		{"nothing matches", 7, []int{8, 9}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := matchPaneByProcess(panes, tc.sid, tc.pids)
			if tc.want == "" {
				if ok {
					t.Fatalf("matched %+v, want nothing", m)
				}
				return
			}
			if !ok || m.pane.windowID != tc.want || m.by != tc.by {
				t.Fatalf("got %+v %v, want %s by %s", m, ok, tc.want, tc.by)
			}
		})
	}
}

func TestNestedHookCannotReplaceDetectedAgent(t *testing.T) {
	for _, source := range []AgentSource{AgentSourceOSC, AgentSourceScreen, AgentSourceProgram} {
		sess, id := bareSessionWithWindow(t)
		_, _, err := sess.ApplyAgentReport(id, AgentReport{State: AgentStateWorking, Source: source, Harness: "codex"})
		if err != nil {
			t.Fatal(err)
		}
		r := AgentReport{State: AgentStateDone, Harness: "claude-code", SessionID: "nested"}
		state, applied, reason, err := sess.applyAgentReport(id, r)
		if err != nil || applied || state != AgentStateWorking || reason != agentRefusedForeignHarness {
			t.Errorf("%s: nested hook returned %s, %v, %q, %v", source, state.Name(), applied, reason, err)
		}
	}
}

func TestNestedHarnessUnderRestingOwner(t *testing.T) {
	sess, id := bareSessionWithWindow(t)
	owner := readHarnessProc(os.Getpid())
	if !owner.timed {
		t.Skip("the system has no process start times")
	}
	child := exec.Command("sleep", "30")
	if err := child.Start(); err != nil {
		t.Skip(err)
	}
	defer func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	}()
	sess.stateMu.Lock()
	sess.setAgentHarnessPID(id, owner.pid, true, false)
	sess.stateMu.Unlock()
	d := &Daemon{}
	if !d.harnessOutsidePane(nil, sess, id, child.Process.Pid, "") || d.harnessOutsidePane(&connState{peerPID: child.Process.Pid}, sess, id, 0, "") || d.harnessOutsidePane(nil, sess, id, owner.pid, "") {
		t.Fatal("the owner and its child must have different rights to the pane")
	}
}

func TestAgentOwnerAfterUpgradeAndCrash(t *testing.T) {
	s, id := bareSessionWithWindow(t)
	child := exec.Command("sleep", "60")
	if err := child.Start(); err != nil {
		t.Skip(err)
	}
	defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
	self, _ := procinfo.ExeID(os.Getpid())
	waitFor(t, "the child runs its own program", func() bool {
		exe, ok := procinfo.ExeID(child.Process.Pid)
		return !ok || exe != self
	})
	r := AgentReport{Harness: "claude-code", State: AgentStateWorking, SessionID: "first", HarnessPID: child.Process.Pid, HarnessIsCaller: true}
	if _, ok, err := s.ApplyAgentReport(id, r); err != nil || !ok {
		t.Fatal(err)
	}
	h := s.handoffRecord()
	next, _ := bareSessionWithWindow(t)
	next.adoptState(h.State, h)
	owner := next.agentHarnessPIDs[id]
	if !owner.timed {
		t.Fatal("upgrade lost the process identity")
	}
	r.SessionID, r.HarnessPID = "second", os.Getpid()
	if _, ok, err := next.ApplyAgentReport(id, r); err != nil || ok {
		t.Fatal("a second process replaced the live owner")
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	if _, ok, reason, err := next.applyAgentReport(id, r); err != nil || !ok {
		t.Fatalf("replacement refused: %s %v", reason, err)
	}
}

func TestFirstAgentReportWaitsForItsWindow(t *testing.T) {
	for _, add := range []bool{true, false} {
		name := "registered"
		if !add {
			name = "failed"
		}
		t.Run(name, func(t *testing.T) {
			d, _ := startTestDaemon(t)
			sess := makeSessionWithWindow(t, d, "first")
			other := sess.GetState().FocusedWindowID
			if err := sess.RenameDaemonWindow(other, "starting"); err != nil {
				t.Fatal(err)
			}
			added := make(chan struct{})
			sess.startingWindows.Store("starting", added)
			done := make(chan *verbError, 1)
			go func() {
				_, verr := d.verbSetAgentState(nil, []byte(`{"session":"first","window":"starting","state":"idle","message":"ready"}`))
				done <- verr
			}()
			select {
			case <-done:
				t.Fatal("the report returned before registration finished")
			case <-time.After(100 * time.Millisecond):
			}
			if add {
				if err := sess.mutateState(func(st *SessionState) error {
					st.Windows = append(st.Windows, WindowState{ID: "starting", Workspace: 1})
					return nil
				}); err != nil {
					t.Fatal(err)
				}
			}
			sess.startingWindows.Delete("starting")
			close(added)
			verr := <-done
			if add {
				if verr != nil || agentStateOf(t, sess, "starting") != AgentStateIdle {
					t.Errorf("the new pane did not receive idle: %v", verr)
				}
			} else if verr == nil || verr.Code != ErrVerbWindowNotFound {
				t.Errorf("a failed add should give window_not_found, got %v", verr)
			}
			if agentStateOf(t, sess, other) != AgentStateNone {
				t.Error("the report changed the pane named after the new pane's ID")
			}
		})
	}
}
