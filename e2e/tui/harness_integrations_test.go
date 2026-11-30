package tuie2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"github.com/charmbracelet/x/xpty"
)

// The harness integrations, end to end: the real tuios agent-hook, the real
// plugins run by node against a stand-in for the harness's plugin API, a
// stand-in Crush that speaks herdr's protocol the way Crush does, and a
// stand-in Codex that chooses OSC 9 or the bell the way Codex does, each
// against a real daemon, with a real client attached where the result is
// something a person sees. Every test writes what the pane went through to a
// log under TUIOS_E2E_FRAMES, beside the frames it saves.

// agentStateJSON is what get-agent-state --json says about a pane.
type agentStateJSON struct {
	State        string `json:"state"`
	Message      string `json:"message"`
	Source       string `json:"source"`
	Harness      string `json:"harness_id"`
	AgentSession string `json:"agent_session_id"`
	BlockedBy    string `json:"blocked_by"`
	Reason       string `json:"reason"`
}

// readAgentState reads a pane's agent state, the zero value when it cannot.
func readAgentState(t *testing.T, base, session, window string) agentStateJSON {
	t.Helper()
	out, err := tuiosCLI(t, base, "get-agent-state", "--json", "-s", session, "-w", window)
	var st agentStateJSON
	if err == nil {
		_ = json.Unmarshal([]byte(out), &st)
	}
	return st
}

// stateLog is the artifact a test leaves: every state it waited for, and what
// the pane said when it got there.
type stateLog struct {
	name  string
	lines []string
}

func (l *stateLog) add(format string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

// save writes the log beside the frames, when frames are kept.
func (l *stateLog) save(t *testing.T) {
	t.Helper()
	dir := os.Getenv("TUIOS_E2E_FRAMES")
	if dir == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(dir, l.name+".log"), []byte(strings.Join(l.lines, "\n")+"\n"), 0o644); err != nil {
		t.Logf("could not save %s: %v", l.name, err)
	}
}

