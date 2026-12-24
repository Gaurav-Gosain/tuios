package transcriptview

import (
	"strings"
	"testing"
)

func TestGroupParts(t *testing.T) {
	var reads []WorkStep
	for _, name := range []string{"src/a", "src/b", "src/c", "src/d", "test/a"} {
		r := resultEntry("id", strings.Repeat("line\n", 248), false)
		reads = append(reads, WorkStep{Entry: Entry{Kind: KindToolCall, Tool: "Read", Target: name, Status: StatusOK}, Result: &r})
	}
	edit := func(path string, added, removed int) WorkStep {
		return WorkStep{Entry: Entry{Kind: KindToolCall, Tool: "Edit", Status: StatusOK, Diff: &Diff{File: path, Added: added, Removed: removed}}}
	}
	a, b, c := edit("src/invoice.go", 3, 10), edit("src/invoice.go", 7, 30), edit("src/invoice.go", 2, 0)
	failed := a
	failed.Status = StatusError
	missing := reads[1]
	missing.Result = &Entry{Text: "first", Truncated: true}
	for _, tc := range []struct {
		steps                []WorkStep
		verb, object, result string
	}{
		{reads, "Read", "5 files", "1,240 lines"},
		{[]WorkStep{reads[0], missing}, "Read", "2 files", ""},
		{[]WorkStep{a, b, c}, "Changed", "invoice.go, 3 times", "+12 -40"},
		{[]WorkStep{a, b, edit("test/invoice.go", 1, 0)}, "Changed", "2 files", "+11 -40"},
		{[]WorkStep{a, failed, b}, "", "", ""},
		{[]WorkStep{a, reads[0]}, "", "", ""},
		{[]WorkStep{a, {Entry: Entry{Kind: KindText}}, b}, "", "", ""},
		{[]WorkStep{a, {Entry: Entry{Kind: KindToolCall, Tool: "AskUserQuestion", Status: StatusOK}}, b}, "", "", ""},
		{nil, "", "", ""},
	} {
		v, o, r := GroupParts(tc.steps)
		if v != tc.verb || o != tc.object || r != tc.result {
			t.Errorf("got %q %q %q, want %q %q %q", v, o, r, tc.verb, tc.object, tc.result)
		}
	}
}

func TestRecordedReadLines(t *testing.T) {
	es := readExample(t, FormatClaude, `{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"r","content":"header\ntext"}]},"toolUseResult":{"file":{"numLines":1}}}`)
	if got := StepResult(&Entry{Tool: "Read"}, &es[0]); got != "1 line" {
		t.Fatal(got)
	}
}
