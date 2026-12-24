package transcriptview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readExample(t *testing.T, format, records string) []Entry {
	t.Helper()
	name := filepath.Join(t.TempDir(), "sample.jsonl")
	if err := os.WriteFile(name, []byte(records+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := Read(name, Options{Format: format, Clean: func(s string) string { return strings.ReplaceAll(s, "PRIVATE", "masked") }})
	if err != nil || p.Skipped != 0 {
		t.Fatalf("read: %v, skipped %d", err, p.Skipped)
	}
	return p.Entries
}

func TestStepWords(t *testing.T) {
	for _, tc := range []struct{ tool, target, want string }{
		{"Bash", "bash -lc 'cd project && go test ./... 2>&1 | tail -20'", "Ran the tests"},
		{"shell", "cd project && bash -lc 'pytest' 2>&1 | tail -n 4", "Ran the tests"},
		{"Bash", "go test -run TestOne ./...", "Ran go test -run TestOne ./..."},
		{"Bash", "go test ./internal/math", "Ran go test ./internal/math"},
		{"exec_command", "pytest -k small", "Ran pytest -k small"},
		{"run_command", "cargo test check", "Ran cargo test check"},
		{"shell", "git diff", "Checked the changes"},
		{"Bash", "ls", "Listed files"},
		{"shell", "npm ci", "Installed dependencies"},
		{"Bash", "go build ./...", "Built the project"},
		{"Bash", "npm run lint", "Ran the linter"},
		{"Read", "x/main.go", "Read main.go"},
		{"WebFetch", "https://go.dev/ref/spec?q=1", "Read go.dev/ref/spec"},
		{"WebSearch", "go iter", "Searched the web for go iter"},
	} {
		e := Entry{Tool: tc.tool, Target: tc.target}
		if got := StepWords(&e, StepDone); got != tc.want || e.Target != tc.target {
			t.Errorf("%q: %q, want %q", tc.target, got, tc.want)
		}
	}
	es := readExample(t, FormatClaude, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","id":"c","input":{"command":"cd dir && git diff\nls","description":"Check PRIVATE files"}}]}}`)
	if len(es) != 1 || StepWords(&es[0], StepDone) != "Check masked files" || es[0].ExactCommand() != "cd dir && git diff\nls" {
		t.Fatalf("description and command: %+v", es)
	}
}

func TestStepResults(t *testing.T) {
	for _, tc := range []struct{ cmd, output, want string }{
		{"go test -v", "--- PASS: TestA (0.00s)\n    --- PASS: TestA/sub (0.00s)\n--- PASS: TestB (0.00s)", "2 pass"},
		{"go test ./...", "ok  m/app  3s\nok  m/lib  2s", "exit 0"},
		{"pytest -q", "=== 7 passed, 1 skipped in 0.12s ===", "7 pass"},
		{"npx jest", "Tests:  5 passed, 5 total", "5 pass"},
		{"cargo test", "test result: ok. 3 passed; 0 failed; 0 ignored\ntest result: ok. 2 passed; 0 failed; 0 ignored", "5 pass"},
		{"make test", "2 passed in 1.12s", "exit 0"},
		{"pytest", "Tests:  5 passed, 5 total", "exit 0"},
	} {
		e := Entry{Tool: "Bash", Target: tc.cmd, Status: StatusOK}
		r := Entry{Text: tc.output, ExitCode: new(0), DurationMS: 10000}
		if got := StepResult(&e, &r); got != tc.want {
			t.Errorf("%q: %q, want %q", tc.cmd, got, tc.want)
		}
	}
	if got := StepResult(&Entry{Tool: "Bash", Target: "go build ./payments", Status: StatusError}, &Entry{Text: "undefined: store", ExitCode: new(1)}); got != "Failed" {
		t.Errorf("a command that failed says %q", got)
	}
	es := readExample(t, FormatCodex, `{"type":"response_item","payload":{"type":"function_call","call_id":"a","name":"exec_command","arguments":{"cmd":"go test -v"}}}
{"type":"response_item","payload":{"type":"function_call_output","call_id":"a","output":"Exit code: 1\nWall time: 12.5 seconds\nOutput:\n`+strings.Repeat(`progress\n`, 40)+`--- FAIL: TestBlue (0.00s)\ntrace\nFAIL"}}`)
	if len(es) != 2 || !strings.HasPrefix(es[1].Text, "--- FAIL: TestBlue") || !es[1].Truncated || StepResult(&es[0], &es[1]) != "1 failed, 12s" {
		t.Fatalf("diagnostic: %+v", es)
	}
}

func TestRecordedMatches(t *testing.T) {
	for _, tc := range []struct{ tool, data, want string }{
		{"Grep", `{"numMatches":6,"numFiles":3}`, "6 places, 3 files"},
		{"Glob", `{"numFiles":0}`, "0 files"},
		{"Grep", `{}`, ""},
		{"WebSearch", `{"results":[{"content":[{"url":"https://example.org"}]}]}`, "1 result"},
	} {
		es := readExample(t, FormatClaude, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r","content":"first\nsecond"}]},"toolUseResult":`+tc.data+`}`)
		if got := StepResult(&Entry{Tool: tc.tool, Status: StatusOK}, &es[0]); got != tc.want {
			t.Errorf("%s: %q", tc.tool, got)
		}
	}
}

func TestStepParts(t *testing.T) {
	for _, tc := range []struct {
		entry        Entry
		when         StepTime
		verb, object string
	}{
		{Entry{Tool: "Read", Target: "app/main.go"}, StepDone, "Read", "main.go"},
		{Entry{Tool: "Edit", Diff: &Diff{File: "src/a.go"}}, StepRuns, "Changing", "a.go"},
		{Entry{Tool: "Bash", Command: "cd app && go test ./..."}, StepRuns, "Running", "all tests"},
		{Entry{Tool: "Bash", Command: "go test ./api"}, StepAsked, "Run", "go test ./api"},
		{Entry{Tool: "Bash", Description: "Check the build"}, StepDone, "", "Check the build"},
		{Entry{Tool: "WebSearch", Target: "red blue"}, StepRuns, "Searching the web for", "red blue"},
		{Entry{Tool: "wait", Target: "2 helpers"}, StepRuns, "Waiting for", "2 helpers"},
		{Entry{Kind: KindThinking}, StepRuns, "Thinking", ""},
	} {
		verb, object := StepParts(&tc.entry, tc.when)
		if verb != tc.verb || object != tc.object || StepWords(&tc.entry, tc.when) != strings.TrimSpace(tc.verb+" "+tc.object) {
			t.Errorf("%+v: got %q + %q, want %q + %q", tc.entry, verb, object, tc.verb, tc.object)
		}
	}
}
