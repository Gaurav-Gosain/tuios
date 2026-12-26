package session

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tuios.dev/vt"
)

func echoHarness(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	manifest := `schema_version = 1
id             = "echoer"
display_name   = "Echoer"

[detect]
comm = ["echoer-agent"]

[resume]
argv = ["echo", "resumed-{session_id}"]
`
	if err := os.WriteFile(filepath.Join(dir, "echoer.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TUIOS_HARNESS_DIR", dir)
}

func savedAgentSession(name string) *SessionState {
	return &SessionState{
		Name:             name,
		CurrentWorkspace: 1,
		Width:            120,
		Height:           40,
		Windows: []WindowState{
			{ID: "win-agent", Title: "agent", Width: 60, Height: 40, Workspace: 1, PTYID: "dead-1",
				AgentState: AgentStateWorking, AgentHarness: "echoer",
				AgentSessionID: "5f1c-9a3d", AgentSessionHarness: "echoer"},
			{ID: "win-aider", Title: "aider", Width: 60, Height: 40, Workspace: 1, PTYID: "dead-2",
				AgentState: AgentStateIdle, AgentHarness: "aider",
				AgentSessionID: "a1", AgentSessionHarness: "aider"},
			{ID: "win-remote", Title: "remote", Width: 60, Height: 40, Workspace: 1, PTYID: "dead-3",
				Host: "build", AgentState: AgentStateWorking, AgentHarness: "echoer",
				AgentSessionID: "r1", AgentSessionHarness: "echoer"},
			{ID: "win-plain", Title: "plain", Width: 60, Height: 40, Workspace: 1, PTYID: "dead-4"},
			{ID: "win-ended", Title: "ended", Width: 60, Height: 40, Workspace: 1, PTYID: "dead-5",
				AgentSessionID: "e1-ended", AgentSessionHarness: "echoer"},
		},
	}
}

func capturePane(t *testing.T, c *verbConn, session, window string) string {
	t.Helper()
	res := result(t, c.call(t, `{"id":1,"verb":"capture-pane","params":{"session":"`+session+`","window":"`+window+`"}}`))
	content, _ := res["content"].(string)
	return content
}

func waitPaneHolds(t *testing.T, c *verbConn, session, window, want string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second * testDeadlineScale)
	for {
		text := capturePane(t, c, session, window)
		if strings.Contains(text, want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("pane %s never showed %q; it shows:\n%s", window, want, text)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// TestRestoreKeepsTheConversationID is the gap under the whole feature: the
// state file kept each pane's agent_session_id, and the restore dropped it,
// because the id is daemon-owned and the restore's state push took daemon
// fields from the empty session it had just created. A window from another
// machine loses it on purpose.
func TestRestoreKeepsTheConversationID(t *testing.T) {
	echoHarness(t)
	d, _ := startTestDaemon(t)
	d.resumeAgents = resumeModeOff

	sess, err := d.restoreSession(savedAgentSession("keep"))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	got := map[string]WindowState{}
	for _, w := range sess.GetState().Windows {
		got[w.ID] = w
	}
	if w := got["win-agent"]; w.AgentSessionID != "5f1c-9a3d" || w.AgentSessionHarness != "echoer" {
		t.Errorf("the restored pane lost its conversation: id %q harness %q", w.AgentSessionID, w.AgentSessionHarness)
	}
	if w := got["win-aider"]; w.AgentSessionID != "a1" {
		t.Errorf("a pane whose harness cannot resume lost its id %q; it is still worth keeping", w.AgentSessionID)
	}
	if w := got["win-remote"]; w.AgentSessionID != "" || w.AgentSessionHarness != "" {
		t.Errorf("a pane that ran on another machine kept that machine's conversation %q", w.AgentSessionID)
	}
	if w := got["win-ended"]; w.AgentSessionID != "e1-ended" {
		t.Errorf("a pane whose agent had exited lost its id %q; resume-agent still needs it", w.AgentSessionID)
	}
}

// TestRestoreOffersOnlyWhatWasRunning is the pane where the person quit the
// agent and went back to shell work before the restart. Its id is kept, so it
// can still be resumed by hand, but the restore does not offer it: no Resume
// row in ask mode and nothing typed in auto mode.
func TestRestoreOffersOnlyWhatWasRunning(t *testing.T) {
	echoHarness(t)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)

	if _, err := d.restoreSession(savedAgentSession("ended-ask")); err != nil {
		t.Fatalf("restore: %v", err)
	}
	waitAttention(t, c, "the running pane's offer", hasKind(AttentionResume, "win-agent"))
	if hasKind(AttentionResume, "win-ended")(mustList(t, c)) {
		t.Error("ask mode offered a conversation whose agent had already exited")
	}

	d.resumeAgents = resumeModeAuto
	if _, err := d.restoreSession(savedAgentSession("ended-auto")); err != nil {
		t.Fatalf("restore: %v", err)
	}
	waitPaneHolds(t, c, "ended-auto", "win-agent", "resumed-5f1c-9a3d")
	time.Sleep(time.Second)
	if text := capturePane(t, c, "ended-auto", "win-ended"); strings.Contains(text, "resumed-") {
		t.Errorf("auto mode typed into a pane whose agent had exited:\n%s", text)
	}

	res := result(t, c.call(t, `{"id":1,"verb":"resume-agent","params":{"session":"ended-auto","window":"win-ended","dry_run":true}}`))
	if res["command"] != "echo resumed-e1-ended" {
		t.Errorf("resume-agent by hand on the ended pane answered %v", res)
	}
}

// TestRestoreOffersOnce is a Resume row nobody answered: the restored pane
// holds a new shell and no agent, so the state the next save writes makes no
// offer, and a dismissed row does not come back on every later restart.
func TestRestoreOffersOnce(t *testing.T) {
	echoHarness(t)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)

	sess, err := d.restoreSession(savedAgentSession("once"))
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	waitAttention(t, c, "the first restore's offer", hasKind(AttentionResume, "win-agent"))

	saved := sess.ResurrectionState()
	w, ok := findWindowState(saved, "win-agent")
	if !ok {
		t.Fatal("the next save lost the pane")
	}
	if w.AgentSessionID != "5f1c-9a3d" {
		t.Errorf("the next save lost the conversation id: %q", w.AgentSessionID)
	}
	if agentWasLive(&w) {
		t.Fatalf("the next save says an agent runs in the new shell: state %q harness %q", w.AgentState, w.AgentHarness)
	}
	if o, ok := d.resumeOfferFor("once", &w); ok {
		t.Errorf("a second restart would offer %v again", o)
	}
}

func mustList(t *testing.T, c *verbConn) []map[string]any {
	t.Helper()
	items, _ := listAttention(t, c, "")
	return items
}

// TestRestoreResumesAutomatically is auto: the command is typed into the
// restored shell with no item opened.
func TestRestoreResumesAutomatically(t *testing.T) {
	echoHarness(t)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	d.resumeAgents = resumeModeAuto

	if _, err := d.restoreSession(savedAgentSession("auto")); err != nil {
		t.Fatalf("restore: %v", err)
	}
	waitPaneHolds(t, c, "auto", "win-agent", "resumed-5f1c-9a3d")
	if items, _ := listAttention(t, c, ""); len(items) != 0 {
		t.Errorf("auto mode opened %v", items)
	}
	for _, w := range []string{"win-aider", "win-plain"} {
		if text := capturePane(t, c, "auto", w); strings.Contains(text, "resumed-") || strings.Contains(text, "aider") && strings.Contains(text, "--") {
			t.Errorf("auto typed into %s, which has nothing to resume:\n%s", w, text)
		}
	}
}

// TestResumeAgentRefusesWhatItCannotDo covers each refusal: nothing
// recorded, a harness with no resume command, an id a shell would read as
// more than one argument, and a pane running a program.
func TestResumeAgentRefusesWhatItCannotDo(t *testing.T) {
	echoHarness(t)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	d.resumeAgents = resumeModeOff
	if _, err := d.restoreSession(savedAgentSession("refuse")); err != nil {
		t.Fatalf("restore: %v", err)
	}

	for _, tc := range []struct{ window, code string }{
		{"win-plain", ErrVerbNotResumable},
		{"win-aider", ErrVerbNotResumable},
		{"win-remote", ErrVerbNotResumable},
	} {
		resp := c.call(t, `{"id":1,"verb":"resume-agent","params":{"session":"refuse","window":"`+tc.window+`"}}`)
		if code := errCode(t, resp); code != tc.code {
			t.Errorf("%s: code %q, want %q", tc.window, code, tc.code)
		}
	}

	sess := d.manager.GetSession("refuse")
	result(t, c.call(t, `{"id":1,"verb":"set-agent-session","params":{"session":"refuse","window":"win-plain","harness":"echoer","agent_session_id":"x; touch /tmp/pwned"}}`))
	resp := c.call(t, `{"id":1,"verb":"resume-agent","params":{"session":"refuse","window":"win-plain"}}`)
	if code := errCode(t, resp); code != ErrVerbNotResumable {
		t.Errorf("an unsafe id: code %q, want %q", code, ErrVerbNotResumable)
	}

	pty, err := d.resolvePTYForTarget(sess, "win-agent")
	if err != nil {
		t.Fatal(err)
	}
	if !waitShellPrompt(t.Context(), pty, time.Now().Add(5*time.Second), 200*time.Millisecond) {
		t.Fatal("the restored shell never drew its prompt")
	}
	if _, err := pty.Write([]byte("sleep 30\r")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if pgid, ok := readForegroundPGID(pty.ShellPID()); !ok || pgid != pty.ShellPID() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sleep never took the foreground")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, ok := readForegroundPGID(pty.ShellPID()); !ok {
		t.Skip("this platform does not say which process group holds a terminal")
	}
	resp = c.call(t, `{"id":1,"verb":"resume-agent","params":{"session":"refuse","window":"win-agent"}}`)
	if code := errCode(t, resp); code != ErrVerbNotReady {
		t.Errorf("a pane running sleep: code %q, want %q", code, ErrVerbNotReady)
	}
	if text := capturePane(t, c, "refuse", "win-agent"); strings.Contains(text, "resumed-") {
		t.Errorf("the command was typed into a running program:\n%s", text)
	}
}

// TestAutoResumeFallsBackToAsking holds the promise auto makes: a shell that
// never reaches its prompt gets the question instead of the command.
func TestAutoResumeFallsBackToAsking(t *testing.T) {
	echoHarness(t)
	d, sp := startTestDaemon(t)
	c := dialVerb(t, sp)
	d.resumeAgents = resumeModeOff
	if _, err := d.restoreSession(savedAgentSession("fallback")); err != nil {
		t.Fatalf("restore: %v", err)
	}
	sess := d.manager.GetSession("fallback")
	pty, err := d.resolvePTYForTarget(sess, "win-agent")
	if err != nil {
		t.Fatal(err)
	}
	if !waitShellPrompt(t.Context(), pty, time.Now().Add(5*time.Second), 200*time.Millisecond) {
		t.Fatal("the restored shell never drew its prompt")
	}
	if _, err := pty.Write([]byte("sleep 30\r")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		pgid, ok := readForegroundPGID(pty.ShellPID())
		if !ok {
			t.Skip("this platform does not say which process group holds a terminal")
		}
		if pgid != pty.ShellPID() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("sleep never took the foreground")
		}
		time.Sleep(20 * time.Millisecond)
	}
	saved, _ := findWindowStatePtr(savedAgentSession("fallback"), "win-agent")
	o, ok := d.resumeOfferFor("fallback", saved)
	if !ok {
		t.Fatal("no offer for the resumable pane")
	}
	d.autoResume(o, 0)
	items := waitAttention(t, c, "the fallback", hasKind(AttentionResume, "win-agent"))
	if len(items) != 1 {
		t.Errorf("the Inbox holds %v", items)
	}
}

