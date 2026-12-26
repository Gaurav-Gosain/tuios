package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

func (e *endedCrew) shell(name, program string, typed bool) (string, *PTY) {
	e.t.Helper()
	cwd := filepath.Join(e.dir, name)
	if err := os.MkdirAll(cwd, 0o700); err != nil {
		e.t.Fatal(err)
	}
	e.t.Setenv("SHELL", program)
	id := result(e.t, callP(e.c, e.t, "new-window", map[string]any{"session": "crew", "name": name, "cwd": cwd}))["window_id"].(string)
	result(e.t, callP(e.c, e.t, "set-agent-session", map[string]any{"session": "crew", "window": id, "harness": "claude-code", "agent_session_id": "conv-" + name}))
	if err := e.sess.mutateState(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, id)
		if err == nil {
			st.Windows[i].AgentLaunch = &AgentLaunch{Harness: "claude-code", SessionID: "conv-" + name, Options: []string{"--model", "opus"}, Typed: typed}
		}
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
	w, _ := findWindowState(e.sess.GetState(), id)
	pty := e.sess.GetPTY(w.PTYID)
	if !waitShellPrompt(e.t.Context(), pty, time.Now().Add(10*time.Second), resumeShellQuiet) {
		e.t.Fatal("the shell shows no prompt")
	}
	e.d.openResumeRow(AttentionItem{Kind: AttentionResume, Session: "crew", Window: id, Harness: "claude-code", AgentSessionID: "conv-" + name})
	return id, pty
}

func (e *endedCrew) write(pty *PTY, text string) {
	e.t.Helper()
	if _, err := pty.Write([]byte(text)); err != nil {
		e.t.Fatal(err)
	}
}

// TestAResumeNeverRunsTheTextOfThePerson: a command that stands at the prompt
// is never run by a resume. The agent starts in a new pane, the text stays, and
// the row says so first. It holds for a shell with prompt marks and for one
// with none, and for an agent that tuios started and one that a person started.
func TestAResumeNeverRunsTheTextOfThePerson(t *testing.T) {
	for _, tc := range []struct {
		name, shell string
		typed       bool
	}{
		{"marks", "bash", true},
		{"no marks", "sh", true},
		{"started by tuios", "bash", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program, err := exec.LookPath(tc.shell)
			if err != nil {
				t.Skip(err)
			}
			e := newEndedCrew(t)
			id, pty := e.shell("ui", program, tc.typed)
			e.write(pty, "echo ran > precious; ")
			waitPaneHolds(t, e.c, "crew", id, "echo ran > precious;")
			eventually(t, "the row says that a new pane opens", 5*time.Second, func() bool { it, _ := e.offer(id); return it.NewPane })
			got := e.resume(id)
			eventually(t, "the agent runs", 5*time.Second, func() bool { return e.starts("ui") == 1 })
			if _, err := os.Stat(filepath.Join(e.dir, "ui", "precious")); err == nil {
				t.Fatal("the resume ran the text at the prompt")
			}
			fresh, _ := got["window_id"].(string)
			if got["new_pane"] != true || fresh == id || got["typed"] != true {
				t.Fatalf("resume-agent answered %v, want a new pane", got)
			}
			eventually(t, "the text is at the prompt", 5*time.Second, func() bool {
				return strings.Contains(strings.Join(strings.Fields(capturePane(t, e.c, "crew", id)), ""), "precious;")
			})
			if text := strings.Join(strings.Fields(capturePane(t, e.c, "crew", id)), ""); strings.Contains(text, "conv-ui") {
				t.Errorf("the old pane has the command:\n%s", text)
			}
			old, _ := findWindowState(e.sess.GetState(), id)
			w, _ := findWindowState(e.sess.GetState(), fresh)
			if old.AgentSessionID != "" || w.AgentSessionID != "conv-ui" || w.CustomName != "ui" || windowLabelOf(&old) == "ui" || w.Workspace != old.Workspace {
				t.Errorf("the conversation is in the old pane as %q and in the new one as %q, named %q", old.AgentSessionID, w.AgentSessionID, w.CustomName)
			}
			if _, ok := e.offer(id); ok {
				t.Error("the row is still open")
			}
		})
	}
}