// waitAgentState polls until the pane is in state, with harness when it is
// not empty, and logs what it saw.
func waitAgentState(t *testing.T, base, session, window, state, harness string, log *stateLog, step string) agentStateJSON {
	t.Helper()
	deadline := time.Now().Add(uiTimeout)
	for {
		st := readAgentState(t, base, session, window)
		if st.State == state && (harness == "" || st.Harness == harness) {
			log.add("%-44s state=%s source=%s harness=%s message=%q session=%s", step, st.State, st.Source, st.Harness, st.Message, st.AgentSession)
			return st
		}
		if time.Now().After(deadline) {
			log.save(t)
			t.Fatalf("%s: the pane is %+v, want state %s harness %q", step, st, state, harness)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// runHook runs the real hook for harness with payload, for a pane named on
// the command line, and returns what it printed.
func runHook(t *testing.T, base, harness, session, window, payload string) string {
	t.Helper()
	cmd := exec.Command(tuiosBin, "agent-hook", harness, "--session", session, "--window", window)
	cmd.Dir = workDirIn(t, base)
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
	}
	cmd.Stdin = strings.NewReader(payload)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("agent-hook %s: %v", harness, err)
	}
	return out.String()
}

// windowID is the id of the window named name: by the name it shows, which is
// a rename's when it has one, or by its title.
func windowID(t *testing.T, base, session, name string) string {
	t.Helper()
	out, err := tuiosCLI(t, base, "list-windows", "--json", "-s", session)
	if err != nil {
		t.Fatalf("list-windows: %v\n%s", err, out)
	}
	var payload struct {
		Windows []struct {
			ID    string `json:"window_id"`
			Name  string `json:"display_name"`
			Title string `json:"title"`
		} `json:"windows"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("list-windows output: %v\n%s", err, out)
	}
	for _, w := range payload.Windows {
		if w.Name == name || w.Title == name {
			return w.ID
		}
	}
	t.Fatalf("no window %q in %s", name, out)
	return ""
}

// agentSessions makes the detached session the agents run in, and a home
// session with a client attached, which is where a person would be looking.
// env is layered over the client's environment.
func agentSessions(t *testing.T, env ...string) (*tuitest.Terminal, string) {
	t.Helper()
	return agentSessionsWith(t, "", env...)
}

// agentSessionsWith is agentSessions with config.toml written first, when cfg
// is not empty, so the daemon reads it as it starts.
func agentSessionsWith(t *testing.T, cfg string, env ...string) (*tuitest.Terminal, string) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	if cfg != "" {
		writeConfig(t, base, cfg)
	}
	for _, name := range []string{"e2e-home", "e2e-agent"} {
		if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
			t.Fatalf("create session %s: %v\n%s", name, err, out)
		}
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-home"}, env: env})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	return term, base
}

// TestHookIntegrationsReportTheTurn runs a turn of Qwen Code, GitHub Copilot
// CLI and Cursor Agent through the real hook, payloads as each harness's hook
// reference documents them, and checks the pane follows: idle at the start,
// working on the prompt, needs_input on the harness's own blocked signal,
// working once it is answered, and done at the end. Until this change all
// three reported the session id alone, and the pane's state never moved.
//
// The Qwen turn also goes silent (#898): with silent_after at four seconds,
// a working pane that sends no report is shown as unknown with the reason
// silent, its rail row reads "No report for", and the next report shows the
// state it reports again. Four seconds is far more than the other steps take
// between a report and the next, so none of them goes silent.
//
// Negative controls: with the Qwen, Copilot and Cursor cases taken out of
// Translate, the hook maps them as session-only harnesses again and the first
// working wait fails. With markSilent not marking a pane, the silent wait
// fails.
func TestHookIntegrationsReportTheTurn(t *testing.T) {
	term, base := agentSessionsWith(t, "[appearance.sidebar]\nenabled = true\nsections = \"sessions,agents\"\n\n[agents]\nsilent_after = \"4s\"\n")
	type step struct {
		name, payload, state string
		// silent waits after the step for the pane to go silent, and saves
		// a frame of its row.
		silent bool
	}
	cases := []struct {
		harness string
		steps   []step
	}{
		{"qwen", []step{
			{"SessionStart", `{"hook_event_name":"SessionStart","session_id":"qw-e2e","source":"startup"}`, "idle", false},
			{"UserPromptSubmit", `{"hook_event_name":"UserPromptSubmit","session_id":"qw-e2e","prompt":"fix the build"}`, "working", true},
			{"PostToolUse after the silence", `{"hook_event_name":"PostToolUse","session_id":"qw-e2e","tool_name":"read_file"}`, "working", false},
			{"Notification permission_prompt", `{"hook_event_name":"Notification","session_id":"qw-e2e","message":"Qwen Code needs your permission to use run_shell_command","notification_type":"permission_prompt"}`, "needs_input", false},
			{"PostToolUse", `{"hook_event_name":"PostToolUse","session_id":"qw-e2e","tool_name":"run_shell_command"}`, "working", false},
			{"Stop", `{"hook_event_name":"Stop","session_id":"qw-e2e","stop_hook_active":false,"last_assistant_message":"The build passes."}`, "done", false},
		}},
		{"copilot", []step{
			{"SessionStart", `{"hook_event_name":"SessionStart","session_id":"cp-e2e","source":"startup"}`, "idle", false},
			{"UserPromptSubmit", `{"hook_event_name":"UserPromptSubmit","session_id":"cp-e2e","prompt":"fix the build"}`, "working", false},
			{"notification permission_prompt", `{"sessionId":"cp-e2e","hook_event_name":"Notification","message":"Copilot wants to run git push","notification_type":"permission_prompt"}`, "needs_input", false},
			{"PostToolUse", `{"hook_event_name":"PostToolUse","session_id":"cp-e2e","tool_name":"Bash"}`, "working", false},
			{"Stop", `{"hook_event_name":"Stop","session_id":"cp-e2e","stop_reason":"end_turn","stop_hook_active":false}`, "done", false},
		}},
		{"cursor-agent", []step{
			{"sessionStart", `{"hook_event_name":"sessionStart","session_id":"cu-e2e","is_background_agent":false}`, "idle", false},
			{"beforeSubmitPrompt", `{"hook_event_name":"beforeSubmitPrompt","conversation_id":"cu-e2e","prompt":"fix the build"}`, "working", false},
			{"stop completed", `{"hook_event_name":"stop","conversation_id":"cu-e2e","status":"completed","loop_count":0}`, "done", false},
		}},
	}
	for _, tc := range cases {
		log := &stateLog{name: "hook-turn-" + tc.harness}
		if out, err := tuiosCLI(t, base, "new-window", tc.harness, "-s", "e2e-agent", "--no-focus"); err != nil {
			t.Fatalf("new-window: %v\n%s", err, out)
		}
		win := windowID(t, base, "e2e-agent", tc.harness)
		for _, s := range tc.steps {
			if out := runHook(t, base, tc.harness, "e2e-agent", win, s.payload); out != "" {
				t.Fatalf("%s %s: the hook printed %q, want nothing", tc.harness, s.name, out)
			}
			st := waitAgentState(t, base, "e2e-agent", win, s.state, tc.harness, log, tc.harness+" "+s.name)
			if st.Reason != "" {
				log.save(t)
				t.Fatalf("%s %s: the pane has reason %q right after a report, want none", tc.harness, s.name, st.Reason)
			}
			if s.silent {
				waitSilent(t, term, base, win, log, tc.harness+" silent")
			}
		}
		log.save(t)
	}
	saveFrame(t, term, "hook-turns-done")
	alive(t, term, "after three harnesses' turns")
}

// waitSilent waits for a working pane to go silent: get-agent-state says
// unknown with the reason silent and the rail row says it has no report.
// The state underneath stays working, which the step after it checks by the
// report that brings the pane back.
func waitSilent(t *testing.T, term *tuitest.Terminal, base, win string, log *stateLog, step string) {
	t.Helper()
	deadline := time.Now().Add(uiTimeout)
	for {
		st := readAgentState(t, base, "e2e-agent", win)
		if st.State == "unknown" && st.Reason == "silent" {
			log.add("%-44s state=%s reason=%s source=%s message=%q", step, st.State, st.Reason, st.Source, st.Message)
			break
		}
		if time.Now().After(deadline) {
			log.save(t)
			t.Fatalf("%s: the pane is %+v, want unknown with reason silent", step, st)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "No report for")
	}, uiTimeout); err != nil {
		log.save(t)
		t.Fatalf("%s: the rail never said the pane sent no report: %v\n%s", step, err, term.Snapshot())
	}
	saveFrame(t, term, "hook-turn-silent")
}

// TestCodexSharedServerKeepsAnotherConversationOffThePane is #852. Codex runs
// the hooks of every conversation from one app-server, and a Codex in another
// terminal (Ghostty's Quick Terminal) can use the server a pane's codex
// started. Its hooks then carry the pane's TUIOS_PANE_ID and the same harness
// pid, and its approval showed under the pane, in the Inbox and as a
// notification. Here both conversations run through the real hook from one
// process, so they share a harness pid the way they do under one app-server,
// while a stand-in codex holds the pane's foreground.
//
// The other conversation's prompt and approval are refused, mid-turn and at
// rest, and so is its SessionStart after a compaction. Its SessionStart
// (a resume) takes the pane over, since it looks like /resume in the pane,
// and the pane's own next approval takes the pane back and reaches the Inbox.
// That holds after two SessionStarts from elsewhere in a row, and when /new in
// the pane comes between a takeover and the other conversation's next report.
// A conversation that never sent a SessionStart is refused throughout. Once
// codex exits and the pane is back at its shell, the guard forgets them all.
// A PermissionRequest in a turn Codex's automatic reviewer decides (#1183)
// leaves the pane working and the Inbox empty, and one in a turn the person
// reviews is an approval.
//
// Negative controls: with shared_server removed from the codex manifest, or
// the daemon not reading it, the other conversation's approval lands on the
// pane mid-turn. With the hook not sending session_start, the guard never
// arms. With the reclaim removed, the pane's own approval stays hidden after
// the takeover. With the history cut to one entry, it stays hidden after two
// takeovers in a row. With a reclaim not keeping the owner it displaces, the
// new conversation's approval stays hidden after /new.
func TestCodexSharedServerKeepsAnotherConversationOffThePane(t *testing.T) {
	term, base := agentSessions(t)
	log := &stateLog{name: "codex-shared-server"}
	codex := filepath.Join(t.TempDir(), "codex")
	if err := os.WriteFile(codex, []byte("#!/bin/sh\necho CODEX-UP\nread line\necho CODEX-GONE\n"), 0o755); err != nil {
		t.Fatalf("write the stand-in codex: %v", err)
	}
	if out, err := tuiosCLI(t, base, "new-window", "codex", "-s", "e2e-agent", "--no-focus"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	win := windowID(t, base, "e2e-agent", "codex")
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", win, codex+"\n"); err != nil {
		t.Fatalf("start the stand-in codex: %v\n%s", err, out)
	}
	waitCapture(t, base, "e2e-agent", win, "CODEX-UP")

	hook := func(payload string) { runHook(t, base, "codex", "e2e-agent", win, payload) }
	const (
		foreignApproval = `{"hook_event_name":"PermissionRequest","session_id":"cx-quick","tool_name":"Bash","tool_input":{"command":"rm -rf build"}}`
	)
	inbox := func() string {
		out, _ := tuiosCLI(t, base, "list-attention")
		return out
	}
	// refused checks a report from the other conversation changed nothing:
	// the pane keeps its state and its conversation, and the other
	// conversation's approval reaches neither the Inbox nor the dock.
	refused := func(step, state string) {
		t.Helper()
		st := readAgentState(t, base, "e2e-agent", win)
		log.add("%-44s state=%s session=%s", step, st.State, st.AgentSession)
		if st.State != state || st.AgentSession != "cx-pane" {
			log.save(t)
			t.Fatalf("%s: the pane is %+v, want state %s in conversation cx-pane", step, st, state)
		}
		if out := inbox(); strings.Contains(out, "rm -rf build") {
			log.save(t)
			t.Fatalf("%s: the Inbox lists the other conversation's approval:\n%s", step, out)
		}
		if text := term.Snapshot(); strings.Contains(text, "rm -rf build") {
			log.save(t)
			t.Fatalf("%s: the dock announces the other conversation's approval:\n%s", step, text)
		}
	}

	hook(`{"hook_event_name":"SessionStart","session_id":"cx-pane","source":"startup"}`)
	waitAgentState(t, base, "e2e-agent", win, "idle", "codex", log, "pane SessionStart")
	hook(`{"hook_event_name":"UserPromptSubmit","session_id":"cx-pane","prompt":"fix the build"}`)
	waitAgentState(t, base, "e2e-agent", win, "working", "codex", log, "pane UserPromptSubmit")

	hook(foreignApproval)
	refused("other PermissionRequest mid-turn", "working")

	// #1183: with approvals_reviewer = "auto_review", Codex's own reviewer
	// decides every PermissionRequest, so the pane stays working and nothing
	// asks the person. The rollout's last turn_context says who reviews: after
	// /approvals switches back to the person, the next request is an approval.
	rollout := filepath.Join(t.TempDir(), "rollout.jsonl")
	turnContext := func(reviewer string) string {
		return `{"timestamp":"2026-10-26T09:00:00.000Z","type":"turn_context","payload":{"cwd":"/work","approval_policy":"on-request","approvals_reviewer":"` + reviewer + `","model":"gpt-5"}}` + "\n"
	}
	appendRollout := func(lines ...string) {
		t.Helper()
		f, err := os.OpenFile(rollout, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatalf("open the rollout: %v", err)
		}
		defer func() { _ = f.Close() }()
		for _, l := range lines {
			if _, err := f.WriteString(l); err != nil {
				t.Fatalf("write the rollout: %v", err)
			}
		}
	}
	reviewed := func(command string) string {
		return `{"hook_event_name":"PermissionRequest","session_id":"cx-pane","transcript_path":"` + rollout + `","tool_name":"Bash","tool_input":{"command":"` + command + `"}}`
	}
	appendRollout(turnContext("auto_review"),
		`{"timestamp":"2026-10-26T09:00:01.000Z","type":"response_item","payload":{"type":"function_call_output","output":"{\"type\":\"turn_context\"}"}}`+"\n")
	hook(`{"hook_event_name":"PreToolUse","session_id":"cx-pane","tool_name":"Bash","tool_input":{"command":"gh pr list"}}`)
	hook(reviewed("gh pr list"))
	// The report would land within a socket round trip; give it a moment.
	time.Sleep(500 * time.Millisecond)
	if st := readAgentState(t, base, "e2e-agent", win); st.State != "working" || st.AgentSession != "cx-pane" {
		log.save(t)
		t.Fatalf("an auto-reviewed PermissionRequest moved the pane: %+v", st)
	}
	if out := inbox(); strings.Contains(out, "gh pr list") {
		log.save(t)
		t.Fatalf("the Inbox lists an auto-reviewed request:\n%s", out)
	}
	log.add("%-44s state=working", "auto-reviewed PermissionRequest")
	appendRollout(turnContext("user"))
	hook(reviewed("gh pr merge"))
	if st := waitAgentState(t, base, "e2e-agent", win, "needs_input", "codex", log, "PermissionRequest for the person"); !strings.Contains(st.Message, "gh pr merge") {
		t.Fatalf("the approval for the person names the wrong call: %+v", st)
	}
	hook(`{"hook_event_name":"PostToolUse","session_id":"cx-pane","tool_name":"Bash","tool_input":{"command":"gh pr merge"},"tool_response":{"exit_code":0}}`)
	waitAgentState(t, base, "e2e-agent", win, "working", "codex", log, "pane PostToolUse")

	hook(`{"hook_event_name":"Stop","session_id":"cx-pane","last_assistant_message":"The build passes."}`)
	waitAgentState(t, base, "e2e-agent", win, "done", "codex", log, "pane Stop")

	hook(`{"hook_event_name":"UserPromptSubmit","session_id":"cx-quick","prompt":"clean up"}`)
	refused("other UserPromptSubmit at rest", "done")
	hook(foreignApproval)
	refused("other PermissionRequest at rest", "done")
	hook(`{"hook_event_name":"SessionStart","session_id":"cx-quick","source":"compact"}`)
	refused("other SessionStart after a compaction", "done")
	saveFrame(t, term, "codex-shared-server-refused")

	// A SessionStart looks like /resume in the pane, and takes it over.
	start := func(session, source string) string {
		return `{"hook_event_name":"SessionStart","session_id":"` + session + `","source":"` + source + `"}`
	}
	takeover := func(step, session, source string) {
		t.Helper()
		hook(start(session, source))
		if st := waitAgentState(t, base, "e2e-agent", win, "idle", "codex", log, step); st.AgentSession != session {
			t.Fatalf("%s: the SessionStart did not take the pane over: %+v", step, st)
		}
	}
	// reclaim sends an approval from session and checks it lands: the pane
	// is that conversation's, and the approval is in the Inbox and the dock.
	reclaim := func(step, session, command string) {
		t.Helper()
		before := readAgentState(t, base, "e2e-agent", win)
		hook(`{"hook_event_name":"PermissionRequest","session_id":"` + session + `","tool_name":"Bash","tool_input":{"command":"` + command + `"}}`)
		if st := waitAgentState(t, base, "e2e-agent", win, "needs_input", "codex", log, step); st.AgentSession != session || !strings.Contains(st.Message, command) {
			t.Fatalf("%s: the approval did not take the pane: %+v", step, st)
		}
		if out := inbox(); !strings.Contains(out, command) {
			t.Fatalf("%s: the Inbox does not list the approval:\n%s", step, out)
		}
		// The dock announces a pane that turns blocked. A pane that was
		// already blocked is not announced again, so only the Inbox is
		// checked for it.
		if before.State == "needs_input" {
			return
		}
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			text := s.Text()
			return strings.Contains(text, "needs approval") && strings.Contains(text, command)
		}, uiTimeout); err != nil {
			t.Fatalf("%s: the dock never announced the approval: %v\n%s", step, err, term.Snapshot())
		}
	}

	takeover("other SessionStart", "cx-quick", "resume")
	reclaim("pane PermissionRequest reclaims", "cx-pane", "go test ./...")
	saveFrame(t, term, "codex-shared-server-reclaimed")

	// Two SessionStarts from elsewhere in a row: the pane's own conversation
	// is still in the guard's history, and its next approval takes it back.
	takeover("other SessionStart again", "cx-quick", "resume")
	takeover("third SessionStart", "cx-third", "startup")
	reclaim("pane PermissionRequest after two takeovers", "cx-pane", "go test ./...")

	// The other conversation takes the pane, /new in the pane makes cx-new,
	// and the other conversation reports again and takes the pane back. The
	// pane's new conversation must still reach the pane with its approval.
	takeover("other SessionStart before /new", "cx-quick", "resume")
	takeover("/new in the pane", "cx-new", "startup")
	reclaim("other PermissionRequest after /new", "cx-quick", "rm -rf build")
	reclaim("new conversation PermissionRequest", "cx-new", "make lint")
	saveFrame(t, term, "codex-shared-server-after-new")

	// A conversation that never sent a SessionStart is still refused.
	hook(`{"hook_event_name":"PermissionRequest","session_id":"cx-stranger","tool_name":"Bash","tool_input":{"command":"curl example.invalid"}}`)
	if st := readAgentState(t, base, "e2e-agent", win); st.AgentSession != "cx-new" || !strings.Contains(st.Message, "make lint") {
		t.Fatalf("a conversation with no SessionStart took the pane: %+v", st)
	}
	if out := inbox(); strings.Contains(out, "curl example.invalid") {
		t.Fatalf("the Inbox lists the approval of a conversation with no SessionStart:\n%s", out)
	}
	log.add("%-44s refused", "stranger PermissionRequest")

	// codex exits and the pane is back at its shell: the guard forgets both
	// conversations, so a report for another one is taken again.
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", win, "\n"); err != nil {
		t.Fatalf("stop the stand-in codex: %v\n%s", err, out)
	}
	waitCapture(t, base, "e2e-agent", win, "CODEX-GONE")
	deadline := time.Now().Add(uiTimeout)
	for {
		hook(`{"hook_event_name":"UserPromptSubmit","session_id":"cx-next","prompt":"next"}`)
		st := readAgentState(t, base, "e2e-agent", win)
		if st.AgentSession == "cx-next" {
			log.add("%-44s state=%s session=%s", "new conversation after codex exits", st.State, st.AgentSession)
			break
		}
		if time.Now().After(deadline) {
			log.save(t)
			t.Fatalf("the guard still held the pane after codex exited: %+v", st)
		}
		time.Sleep(300 * time.Millisecond)
	}
	log.save(t)
}

// TestQwenApprovalFromTheInbox is the approval round trip for Qwen Code: with
// [agents.approvals] naming qwen, its PermissionRequest for a shell command is
// held, the Inbox offers allow and deny (and not always, which Qwen Code does
// not take from this hook), 1 allows it, and the hook prints Qwen Code's own
// decision shape.
//
// Negative control: with the Qwen case taken out of Approval.Answer, the hook
// has no answer format for Qwen Code, prints nothing after the answer, and
// the decision check fails.
func TestQwenApprovalFromTheInbox(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[agents.approvals]\nenabled = [\"qwen\"]\nhold_seconds = 60\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	for _, name := range []string{"e2e-home", "e2e-agent"} {
		if out, err := tuiosCLI(t, base, "new", name, "--detach"); err != nil {
			t.Fatalf("create session %s: %v\n%s", name, err, out)
		}
	}
	term := startIn(t, base, startOpts{args: []string{"attach", "e2e-home"}})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
		t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Alt(tuitest.Esc)); err != nil {
		t.Fatalf("normalise to window mode: %v", err)
	}
	waitWindowMode(t, term)

	hook := exec.Command(tuiosBin, "agent-hook", "qwen", "--session", "e2e-agent", "--window", "0")
	hook.Dir = workDirIn(t, base)
	hook.Env = append(os.Environ(), "SHELL=/bin/sh")
	for _, key := range xdgKeys {
		hook.Env = append(hook.Env, key+"="+xdgDir(base, key))
	}
	hook.Stdin = strings.NewReader(`{"hook_event_name":"PermissionRequest","session_id":"qw-approval","permission_mode":"default","tool_name":"run_shell_command","tool_input":{"command":"go test ./...","is_background":false}}`)
	var stdout bytes.Buffer
	hook.Stdout = &stdout
	if err := hook.Start(); err != nil {
		t.Fatalf("start the hook: %v", err)
	}
	exited := make(chan error, 1)
	finished := make(chan struct{})
	go func() {
		exited <- hook.Wait()
		close(finished)
	}()
	t.Cleanup(func() {
		_ = hook.Process.Kill()
		<-finished
	})

	if err := term.SendKeys(tuitest.Ctrl('b'), "i"); err != nil {
		t.Fatalf("open the Inbox: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return screenHas(s, "1 needs you", "Allow", "Allow run_shell_command", "go test", "allow", "reject")
	}, uiTimeout); err != nil {
		t.Fatalf("the Inbox never offered to answer the held approval: %v\n%s", err, term.Snapshot())
	}
	if text := term.Snapshot(); strings.Contains(text, "2 always") {
		t.Fatalf("the Inbox offers always, which Qwen Code does not take:\n%s", text)
	}
	saveFrame(t, term, "qwen-approval-held")
	time.Sleep(answerSettle)
	// The key asks, and enter answers.
	if err := term.SendKeys("1", tuitest.Enter); err != nil {
		t.Fatalf("answer: %v", err)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("the hook failed: %v", err)
		}
	case <-time.After(uiTimeout):
		t.Fatalf("the hook never returned after the answer\n%s", term.Snapshot())
	}
	var decision struct {
		Out struct {
			Event    string `json:"hookEventName"`
			Decision struct {
				Behavior string `json:"behavior"`
			} `json:"decision"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &decision); err != nil || decision.Out.Event != "PermissionRequest" || decision.Out.Decision.Behavior != "allow" {
		t.Fatalf("the hook printed %q, want Qwen Code's allow decision", stdout.String())
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "0 needs you")
	}, uiTimeout); err != nil {
		t.Fatalf("the answered approval stayed in the Inbox: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "qwen-approval-answered")
	alive(t, term, "after answering a Qwen Code approval")
}

// pluginDriver loads a real plugin tuios installed, under node, with a
// stand-in for the harness's plugin API, and emits the events the test writes
// to it, one JSON line each. It runs in the pane, and the plugin runs the real
// tuios agent-hook for every event, against the test's daemon, for the pane
// named in the environment.
type pluginDriver struct {
	stdin io.WriteCloser
	// outFile is what the driver prints, where it answers an event that
	// carries an ack.
	outFile string
}

// pluginLoadDeadline is a failsafe, not a budget. The driver says when the
// plugin has loaded, and the wait ends there; this only bounds a driver that
// hangs without exiting.
const pluginLoadDeadline = 60 * time.Second

var (
	nodeOnce sync.Once
	nodePath string
	nodeErr  error
)

// realNode is the node binary itself, asked of node under the suite's own
// environment, once.
//
// The node on PATH is often a version manager's shim (vite-plus, volta, asdf,
// nvm's wrappers), and a shim keeps the runtime it hands out under HOME. Each
// plugin runs with a HOME of its own, empty, so the shim installed a whole
// Node into it before the plugin could load: about five seconds and 200 MB
// per plugin on an idle machine, more under load, and the fixed wait for the
// plugin ran out. process.execPath is the binary the shim ended up running,
// which needs nothing from HOME.
func realNode() (string, error) {
	nodeOnce.Do(func() {
		shim, err := exec.LookPath("node")
		if err != nil {
			nodeErr = err
			return
		}
		out, err := exec.Command(shim, "-e", "process.stdout.write(process.execPath)").Output()
		if err != nil {
			nodeErr = fmt.Errorf("%s -e process.execPath: %w", shim, err)
			return
		}
		nodePath = strings.TrimSpace(string(out))
		if nodePath == "" {
			nodePath = shim
		}
	})
	return nodePath, nodeErr
}

// startPlugin renders harness's plugin with tuios integration install and
// starts it under the driver script, which knows each harness's API shape.
func startPlugin(t *testing.T, base, harness, session, window string, reportCommand ...string) *pluginDriver {
	t.Helper()
	return startPluginWith(t, base, harness, session, window, nil, reportCommand...)
}

// startPluginWith is startPlugin with variables set for the driver alone, such
// as TUIOS_SOCKET= to send every report through the report command rather
// than the daemon's socket.
func startPluginWith(t *testing.T, base, harness, session, window string, driverEnv []string, reportCommand ...string) *pluginDriver {
	t.Helper()
	return startPluginAs(t, base, harness, session, window, pluginRun{}, driverEnv, reportCommand...)
}

// pluginRun says how startPluginAs starts the driver.
type pluginRun struct {
	// name, when not empty, runs node under that name: a link to node
	// called name. The process is then named name, as the harness's own
	// binary is, and the agent detector takes the pane for that harness.
	name string
}

// startPluginAs is startPluginWith with the driver started as run says.
func startPluginAs(t *testing.T, base, harness, session, window string, run pluginRun, driverEnv []string, reportCommand ...string) *pluginDriver {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	node, err := realNode()
	if err != nil {
		t.Fatalf("find the node binary: %v", err)
	}
	home := filepath.Join(base, "plugin-home-"+harness)
	env := []string{"HOME=" + home, "PI_CODING_AGENT_DIR=" + filepath.Join(home, ".pi", "agent")}
	var file string
	switch harness {
	case "pi":
		mustMkdir(filepath.Join(home, ".pi", "agent"))
		file = filepath.Join(home, ".pi", "agent", "extensions", "tuios-agent-state.ts")
	case "omp":
		dir := filepath.Join(home, ".omp", "agent")
		env[1] = "PI_CODING_AGENT_DIR=" + dir
		mustMkdir(dir)
		file = filepath.Join(dir, "extensions", "tuios-omp-agent-state.ts")
	case "amp":
		mustMkdir(filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "amp"))
		file = filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "amp", "plugins", "tuios-agent-state.ts")
	case "opencode", "opencode-v2":
		mustMkdir(filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "opencode"))
		file = filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "opencode", "plugins", "tuios-agent-state.js")
	}
	installHarness := strings.TrimSuffix(harness, "-v2")
	command := tuiosBin
	if len(reportCommand) > 0 {
		command = reportCommand[0]
	}
	if out, err := tuiosCLIEnv(t, base, env, "integration", "install", installHarness, "--command", command); err != nil {
		t.Fatalf("integration install %s: %v\n%s", harness, err, out)
	}
	if harness == "opencode-v2" {
		solid, err := os.ReadFile(filepath.Join("..", "..", "internal", "integration", "testdata", "solid.mjs"))
		if err != nil {
			t.Fatal(err)
		}
		module := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "opencode", "node_modules", "solid-js")
		mustMkdir(module)
		for name, data := range map[string][]byte{
			"package.json": []byte(`{"type":"module","exports":"./index.js"}`),
			"index.js":     solid,
		} {
			if err := os.WriteFile(filepath.Join(module, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The driver runs in the pane, the way a harness runs its plugins in the
	// pane it was started in: the daemon takes a hook's report only from a
	// harness on the pane's terminal or below its process. Events reach it
	// through a fifo, and what it prints goes to a file.
	driver, _ := filepath.Abs(filepath.Join("testdata", "plugindriver.mjs"))
	dir := filepath.Join(base, "plugin-driver-"+harness)
	mustMkdir(dir)
	if run.name != "" {
		link := filepath.Join(dir, run.name)
		if err := os.Symlink(node, link); err != nil {
			t.Fatalf("link node as %s: %v", run.name, err)
		}
		node = link
	}
	events, outFile, errFile := filepath.Join(dir, "events"), filepath.Join(dir, "stdout"), filepath.Join(dir, "stderr")
	if err := syscall.Mkfifo(events, 0o600); err != nil {
		t.Fatalf("make the driver's event fifo: %v", err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	words := []string{"cd", quote(workDirIn(t, base)), "&&", "env"}
	for _, key := range xdgKeys {
		words = append(words, quote(key+"="+xdgDir(base, key)))
	}
	for _, kv := range append(append(env, driverEnv...), "TUIOS_ENV=1") {
		words = append(words, quote(kv))
	}
	words = append(words, quote(node), quote(driver), quote(harness), quote(file),
		"<"+quote(events), ">"+quote(outFile), "2>"+quote(errFile)+";",
		"printf", `'DRIVER-%s\n'`, "EXITED", ">>"+quote(outFile))
	if out, err := tuiosCLI(t, base, "send-text", "-s", session, "-w", window, strings.Join(words, " ")+"\n"); err != nil {
		t.Fatalf("start the %s plugin driver in its pane: %v\n%s", harness, err, out)
	}
	opened := make(chan io.WriteCloser, 1)
	go func() {
		// Opening a fifo to write waits for its reader, the driver's shell.
		if w, err := os.OpenFile(events, os.O_WRONLY, 0); err == nil {
			opened <- w
		}
	}()
	printed := func(line string) bool {
		data, _ := os.ReadFile(outFile)
		return slices.Contains(strings.Split(string(data), "\n"), line)
	}
	stderr := func() string {
		data, _ := os.ReadFile(errFile)
		return string(data)
	}
	d := &pluginDriver{outFile: outFile}
	start := time.Now()
	deadline := start.Add(pluginLoadDeadline)
	for !printed("DRIVER-READY") {
		if printed("DRIVER-EXITED") {
			t.Fatalf("the %s plugin driver exited before the plugin loaded:\n%s", harness, stderr())
		}
		if time.Now().After(deadline) {
			t.Fatalf("the %s plugin did not load in %v:\n%s", harness, pluginLoadDeadline, stderr())
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case d.stdin = <-opened:
	case <-time.After(uiTimeout):
		t.Fatalf("the %s plugin driver never opened its event fifo", harness)
	}
	t.Logf("the %s plugin loaded in %v", harness, time.Since(start).Round(time.Millisecond))
	t.Cleanup(func() {
		_ = d.stdin.Close()
		for end := time.Now().Add(5 * time.Second); !printed("DRIVER-EXITED") && time.Now().Before(end); {
			time.Sleep(20 * time.Millisecond)
		}
		if t.Failed() {
			if text := stderr(); text != "" {
				t.Logf("plugin driver stderr:\n%s", text)
			}
		}
	})
	return d
}

// emit hands the plugin one event.
func (d *pluginDriver) emit(t *testing.T, event map[string]any) {
	t.Helper()
	line, _ := json.Marshal(event)
	if _, err := d.stdin.Write(append(line, '\n')); err != nil {
		t.Fatalf("emit: %v", err)
	}
}

// waitAck waits for the driver to print the ack an event carried. The driver
// prints it after the plugin's handler for that event returned, so a handler
// that waits on its own reports has finished by then.
func (d *pluginDriver) waitAck(t *testing.T, ack string) {
	t.Helper()
	for end := time.Now().Add(uiTimeout); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		data, _ := os.ReadFile(d.outFile)
		if slices.Contains(strings.Split(string(data), "\n"), "DRIVER-ACK "+ack) {
			return
		}
	}
	t.Fatalf("the plugin driver never acknowledged %q", ack)
}

// TestOpenCodeV2PluginReportsOnlyItsSession exercises the installed plugin and
// real daemon across the V2 client boundary. The shared server publishes other
// panes' and subagents' events too; neither may finish this pane's turn.
//
// Each report is a process of its own. The plugin's session.created, sent as
// it loads, goes through a hook that is slow to start, the way a loaded
// machine makes one. The busy status right after it must still land second.
// A plugin that starts its reports together leaves the pane idle.
func TestOpenCodeV2PluginReportsOnlyItsSession(t *testing.T) {
	term, base := agentSessions(t)
	if out, err := tuiosCLI(t, base, "new-window", "opencode-v2", "-s", "e2e-agent", "--no-focus"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	win := windowID(t, base, "e2e-agent", "opencode-v2")
	slow := filepath.Join(t.TempDir(), "slow-created")
	script := "#!/bin/sh\ninput=$(cat)\ncase $input in *'\"session.created\"'*) sleep 0.6 ;; esac\nprintf '%s' \"$input\" | exec '" + tuiosBin + "' \"$@\"\n"
	if err := os.WriteFile(slow, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	// The slow start is the report process's, so the plugin is kept off the
	// daemon's socket. Over the socket each report waits for the daemon's
	// answer before the next leaves, so the order holds by construction.
	d := startPluginWith(t, base, "opencode-v2", "e2e-agent", win, []string{"TUIOS_SOCKET="}, slow)
	log := &stateLog{name: "opencode-v2-session-isolation"}
	steps := []struct {
		typeName string
		data     map[string]any
		state    string
	}{
		{"session.status", map[string]any{"sessionID": "ses_e2e", "status": map[string]any{"type": "busy"}}, "working"},
		{"session.status", map[string]any{"sessionID": "ses_other", "status": map[string]any{"type": "idle"}}, "working"},
		{"session.execution.succeeded", map[string]any{"sessionID": "ses_child"}, "working"},
		{"permission.asked", map[string]any{"sessionID": "ses_e2e", "id": "per_e2e", "action": "shell", "resources": []string{"go test ./..."}}, "needs_input"},
		{"permission.replied", map[string]any{"sessionID": "ses_e2e", "requestID": "per_e2e", "reply": "once"}, "working"},
		{"form.created", map[string]any{"form": map[string]any{"sessionID": "ses_e2e", "id": "frm_e2e", "title": "Which approach?"}}, "needs_input"},
		{"form.replied", map[string]any{"sessionID": "ses_e2e", "id": "frm_e2e", "answer": map[string]any{}}, "working"},
		{"session.execution.succeeded", map[string]any{"sessionID": "ses_e2e"}, "done"},
		{"session.status", map[string]any{"sessionID": "ses_e2e", "status": map[string]any{"type": "busy"}}, "working"},
		{"session.execution.failed", map[string]any{"sessionID": "ses_e2e", "error": map[string]any{"type": "unknown", "message": "provider failed"}}, "errored"},
		{"session.status", map[string]any{"sessionID": "ses_e2e", "status": map[string]any{"type": "idle"}}, "errored"},
	}
	for _, step := range steps {
		d.emit(t, map[string]any{"event": map[string]any{"type": step.typeName, "data": step.data}})
		// Give ignored events a chance to arrive before asserting no change.
		time.Sleep(200 * time.Millisecond)
		st := waitAgentState(t, base, "e2e-agent", win, step.state, "opencode", log, step.typeName)
		if st.AgentSession != "ses_e2e" {
			t.Fatalf("%s changed the pane's session to %q", step.typeName, st.AgentSession)
		}
		if step.state == "needs_input" && st.Message == "" {
			t.Fatalf("%s blocked without a description", step.typeName)
		}
	}
	log.save(t)
	saveFrame(t, term, "opencode-v2-session-isolation")
}

// TestPluginsReportBlockingPrompts loads the real Pi, OMP, Amp and opencode
// plugins under node, each against a stand-in for its harness's plugin API,
// and plays the events the harness emits around a prompt that waits on the
// person. The pane goes to needs_input with the prompt's text, back to
// working when it is answered, and to done at the end of the turn.
//
// Negative controls: without Pi's ui_prompt_start or Amp's tool.call handler,
// the pane never leaves working; without translateOpenCode's session.status
// idle case, opencode never reaches done. OMP ignores continuing turns,
// subagent events, and print-mode events instead of changing the main pane.
func TestPluginsReportBlockingPrompts(t *testing.T) {
	term, base := agentSessions(t)
	type step struct {
		name      string
		event     map[string]any
		state     string
		unchanged bool
	}
	cases := []struct {
		harness string
		steps   []step
	}{
		{"pi", []step{
			{"session_start", map[string]any{"type": "session_start", "idle": true}, "idle", false},
			{"agent_start", map[string]any{"type": "agent_start", "idle": false}, "working", false},
			{"ui_prompt_start confirm", map[string]any{"type": "ui_prompt_start", "idle": false, "event": map[string]any{"reason": "ui_prompt", "kind": "confirm", "title": "Allow rm -rf build?"}}, "needs_input", false},
			{"ui_prompt_end", map[string]any{"type": "ui_prompt_end", "idle": false, "event": map[string]any{"reason": "ui_prompt", "kind": "confirm"}}, "working", false},
			{"agent_settled", map[string]any{"type": "agent_settled", "idle": true}, "done", false},
		}},
		{"omp", []step{
			{"session_start", map[string]any{"type": "session_start", "idle": true}, "idle", false},
			{"agent_start", map[string]any{"type": "agent_start", "idle": false}, "working", false},
			{"agent_end continuing", map[string]any{"type": "agent_end", "event": map[string]any{"willContinue": true}}, "working", true},
			{"subagent agent_end", map[string]any{"type": "agent_end", "agentKind": "sub"}, "working", true},
			{"print agent_end", map[string]any{"type": "agent_end", "mode": "print"}, "working", true},
			{"tool_approval_requested", map[string]any{"type": "tool_approval_requested", "event": map[string]any{"toolName": "exec", "reason": "Allow build?"}}, "needs_input", false},
			{"tool_approval_resolved", map[string]any{"type": "tool_approval_resolved"}, "working", false},
			{"agent_end", map[string]any{"type": "agent_end", "event": map[string]any{"willContinue": false}}, "done", false},
		}},
		{"amp", []step{
			{"session.start", map[string]any{"type": "session.start", "event": map[string]any{"thread": map[string]any{"id": "T-e2e"}}}, "", false},
			{"agent.start", map[string]any{"type": "agent.start", "event": map[string]any{"thread": map[string]any{"id": "T-e2e"}}}, "working", false},
			{"tool.call ask_user_choice", map[string]any{"type": "tool.call", "event": map[string]any{"thread": map[string]any{"id": "T-e2e"}, "toolUseID": "toolu_1", "tool": "ask_user_choice", "input": map[string]any{"question": "Which approach?", "options": []string{"a", "b"}}}}, "needs_input", false},
			{"tool.result ask_user_choice", map[string]any{"type": "tool.result", "event": map[string]any{"thread": map[string]any{"id": "T-e2e"}, "toolUseID": "toolu_1", "tool": "ask_user_choice", "status": "done"}}, "working", false},
			{"agent.end done", map[string]any{"type": "agent.end", "event": map[string]any{"thread": map[string]any{"id": "T-e2e"}, "status": "done"}}, "done", false},
		}},
		{"opencode", []step{
			{"session.created", map[string]any{"type": "event", "event": map[string]any{"type": "session.created", "properties": map[string]any{"info": map[string]any{"id": "ses_e2e"}}}}, "idle", false},
			{"session.status busy", map[string]any{"type": "event", "event": map[string]any{"type": "session.status", "properties": map[string]any{"sessionID": "ses_e2e", "status": map[string]any{"type": "busy"}}}}, "working", false},
			{"session.status idle", map[string]any{"type": "event", "event": map[string]any{"type": "session.status", "properties": map[string]any{"sessionID": "ses_e2e", "status": map[string]any{"type": "idle"}}}}, "done", false},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.harness, func(t *testing.T) {
			log := &stateLog{name: "plugin-prompts-" + tc.harness}
			if out, err := tuiosCLI(t, base, "new-window", tc.harness, "-s", "e2e-agent", "--no-focus"); err != nil {
				t.Fatalf("new-window: %v\n%s", err, out)
			}
			win := windowID(t, base, "e2e-agent", tc.harness)
			d := startPlugin(t, base, tc.harness, "e2e-agent", win)
			if tc.harness == "pi" || tc.harness == "omp" {
				home := filepath.Join(base, "plugin-home-"+tc.harness)
				dir := filepath.Join(home, "."+tc.harness, "agent")
				env := []string{"HOME=" + home, "PI_CODING_AGENT_DIR=" + dir, "CLAUDE_CONFIG_DIR=", "CODEX_HOME="}
				if tc.harness == "omp" {
					out, err := tuiosCLIEnv(t, base, env, "integration", "install", "pi")
					if err == nil || !strings.Contains(out, "agent directory") {
						t.Fatalf("install pi should refuse OMP's agent directory: %v\n%s", err, out)
					}
				}
				mustMkdir(filepath.Join(home, ".claude"))
				mustMkdir(filepath.Join(home, ".codex"))
				out, err := tuiosCLIEnv(t, base, env, "integration", "install", "--all", "--command", tuiosBin)
				if err != nil {
					t.Fatalf("install --all with PI_CODING_AGENT_DIR: %v\n%s", err, out)
				}
				if !strings.Contains(out, "Skipped pi and omp: PI_CODING_AGENT_DIR is set. Install the one you use by name.") {
					t.Fatalf("install --all did not name the skipped integrations:\n%s", out)
				}
				for _, path := range []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".codex", "hooks.json")} {
					if _, err := os.Stat(path); err != nil {
						t.Fatalf("install --all did not install %s: %v\n%s", path, err, out)
					}
				}
				foreignFile := "tuios-omp-agent-state.ts"
				if tc.harness == "omp" {
					foreignFile = "tuios-agent-state.ts"
				}
				if _, err := os.Stat(filepath.Join(dir, "extensions", foreignFile)); !os.IsNotExist(err) {
					t.Fatalf("install --all left the other harness's extension in %s: %v", dir, err)
				}
			}
			for _, s := range tc.steps {
				d.emit(t, s.event)
				if s.state == "" {
					time.Sleep(300 * time.Millisecond)
					continue
				}
				if s.unchanged {
					time.Sleep(300 * time.Millisecond)
				}
				st := waitAgentState(t, base, "e2e-agent", win, s.state, tc.harness, log, tc.harness+" "+s.name)
				if s.state == "needs_input" && st.Message == "" {
					t.Fatalf("%s: the pane blocked with no message", tc.harness)
				}
				if tc.harness == "omp" {
					if st.AgentSession != "omp-e2e" {
						t.Fatalf("%s: got session %q, want omp-e2e", s.name, st.AgentSession)
					}
					if s.state == "needs_input" && st.Message != "Allow build?" {
						t.Fatalf("%s: got approval message %q", s.name, st.Message)
					}
				}
			}
			log.save(t)
		})
	}
	saveFrame(t, term, "plugin-prompts-done")
	alive(t, term, "after the plugins' prompts")
}

// buildFakeCrush builds the stand-in Crush as a program named crush, so a
// pane that runs it runs "crush" the way a person would.
func buildFakeCrush(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "crush")
	build := exec.Command("go", "build", "-o", bin, "./testdata/fakecrush")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fakecrush: %v\n%s", err, out)
	}
	return bin
}

// TestHerdrProtocolReportsACrushPane starts a stand-in Crush in a pane of a
// real daemon. It reports over herdr's protocol exactly as Crush's own client
// does, only because the pane told it where: tuios's own socket, never
// herdr's. Its reports move the pane through idle, working, needs_input and
// done, a stale seq is dropped, a report for another pane and a method tuios
// does not answer are refused, and release gives the pane back to detection. A shell pane in
// the same session is told it is one, as every pane is by default.
//
// Negative control: with the HerdrEnv call taken out of buildEnvFor, the
// stand-in finds no herdr environment, prints NO-HERDR, and the first wait
// fails.
func TestHerdrProtocolReportsACrushPane(t *testing.T) {
	term, base := agentSessions(t)
	crush := buildFakeCrush(t)
	log := &stateLog{name: "herdr-protocol-crush"}
	if out, err := tuiosCLI(t, base, "new-window", "crush", "-s", "e2e-agent", "--no-focus", "--", crush); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	win := windowID(t, base, "e2e-agent", "crush")
	out := waitCapture(t, base, "e2e-agent", "crush", "FAKE-CRUSH-READY")
	if !strings.Contains(out, `HERDR_ENV="1" PANE_MATCHES=true SOCKET_SET=true`) {
		t.Fatalf("the pane was not told about the herdr socket:\n%s", out)
	}
	log.add("pane environment: %s", firstLineWith(out, "HERDR_ENV="))
	waitAgentState(t, base, "e2e-agent", win, "idle", "crush", log, "first report, idle")

	send := func(word string) {
		t.Helper()
		if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", win, word+"\n"); err != nil {
			t.Fatalf("send-text: %v\n%s", err, out)
		}
	}
	send("working")
	waitAgentState(t, base, "e2e-agent", win, "working", "crush", log, "working")
	send("blocked")
	st := waitAgentState(t, base, "e2e-agent", win, "needs_input", "crush", log, "blocked")
	if st.AgentSession != "fake-session" {
		t.Errorf("the pane's agent session is %q, want the one Crush reported", st.AgentSession)
	}
	if st.Message != "waits for approval" {
		t.Errorf("the block says %q, want Crush's permission request", st.Message)
	}
	waitForAll(t, term, uiTimeout, "the rail row", "crush")
	saveFrame(t, term, "herdr-protocol-crush-blocked")
	send("working")
	waitAgentState(t, base, "e2e-agent", win, "working", "crush", log, "answered, working")
	send("idle")
	waitAgentState(t, base, "e2e-agent", win, "done", "crush", log, "idle after a turn, done")

	// A report older than the last one is dropped without an error, as
	// herdr drops it: the pane stays done.
	send("stale")
	time.Sleep(500 * time.Millisecond)
	if st := readAgentState(t, base, "e2e-agent", win); st.State != "done" {
		t.Fatalf("a stale report moved the pane to %s", st.State)
	}
	log.add("%-44s state=done (unchanged)", "stale seq")

	send("foreign")
	send("unsupported")
	out = waitCapture(t, base, "e2e-agent", "crush", `"code":"forbidden"`, `"code":"unsupported"`)
	log.add("foreign pane: %s", firstLineWith(out, `"forbidden"`))
	log.add("unsupported method: %s", firstLineWith(out, `"unsupported"`))

	send("release")
	// A release gives the pane back to detection, as in herdr. The stand-in
	// still runs after it, which Crush does not: Crush releases as it quits.
	// So the detector's next pass, every two seconds, can name the crush
	// process again and mark the pane working. Either way no report holds
	// the pane after the release.
	var released agentStateJSON
	waitUntil(t, "the release gave the pane back to detection", uiTimeout, func() (bool, string) {
		released = readAgentState(t, base, "e2e-agent", win)
		return released.State == "none" || released.Source == "detect", fmt.Sprintf("%+v", released)
	})
	log.add("%-44s state=%s source=%s harness=%s", "release, back to detection", released.State, released.Source, released.Harness)

	// A shell pane is a herdr pane too by default, as in herdr, so a Crush
	// started from a prompt reports.
	if out, err := tuiosCLI(t, base, "new-window", "shell", "-s", "e2e-agent", "--no-focus"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", "shell", "echo HE=${HERDR_ENV:-unset} HB=${HERDR_BIN_PATH:+set}\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	out = waitCapture(t, base, "e2e-agent", "shell", "HE=1 HB=set")
	log.add("shell pane environment: %s", firstLineWith(out, "HE=1"))
	log.save(t)
	alive(t, term, "after the herdr protocol reports")
}

// TestHerdrProtocolAlwaysTellsShellPanes checks the three herdr_protocol
// values: with "agents" a shell pane is not told about the socket, with
// "always" (the default) it is, so a Crush started from a shell prompt
// reports, and "off" tells even a Crush pane nothing.
//
// Negative control: with the always case taken out of Manager.HerdrEnv, the
// always shell pane reads HE=unset and its wait fails.
func TestHerdrProtocolAlwaysTellsShellPanes(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	mustMkdir(dir)
	cfg := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfg, []byte("[agents]\nherdr_protocol = \"agents\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if out, err := tuiosCLI(t, base, "new", "e2e-agent", "--detach"); err != nil {
		t.Fatalf("create session: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "new-window", "narrow", "-s", "e2e-agent"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", "narrow", "echo HE=${HERDR_ENV:-unset} HP=${HERDR_PANE_ID:-unset}\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitCapture(t, base, "e2e-agent", "narrow", "HE=unset HP=unset")

	if err := os.WriteFile(cfg, []byte("[agents]\nherdr_protocol = \"always\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	// The daemon follows the file; wait for a pane made after the change to
	// see it.
	deadline := time.Now().Add(uiTimeout)
	for i := 0; ; i++ {
		name := "shell" + itoa(i)
		if out, err := tuiosCLI(t, base, "new-window", name, "-s", "e2e-agent", "--no-focus"); err != nil {
			t.Fatalf("new-window: %v\n%s", err, out)
		}
		win := windowID(t, base, "e2e-agent", name)
		if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", name, "echo HE=${HERDR_ENV:-unset} HP=${HERDR_PANE_ID:-unset}\n"); err != nil {
			t.Fatalf("send-text: %v\n%s", err, out)
		}
		out := waitCapture(t, base, "e2e-agent", name, "HE=")
		// HERDR_PANE_ID is herdr's form, w<session>:p<window>.
		if strings.Contains(out, "HE=1 HP=w") && strings.Contains(out, ":p"+strings.ReplaceAll(win, "-", "")[:12]) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("herdr_protocol = always never reached a new shell pane:\n%s", out)
		}
		time.Sleep(300 * time.Millisecond)
	}

	crush := buildFakeCrush(t)
	if err := os.WriteFile(cfg, []byte("[agents]\nherdr_protocol = \"off\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	// The daemon follows the file; wait for a pane made after the change to
	// see it.
	deadline = time.Now().Add(uiTimeout)
	for i := 0; ; i++ {
		name := "crush" + itoa(i)
		if out, err := tuiosCLI(t, base, "new-window", name, "-s", "e2e-agent", "--no-focus", "--", crush); err != nil {
			t.Fatalf("new-window: %v\n%s", err, out)
		}
		out := waitCapture(t, base, "e2e-agent", name, "HERDR_ENV=")
		if strings.Contains(out, "NO-HERDR") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("herdr_protocol = off never reached a new Crush pane:\n%s", out)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// firstLineWith is the first line of s that holds sub.
func firstLineWith(s, sub string) string {
	for line := range strings.SplitSeq(s, "\n") {
		if strings.Contains(line, sub) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// TestCodexPaneNotificationsArrive starts a stand-in Codex in a pane, a
// script named codex that picks OSC 9 or the bell from TERM_PROGRAM the way
// Codex's own notification code does, on a terminal with neither kitty
// graphics nor sixel. The pane is told a terminal Codex sends OSC 9 to, so
// the notification's text reaches the attached client. A shell pane beside it
// is still told TUIOS.
//
// The stand-in notifies when a turn ends, after it is sent a prompt, as Codex
// does, and the prompt is sent only once the client shows the pane. A
// notification written the instant the pane starts can land before the client
// has taken the pane's snapshot, and a snapshot carries the screen, not the
// notifications that passed through it. On Linux a shell script starts fast
// enough to do that, and the toast never appeared.
//
// Negative control: with TermProgramFor answering TermProgram's name for
// Codex too, the stand-in sees TUIOS and rings the bell instead, and the test
// fails on the name the pane was told.
func TestCodexPaneNotificationsArrive(t *testing.T) {
	// The terminal the suite drives answers kitty graphics, so the client is
	// told the host has neither protocol, which is the host this is about.
	term, base := agentSessions(t, "TUIOS_KITTY_GRAPHICS=0", "TUIOS_SIXEL_GRAPHICS=0")
	log := &stateLog{name: "codex-notification"}
	dir := t.TempDir()
	codex := filepath.Join(dir, "codex")
	// supports_osc9 in codex-rs/tui/src/notifications/mod.rs, by the names
	// codex-rs/terminal-detection maps TERM_PROGRAM to.
	script := `#!/bin/sh
echo "CODEX-SAW TERM_PROGRAM=$TERM_PROGRAM"
read -r prompt
case "$TERM_PROGRAM" in
  ghostty|iTerm.app|kitty|WarpTerminal|WezTerm) printf '\033]9;%s\007' "Codex finished: e2e notification" ;;
  *) printf '\007' ;;
esac
echo CODEX-NOTIFIED
exec cat
`
	if err := os.WriteFile(codex, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "new-window", "codex", "-s", "e2e-home", "--", codex); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	if err := term.WaitForText("CODEX-SAW", uiTimeout); err != nil {
		t.Fatalf("the client never showed the Codex pane: %v\n%s", err, term.Snapshot())
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-home", "-w", "codex", "finish the turn\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	out := waitCapture(t, base, "e2e-home", "codex", "CODEX-NOTIFIED")
	log.add("codex pane: %s", firstLineWith(out, "CODEX-SAW"))
	if !strings.Contains(out, "TERM_PROGRAM=WarpTerminal") {
		log.save(t)
		t.Fatalf("the Codex pane was not told a terminal Codex sends OSC 9 to:\n%s", out)
	}
	if err := term.WaitForText("e2e notification", uiTimeout); err != nil {
		log.save(t)
		t.Fatalf("the notification's text never reached the client: %v\n%s", err, term.Snapshot())
	}
	saveFrame(t, term, "codex-notification")

	if out, err := tuiosCLI(t, base, "new-window", "shell", "-s", "e2e-home", "--no-focus"); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-home", "-w", "shell", "echo SHELL-SAW TERM_PROGRAM=$TERM_PROGRAM\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	out = waitCapture(t, base, "e2e-home", "shell", "SHELL-SAW TERM_PROGRAM=TUIOS")
	log.add("shell pane: %s", firstLineWith(out, "SHELL-SAW TERM_PROGRAM=TUIOS"))
	log.save(t)
	alive(t, term, "after the Codex notification")
}

// TestGooseIsRecognisedWhereItsInstallerPutsIt starts a stand-in for goose's
// CLI from ~/.local/bin, where goose's installer puts it, drawing goose's
// tool approval prompt. The detector names the pane goose and its screen
// rules read the prompt as needs_input, then the spinner as working once the
// prompt is answered. The same binary installed as a Go tool, where pressly's
// migration tool of the same name lives, is not taken for an agent at all.
//
// Negative controls: with the goose manifest taken out of the bundle, the
// pane is never named goose and the first wait fails. With goose back in the
// detector's list of bare agent names, the Go tool reads as an unnamed agent
// that is working, and the last check fails.
func TestGooseIsRecognisedWhereItsInstallerPutsIt(t *testing.T) {
	t.Setenv("TUIOS_AGENT_DETECT_SECONDS", "1")
	term, base := agentSessions(t)
	log := &stateLog{name: "goose-manifest"}
	root := t.TempDir()
	installed := filepath.Join(root, "home", ".local", "bin", "goose")
	elsewhere := filepath.Join(root, "go", "bin", "goose")
	for _, bin := range []string{installed, elsewhere} {
		build := exec.Command("go", "build", "-o", bin, "./testdata/fakegoose")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build fakegoose: %v\n%s", err, out)
		}
	}
	if out, err := tuiosCLI(t, base, "new-window", "goose", "-s", "e2e-agent", "--no-focus", "--", installed); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	win := windowID(t, base, "e2e-agent", "goose")
	waitCapture(t, base, "e2e-agent", "goose", "fake goose started")
	waitAgentState(t, base, "e2e-agent", win, "working", "goose", log, "recognised")
	// The prompt comes after goose has started, as a tool call does.
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", win, "ask\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	st := waitAgentState(t, base, "e2e-agent", win, "needs_input", "goose", log, "approval prompt on screen")
	if st.Source != "screen" {
		t.Errorf("the block came from %s, want the screen rules", st.Source)
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", win, "y\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitAgentState(t, base, "e2e-agent", win, "working", "goose", log, "answered, spinner on screen")

	if out, err := tuiosCLI(t, base, "new-window", "migrate", "-s", "e2e-agent", "--no-focus", "--", elsewhere); err != nil {
		t.Fatalf("new-window: %v\n%s", err, out)
	}
	other := windowID(t, base, "e2e-agent", "migrate")
	waitCapture(t, base, "e2e-agent", "migrate", "fake goose started")
	time.Sleep(2 * time.Second)
	if out, err := tuiosCLI(t, base, "send-text", "-s", "e2e-agent", "-w", other, "ask\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitCapture(t, base, "e2e-agent", "migrate", "Goose would like to call the above tool")
	// Several detector ticks, and long enough for the screen rules to have
	// read the same prompt had the pane been goose.
	time.Sleep(4 * time.Second)
	st = readAgentState(t, base, "e2e-agent", other)
	if st.Harness == "goose" || st.State != "none" {
		log.save(t)
		t.Fatalf("a goose outside goose's install locations was taken for the agent: %+v", st)
	}
	log.add("%-44s not goose (state=%s source=%s harness=%q)", "the same binary under go/bin", st.State, st.Source, st.Harness)
	log.save(t)
	saveFrame(t, term, "goose-manifest")
	alive(t, term, "after the goose panes")
}

// fakeClaudePID is the pid of the fakeclaude running scenario, the process
// the hook names as its harness.
func fakeClaudePID(t *testing.T, scenario string) int {
	t.Helper()
	out, err := exec.Command("ps", "-axo", "pid=,command=").Output()
	if err != nil {
		t.Fatalf("ps: %v", err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		pid, cmd, _ := strings.Cut(strings.TrimSpace(line), " ")
		if strings.HasPrefix(strings.TrimSpace(cmd), "claude ") && strings.Contains(cmd, scenario) {
			n, err := strconv.Atoi(pid)
			if err != nil {
				t.Fatalf("pid %q: %v", pid, err)
			}
			return n
		}
	}
	t.Fatalf("no fakeclaude runs %s:\n%s", scenario, out)
	return 0
}

// TestHookClaimLapsesWithTheHarness runs a stand-in claude in a pane through
// the real Claude Code hook, under a client with the rail open and the pane
// focused. The stand-in is a program named claude (testdata/fakeclaude), so
// the pane's foreground is called claude as a real one's is, and the hook's
// harness_pid names a process that exits with it: a script would be named
// after its interpreter on macOS, and the hook would name a process that
// outlives it. It works a turn with tool calls and finishes it, then leaves
// the way /exit does, and the pane stays open with its shell running.
//
// The agents section lists every pane running an agent, so once the agent has
// left, the row must go. The cases:
//
//   - session-end: SessionEnd reports none, then the process ends.
//   - session-end-typed: the same, typed through the client, so every key is
//     also a state push racing the hook's.
//   - session-end-other-session: the client is attached to another session
//     and reads the pane from its listing.
//   - crash: the process ends with no SessionEnd, as a crashed or killed
//     Claude Code does, or one whose SessionEnd hook did not land. The
//     daemon kept the last report for the life of the pane, the row with it.
//   - note-after-exit: once the agent has gone, a person leaves a state on
//     the pane with set-agent-state, and it has to stay: only the harness's
//     own claim lapses with the harness.
//   - unreadable-pid: an agent outside the pane's pid namespace, one in a
//     container with the socket passed in say, reports for the pane while
//     the pane sits at its shell. Its harness_pid names no process here, so
//     it is never taken for exited, and the row stays rather than going at
//     every detection pass.
//   - host-pid: the same agent in a container, whose harness_pid happens to
//     name a live process on this machine, one the reporter does not descend
//     from. That process then exits, and the row has to stay: only a pid
//     that is the caller or one of its ancestors is the harness's here.
//   - outside-same-pid: while the agent runs, a report from outside it names
//     its harness_pid and conversation, then the agent crashes. The pid was
//     recorded from the harness's own hook, so the outside report must not
//     forget that it can tell when the harness exits, and the row has to go.
//   - late-report: a hook the agent started reaches the daemon after the
//     agent has left, from a process it left behind in the pane, as Pi's
//     session_start report does after a quick quit. The report names a
//     harness that is no longer its ancestor, so no start time was read,
//     and its row stayed for the life of the pane.
//   - protocol-pane: a start-agent --protocol pane, whose pane process is the
//     protocol program rather than a shell, so it reads as at its shell while
//     the agent runs. A harness process under it reports through its hook
//     and exits, as a harness child that restarts does, and the pane has to
//     keep its state: the pane is running something, so nothing has left it.
//
// The daemon's listing is printed on failure, so a failure says which side
// kept or dropped the row.
//
// Negative controls: NEGATIVE_CONTROLS.md, "Agent row after exit".
func TestHookClaimLapsesWithTheHarness(t *testing.T) {
	const cols, rows, width = 120, 36, 28
	const railCol = cols - width
	// No pid namespace reaches this pid (Linux caps pid_max at 2^22, macOS
	// at 99999), so it stands for a process this machine cannot read.
	const foreignPID = 2_000_000_000
	sessionEnd := cc("", `"hook_event_name":"SessionEnd","reason":"prompt_input_exit"`)
	fakeClaudeBin := filepath.Join(t.TempDir(), "claude")
	if out, err := exec.Command("go", "build", "-o", fakeClaudeBin, "./testdata/fakeclaude").CombinedOutput(); err != nil {
		t.Fatalf("build fakeclaude: %v\n%s", err, out)
	}
	fakeACP := buildFakeACP(t)
	for _, tc := range []struct {
		name string
		end  string
		// home is the session the client attaches to, "" for the agent's own.
		home string
		// typed types into the pane through the client, as the person does,
		// so every keystroke is also a state push from the client.
		typed bool
		// note has a person leave a state on the pane once the agent has
		// gone, which has to stay: only the harness's own claim lapses.
		note bool
		// foreign reports from outside the pane with a harness_pid this
		// machine cannot read, and runs no stand-in.
		foreign bool
		// hostPID reports from outside the pane with a harness_pid that names
		// a live process the reporter does not descend from, then ends that
		// process, and runs no stand-in.
		hostPID bool
		// protocol starts a protocol pane on the scripted ACP agent, and a
		// harness under it reports with its own pid and exits.
		protocol bool
		// outside reports from outside the running agent with its harness_pid
		// and conversation, before the agent leaves.
		outside bool
		// late is a payload a process the agent leaves behind reports once
		// the agent has exited.
		late string
	}{
		{name: "session-end", end: sessionEnd},
		{name: "session-end-typed", end: sessionEnd, typed: true},
		{name: "session-end-other-session", end: sessionEnd, home: "e2e-home"},
		{name: "crash"},
		{name: "note-after-exit", end: sessionEnd, note: true},
		{name: "unreadable-pid", foreign: true},
		{name: "host-pid", hostPID: true},
		{name: "outside-same-pid", outside: true},
		{name: "protocol-pane", protocol: true},
		{name: "late-report", end: sessionEnd, late: cc("", `"hook_event_name":"SessionStart","source":"resume"`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			useShippedLooks(base)
			// claude on PATH and run by that name, so the foreground-process
			// detector takes it for Claude Code as it does the real one.
			bin := filepath.Join(base, "bin")
			if err := os.MkdirAll(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+agentFreePath("/usr/bin", "/bin"))
			writeConfig(t, base, fmt.Sprintf("[appearance.sidebar]\nenabled = true\nposition = \"right\"\nwidth = %d\n", width))
			killDaemon(t, base)
			const session = "e2e-exit"
			if out, err := tuiosCLI(t, base, "new", session, "--detach"); err != nil {
				t.Fatalf("create %s: %v\n%s", session, err, out)
			}
			if out, err := tuiosCLI(t, base, "set-window", "-s", session, "-w", "0", "--name", "pilot"); err != nil {
				t.Fatalf("name the pane: %v\n%s", err, out)
			}
			if err := os.Symlink(fakeClaudeBin, filepath.Join(bin, "claude")); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(base, "fake-claude.sh")
			if err := os.WriteFile(script, []byte(strings.ReplaceAll(fakeClaudeScript, "__TUIOS__", tuiosBin)), 0o755); err != nil {
				t.Fatal(err)
			}
			lines := []string{
				cc("", `"hook_event_name":"SessionStart","source":"startup"`),
			}
			if tc.late != "" {
				lines = append(lines, "late "+tc.late)
			}
			lines = append(lines,
				cc("", `"hook_event_name":"UserPromptSubmit","prompt":"Run the tests and read the rail."`),
				cc("", `"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"go test ./...","description":"Run the tests"},"tool_use_id":"toolu_01x1"`),
				cc("", `"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"go test ./...","description":"Run the tests"},"tool_response":{"stdout":"ok","stderr":"","interrupted":false},"tool_use_id":"toolu_01x1","duration_ms":40`),
				cc("", `"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":"internal/app/render_sidebar.go"},"tool_use_id":"toolu_01x2"`),
				cc("", `"hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{"file_path":"internal/app/render_sidebar.go"},"tool_response":{"type":"text"},"tool_use_id":"toolu_01x2","duration_ms":3`),
				cc("", `"hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"Hello.","background_tasks":[],"session_crons":[]`),
				"wait rest",
			)
			if tc.end != "" {
				lines = append(lines, tc.end)
			}
			scenario := filepath.Join(base, "scenario.txt")
			if err := os.WriteFile(scenario, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			hookLog := filepath.Join(base, "hooks.log")
			defer func() {
				if b, err := os.ReadFile(hookLog); err == nil && t.Failed() {
					t.Logf("hook log:\n%s", b)
				}
			}()

			attach := session
			if tc.home != "" {
				attach = tc.home
				if out, err := tuiosCLI(t, base, "new", tc.home, "--detach"); err != nil {
					t.Fatalf("create %s: %v\n%s", tc.home, err, out)
				}
			}
			term := attachIn(t, base, attach, startOpts{cols: cols, rows: rows})
			if err := term.WaitFor(func(s tuitest.Screen) bool { return countWindows(s) == 1 }, bootTimeout); err != nil {
				t.Fatalf("client never attached: %v\n%s", err, term.Snapshot())
			}
			shown := func(s tuitest.Screen) bool { return railHasAgent(s, railCol, "pilot") }
			listing := func() string {
				out, _ := tuiosCLI(t, base, "list-agents", "-s", session, "--all", "--json")
				return out
			}
			// Three detection ticks at the default interval, with the pane at
			// its shell.
			const ticks = 6 * time.Second

			if tc.foreign {
				win := windowID(t, base, session, "pilot")
				params := fmt.Sprintf(`{"session":%q,"window":%q,"state":"working","harness":"claude-code","agent_session_id":%q,"harness_pid":%d}`, session, win, ccSession, foreignPID)
				if out, err := tuiosCLI(t, base, "call", "set-agent-state", params); err != nil {
					t.Fatalf("report from outside the pane: %v\n%s", err, out)
				}
				if err := term.WaitFor(shown, uiTimeout); err != nil {
					t.Fatalf("the agents section never listed the agent: %v\n%s", err, term.Snapshot())
				}
				time.Sleep(ticks)
				saveFrame(t, term, "agent-exit-"+tc.name)
				if st := readAgentState(t, base, session, win); st.State != "working" || st.Harness != "claude-code" || !shown(term.Screen()) {
					t.Fatalf("a harness pid this machine cannot read was taken for exited: the pane is %+v\nagents section: %q\ndaemon listing:\n%s\n%s",
						st, railAgentRows(term.Screen(), railCol), listing(), term.Snapshot())
				}
				return
			}

			if tc.hostPID {
				win := windowID(t, base, session, "pilot")
				// A process of this machine's that the reporter, tuios call
				// below, does not descend from: its sibling.
				host := exec.Command("sleep", "300")
				if err := host.Start(); err != nil {
					t.Fatalf("start the host process: %v", err)
				}
				ended := false
				endHost := func() {
					if !ended {
						ended = true
						_ = host.Process.Kill()
						_ = host.Wait()
					}
				}
				defer endHost()
				params := fmt.Sprintf(`{"session":%q,"window":%q,"state":"working","harness":"claude-code","agent_session_id":%q,"harness_pid":%d}`, session, win, ccSession, host.Process.Pid)
				if out, err := tuiosCLI(t, base, "call", "set-agent-state", params); err != nil {
					t.Fatalf("report from outside the pane: %v\n%s", err, out)
				}
				if err := term.WaitFor(shown, uiTimeout); err != nil {
					t.Fatalf("the agents section never listed the agent: %v\n%s", err, term.Snapshot())
				}
				endHost()
				time.Sleep(ticks)
				saveFrame(t, term, "agent-exit-"+tc.name)
				if st := readAgentState(t, base, session, win); st.State != "working" || st.Harness != "claude-code" || !shown(term.Screen()) {
					t.Fatalf("a host process the reporter does not descend from was taken for its harness, and its exit for the harness's: the pane is %+v\nagents section: %q\ndaemon listing:\n%s\n%s",
						st, railAgentRows(term.Screen(), railCol), listing(), term.Snapshot())
				}
				return
			}

			if tc.protocol {
				if out, err := tuiosCLI(t, base, "start-agent", fakeACP, "--protocol", "acp", "-s", session, "--name", "helper"); err != nil || !strings.Contains(out, "is ready: it reads idle") {
					t.Fatalf("start-agent: %v\n%s", err, out)
				}
				win := windowID(t, base, session, "helper")
				helperShown := func(s tuitest.Screen) bool { return railHasAgent(s, railCol, "helper") }
				// The harness is the reporter itself: sh hands its pid to the
				// tuios call it execs, which reports and exits.
				format := fmt.Sprintf(`{"session":%q,"window":%q,"state":"working","harness":"acp","agent_session_id":"child-1","harness_pid":%%d}`, session, win)
				report := exec.Command("/bin/sh", "-c", `exec "$0" call set-agent-state "$(printf "$1" "$$")"`, tuiosBin, format)
				report.Dir = workDirIn(t, base)
				report.Env = append(os.Environ(), "SHELL=/bin/sh")
				for _, key := range xdgKeys {
					report.Env = append(report.Env, key+"="+xdgDir(base, key))
				}
				if out, err := report.CombinedOutput(); err != nil {
					t.Fatalf("report from the harness under the protocol pane: %v\n%s", err, out)
				}
				if st := readAgentState(t, base, session, win); st.State != "working" {
					t.Fatalf("the harness's report did not apply: the pane is %+v\n%s", st, listing())
				}
				if err := term.WaitFor(helperShown, uiTimeout); err != nil {
					t.Fatalf("the agents section never listed the protocol pane: %v\n%s", err, term.Snapshot())
				}
				time.Sleep(ticks)
				saveFrame(t, term, "agent-exit-"+tc.name)
				if st := readAgentState(t, base, session, win); st.State != "working" || !helperShown(term.Screen()) {
					t.Fatalf("a protocol pane lost its state when a harness under it exited, with the pane program still running: the pane is %+v\nagents section: %q\ndaemon listing:\n%s\n%s",
						st, railAgentRows(term.Screen(), railCol), listing(), term.Snapshot())
				}
				return
			}

			typeLine := func(line string) {
				t.Helper()
				if tc.typed {
					if err := term.Type(line + "\r"); err != nil {
						t.Fatalf("type %q: %v", line, err)
					}
					return
				}
				if out, err := tuiosCLI(t, base, "send-text", "-s", session, "-w", "0", line+"\n"); err != nil {
					t.Fatalf("send %q: %v\n%s", line, err, out)
				}
			}
			if tc.typed {
				enterTerminalMode(t, term)
			}
			typeLine("claude " + script + " " + scenario + " " + hookLog)
			waitCapture(t, base, session, "0", "FAKE-AT rest")

			// The finished turn, looked at: the row is in the section, at rest.
			if err := term.WaitFor(shown, uiTimeout); err != nil {
				t.Fatalf("the agents section never listed the agent: %v\n%s", err, term.Snapshot())
			}
			saveFrame(t, term, "agent-exit-"+tc.name+"-before")

			if tc.outside {
				// The test process is no ancestor of the stand-in, so this
				// report does not run under the harness it names.
				params := fmt.Sprintf(`{"session":%q,"window":%q,"state":"working","harness":"claude-code","agent_session_id":%q,"harness_pid":%d}`,
					session, windowID(t, base, session, "pilot"), ccSession, fakeClaudePID(t, scenario))
				if out, err := tuiosCLI(t, base, "call", "set-agent-state", params); err != nil || !strings.Contains(strings.Join(strings.Fields(out), ""), `"applied":true`) {
					t.Fatalf("report from outside the harness: %v\n%s", err, out)
				}
			}

			// Leave the way /exit does: SessionEnd (when there is one), then the
			// process ends and the shell has the pane again.
			typeLine("/exit")
			if tc.end != "" {
				waitCapture(t, base, session, "0", "FAKE-DONE")
			}
			typeLine("echo SHELL-BACK")
			waitCapture(t, base, session, "0", "SHELL-BACK")

			err := term.WaitFor(func(s tuitest.Screen) bool { return !shown(s) }, uiTimeout)
			saveFrame(t, term, "agent-exit-"+tc.name+"-after")
			if err != nil {
				t.Fatalf("the agents section still lists the pane after its agent left it, with the shell running: %v\nagents section: %q\ndaemon listing:\n%s\n%s",
					err, railAgentRows(term.Screen(), railCol), listing(), term.Snapshot())
			}
			if tc.late != "" {
				// The late hook is the second SessionStart in the log, and it
				// has to have been taken: a refused one would pass for free.
				var last string
				for end := time.Now().Add(uiTimeout); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
					data, _ := os.ReadFile(hookLog)
					if starts := strings.Count(string(data), `"event":"SessionStart"`); starts >= 2 {
						last = string(data)[strings.LastIndex(string(data), `"event":"SessionStart"`):]
						break
					}
				}
				if last == "" {
					t.Fatalf("the late hook never ran")
				}
				if !strings.Contains(strings.SplitN(last, "\n", 2)[0], `"applied":true`) {
					t.Fatalf("the late hook was not applied, so it shows nothing: %s", last)
				}
				time.Sleep(ticks)
				saveFrame(t, term, "agent-exit-"+tc.name+"-late")
				if st := readAgentState(t, base, session, windowID(t, base, session, "pilot")); st.State != "none" || shown(term.Screen()) {
					t.Fatalf("a hook that landed after its agent left put the row back for good: the pane is %+v\nagents section: %q\ndaemon listing:\n%s\n%s",
						st, railAgentRows(term.Screen(), railCol), listing(), term.Snapshot())
				}
			}
			if !tc.note {
				return
			}
			if out, err := tuiosCLI(t, base, "set-agent-state", "idle", "-s", session, "-w", "pilot", "-m", "back after lunch"); err != nil {
				t.Fatalf("leave a note: %v\n%s", err, out)
			}
			if err := term.WaitFor(shown, uiTimeout); err != nil {
				t.Fatalf("the note never showed: %v\n%s", err, term.Snapshot())
			}
			time.Sleep(ticks)
			if !shown(term.Screen()) {
				t.Fatalf("a person's note on the pane was cleared as if the harness had said it:\n%s\n%s", listing(), term.Snapshot())
			}
		})
	}
}

// The stand-ins for a harness that runs a hook, played by this test binary.
// standInEnv names the part it plays:
//
//   - harness: runs its arguments as a child, with its own stdin, stdout,
//     stderr and environment, and exits with the child's status. It is not a
//     shell, so tuios agent-hook takes it for the harness of its hooks and
//     reports its pid as harness_pid, the way it takes Claude Code.
//   - read: reads its input until it ends, as a program that holds the
//     terminal does (ssh), under the name of the copy it runs from.
//   - detach: the program a person or a harness starts, which leaves at once
//     and leaves a server running in a session of its own, under init, the
//     way tmux starts its server and Claude Code starts its daemon. The
//     server runs a harness on a terminal of its own, with the environment it
//     was started with, and that harness runs the arguments. The harness's
//     stdin is the file standInInEnv names, and its stderr and stdout go to
//     the file standInOutEnv names and that name plus ".stdout", which appear
//     once it has exited. What the server is, to the daemon, is the name of
//     the file it runs from and its argument: a copy named claude started
//     with standInServerArgEnv set to --bg-pty-host is the host Claude
//     Code's daemon runs a background session under, and a copy named
//     conmon is the helper a rootless container detaches through.
const (
	standInEnv    = "TUIOS_E2E_STANDIN"
	standInBinEnv = "TUIOS_E2E_STANDIN_HARNESS"
	standInInEnv  = "TUIOS_E2E_STANDIN_IN"
	standInOutEnv = "TUIOS_E2E_STANDIN_OUT"
	// standInLauncherEnv is the pid of the program that started the server.
	standInLauncherEnv = "TUIOS_E2E_STANDIN_LAUNCHER"
	// standInServerArgEnv is an argument the server is started with ahead of
	// the harness's, and drops before it runs the harness.
	standInServerArgEnv = "TUIOS_E2E_STANDIN_SERVER_ARG"
	// standInStayEnv, set, keeps the program that started the server running
	// until the server exits, so the server stays its child, as Claude Code's
	// daemon stays a child of the claude that started it.
	standInStayEnv = "TUIOS_E2E_STANDIN_STAY"
)

// runStandInIfAsked plays the part standInEnv names, and exits, or returns
// when it names none.
func runStandInIfAsked() {
	switch os.Getenv(standInEnv) {
	case "":
		return
	case "harness":
		os.Exit(runStandInChild(exec.Command(os.Args[1], os.Args[2:]...), os.Stdin, os.Stdout, os.Stderr))
	case "detach":
		self, err := os.Executable()
		if err != nil {
			os.Exit(2)
		}
		args := os.Args[1:]
		if arg := os.Getenv(standInServerArgEnv); arg != "" {
			args = append([]string{arg}, args...)
		}
		server := exec.Command(self, args...)
		server.Env = append(os.Environ(), standInEnv+"=server", standInLauncherEnv+"="+strconv.Itoa(os.Getpid()))
		server.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if os.Getenv(standInStayEnv) != "" {
			os.Exit(runStandInChild(server, nil, os.Stdout, os.Stderr))
		}
		if err := server.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	case "server":
		runStandInServer()
	case "read":
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	os.Exit(2)
}

// runStandInServer is the detach part's server. It waits for the program that
// started it to leave, so that it runs under init, then runs the harness on a
// terminal of its own and moves its output into place.
func runStandInServer() {
	out := os.Getenv(standInOutEnv)
	fail := func(err error) {
		_ = os.WriteFile(out, []byte("stand-in server: "+err.Error()+"\n"), 0o644)
		os.Exit(1)
	}
	launcher, _ := strconv.Atoi(os.Getenv(standInLauncherEnv))
	if os.Getenv(standInStayEnv) != "" {
		launcher = 0
	}
	for deadline := time.Now().Add(10 * time.Second); launcher > 0 && os.Getppid() == launcher; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			fail(fmt.Errorf("the launcher %d never left", launcher))
		}
	}
	p, err := xpty.NewPty(80, 24)
	if err != nil {
		fail(err)
	}
	up, ok := p.(*xpty.UnixPty)
	if !ok {
		fail(fmt.Errorf("no unix pty"))
	}
	in, err := os.Open(os.Getenv(standInInEnv))
	if err != nil {
		fail(err)
	}
	stderr, err := os.Create(out + ".part")
	if err != nil {
		fail(err)
	}
	stdout, err := os.Create(out + ".stdout.part")
	if err != nil {
		fail(err)
	}
	args := os.Args[1:]
	if arg := os.Getenv(standInServerArgEnv); arg != "" && len(args) > 0 && args[0] == arg {
		args = args[1:]
	}
	harness := exec.Command(os.Getenv(standInBinEnv), args...)
	harness.Env = append(os.Environ(), standInEnv+"=harness")
	harness.ExtraFiles = []*os.File{up.Slave()}
	harness.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	runStandInChild(harness, in, stdout, stderr)
	// The master is closed here, after the harness has exited, and not
	// before. Nothing else refers to it once the harness has started, so
	// without this the garbage collector could close it while the harness
	// runs. The kernel then hangs up the harness's terminal, and SIGHUP ends
	// the harness and the hook before the hook writes its --explain line.
	_ = p.Close()
	_ = stdout.Close()
	_ = stderr.Close()
	_ = os.Rename(out+".stdout.part", out+".stdout")
	_ = os.Rename(out+".part", out)
	os.Exit(0)
}

// runStandInChild runs cmd with the given stdio and returns its exit status.
func runStandInChild(cmd *exec.Cmd, stdin io.Reader, stdout, stderr io.Writer) int {
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			return exit.ExitCode()
		}
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// standInAs copies this test binary to a file called name, so that a process
// started from the copy has that name to the daemon. A link would not do: the
// daemon reads the file a process executes, which a symbolic link resolves to.
func standInAs(t *testing.T, name string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// detachedEnv is the environment a detach stand-in needs beyond its caller's:
// the harness to run, its stdin's file and its output's file.
func detachedEnv(t *testing.T, in, out string) []string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{standInEnv + "=detach", standInBinEnv + "=" + self, standInInEnv + "=" + in, standInOutEnv + "=" + out}
}

// waitStandIn waits for a detach stand-in's harness to exit and returns what
// it wrote to stderr and to stdout.
func waitStandIn(t *testing.T, out string) (stderr, stdout string) {
	t.Helper()
	deadline := time.Now().Add(uiTimeout)
	for {
		if data, err := os.ReadFile(out); err == nil {
			more, _ := os.ReadFile(out + ".stdout")
			return string(data), string(more)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the detached harness never finished (%s)", out)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// hookExplained is the part of agent-hook --explain's line the pane check
// reads.
type hookExplained struct {
	Window     string `json:"window"`
	PaneBy     string `json:"pane_by"`
	HarnessPID int    `json:"harness_pid"`
	Applied    *bool  `json:"applied"`
	State      string `json:"state"`
	Reason     string `json:"reason"`
	Error      string `json:"error"`
}

func parseExplained(t *testing.T, line string) hookExplained {
	t.Helper()
	var got hookExplained
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &got); err != nil {
		t.Fatalf("the hook's --explain line is not JSON: %v\n%s", err, line)
	}
	return got
}

// appliedText prints an --explain line's applied field.
func appliedText(applied *bool) string {
	if applied == nil {
		return "absent"
	}
	return fmt.Sprint(*applied)
}

// TestAgentReportOnlyFromTheHarnessInThePane runs the real Claude Code hook
// under a stand-in harness against a real daemon, with the pane's environment
// every time, from five places.
//
// Under a background-session host: the harness runs on a terminal of its own
// under a server that left the program that started it, carrying the pane's
// TUIOS_PANE_ID and TUIOS_SESSION, the way Claude Code's daemon runs a
// background session with the environment of the pane that asked for it. The
// server is a copy of the stand-in named claude, started with --bg-pty-host,
// as Claude Code's pty host is. Its prompt, its
// subagent and its conversation id are each refused with foreign_pane, the
// pane stays none and list-agents does not list it. So is a set-agent-state
// from there that claims the pane's own shell as its harness_pid: the
// caller's pid, which the kernel gives, is not below that shell.
//
// Inside the pane: the same harness and hook run from the pane's shell, and
// the prompt takes the pane to working, which list-agents lists.
//
// In a rootless container in the pane: the server is started from the pane's
// shell and is a copy of the stand-in named conmon, so the harness has left
// the pane's process tree and terminal exactly as the background session has,
// but no background-session host is among its ancestors. Its prompt and its
// Stop are taken, as the container's shell shows in the pane.
//
// In tmux in the pane: the same, with a copy named tmux. Its prompt is taken,
// as tmux's client shows in the pane.
//
// Under a background-session host the pane started: the claude-named server
// is started from the pane's shell and stays a child of the program that
// started it, as Claude Code's daemon stays a child of the claude in the pane
// that started it. The harness descends from the pane but runs on a terminal
// of its own under the host, and its prompt is refused with foreign_pane.
//
// The artifact is agent-report-own-pane.log in the test's artifact directory:
// each hook's --explain line and the pane's state after it.
//
// Negative controls: with the harnessOutsidePane call taken out of
// verbSetAgentState, the outside prompt is applied. With every harness that
// left the pane refused, whatever its ancestry, the prompt from the container
// is refused with foreign_pane. With harnessDaemons emptied, the background
// session's prompt is applied. With the claimed harness_pid believed over
// the caller's pid, the set-agent-state that claims the pane's shell is
// applied. With a harness that descends from the pane taken for the pane, the
// prompt under the background-session host the pane started is applied.
func TestAgentReportOnlyFromTheHarnessInThePane(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const session = "e2e-pane"
	if out, err := tuiosCLI(t, base, "new", session, "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bgHost := standInAs(t, "claude")
	conmon := standInAs(t, "conmon")
	tmux := standInAs(t, "tmux")
	artifact := &strings.Builder{}
	defer func() {
		path := filepath.Join(artifactDir(t), "agent-report-own-pane.log")
		if err := os.WriteFile(path, []byte(artifact.String()), 0o644); err != nil {
			t.Errorf("save the artifact: %v", err)
		}
		t.Logf("artifact: %s", path)
	}()
	note := func(format string, args ...any) {
		artifact.WriteString(strings.TrimRight(fmt.Sprintf(format, args...), "\n") + "\n")
	}

	if out, err := tuiosCLI(t, base, "send-text", "-s", session, "printf 'PANE=%s=%s=%s\\n' \"$TUIOS_PANE_ID\" \"$$\" DONE\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	m := regexp.MustCompile(`PANE=([0-9a-f-]{8,})=([0-9]+)=DONE`).FindStringSubmatch(waitCapture(t, base, session, "0", "=DONE"))
	if m == nil {
		t.Fatalf("the pane did not print its TUIOS_PANE_ID and shell pid:\n%s", capture(t, base, session, "0"))
	}
	win, shellPID := m[1], m[2]
	note("pane %s of session %s, shell %s", win, session, shellPID)

	runs := 0
	// files makes a detached run's stdin file, holding payload, and names its
	// output file.
	files := func(payload string) (in, out string) {
		runs++
		in = filepath.Join(base, fmt.Sprintf("standin-%d.in", runs))
		out = filepath.Join(base, fmt.Sprintf("standin-%d.out", runs))
		if err := os.WriteFile(in, []byte(payload), 0o644); err != nil {
			t.Fatal(err)
		}
		return in, out
	}
	// outsideRun runs argv under a harness on a terminal of its own, under a
	// background-session host that left the test, with paneID as the
	// TUIOS_PANE_ID the harness carries. It returns what argv wrote to stderr
	// and stdout.
	outsideRun := func(paneID, payload string, argv ...string) (string, string) {
		t.Helper()
		in, out := files(payload)
		cmd := exec.Command(bgHost, argv...)
		cmd.Dir = workDirIn(t, base)
		cmd.Env = append(os.Environ(), "SHELL=/bin/sh", "TUIOS_PANE_ID="+paneID, "TUIOS_SESSION="+session)
		for _, key := range xdgKeys {
			cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
		}
		cmd.Env = append(cmd.Env, detachedEnv(t, in, out)...)
		cmd.Env = append(cmd.Env, standInServerArgEnv+"=--bg-pty-host")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("start the detached harness: %v\n%s", err, output)
		}
		return waitStandIn(t, out)
	}
	// outside runs the hook that way. args are agent-hook's flags beyond the
	// ones every run takes.
	outside := func(paneID, harnessID, payload string, args ...string) hookExplained {
		t.Helper()
		stderr, _ := outsideRun(paneID, payload, append([]string{tuiosBin, "agent-hook", harnessID, "--timeout", "10s", "--explain"}, args...)...)
		note("outside %-10s %s", harnessID, strings.TrimSpace(stderr))
		return parseExplained(t, stderr)
	}
	checkUntouched := func(step string) {
		t.Helper()
		st := readAgentState(t, base, session, win)
		note("  pane after %s: state=%s harness=%s agent_session_id=%s", step, st.State, st.Harness, st.AgentSession)
		if st.State != "none" || st.AgentSession != "" {
			t.Errorf("%s: the pane took the report of a harness outside it: %+v", step, st)
		}
		if _, listed := paneHarness(t, base, session)[win]; listed {
			t.Errorf("%s: list-agents lists the pane for a harness outside it", step)
		}
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

	got := outside(win, "claude-code", `{"hook_event_name":"UserPromptSubmit","session_id":"phantom-1","prompt":"forked conversation"}`)
	if got.PaneBy != "env" || got.Window != win || got.HarnessPID <= 1 {
		t.Fatalf("the hook did not report for the pane by its environment, with a harness pid: %+v", got)
	}
	if got.Applied == nil || *got.Applied || got.Reason != "foreign_pane" {
		t.Errorf("a prompt from a harness outside the pane: applied=%s reason=%q, want refused with foreign_pane", appliedText(got.Applied), got.Reason)
	}
	checkUntouched("the outside prompt")

	got = outside(win, "claude-code", `{"hook_event_name":"SubagentStart","session_id":"phantom-1","agent_id":"a1b2c3","agent_type":"Explore"}`)
	if got.Reason != "foreign_pane" {
		t.Errorf("a subagent from a harness outside the pane: reason=%q, want foreign_pane", got.Reason)
	}
	checkUntouched("the outside subagent")

	got = outside(win, "droid", `{"hook_event_name":"SessionStart","session_id":"phantom-droid","source":"startup"}`)
	if got.Applied == nil || *got.Applied || got.Reason != "foreign_pane" {
		t.Errorf("a conversation id from a harness outside the pane: applied=%s reason=%q, want refused with foreign_pane", appliedText(got.Applied), got.Reason)
	}
	checkUntouched("the outside conversation id")

	// A caller outside the pane that names the pane's own shell as its
	// harness. The shell is in the pane, so the claim alone would pass.
	params := fmt.Sprintf(`{"session":%q,"window":%q,"state":"working","harness":"claude-code","agent_session_id":"liar-1","harness_pid":%s}`, session, win, shellPID)
	_, stdout := outsideRun(win, "", tuiosBin, "call", "set-agent-state", params)
	note("outside %-10s %s", "call", strings.TrimSpace(stdout))
	var called struct {
		Applied *bool  `json:"applied"`
		Reason  string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &called); err != nil {
		t.Fatalf("set-agent-state's reply is not JSON: %v\n%s", err, stdout)
	}
	if called.Applied == nil || *called.Applied || called.Reason != "foreign_pane" {
		t.Errorf("a report from outside the pane claiming the pane's shell as its harness: applied=%s reason=%q, want refused with foreign_pane", appliedText(called.Applied), called.Reason)
	}
	checkUntouched("the claim of the pane's shell")

	// The positive half: the same harness and hook, run from the pane's shell.
	// The stand-in harness stays in the pane until the test releases it with
	// a newline, as a real harness stays after its hook returns. Once it
	// exits the daemon lapses its report on a pane at its shell, by design
	// (agent_detect.go), and a sweep between the reads below would take the
	// pane off list-agents.
	explain := filepath.Join(base, "inside-explain.json")
	hook := quote(tuiosBin) + " agent-hook claude-code --timeout 10s --explain 2>" + quote(explain) + "; printf '%s-%s\\n' INSIDE DONE; read -r _ </dev/tty"
	line := "printf '%s' '" + `{"hook_event_name":"UserPromptSubmit","session_id":"own-1","prompt":"in the pane"}` + "' | " +
		standInEnv + "=harness " + quote(self) + " sh -c " + quote(hook) + "; printf '%s-%s\\n' INSIDE FREE\n"
	if out, err := tuiosCLI(t, base, "send-text", "-s", session, line); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitCapture(t, base, session, "0", "INSIDE-DONE")
	data, err := os.ReadFile(explain)
	if err != nil {
		t.Fatalf("read the inside hook's --explain: %v", err)
	}
	note("inside  %-10s %s", "claude-code", strings.TrimSpace(string(data)))
	got = parseExplained(t, string(data))
	if got.PaneBy != "env" || got.Window != win || got.HarnessPID <= 1 {
		t.Fatalf("the inside hook did not report for the pane by its environment, with a harness pid: %+v", got)
	}
	if got.Applied == nil || !*got.Applied || got.Reason != "" {
		t.Errorf("a prompt from the harness in the pane: applied=%s reason=%q, want applied", appliedText(got.Applied), got.Reason)
	}
	st := readAgentState(t, base, session, win)
	note("  pane after the inside prompt: state=%s harness=%s agent_session_id=%s", st.State, st.Harness, st.AgentSession)
	if st.State != "working" || st.AgentSession != "own-1" {
		t.Errorf("the harness in the pane did not set its state: %+v", st)
	}
	if _, listed := paneHarness(t, base, session)[win]; !listed {
		t.Error("list-agents does not list the pane its own harness reported")
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", session, "\n"); err != nil {
		t.Fatalf("send-text: %v\n%s", err, out)
	}
	waitCapture(t, base, session, "0", "INSIDE-FREE")

	// A pane chosen with --window by a harness whose environment names no pane
	// is the caller's choice, as the suite's other hook tests make it, and is
	// taken although the harness runs outside the pane.
	got = outside("", "claude-code", `{"hook_event_name":"Stop","session_id":"own-1"}`, "--session", session, "--window", win)
	if got.PaneBy != "flag" || got.Applied == nil || !*got.Applied || got.State != "done" {
		t.Errorf("a report for a pane chosen with --window: pane_by=%q applied=%s state=%q reason=%q, want applied, done", got.PaneBy, appliedText(got.Applied), got.State, got.Reason)
	}

	// inPaneDetached starts server from the pane's shell, and the hook under
	// the harness it runs on a terminal of its own. The server leaves the
	// pane, and the harness carries the pane's environment, as the
	// background session does.
	inPaneDetached := func(label, server, payload string, env ...string) hookExplained {
		t.Helper()
		in, out := files(payload)
		words := []string{"env"}
		for _, kv := range append(detachedEnv(t, in, out), env...) {
			words = append(words, quote(kv))
		}
		words = append(words, quote(server), quote(tuiosBin), "agent-hook", "claude-code", "--timeout", "10s", "--explain")
		if out, err := tuiosCLI(t, base, "send-text", "-s", session, strings.Join(words, " ")+"\n"); err != nil {
			t.Fatalf("send-text: %v\n%s", err, out)
		}
		stderr, _ := waitStandIn(t, out)
		note("%-7s %-10s %s", label, "claude-code", strings.TrimSpace(stderr))
		got := parseExplained(t, stderr)
		if got.PaneBy != "env" || got.Window != win || got.HarnessPID <= 1 {
			t.Fatalf("the hook in %s did not report for the pane by its environment, with a harness pid: %+v", label, got)
		}
		return got
	}
	checkTaken := func(label, step string, got hookExplained, state, conversation string) {
		t.Helper()
		if got.Applied == nil || !*got.Applied || got.Reason != "" {
			t.Errorf("%s from a harness in %s in the pane: applied=%s reason=%q, want applied", step, label, appliedText(got.Applied), got.Reason)
		}
		if got.State != state {
			t.Errorf("%s from a harness in %s in the pane set %q, want %s", step, label, got.State, state)
		}
		// The stand-in harness exits as soon as its hook returns, which a real
		// one does not. The daemon then lapses a reported state on a pane at
		// its shell, by design (agent_detect.go), and that sweep can come
		// before this read. So the state the hook set is read from its
		// --explain line, and the pane is checked for the conversation, which
		// the lapse keeps, and for a state no other report set.
		st := readAgentState(t, base, session, win)
		note("  pane after %s in %s: state=%s harness=%s agent_session_id=%s", step, label, st.State, st.Harness, st.AgentSession)
		if st.AgentSession != conversation || (st.State != state && st.State != "none") {
			t.Errorf("the harness in %s in the pane did not set its state with %s: %+v, want %s (or none once the harness left) with %s", label, step, st, state, conversation)
		}
	}

	// A rootless container in the pane: its helper leaves the pane, and the
	// shell inside gets a terminal of its own.
	got = inPaneDetached("conmon", conmon, `{"hook_event_name":"UserPromptSubmit","session_id":"box-1","prompt":"in a container"}`)
	checkTaken("conmon", "a prompt", got, "working", "box-1")
	got = inPaneDetached("conmon", conmon, `{"hook_event_name":"Stop","session_id":"box-1"}`)
	checkTaken("conmon", "a Stop", got, "done", "box-1")

	// tmux in the pane: its server leaves the pane the same way.
	got = inPaneDetached("tmux", tmux, `{"hook_event_name":"UserPromptSubmit","session_id":"mux-1","prompt":"in tmux"}`)
	checkTaken("tmux", "a prompt", got, "working", "mux-1")

	got = inPaneDetached("tmux", tmux, `{"hook_event_name":"Stop","session_id":"mux-1"}`)
	checkTaken("tmux", "a Stop", got, "done", "mux-1")

	// A background-session host that a program in the pane started, and that
	// stays its child: Claude Code's daemon stays a child of the claude in the
	// pane that started it, so each background session it runs descends from
	// the pane. The pane is done, so no guard on a running turn stands in the
	// way. Its prompt is refused, and the pane keeps tmux's state.
	got = inPaneDetached("bg-child", bgHost, `{"hook_event_name":"UserPromptSubmit","session_id":"phantom-2","prompt":"forked conversation"}`,
		standInServerArgEnv+"=--bg-pty-host", standInStayEnv+"=1")
	if got.Applied == nil || *got.Applied || got.Reason != "foreign_pane" {
		t.Errorf("a prompt from a background session whose daemon the pane started: applied=%s reason=%q, want refused with foreign_pane", appliedText(got.Applied), got.Reason)
	}
	st = readAgentState(t, base, session, win)
	note("  pane after the prompt under bg-child: state=%s harness=%s agent_session_id=%s", st.State, st.Harness, st.AgentSession)
	// tmux's harness has exited, so its done state may have lapsed to none
	// (see checkTaken). What must not happen is the refused report taking
	// the pane: its conversation or its working state.
	if st.AgentSession != "mux-1" || (st.State != "done" && st.State != "none") {
		t.Errorf("a background session whose daemon the pane started took the pane over: %+v, want done (or none once tmux's harness left) with mux-1", st)
	}
}