// TestWaitShellPromptReadiness accepts prompt marks or quiet unmarked shells,
// never command-finished marks alone.
func TestWaitShellPromptReadiness(t *testing.T) {
	for _, tc := range []struct {
		name  string
		marks []vt.SemanticMarkerType
		want  bool
		wait  bool
	}{
		{"input ready", []vt.SemanticMarkerType{vt.MarkerPromptStart, vt.MarkerCommandStart}, true, false},
		{"A-only prompt", []vt.SemanticMarkerType{vt.MarkerPromptStart}, true, false},
		{"command finished", []vt.SemanticMarkerType{vt.MarkerCommandExecuted, vt.MarkerCommandFinished}, false, true},
		{"unmarked fallback", nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pty := &PTY{}
			for _, mark := range tc.marks {
				pty.shell.note(vt.SemanticMarker{Type: mark, ExitCode: -1}, time.Now(), markContext{})
			}
			pty.lastOutput.Store(time.Now().Add(-time.Second).UnixNano())
			quiet := 20 * time.Millisecond
			if !tc.wait && len(tc.marks) > 0 {
				quiet = time.Hour
			}
			start := time.Now()
			if got := waitShellPrompt(t.Context(), pty, start.Add(80*time.Millisecond), quiet); got != tc.want {
				t.Errorf("ready=%v, want %v", got, tc.want)
			}
			if tc.wait && time.Since(start) < 80*time.Millisecond {
				t.Error("decided before the readiness deadline")
			}
			if !tc.wait && time.Since(start) >= 80*time.Millisecond {
				t.Error("waited for the deadline instead of readiness")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	pty := &PTY{}
	pty.lastOutput.Store(time.Now().Add(-time.Second).UnixNano())
	if waitShellPrompt(ctx, pty, time.Now().Add(time.Second), time.Millisecond) {
		t.Error("a canceled wait reported ready")
	}
	pty.exited = true
	if waitShellPrompt(t.Context(), pty, time.Now().Add(time.Second), time.Millisecond) {
		t.Error("an exited shell reported ready")
	}
}

// TestResumeItemClosesWhenAnAgentWorks: a resume typed by hand, or a new
// agent, puts the pane to work, and the offer is spent.
func TestResumeItemClosesWhenAnAgentWorks(t *testing.T) {
	a, _ := recordingAttention()
	a.openResume(AttentionItem{Session: "work", Window: "w1", Summary: "claude --resume 5f1c"})
	a.openResume(AttentionItem{Session: "work", Window: "w2", Summary: "claude --resume 7a"})

	a.noteSessionEvent("work", agentEvent("w1", "none", "idle", "", "", 0, 0))
	if len(openItems(t, a)) != 2 {
		t.Fatalf("idle closed a resume offer: %v", openItems(t, a))
	}
	a.noteSessionEvent("work", agentEvent("w1", "idle", "working", "", "", 0, 0))
	a.noteSessionEvent("work", SessionEvent{Type: EventWindowClosed, Window: "w2"})
	if items := openItems(t, a); len(items) != 0 {
		t.Errorf("working and a closed window left %v open", items)
	}
}

// TestSavedResumeItemsAreNotLoaded: the restore opens resume items from the
// windows it brings back, so a saved one is dropped rather than doubled.
func TestSavedResumeItemsAreNotLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "items.json")
	a, _ := recordingAttention()
	a.path = path
	a.openResume(AttentionItem{Session: "work", Window: "w1", Summary: "claude --resume 5f1c"})
	a.submit(true)
	a.file.wait()

	b, _ := recordingAttention()
	b.load(path, func(string, string) bool { return true })
	if items := openItems(t, b); len(items) != 0 {
		t.Errorf("a saved resume item came back: %v", items)
	}
}

func TestResumeEndedCommand(t *testing.T) {
	for _, tc := range []struct {
		name, finish        string
		keep, close, killed bool
	}{
		{"quit", "exit 0", true, false, false},
		{"signal", "kill -9 $$", false, false, true},
		{"close", "kill -9 $$", false, true, true},
		{"keep", "kill -9 $$", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			echoHarness(t)
			d, sp := startTestDaemon(t)
			sess := makeSessionWithWindow(t, d, "resume")
			c := dialVerb(t, sp)
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			got := result(t, callP(c, t, "new-window", map[string]any{
				"session": "resume", "name": "worker", "cwd": dir, "grants": []string{"read"},
				"command":   []string{"sh", "-c", "read line; " + tc.finish},
				"keep_open": tc.keep, "close_on_exit": tc.close,
			}))
			id := got["window_id"].(string)
			result(t, callP(c, t, "set-agent-session", map[string]any{
				"session": "resume", "window": id, "harness": "echoer", "agent_session_id": "conv-123",
			}))
			before, _ := findWindowState(sess.GetState(), id)
			p := sess.GetPTY(before.PTYID)
			if _, err := p.Write([]byte("stop\r")); err != nil {
				t.Fatal(err)
			}
			select {
			case <-p.exitedChan():
			case <-time.After(5 * time.Second):
				t.Fatal("program did not exit")
			}
			if tc.killed {
				waitAttention(t, c, "resume after signal", hasKind(AttentionResume, id))
			} else if hasKind(AttentionResume, id)(mustList(t, c)) {
				t.Fatal("offered to resume after a normal exit")
			}
			if !tc.killed {
				if hold := d.pipes.shut(); hold != "" {
					t.Fatal(hold)
				}
				plan, err := d.typeResume(sess, id, false)
				d.pipes.open()
				if err == nil {
					t.Fatal("resumed during an upgrade")
				}
				verr := d.resumeError(sess, &plan, err)
				if !strings.Contains(verr.Message, "program ended") || verr.Hint == nil || verr.Hint.Command != "echo resumed-conv-123" {
					t.Fatalf("missing recovery command: %+v", verr)
				}
			}
			result(t, callP(c, t, "resume-agent", map[string]any{"session": "resume", "window": id}))
			waitPaneHolds(t, c, "resume", id, "resumed-conv-123")
			after, ok := findWindowState(sess.GetState(), id)
			if !ok || before.PTYID == after.PTYID || after.AgentSessionID != "conv-123" ||
				after.Cwd != before.Cwd || after.CustomName != before.CustomName || !slices.Equal(after.Grants, []string{"read"}) ||
				after.Workspace != before.Workspace || after.X != before.X || after.Y != before.Y {
				t.Errorf("pane changed: %+v", after)
			}
		})
	}
}

