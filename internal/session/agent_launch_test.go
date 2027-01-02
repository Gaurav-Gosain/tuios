package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tuios.dev/progstatus"
)

func TestSplitAgentWords(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
		bad  bool
	}{
		{in: "claude", want: []string{"claude"}},
		{in: "  codex   --model o5 ", want: []string{"codex", "--model", "o5"}},
		{in: `aider --message 'fix the "bug"'`, want: []string{"aider", "--message", `fix the "bug"`}},
		{in: `x "a \"b\" \\ c" d\ e`, want: []string{"x", `a "b" \ c`, "d e"}},
		{in: `x ''`, want: []string{"x", ""}},
		{in: `x $HOME $(id) ; rm`, want: []string{"x", "$HOME", "$(id)", ";", "rm"}},
		{in: `x 'open`, bad: true},
		{in: `x \`, bad: true},
	} {
		got, err := splitAgentWords(tc.in)
		if tc.bad {
			if err == nil {
				t.Errorf("splitAgentWords(%q) = %q, want an error", tc.in, got)
			}
			continue
		}
		if err != nil || strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") || len(got) != len(tc.want) {
			t.Errorf("splitAgentWords(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestCallerEnvRefusesWhatItMayNotSet(t *testing.T) {
	for _, env := range []map[string]string{
		{"TUIOS_PANE_ID": "x"},
		{"TUIOS_SOCKET": "/tmp/s"},
		{"TMUX": "/tmp/t"},
		{"1BAD": "x"},
		{"A=B": "x"},
		{"NUL": "a\x00b"},
	} {
		if _, _, verr := callerEnv(nil, env); verr == nil || verr.Code != ErrVerbInvalidParams {
			t.Errorf("callerEnv(%v) = %v, want invalid_params", env, verr)
		}
	}
	for _, cs := range []*connState{{viaLink: true}, {paneOnly: true}} {
		if _, _, verr := callerEnv(cs, map[string]string{"PATH": "/usr/bin"}); verr == nil || verr.Code != ErrVerbForbidden {
			t.Errorf("env from another machine (%+v) = %v, want forbidden", cs, verr)
		}
	}
	got, path, verr := callerEnv(nil, map[string]string{"PATH": "/opt/bin:/usr/bin", "ANTHROPIC_MODEL": "o"})
	if verr != nil || path != "/opt/bin:/usr/bin" || strings.Join(got, ",") != "ANTHROPIC_MODEL=o,PATH=/opt/bin:/usr/bin" {
		t.Errorf("callerEnv = %q, %q, %v", got, path, verr)
	}
}

// TestBuildEnvWithPutsTheCallersVariablesUnderTuios: the caller's value
// replaces the daemon's, and cannot change what tuios sets after it.
func TestBuildEnvWithPutsTheCallersVariablesUnderTuios(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "env")
	t.Setenv("FAN_DAEMON_ONLY", "daemon")
	env := sess.buildEnvWith("w1", false, []string{"FAN_DAEMON_ONLY=caller", "TERM=dumb"})
	if got := envValue(env, "FAN_DAEMON_ONLY"); got != "caller" {
		t.Errorf("FAN_DAEMON_ONLY = %q, want the caller's", got)
	}
	count := 0
	for _, kv := range env {
		if strings.HasPrefix(kv, "FAN_DAEMON_ONLY=") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("FAN_DAEMON_ONLY appears %d times", count)
	}
	last := ""
	for _, kv := range env {
		if strings.HasPrefix(kv, "TERM=") {
			last = kv
		}
	}
	if last == "TERM=dumb" {
		t.Error("the caller's TERM won over the one tuios sets")
	}
}

func fakeProgram(t *testing.T, name, script string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "bin-"+name)
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

const echoScript = "echo \"ARGS: $*\"\necho \"MARK: $FAN_MARK\"\nwhile IFS= read -r line; do echo \"GOT: $line\"; done\n"

// TestFanHoldsAPromptAndSaysSoInTheInbox: an agent that sits on a screen
// nothing recognises turns its prompt held and raises a question in the Inbox;
// once it is ready the prompt goes in and the question closes.
func TestFanHoldsAPromptAndSaysSoInTheInbox(t *testing.T) {
	old := agentHeldAfter
	agentHeldAfter = 150 * time.Millisecond
	t.Cleanup(func() { agentHeldAfter = old })

	d, sp, repo := worktreeFixture(t)
	fakeClaudeOnPath(t)
	c := dialVerb(t, sp)
	res := result(t, callVerb(t, c, "fan", map[string]any{"count": 1, "agent": "claude", "prompt": "Held task.", "repo": repo, "name": "held"}))
	row := res["sessions"].([]any)[0].(map[string]any)
	sess := d.manager.GetSession(row["session"].(string))
	windowID := row["window_id"].(string)
	if err := sess.SetDaemonWindowAgentState(windowID, AgentStateUnknown, ""); err != nil {
		t.Fatal(err)
	}
	info := waitPromptStatus(t, sess, PromptHeld)
	if !strings.Contains(info.PromptNote, "first-run") {
		t.Errorf("held note = %q", info.PromptNote)
	}
	items, _ := listAttention(t, c, `{"kinds":["question"]}`)
	if len(items) != 1 || items[0]["window"] != windowID || items[0]["summary"] != heldPromptSummary {
		t.Fatalf("the Inbox does not hold the question for the held prompt: %v", items)
	}

	if err := sess.SetDaemonWindowAgentState(windowID, AgentStateIdle, ""); err != nil {
		t.Fatal(err)
	}
	waitPromptStatus(t, sess, PromptSent)
	deadline := time.Now().Add(3 * time.Second)
	for {
		items, _ = listAttention(t, c, `{"kinds":["question"]}`)
		if len(items) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the held question stayed after the prompt went in: %v", items)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// TestHeldQuestionLeavesThePanesOwnQuestionAlone: closing the held item does
// not close a real question the pane raised on the same key.
func TestHeldQuestionLeavesThePanesOwnQuestionAlone(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess, _, b := twoWindowSession(t, d, "held")
	c := dialVerb(t, sp)
	st := sess.GetState()
	w, _ := findWindowState(st, b)
	summary := d.attention.openHeldPrompt("held", w)
	setAgentState(t, c, "held", b, "needs_input", "question", "Which branch?")
	d.attention.closeHeldPrompt("held", b, summary)
	items, _ := listAttention(t, c, `{"kinds":["question"]}`)
	if len(items) != 1 || items[0]["summary"] != "Which branch?" {
		t.Errorf("closing the held item took the pane's own question with it: %v", items)
	}
}

func TestStartAgentStopsAtABlockedAgentAndAtNoEvidence(t *testing.T) {
	d, sp := startTestDaemon(t)
	sess := makeSessionWithWindow(t, d, "start2")
	claudeBin := fakeProgram(t, "claude", echoScript)
	toolBin := fakeProgram(t, "mytool", echoScript)
	c := dialVerb(t, sp)
	path := claudeBin + string(os.PathListSeparator) + toolBin + string(os.PathListSeparator) + os.Getenv("PATH")

	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			for _, w := range sess.GetState().Windows {
				if w.CustomName == "trusting" {
					_ = sess.SetDaemonWindowAgentState(w.ID, AgentStateNeedsInput, "Do you trust this folder?")
					return
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	res := result(t, callVerb(t, c, "start-agent", map[string]any{
		"session": "start2", "agent": "claude", "name": "trusting", "env": map[string]string{"PATH": path},
		"prompt": "x", "ready_timeout": 4000,
	}))
	if res["ready"] != false || res["outcome"] != string(agentStartBlocked) || res["prompt_status"] != PromptNotSent {
		t.Errorf("a blocked agent: %v, want ready false, outcome blocked and no prompt", res)
	}
	if _, ok := findWindowState(sess.GetState(), res["window_id"].(string)); !ok {
		t.Error("the blocked agent's pane was not kept")
	}

	raw, _ := json.Marshal(map[string]any{"session": "start2", "agent": "mytool", "env": map[string]string{"PATH": path}, "ready_timeout": 300})
	out, verr := d.verbStartAgent(nil, raw)
	if verr != nil {
		t.Fatal(verr)
	}
	res = out.(map[string]any)
	if res["ready"] != false || res["outcome"] != string(agentStartTimeout) {
		t.Errorf("a program with no evidence: %v, want ready false on timeout", res)
	}

	raw, _ = json.Marshal(map[string]any{"session": "start2", "agent": "claude", "env": map[string]string{"PATH": path}})
	if _, verr := d.verbStartAgent(&connState{viaLink: true}, raw); verr == nil || verr.Code != ErrVerbForbidden {
		t.Errorf("start-agent with env over a link: %v, want forbidden", verr)
	}
}

func envValue(env []string, key string) string {
	prefix := key + "="
	for _, kv := range slices.Backward(env) {
		if len(kv) > len(prefix) && kv[:len(prefix)] == prefix {
			return kv[len(prefix):]
		}
	}
	return ""
}

func TestHarnessLaunchChoices(t *testing.T) {
	d := &Daemon{agentMatcher: newAgentMatcher(nil)}
	for _, tc := range []struct {
		id, model, effort, mode, want string
	}{
		{"codex", "gpt-6.3-astra", "low", "read-only", "--model gpt-6.3-astra -c model_reasoning_effort=low --sandbox read-only"},
		{"codex", "", "high", "on-request", "-c model_reasoning_effort=high --ask-for-approval on-request"},
		{"codex", "", "", "never", "--ask-for-approval never"},
		{"antigravity", "gemini-4-neon-low", "low", "plan", "--model gemini-4-neon-low --effort low --mode plan"},
		{"antigravity", "", "none", "", "--effort none"},
		{"codex", "", "low=high", "", ""},
		{"codex", "", "", "auto", ""},
		{"antigravity", "", "", "never", ""},
	} {
		got, err := d.withChoice(agentLaunch{harness: tc.id}, launchChoice{Model: tc.model, Effort: tc.effort, PermissionMode: tc.mode})
		if tc.want == "" {
			if err == nil {
				t.Errorf("accepted invalid choice %+v", tc)
			}
		} else if err != nil || !slices.Equal(got.argv, strings.Fields(tc.want)) {
			t.Errorf("%+v: got %q, %v", tc, got.argv, err)
		}
	}
}

func TestAntigravityLaunchWaitsForAutomaticSignIn(t *testing.T) {
	d, _, _, id, _ := scopeFixture(t)
	sess := d.manager.GetSession("a")
	attributeHarness(t, sess, id, "antigravity")
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
	feedProgramStatus(t, pty, "\x1b]7501;state=blocked:kind=auth:app=antigravity\x1b\\")
	eventually(t, "automatic sign-in", 5*time.Second, func() bool {
		return agentStateOf(t, sess, id) == AgentStateUnknown
	})
	done := make(chan agentStartOutcome, 1)
	go func() {
		_, outcome := d.waitAgentStart(sess, id, "antigravity", 5*time.Second, true, false, nil)
		done <- outcome
	}()
	time.Sleep(time.Second)
	feedProgramStatus(t, pty, "\x1b]7501;state=idle:app=antigravity\x1b\\")
	if outcome := <-done; outcome != agentStartReady {
		t.Fatalf("automatic sign-in: got %s, want ready", outcome)
	}
	feedProgramStatus(t, pty, "\x1b]7501;state=blocked:kind=auth:app=antigravity\x1b\\")
	eventually(t, "sign-in prompt", 5*time.Second, func() bool {
		return agentStateOf(t, sess, id) == AgentStateNeedsInput
	})
	if _, outcome := d.waitAgentStart(sess, id, "antigravity", time.Second, true, false, nil); outcome != agentStartBlocked {
		t.Fatalf("sign-in after startup: got %s, want blocked", outcome)
	}
}

func TestCodexLaunchRequiresTheComposerAfterIdle(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess, id := bareSessionWithSilentWindow(t)
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
	if _, applied, err := sess.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceProgram, Harness: "codex"}); err != nil || !applied {
		t.Fatalf("idle report: applied=%v, err=%v", applied, err)
	}
	const review = clearScreen + "  Hooks need review\r\n› 1. Review hooks\r\n  2. Trust all and continue\r\n  3. Continue without trusting (hooks won't run)\r\n  enter confirm · esc skip"
	feedVT(t, pty, review)
	w, outcome := d.waitAgentStart(sess, id, "codex", time.Second, true, false, nil)
	if outcome != agentStartBlocked || w.AgentState != AgentStateNeedsInput || w.AgentKind != "approval" {
		t.Fatalf("hook review: got %s, %s, %s", outcome, w.AgentState, w.AgentKind)
	}
	done := make(chan agentStartOutcome, 1)
	go func() {
		_, outcome := d.waitAgentStart(sess, id, "codex", 3*time.Second, false, false, nil)
		done <- outcome
	}()
	select {
	case got := <-done:
		t.Fatalf("hook review returned %s before the composer appeared", got)
	case <-time.After(100 * time.Millisecond):
	}
	feedVT(t, pty, clearScreen+"› Ask Codex to do anything\r\n  ? for shortcuts")
	if outcome := <-done; outcome != agentStartReady {
		t.Fatalf("empty composer: got %s, want ready", outcome)
	}
	feedVT(t, pty, "\x1b[?2004h"+review)
	if status, _, _ := d.typeFirstPrompt(sess, id, "codex", "hello"); status != PromptNotSent {
		t.Fatalf("dialog replaced the composer: got %s, want no prompt", status)
	}
}

// TestCopilotLaunchWaitsForItsBox: Copilot reports idle before its opening
// animation ends, and in a new folder it then asks for trust. A prompt typed
// at the report was lost. The rows are from a start of Copilot CLI.
func TestCopilotLaunchWaitsForItsBox(t *testing.T) {
	const animation = clearScreen + "  Current   Sessions   Issues   Pull requests   Gists\r\n\r\n   ▀▀▀▀▀▀▀▀▀▀▀▀▀▀      ▀▀▀▀▀▀▀▀▀▀▀▀▀▀"
	for _, tc := range []struct {
		name, next string
		want       agentStartOutcome
	}{
		{"a folder it trusts", "╻▄▄▄▄▄▄▄▄\r\n┃\r\n╹▀▀▀▀▀▀▀▀\r\n Interactive · Manual Approval · / commands · ? help · tab next tab", agentStartReady},
		{"a new folder", "│ Do you trust the files in this folder?  │\r\n│ ❯ 1. Yes  │\r\n│ ↑/↓ to navigate · enter to select · esc to cancel  │", agentStartBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, _ := startTestDaemon(t)
			sess, id := bareSessionWithSilentWindow(t)
			pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
			if _, applied, err := sess.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceProgram, Harness: "copilot"}); err != nil || !applied {
				t.Fatalf("idle report: applied=%v, err=%v", applied, err)
			}
			feedVT(t, pty, animation)
			done := make(chan agentStartOutcome, 1)
			go func() {
				_, outcome := d.waitAgentStart(sess, id, "copilot", 5*time.Second, true, false, nil)
				done <- outcome
			}()
			select {
			case got := <-done:
				t.Fatalf("the start returned %s during the animation", got)
			case <-time.After(2 * screenScanInterval):
			}
			feedVT(t, pty, clearScreen+tc.next)
			if got := <-done; got != tc.want {
				t.Errorf("the start returned %s, want %s", got, tc.want)
			}
		})
	}
}

// TestOpenCodeLaunchWaitsForAStillBox: opencode reports idle before it draws
// its box, and the first box belongs to a fallback model until the config is
// read. A prompt typed at either moment was lost. The box is from a start of
// opencode.
func TestOpenCodeLaunchWaitsForAStillBox(t *testing.T) {
	const box = clearScreen + "  a tip\r\n\r\n ┃\r\n ┃  Ask anything… \"Fix a TODO in the codebase\"\r\n ┃\r\n ┃  Build · Muse Spark 1.3 Free OpenCode Zen\r\n ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\r\n        tab agents  ctrl+p commands"
	d, _ := startTestDaemon(t)
	sess, id := bareSessionWithSilentWindow(t)
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
	if _, applied, err := sess.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceProgram, Harness: "opencode"}); err != nil || !applied {
		t.Fatalf("idle report: applied=%v, err=%v", applied, err)
	}
	done := make(chan agentStartOutcome, 1)
	go func() {
		_, outcome := d.waitAgentStart(sess, id, "opencode", 8*time.Second, true, false, nil)
		done <- outcome
	}()
	tooEarly := func(when string) {
		t.Helper()
		select {
		case got := <-done:
			t.Fatalf("the start returned %s %s", got, when)
		case <-time.After(2 * screenScanInterval):
		}
	}
	tooEarly("before the box was drawn")
	stillChanging := time.Now().Add(time.Hour).UnixNano()
	pty.lastOutput.Store(stillChanging)
	feedVT(t, pty, box)
	tooEarly("while the box still changed")
	pty.lastOutput.Store(time.Now().Add(-openCodeBoxQuiet).UnixNano())
	if got := <-done; got != agentStartReady {
		t.Errorf("the start returned %s, want %s", got, agentStartReady)
	}
}

func TestCodexLaunchWithoutAReadableBoxStillTakesItsPrompt(t *testing.T) {
	d, _ := startTestDaemon(t)
	sess, id := bareSessionWithSilentWindow(t)
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
	if _, applied, err := sess.ApplyAgentReport(id, AgentReport{State: AgentStateIdle, Source: AgentSourceProgram, Harness: "codex"}); err != nil || !applied {
		t.Fatalf("idle report: applied=%v, err=%v", applied, err)
	}
	feedVT(t, pty, "\x1b[?2004h"+clearScreen+"a build of codex that draws another box")
	if _, outcome := d.waitAgentStart(sess, id, "codex", codexBoxGrace+3*time.Second, true, false, nil); outcome != agentStartReady {
		t.Fatalf("no readable box: got %s, want ready", outcome)
	}
	if status, note, _ := d.typeFirstPrompt(sess, id, "codex", "hello"); status == PromptNotSent {
		t.Fatalf("no readable box: the prompt was not typed: %s", note)
	}
}

func TestAntigravityKeyringDoesNotAskForInput(t *testing.T) {
	sess, id := bareSessionWithSilentWindow(t)
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
	attributeHarness(t, sess, id, "antigravity")
	now := time.Now()
	for _, tc := range []struct {
		state progstatus.State
		age   time.Duration
		want  AgentState
	}{
		{progstatus.Blocked, 16 * time.Second, AgentStateUnknown},
		{progstatus.Idle, 0, AgentStateIdle},
	} {
		r := progstatus.Report{App: "antigravity", State: tc.state}
		if tc.state == progstatus.Blocked {
			r.Kind = progstatus.Auth
		}
		pty.progStatus.Apply(r, now.Add(-tc.age).UnixNano())
		sess.applyProgramStatus(id, pty.ID, true, nil)
		if got := agentStateOf(t, sess, id); got != tc.want {
			t.Errorf("after %s: got %s, want %s", tc.age, got.Name(), tc.want.Name())
		}
	}
}

func TestAntigravityPersistentSignIn(t *testing.T) {
	sess, id := bareSessionWithSilentWindow(t)
	pty := sess.GetPTY(ptyIDOfWindow(t, sess, id))
	attributeHarness(t, sess, id, "antigravity")
	auth := progstatus.Report{App: "antigravity", State: progstatus.Blocked, Kind: progstatus.Auth}
	apply := func(r progstatus.Report) WindowState {
		pty.progStatus.Apply(r, time.Now().Add(time.Hour).UnixNano())
		sess.applyProgramStatus(id, pty.ID, true, nil)
		return sess.GetState().Windows[0]
	}
	w := apply(auth)
	if w.AgentState != AgentStateUnknown || pty.signInTimer == nil || antigravitySignInGrace > 20*time.Second {
		t.Fatal("expected a bounded keyring wait independent of the report timestamp")
	}
	pty.signInTimer.Stop()
	pty.signInTimer = nil
	check := func(w WindowState) {
		t.Helper()
		if w.AgentState != AgentStateNeedsInput || w.AgentKind != "auth" || !strings.Contains(w.AgentMessage, "Sign in") {
			t.Fatalf("sign-in: got %s %s %q", w.AgentState.Name(), w.AgentKind, w.AgentMessage)
		}
	}
	check(apply(auth))
	apply(progstatus.Report{State: progstatus.Idle, App: "antigravity"})
	apply(progstatus.Report{State: progstatus.Clear})
	check(apply(auth))
}

func TestAntigravityExplicitSignIn(t *testing.T) {
	s, id, pid := agentPaneWithHarness(t, "antigravity", AgentStateUnknown)
	p := s.GetPTY(pid)
	r := progstatus.Report{App: "antigravity", State: progstatus.Blocked, Kind: progstatus.Auth}
	p.progStatus.Apply(r, time.Now().UnixNano())
	s.applyProgramStatus(id, pid, true, nil)
	feedVT(t, p, clearScreen+"Sign in with Google\r\n")
	s.scanPaneForAgent(pid, newAgentMatcher(nil).registry)
	if agentStateOf(t, s, id) == AgentStateNeedsInput {
		t.Fatal("the first look at a sign-in screen asks the person")
	}
	s.idle.mu.Lock()
	s.idle.signIns[id] = time.Now().Add(-signInSettle)
	s.idle.mu.Unlock()
	s.scanPaneForAgent(pid, newAgentMatcher(nil).registry)
	if w := s.GetState().Windows[0]; w.AgentState != AgentStateNeedsInput || w.AgentKind != "auth" {
		t.Fatalf("missed sign-in on screen: %s %s", w.AgentState, w.AgentKind)
	}
	r.Msg = "Sign in now."
	p.progStatus.Apply(r, time.Now().UnixNano())
	s.applyProgramStatus(id, pid, true, nil)
	if p.signInTimer != nil || agentStateOf(t, s, id) != AgentStateNeedsInput {
		t.Fatal("explicit request still waits on the keyring")
	}
}
