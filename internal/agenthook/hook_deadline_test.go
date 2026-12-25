package agenthook

import (
	"bytes"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// TestAgentHookWaitsForASlowDaemon: with a slow daemon, a prompt that the Inbox
// may answer gets AnswerDeadline for its report, and is held and answered. Each
// other hook gives up at Deadline: with approvals off, a plan with hold_plans
// off, an event that asks nothing, a call the Inbox does not take, and a
// --timeout of its own. The times are exact, because the clock is not real.
func TestAgentHookWaitsForASlowDaemon(t *testing.T) {
	bash := func(_ string, plan bool) bool { return !plan }
	const (
		plan  = `{"hook_event_name":"PermissionRequest","session_id":"s1","tool_name":"ExitPlanMode","tool_input":{"plan":"# Split billing\n\nMove it."}}`
		tool  = `{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`
		other = `{"hook_event_name":"PermissionRequest","session_id":"s1","tool_name":"NotebookEdit","tool_input":{"notebook_path":"a.ipynb"}}`
	)
	for _, tc := range []struct {
		name    string
		payload string
		holds   func(string, bool) bool
		timeout time.Duration
		slow    time.Duration
		took    time.Duration
		held    bool
	}{
		{name: "a prompt with approvals on", payload: claudeBash, holds: bash, slow: 3 * time.Second, took: 3 * time.Second, held: true},
		{name: "a fast daemon", payload: claudeBash, holds: bash, held: true},
		{name: "a stuck daemon", payload: claudeBash, holds: bash, slow: time.Minute, took: AnswerDeadline},
		{name: "approvals off", payload: claudeBash, holds: func(string, bool) bool { return false }, slow: 3 * time.Second, took: Deadline},
		{name: "nobody says if approvals are on", payload: claudeBash, slow: 3 * time.Second, took: Deadline},
		{name: "a plan with hold_plans off", payload: plan, holds: bash, slow: 3 * time.Second, took: Deadline},
		{name: "a tool call", payload: tool, holds: bash, slow: 3 * time.Second, took: Deadline},
		{name: "a call the Inbox does not take", payload: other, holds: bash, slow: 3 * time.Second, took: Deadline},
		{name: "a timeout of its own", payload: claudeBash, holds: bash, timeout: time.Second, slow: 3 * time.Second, took: time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := &holdDaemon{answer: answerWith("once", "answered", "")}
				var stdout, stderr bytes.Buffer
				dials := 0
				start := time.Now()
				Run(Options{Explain: true, Timeout: tc.timeout}, []string{"claude-code"}, IO{
					Stdin:  strings.NewReader(tc.payload),
					Stdout: &stdout,
					Stderr: &stderr,
					Getenv: func(k string) string { return map[string]string{"TUIOS_PANE_ID": "w7", "TUIOS_SESSION": "work"}[k] },
					Dial: func() (Caller, error) {
						if dials++; dials == 1 {
							time.Sleep(tc.slow)
						}
						return d, nil
					},
					Holds: tc.holds,
				})
				took, printed, held := time.Since(start), stdout.String(), len(d.holdCalls())
				time.Sleep(tc.slow)
				synctest.Wait()
				if stdout.String() != printed || len(d.holdCalls()) != held {
					t.Error("the hook still held or printed after it gave up")
				}
				if took != tc.took {
					t.Errorf("the hook took %s, want %s\n%s", took, tc.took, stderr.String())
				}
				if want := map[bool]int{true: 1}[tc.held]; held != want || strings.Contains(printed, `"behavior":"allow"`) != tc.held {
					t.Errorf("held %d times and printed %q, want held %t\n%s", held, printed, tc.held, stderr.String())
				}
				if tc.held && d.timeout != agentHookHoldMax-tc.took {
					t.Errorf("the hold may take %s, so the hook can outlive the limit of the harness", d.timeout)
				}
			})
		})
	}
}