func TestProtocolLaunchKeepsResumeOptions(t *testing.T) {
	d, sp := startTestDaemon(t)
	fakeProtoExe(t, d)
	fakeProgramOnPath(t, "codex")
	c := dialVerb(t, sp)
	res := result(t, c.call(t, `{"id":1,"verb":"start-agent","params":{"session":"proto","agent":"codex","args":["-c","model_reasoning_effort=high","--other-policy=private"],"protocol":"codex","no_wait":true}}`))
	sess := d.manager.GetSession("proto")
	w, ok := findWindowState(sess.GetState(), res["window_id"].(string))
	if !ok || w.AgentLaunch == nil {
		t.Fatal("protocol launch lost the original options")
	}
	k := w.AgentLaunch
	if !slices.Equal(k.Options, []string{"-c", "model_reasoning_effort=high"}) || !slices.Equal(k.Left, []string{"--other-policy"}) || k.Protocol != "codex" {
		t.Fatalf("resume options %+v", k)
	}
	none := jsonParams(c.call(t, `{"id":2,"verb":"resume-agent","params":{"session":"proto","window":"`+w.ID+`"}}`))
	if !strings.Contains(none, "first prompt") || strings.Contains(none, "claude") {
		t.Errorf("a pane with no recorded conversation answers %s", none)
	}
	result(t, callP(c, t, "set-agent-session", map[string]any{"session": "proto", "window": w.ID, "harness": "codex", "agent_session_id": "th-1"}))
	dry := result(t, callP(c, t, "resume-agent", map[string]any{"session": "proto", "window": w.ID, "dry_run": true}))
	if got, _ := dry["command"].(string); !strings.Contains(got, "agent-proto --protocol codex") || !strings.Contains(got, "--resume th-1 -- codex app-server -c model_reasoning_effort=high") {
		t.Errorf("the resume runs %q", got)
	}
}