// TestAResumeTypesOnlyAtAnEmptyPrompt is the other half: a new shell, and one
// whose last command ended, take the line in their own pane.
func TestAResumeTypesOnlyAtAnEmptyPrompt(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip(err)
	}
	for _, used := range []bool{false, true} {
		e := newEndedCrew(t)
		id, pty := e.shell("ui", bash, true)
		if used {
			e.write(pty, "echo o'n'e\r")
			waitPaneHolds(t, e.c, "crew", id, "\none")
			eventually(t, "the prompt is empty", 10*time.Second, func() bool { return pty.readPrompt().empty })
		}
		if got := e.resume(id); got["new_pane"] != nil || got["window_id"] != id {
			t.Errorf("used=%v: resume-agent answered %v, want the same pane", used, got)
		}
		eventually(t, "the agent runs", 5*time.Second, func() bool { return e.starts("ui") == 1 })
	}
}

// TestAnAgentOfTuiosStartsWithNoShell: a pane that holds a new shell since the
// restart, and that nobody typed in, runs the agent as start-agent does.
func TestAnAgentOfTuiosStartsWithNoShell(t *testing.T) {
	e := newEndedCrew(t)
	id, pty := e.shell("ui", "/bin/sh", false)
	shell := pty.ShellPID()
	if got := e.resume(id); got["new_pane"] != nil || got["window_id"] != id {
		t.Fatalf("resume-agent answered %v, want the same pane", got)
	}
	eventually(t, "the agent runs", 5*time.Second, func() bool { return e.starts("ui") == 1 })
	w, _ := findWindowState(e.sess.GetState(), id)
	if w.ShellPID == shell || w.PTYID == pty.ID {
		t.Error("the shell still holds the pane")
	}
	if text := capturePane(t, e.c, "crew", id); strings.Contains(text, "--resume") {
		t.Errorf("tuios typed the command:\n%s", text)
	}
	if got := e.argv("ui"); !slices.Contains(got, "opus") {
		t.Errorf("the agent got %q", got)
	}
}

