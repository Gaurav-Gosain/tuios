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

func TestTurnParts(t *testing.T) {
	for _, tc := range []struct {
		turn          Turn
		now           int64
		label, result string
	}{
		{Turn{Finished: true, StartAt: 1000, EndAt: 841000, ChangedFiles: 4, Passed: 142}, 900000, "Worked 14 min", "4 files, 142 tests pass"},
		{Turn{StartAt: 1000, Thoughts: 412}, 3841000, "Working 1 h 4 min", "412 steps"},
		{Turn{Finished: true, ChangedFiles: 1, Passed: 1, Failed: 1, FixedBy: map[int]int{0: 2}}, 0, "Worked", "1 file, 1 test passes, 1 failed, then fixed"},
		{Turn{StartAt: 1000, EndAt: 4500, Thoughts: 1}, 0, "Working 3 s", "1 step"},
		{Turn{Finished: true, Thoughts: 1, Interrupted: true}, 0, "Worked", "1 step, stopped"},
		{Turn{}, 90000, "Working", ""},
	} {
		label, result := TurnParts(&tc.turn, tc.now)
		if label != tc.label || result != tc.result {
			t.Errorf("got %q %q, want %q %q", label, result, tc.label, tc.result)
		}
	}
}

func TestTurnPartsFromResults(t *testing.T) {
	run := func(cmd, status string, n int) Step {
		return FoldStep(&Entry{Kind: KindToolCall, Tool: "Bash", Target: cmd}, &Entry{Status: status, Truncated: true, Report: &TestReport{Runner: "pytest", Passed: n}})
	}
	edit := Step{Kind: KindToolCall, Tool: "Edit", Target: "one.go", Status: StatusOK}
	failed := edit
	failed.Target, failed.Status = "two.go", StatusError
	steps := []Step{edit, edit, failed, run("pytest", StatusError, 3), run("pytest", StatusOK, 142), run("pytest", StatusOK, 142), run("echo output", StatusOK, 99), {Kind: KindText, Role: RoleAssistant}}
	turn := Turns(steps, true)[0]
	if _, got := TurnParts(&turn, 0); got != "1 file, 142 tests pass, 1 failed, then fixed, 1 still failed" {
		t.Fatal(got)
	}
}

func TestCockpitTurnGroupsTools(t *testing.T) {
	steps := []Step{
		{Kind: KindToolCall, Tool: "Edit"},
		{Kind: KindToolCall, Tool: "WebSearch"},
		{Kind: KindToolCall, Tool: "AskUserQuestion"},
		{Kind: KindToolCall, Tool: "Agent"},
		{Kind: KindText, Role: RoleAssistant},
	}
	desktop := CockpitTurns(steps, true)[0]
	if got := desktop.Summary(); got != "Edited 1 file, searched once and used 2 tools" || !desktop.Hidden(steps, 2) {
		t.Fatalf("desktop summary %q, question hidden %v", got, desktop.Hidden(steps, 2))
	}
	phone := Turns(steps, true)[0]
	if got := phone.Summary(); got != "Changed 1 file, used the web once and 2 other actions" || phone.Hidden(steps, 2) {
		t.Fatalf("phone summary %q, question hidden %v", got, phone.Hidden(steps, 2))
	}
}

func TestCockpitTurnKeepsErrorsBeforeAnAnswer(t *testing.T) {
	steps := []Step{
		{Role: RoleUser, Kind: KindText, Text: "check"},
		{Kind: KindToolCall, Tool: "Read"},
		{Role: RoleAssistant, Kind: KindError, Text: "error during work"},
		{Role: RoleAssistant, Kind: KindText, Text: "answer"},
	}
	desktop := CockpitTurns(steps, true)[0]
	if desktop.Folds() || desktop.Failed != 1 || desktop.Summary() != "Read 1 file (1 failed)" {
		t.Fatalf("desktop summary %q, folds %v", desktop.Summary(), desktop.Folds())
	}
	phone := Turns(steps, true)[0]
	if !phone.Folds() || phone.Failed != 0 || phone.Hidden(steps, 2) {
		t.Fatalf("phone summary %q, folds %v, error hidden %v", phone.Summary(), phone.Folds(), phone.Hidden(steps, 2))
	}
}
