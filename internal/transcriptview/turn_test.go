package transcriptview

import (
	"strings"
	"testing"
)

func TestTurnTargets(t *testing.T) {
	var steps []Step
	for range 5 {
		steps = append(steps, Step{Kind: KindToolCall, Tool: "Edit", Target: "one/file"})
	}
	for _, target := range []string{"one/file", "two/file", "one/file"} {
		steps = append(steps, Step{Kind: KindToolCall, Tool: "Read", Target: target})
	}
	turn := Turns(steps, true)[0]
	if turn.Work() != 8 || turn.Summary() != "Changed 1 file, 5 edits and read 2 files" {
		t.Fatal(turn.Summary(), turn.Work())
	}
}

func TestTurnRetry(t *testing.T) {
	call := func(cmd, status, output string) Step {
		return Step{Kind: KindToolCall, Tool: "Bash", Target: cmd, Status: status, Output: output}
	}
	bad := call("go test ./...", StatusError, "--- FAIL: TestDraw")
	good := call("go test ./...", StatusOK, "ok")
	answer := Step{Role: RoleAssistant, Kind: KindText}
	for _, tc := range []struct {
		label string
		steps []Step
		fold  bool
	}{
		{"command", []Step{bad, good, answer}, true},
		{"named test", []Step{bad, call("go test -run TestDraw -v", StatusOK, "--- PASS: TestDraw (0.1s)"), answer}, true},
		{"other test", []Step{bad, call("go test -run TestBlue", StatusOK, "--- PASS: TestBlue"), answer}, false},
		{"different runner", []Step{bad, call("echo ok", StatusOK, "--- PASS: TestDraw"), answer}, false},
		{"failed again", []Step{bad, good, bad, answer}, false},
		{"harness stopped", []Step{bad, good, {Kind: KindError}, {Kind: KindText, Role: RoleUser}}, false},
		{"next prompt", []Step{bad, {Kind: KindText, Role: RoleUser}, good, answer}, false},
		{"declined", []Step{bad, call("go test ./...", StatusDeclined, ""), answer}, false},
	} {
		turn := Turns(tc.steps, true)[0]
		if turn.Folds() != tc.fold || tc.fold && (turn.FixedBy[0] != 1 || !strings.Contains(turn.Summary(), "1 failed, then fixed")) {
			t.Errorf("%s: %+v", tc.label, turn)
		}
	}
}