// TestAnAgentThatDoesNotStartKeepsItsRow: an agent that ends at once is not
// resumed. Its row comes back with the reason, and the next resume still has
// the options.
func TestAnAgentThatDoesNotStartKeepsItsRow(t *testing.T) {
	fails := func(e *endedCrew, id string, starts int) {
		t := e.t
		t.Helper()
		e.end("ui", "3")
		e.resume(id)
		eventually(t, "the agent ends at once", 5*time.Second, func() bool { return e.starts("ui") == starts })
		eventually(t, "the row is back", 8*time.Second, func() bool {
			it, ok := e.offer(id)
			return ok && it.Ended == "it did not start (exit status 3)"
		})
		w, _ := findWindowStatePtr(e.sess.GetState(), id)
		plan, err := e.d.planOf("crew", w)
		if err != nil || !slices.Contains(plan.argv, "opus") || len(plan.left) > 0 {
			t.Errorf("the next resume runs %q and omits %q, %v", plan.argv, plan.left, err)
		}
	}
	t.Run("in its pane", func(t *testing.T) {
		for _, led := range []bool{true, false} {
			e := newEndedCrew(t)
			id := e.start("ui", "claude", led, "--model", "opus")
			e.end("ui", "kill")
			eventually(t, "the row", 5*time.Second, func() bool { _, ok := e.offer(id); return ok })
			fails(e, id, 2)
		}
	})
	t.Run("typed", func(t *testing.T) {
		bash, err := exec.LookPath("bash")
		if err != nil {
			t.Skip(err)
		}
		e := newEndedCrew(t)
		id, _ := e.shell("ui", bash, true)
		if err := e.sess.mutateState(func(st *SessionState) error {
			i, err := findWindowStateIndex(st.Windows, id)
			if err == nil {
				st.Windows[i].AgentLaunch, st.Windows[i].AgentFlags = nil, &KeptFlags{Harness: "claude-code", SessionID: "conv-ui", Flags: []string{"--model", "opus"}}
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		fails(e, id, 1)
	})
}

// TestAnOptionThatIsLeftOutKeepsItsOwnRow: the row for several agents and the
// command for all do not hold an agent whose option tuios omits. Its own row
// names the option, and each option after the first that tuios does not know.
func TestAnOptionThatIsLeftOutKeepsItsOwnRow(t *testing.T) {
	e := newEndedCrew(t)
	names := []string{"a1", "a2", "free"}
	ids := map[string]string{}
	for _, n := range names {
		args := []string{"--model", "opus"}
		if n == "free" {
			args = []string{"--deny-net", "--permission-mode", "plan"}
		}
		ids[n] = e.start(n, "claude", true, args...)
	}
	for _, n := range names {
		e.end(n, "kill")
	}
	eventually(t, "three rows", 5*time.Second, func() bool { return len(e.d.resumeCandidates("", "")) == 3 })
	one, _ := e.offer(ids["a1"])
	two, _ := e.offer(ids["a2"])
	free, _ := e.offer(ids["free"])
	if one.Batch == "" || one.Batch != two.Batch || free.Batch != "" {
		t.Errorf("the batches are %q, %q and %q, want the last one empty", one.Batch, two.Batch, free.Batch)
	}
	if want := []string{"--deny-net", "--permission-mode"}; !slices.Equal(free.LeftOut, want) || !strings.Contains(free.Summary, "Omitted --deny-net, --permission-mode") {
		t.Errorf("the row names %q in %q, want %q", free.LeftOut, free.Summary, want)
	}
	res := result(t, callP(e.c, t, "resume-agent", map[string]any{"all": true}))
	eventually(t, "the two others run", 15*time.Second, func() bool { return e.starts("a1") == 2 && e.starts("a2") == 2 })
	for _, a := range res["agents"].([]any) {
		row := a.(map[string]any)
		msg, _ := row["error"].(string)
		if held := row["name"] == "free"; held != (msg != "") || held && (row["typed"] != false || !strings.Contains(msg, "tuios omits --deny-net, --permission-mode") || !strings.Contains(msg, "tuios resume-agent -s crew -w ")) {
			t.Errorf("the line is %v", row)
		}
	}
	time.Sleep(resumeSettlePoll)
	if _, ok := e.offer(ids["free"]); !ok || e.starts("free") != 1 {
		t.Error("the command for all started the agent with the option that tuios omits")
	}
	e.resume(ids["free"])
	eventually(t, "the person starts it by its own row", 10*time.Second, func() bool { return e.starts("free") == 2 })
}

// TestAResumeRowSurvivesTheDaemon: the next daemon has the rows and the resume
// that waits, and no row whose conversation runs again or is gone.
func TestAResumeRowSurvivesTheDaemon(t *testing.T) {
	e := newEndedCrew(t)
	ids := map[string]string{}
	ids["runs"], _ = e.shell("runs", "/bin/sh", true)
	for _, n := range []string{"asks", "waits"} {
		ids[n] = e.start(n, "claude", true)
		if _, _, err := e.sess.ApplyAgentReport(ids[n], AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
			t.Fatal(err)
		}
		e.end(n, "kill")
	}
	eventually(t, "three rows", 5*time.Second, func() bool { return len(e.d.resumeCandidates("", "")) == 3 })
	setMemory(t, 1<<30, 64<<30)
	e.resume(ids["waits"])
	path := filepath.Join(t.TempDir(), "items.json")
	e.d.attention.path = path
	e.d.attention.submit(true)
	e.d.attention.file.wait()
	if _, _, err := e.sess.ApplyAgentReport(ids["runs"], AgentReport{State: AgentStateWorking, Source: AgentSourceReport, Harness: "claude-code"}); err != nil {
		t.Fatal(err)
	}
	next, _ := recordingAttention()
	next.keepsResume = e.d.resumeKept
	adopted, _ := e.offer(ids["waits"])
	adopted.ID, adopted.WaitsFor = "", ""
	next.openResume(adopted)
	next.load(path, func(string, string) bool { return true })
	got := map[string]string{}
	for _, it := range openItems(t, next) {
		if it.Kind == AttentionResume {
			got[it.Name] = it.WaitsFor + " " + it.Ended
		}
	}
	const why = "it was killed (signal 9)"
	if len(got) != 2 || got["asks"] != " "+why || got["waits"] != resumeWaitsMemory+" "+why {
		t.Fatalf("the next daemon has the rows %q", got)
	}
}

// TestWhatThePromptHolds: only an empty prompt takes a line. The mark of a new
// prompt after the text does not prove that the text is gone, unless a command
// ran in between.
func TestWhatThePromptHolds(t *testing.T) {
	base := time.Now().Add(-time.Minute)
	at := func(s int) time.Time { return base.Add(time.Duration(s) * time.Second) }
	type step struct {
		at    int
		text  string
		marks []vt.SemanticMarkerType
	}
	prompt := []vt.SemanticMarkerType{vt.MarkerPromptStart, vt.MarkerCommandStart}
	ran := append([]vt.SemanticMarkerType{vt.MarkerCommandExecuted, vt.MarkerCommandFinished}, prompt...)
	for _, tc := range []struct {
		name  string
		steps []step
		want  bool
	}{
		{"a new prompt", []step{{1, "", prompt}}, true},
		{"text", []step{{1, "", prompt}, {2, "rm ", nil}}, false},
		{"focus reports are no text", []step{{1, "", prompt}, {2, "\x1b[I", nil}}, true},
		{"enter on an empty line", []step{{1, "", prompt}, {2, "\r", nil}, {3, "", prompt}}, true},
		{"a command that ended", []step{{1, "", prompt}, {2, "ls\r", nil}, {3, "", ran}}, true},
		{"text typed while it ran", []step{{1, "", prompt}, {2, "ls\r", nil}, {3, "rm ", nil}, {4, "", ran}}, false},
		{"a second line", []step{{1, "", prompt}, {2, "ls\r", nil}, {3, "", ran}, {4, "rm ", nil}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &PTY{}
			p.lastOutput.Store(base.UnixNano())
			for _, s := range tc.steps {
				for _, m := range s.marks {
					p.shell.note(vt.SemanticMarker{Type: m, ExitCode: -1}, at(s.at), markContext{})
				}
				if s.text != "" {
					_, commandRan, _ := p.shell.promptTimes()
					p.line.note([]byte(s.text), commandRan, at(s.at))
				}
			}
			if got := p.readPrompt(); got.empty != tc.want {
				t.Errorf("the prompt is %+v, want empty=%v", got, tc.want)
			}
			var next paneLine
			next.restore(p.line.handoffState(), time.Now())
			p.line.restore(next.handoffState(), time.Now())
			if got := p.readPrompt(); got.empty != tc.want {
				t.Errorf("after a live upgrade the prompt is %+v, want empty=%v", got, tc.want)
			}
		})
	}
	var old paneLine
	old.restore(handoffLine{}, time.Now())
	if touched, _, open := old.read(); !touched || open.IsZero() {
		t.Error("a pane from an older daemon counts as empty")
	}
}

// TestAResumedAgentHasTheModeOfItsStart: the mode that a restored pane keeps
// for its agent holds again from the resume, in each way tuios resumes one, and
// not after a start that failed.
func TestAResumedAgentHasTheModeOfItsStart(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip(err)
	}
	for _, tc := range []struct {
		name         string
		typed, text  bool
		fails, holds bool
		leaves       bool
	}{
		{name: "in its pane", holds: true},
		{name: "typed", typed: true, holds: true},
		{name: "in a new pane", typed: true, text: true, holds: true},
		{name: "typed and failed", typed: true, fails: true},
		{name: "typed and left", typed: true, leaves: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEndedCrew(t)
			id, pty := e.shell("ui", bash, tc.typed)
			changePane(t, e.sess, id, func(w *WindowState) {
				w.AgentStart, w.OpenerLimit = &AgentStart{Harness: "claude-code", Idle: true}, &AgentStart{Harness: "codex"}
			})
			if tc.text {
				e.write(pty, "echo some text")
				waitPaneHolds(t, e.c, "crew", id, "echo some text")
			}
			if tc.fails {
				e.end("ui", "3")
			}
			fresh, _ := e.resume(id)["window_id"].(string)
			if (fresh != id) != tc.text {
				t.Fatalf("the agent is in pane %s, and the old pane is %s", fresh, id)
			}
			eventually(t, "the agent runs", 5*time.Second, func() bool { return e.starts("ui") == 1 })
			if tc.leaves {
				e.end("ui", "0")
			}
			eventually(t, "the mode of the start", 8*time.Second, func() bool {
				w, _ := findWindowState(e.sess.GetState(), fresh)
				_, row := e.offer(fresh)
				return w.AgentStart != nil && w.AgentStart.Idle == !tc.holds && row == tc.fails
			})
			if w, _ := findWindowState(e.sess.GetState(), fresh); w.OpenerLimit == nil || w.OpenerLimit.Harness != "codex" {
				t.Errorf("the limit of the opener is %+v", w.OpenerLimit)
			}
			if w, _ := findWindowState(e.sess.GetState(), id); tc.text && (w.AgentStart == nil || !w.AgentStart.Idle) {
				t.Errorf("the old pane, with only a shell, has %+v", w.AgentStart)
			}
		})
	}
}
